package collect

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/dfornika/slurm-monitor/internal/cache"
	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// Options configure Run.
type Options struct {
	Dir    string
	Runner slurm.Runner
	User   string // who runs it, for the manifest and the lock

	Every        map[string]time.Duration // how often each kind is read; a kind left out is not
	HistoryHours int                      // the history snapshot's window (all users)

	Cache string // the Efficiency cache to keep usage in, or "" for none
	Files fs.FS  // where jobs' work dirs are read (nil: the file system)
	Once  bool   // read each kind once, then return
	Log   io.Writer
}

// staleLock is how long a lock may go without a refresh (every 30 s, and
// after a slow sacct) before another host's collect takes it over.
const staleLock = 5 * time.Minute

// maxBackoff caps the wait after errors in a row.
const maxBackoff = 10 * time.Minute

// cacheWait is how long collect waits for another cache writer (an
// import) before leaving that round's usage for the next.
const cacheWait = 5 * time.Second

type kindState struct {
	every time.Duration
	next  time.Time
	fails int
}

// Run reads Slurm's state on its intervals and writes snapshots to o.Dir
// until ctx ends (or once, with o.Once). It holds the directory's lock
// while it runs; another collect for the same directory is refused.
func Run(ctx context.Context, o Options) error {
	if o.Log == nil {
		o.Log = io.Discard
	}
	if o.HistoryHours <= 0 {
		o.HistoryHours = 24
	}
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return err
	}
	lock, err := TakeLock(o.Dir, o.User, staleLock)
	if err != nil {
		return err
	}
	defer lock.Release()

	host, _ := os.Hostname()
	man := Manifest{Schema: Schema, Host: host, User: o.User, PID: os.Getpid(), Started: time.Now(), Files: map[string]FileEntry{}}
	if old, err := ReadManifest(o.Dir); err == nil {
		for k, e := range old.Files { // keep what is known of files not rewritten yet
			man.Files[k] = e
		}
	}
	if b, err := o.Runner.Run(ctx, slurm.VersionCmd); err == nil {
		man.SlurmVersion = slurm.ParseVersion(b)
	}
	usage := false // sacct records CPU time and MaxRSS here
	if b, err := o.Runner.Run(ctx, slurm.ConfigCmd); err == nil {
		conf := slurm.ParseConfig(b)
		usage, _ = conf.UsageRecorded()
		man.AcctGather = conf["JobAcctGatherType"]
	}

	c := &collector{o: o, man: &man, usage: usage, noTrace: map[string]bool{}}
	kinds := map[string]*kindState{}
	now := time.Now()
	for _, k := range Kinds {
		if d := o.Every[k]; d > 0 {
			kinds[k] = &kindState{every: d, next: now}
			e := man.Files[k]
			e.File, e.EverySeconds = k+".json", int(d/time.Second)
			man.Files[k] = e
		}
	}
	if len(kinds) == 0 {
		return errors.New("nothing to collect")
	}
	fmt.Fprintf(o.Log, "collecting into %s (%s)\n", o.Dir, everyText(o.Every))
	touched := now
	for {
		now = time.Now()
		for _, k := range Kinds {
			ks := kinds[k]
			if ks == nil || now.Before(ks.next) {
				continue
			}
			if err := c.collect(ctx, k); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				ks.fails++
				ks.next = time.Now().Add(min(maxBackoff, ks.every<<min(ks.fails, 6)))
				if ks.fails == 1 || ks.fails%10 == 0 {
					fmt.Fprintf(o.Log, "%s: %v (try %d; next in %s)\n", k, err, ks.fails, time.Until(ks.next).Round(time.Second))
				}
			} else {
				if ks.fails > 0 {
					fmt.Fprintf(o.Log, "%s: working again\n", k)
				}
				ks.fails, ks.next = 0, time.Now().Add(ks.every)
			}
			c.man.Updated = time.Now()
			if err := writeJSON(o.Dir, ManifestFile, c.man); err != nil {
				fmt.Fprintf(o.Log, "manifest: %v\n", err)
			}
		}
		if o.Once {
			return nil
		}
		if time.Since(touched) > 30*time.Second {
			lock.Touch()
			touched = time.Now()
		}
		next := now.Add(time.Minute)
		for _, ks := range kinds {
			if ks.next.Before(next) {
				next = ks.next
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(max(time.Until(next), 100*time.Millisecond)):
		}
	}
}

func everyText(every map[string]time.Duration) string {
	var parts []string
	for _, k := range Kinds {
		if d := every[k]; d > 0 {
			parts = append(parts, fmt.Sprintf("%s every %s", k, d))
		}
	}
	return strings.Join(parts, ", ")
}

type collector struct {
	o       Options
	man     *Manifest
	usage   bool
	noTrace map[string]bool // jobs whose work dir had no trace: not read again
}

// collect reads one kind and writes its file. A failed read leaves the
// file as it was and records the error in the manifest.
func (c *collector) collect(ctx context.Context, kind string) error {
	e := c.man.Files[kind]
	s, err := c.read(ctx, kind)
	var pe *slurm.ParseError
	if err != nil && !errors.As(err, &pe) {
		e.Error, e.ErrorAt = err.Error(), now()
		c.man.Files[kind] = e
		return err
	}
	s.Header = Header{Schema: Schema, Kind: kind, Taken: time.Now(), Host: c.man.Host,
		SlurmVersion: c.man.SlurmVersion, EverySeconds: e.EverySeconds}
	if werr := writeJSON(c.o.Dir, kind+".json", s); werr != nil {
		e.Error, e.ErrorAt = "writing the snapshot: "+werr.Error(), now()
		c.man.Files[kind] = e
		return werr
	}
	e.Taken, e.Error, e.ErrorAt = s.Taken, "", nil
	if err != nil { // some lines could not be read: the rest were written
		e.Error, e.ErrorAt = err.Error(), now()
	}
	c.man.Files[kind] = e
	if kind == KindHistory && c.o.Cache != "" {
		c.keepUsage(ToHist(s.History))
	}
	return nil
}

func (c *collector) read(ctx context.Context, kind string) (Snapshot, error) {
	var s Snapshot
	switch kind {
	case KindQueue:
		b, err := c.o.Runner.Run(ctx, slurm.QueueCmd)
		if err != nil {
			return s, err
		}
		jobs, err := slurm.ParseQueue(b)
		s.Jobs = FromJobs(jobs)
		return s, err
	case KindNodes:
		b, err := c.o.Runner.Run(ctx, slurm.NodesCmd)
		if err != nil {
			return s, err
		}
		nodes, err := slurm.ParseNodes(b)
		s.Nodes = FromNodes(nodes)
		return s, err
	case KindPriority:
		b, err := c.o.Runner.Run(ctx, slurm.PriorityCmd)
		if err != nil {
			return s, err
		}
		ps, err := slurm.ParsePriority(b)
		s.Priority = FromPrios(ps)
		return s, err
	case KindHistory:
		b, err := c.o.Runner.Run(ctx, slurm.HistoryCmd("", c.o.HistoryHours))
		if err != nil {
			return s, err
		}
		js, err := slurm.ParseHistory(b)
		s.Hours, s.History = c.o.HistoryHours, FromHist(js)
		return s, err
	}
	return s, fmt.Errorf("unknown kind %q", kind)
}

// keepUsage puts finished jobs' usage in the Efficiency cache: sacct's,
// where the cluster records it, and the Nextflow trace in the work dirs of
// Nextflow's tasks (jobs named nf-...) that the cache does not have yet.
// A cache busy with another writer is left for the next round.
func (c *collector) keepUsage(jobs []slurm.HistJob) {
	var tasks []cache.Task
	if c.usage {
		for _, j := range jobs {
			if t, ok := cache.FromHist(j); ok {
				tasks = append(tasks, t)
			}
		}
	}
	db, err := cache.Open(c.o.Cache)
	if err != nil {
		fmt.Fprintf(c.o.Log, "cache: %v\n", err)
		return
	}
	have, err := db.HasJobs()
	db.Close()
	if err != nil {
		fmt.Fprintf(c.o.Log, "cache: %v\n", err)
		return
	}
	var nf []slurm.HistJob
	for _, j := range jobs {
		if strings.HasPrefix(j.Name, "nf-") && !c.noTrace[j.ID] {
			nf = append(nf, j)
		}
	}
	files := c.o.Files
	if files == nil {
		files = os.DirFS("/")
	}
	traced, _, _ := cache.TracesOf(files, nf, have)
	seen := map[string]bool{}
	for _, t := range traced {
		seen[t.JobID] = true
	}
	for _, j := range nf {
		if j.Finished() && j.WorkDir != "" && !have[j.ID] && !seen[j.ID] {
			c.noTrace[j.ID] = true
		}
	}
	tasks = append(tasks, traced...)
	if len(tasks) == 0 {
		return
	}
	a, err := cache.Save(c.o.Cache, tasks, "", cacheWait)
	switch {
	case errors.Is(err, cache.ErrBusy):
		fmt.Fprintf(c.o.Log, "cache: busy, left for the next round\n")
	case err != nil:
		fmt.Fprintf(c.o.Log, "cache: %v\n", err)
	case a.New > 0:
		fmt.Fprintf(c.o.Log, "cache: %d new tasks, %d updated\n", a.New, a.Updated)
	}
}

func now() *time.Time {
	t := time.Now()
	return &t
}
