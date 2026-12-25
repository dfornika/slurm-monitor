package collect

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dfornika/slurm-monitor/internal/cache"
	"github.com/dfornika/slurm-monitor/internal/slurm"
)

func demoEvery() map[string]time.Duration {
	return map[string]time.Duration{KindQueue: 15 * time.Second, KindNodes: 30 * time.Second,
		KindPriority: 5 * time.Minute, KindHistory: 10 * time.Minute}
}

func TestRoundTrip(t *testing.T) {
	r := slurm.Demo()
	ctx := context.Background()
	b, _ := r.Run(ctx, slurm.QueueCmd)
	jobs, _ := slurm.ParseQueue(b)
	if got := ToJobs(FromJobs(jobs)); !reflect.DeepEqual(got, roundTimes(jobs)) {
		t.Errorf("jobs differ after the round trip:\n%+v\n%+v", got[0], jobs[0])
	}
	b, _ = r.Run(ctx, slurm.NodesCmd)
	nodes, _ := slurm.ParseNodes(b)
	if got := ToNodes(FromNodes(nodes)); !reflect.DeepEqual(got, nodes) {
		t.Error("nodes differ after the round trip")
	}
	b, _ = r.Run(ctx, slurm.HistoryCmd("", 24))
	hist, _ := slurm.ParseHistory(b)
	back := ToHist(FromHist(hist))
	for i := range hist {
		h, g := hist[i], back[i]
		if g.ID != h.ID || g.Elapsed != h.Elapsed.Truncate(time.Second) || g.MaxRSS != h.MaxRSS || !g.End.Equal(h.End) || g.WorkDir != h.WorkDir {
			t.Fatalf("history %d: %+v, want %+v", i, g, h)
		}
	}
}

// roundTimes: times keep whole seconds in the files.
func roundTimes(js []slurm.Job) []slurm.Job {
	out := make([]slurm.Job, len(js))
	for i, j := range js {
		j.Submit, j.Start = parseTS(ts(j.Submit)), parseTS(ts(j.Start))
		out[i] = j
	}
	return out
}

func TestRunOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "snapshots")
	db := filepath.Join(t.TempDir(), "cache.db")
	err := Run(context.Background(), Options{Dir: dir, Runner: slurm.Demo(), User: "alice", Every: demoEvery(),
		Cache: db, Files: slurm.DemoFiles(), Once: true})
	if err != nil {
		t.Fatal(err)
	}
	man, err := ReadManifest(dir)
	if err != nil || man.SlurmVersion != "20.11.8" || man.User != "alice" || len(man.Files) != 4 || man.AcctGather == "" {
		t.Fatalf("manifest: %+v, %v", man, err)
	}
	for _, k := range Kinds {
		e := man.Files[k]
		if e.Taken.IsZero() || e.Error != "" || e.File != k+".json" || e.EverySeconds == 0 {
			t.Errorf("%s: %+v", k, e)
		}
		s, err := Read(dir, k)
		if err != nil || !s.Taken.Equal(e.Taken) || s.Kind != k {
			t.Errorf("%s: %v", k, err)
		}
	}
	s, _ := Read(dir, KindHistory)
	users := map[string]bool{}
	for _, j := range s.History {
		users[j.User] = true
	}
	if len(users) < 2 || s.Hours != 24 {
		t.Errorf("history should hold every user's jobs over 24 hours: %v, %d", users, s.Hours)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".*tmp*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
	if _, err := os.Stat(filepath.Join(dir, LockFile)); !errors.Is(err, os.ErrNotExist) {
		t.Error("the lock should be given back")
	}
	c, _ := cache.Open(db)
	defer c.Close()
	ts, _ := c.Tasks()
	if len(ts) == 0 {
		t.Error("the cache should hold the history's usage")
	}
}

// A command that fails leaves its file as it was, and says so in the
// manifest; the others are still written.
type failing struct {
	slurm.Runner
	name string
}

func (f failing) Run(ctx context.Context, c slurm.Cmd) ([]byte, error) {
	if c.Name == f.name {
		return nil, errors.New("sprio: Unable to contact slurm controller")
	}
	return f.Runner.Run(ctx, c)
}

func TestAFailureKeepsTheLastSnapshot(t *testing.T) {
	dir := t.TempDir()
	o := Options{Dir: dir, Runner: slurm.Demo(), Every: demoEvery(), Once: true}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	before, _ := Read(dir, KindPriority)
	o.Runner = failing{slurm.Demo(), "sprio"}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	man, _ := ReadManifest(dir)
	e := man.Files[KindPriority]
	if !strings.Contains(e.Error, "Unable to contact") || e.ErrorAt == nil || !e.Taken.Equal(before.Taken) {
		t.Errorf("priority: %+v", e)
	}
	if after, _ := Read(dir, KindPriority); len(after.Priority) != len(before.Priority) || !after.Taken.Equal(before.Taken) {
		t.Error("the last good priority snapshot should stay")
	}
	if q := man.Files[KindQueue]; q.Error != "" || !q.Taken.After(before.Taken) {
		t.Errorf("queue: %+v", q)
	}
}

func TestOneCollectPerDir(t *testing.T) {
	dir := t.TempDir()
	l, err := TakeLock(dir, "alice", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	err = Run(context.Background(), Options{Dir: dir, Runner: slurm.Demo(), Every: demoEvery(), Once: true})
	if !errors.Is(err, ErrRunning) || !strings.Contains(err.Error(), "alice") || !strings.Contains(err.Error(), LockFile) {
		t.Errorf("a second collect: %v", err)
	}
	l.Release()
	if err := Run(context.Background(), Options{Dir: dir, Runner: slurm.Demo(), Every: demoEvery(), Once: true}); err != nil {
		t.Errorf("after the first stopped: %v", err)
	}
}

func TestLeftoverLocks(t *testing.T) {
	host, _ := os.Hostname()
	dir := t.TempDir()
	path := filepath.Join(dir, LockFile)
	// a collect on this host that has gone
	b, _ := json.Marshal(lockInfo{Host: host, PID: 1 << 22, User: "bob", Started: time.Now()})
	os.WriteFile(path, b, 0o644)
	l, err := TakeLock(dir, "alice", time.Hour)
	if err != nil {
		t.Fatalf("a dead collect's lock: %v", err)
	}
	l.Release()
	// on another host, refreshed lately: kept; not refreshed for long: taken
	b, _ = json.Marshal(lockInfo{Host: "login2", PID: 4242, User: "bob", Started: time.Now()})
	os.WriteFile(path, b, 0o644)
	if _, err := TakeLock(dir, "alice", time.Hour); !errors.Is(err, ErrRunning) || !strings.Contains(err.Error(), "login2") {
		t.Errorf("another host's live lock: %v", err)
	}
	old := time.Now().Add(-2 * time.Hour)
	os.Chtimes(path, old, old)
	if l, err := TakeLock(dir, "alice", time.Hour); err != nil {
		t.Errorf("a stale lock: %v", err)
	} else {
		l.Release()
	}
}

func TestRunStopsWithTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() {
		done <- Run(ctx, Options{Dir: t.TempDir(), Runner: slurm.Demo(), Every: demoEvery()})
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run kept going")
	}
}

func TestReadRefusesAnotherSchema(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ManifestFile), []byte(`{"schema": 2}`), 0o644)
	if _, err := ReadManifest(dir); !errors.Is(err, ErrSchema) {
		t.Errorf("got %v", err)
	}
}
