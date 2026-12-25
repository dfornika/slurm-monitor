// Package cache keeps tasks' requested and used resources (from Nextflow
// traces and from sacct) in a small SQLite file, so they outlast the work
// dirs and job records they came from.
//
// The file is often in a home directory on NFS, where SQLite's locking can
// be unreliable. So the cache uses the rollback journal (WAL needs shared
// memory, which NFS cannot give), waits for a busy lock instead of failing
// at once, and lets one writer at a time in through a lock file beside it.
package cache

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go: the binary stays static

	"github.com/dfornika/slurm-monitor/internal/nftrace"
)

// DefaultPath is $XDG_DATA_HOME/slurm-monitor/cache.db, or
// ~/.local/share/slurm-monitor/cache.db.
func DefaultPath() string {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dir, "slurm-monitor", "cache.db")
}

// Task is one task's record in the cache. Unknown numbers are -1.
type Task struct {
	Key      string // nf:<hash> for a Nextflow task, job:<id> for one from sacct only
	Source   string // "nextflow" or "sacct"
	JobID    string
	Process  string // nftrace.Process of the name
	Name     string
	WorkDir  string
	Status   string
	Exit     string
	Submit   time.Time
	Realtime time.Duration
	CPUPct   float64 // 100 = one CPU busy
	PeakRSS  int64   // bytes
	ReqCPUs  int
	ReqMem   int64 // bytes

	LaunchDir string // the Nextflow run's launch dir, if known
	Run       string // the run that executed it (its name), if known
	RunHow    string // how that is known: nftrace.LinkLog, LinkTrace or LinkTime (inferred)
}

// FromTrace is a Nextflow task as a cache record.
func FromTrace(t nftrace.Task) Task {
	key := "nf:" + t.Hash
	if t.Hash == "" {
		key = "nfdir:" + t.WorkDir
		if t.WorkDir == "" {
			key = "nfname:" + t.Name + "@" + strconv.FormatInt(t.Submit.UnixMilli(), 10)
		}
	}
	return Task{Key: key, Source: "nextflow", JobID: t.JobID, Process: nftrace.Process(t.Name), Name: t.Name,
		WorkDir: t.WorkDir, Status: t.Status, Exit: t.Exit, Submit: t.Submit, Realtime: t.Realtime,
		CPUPct: t.CPUPct, PeakRSS: t.PeakRSS, ReqCPUs: t.ReqCPUs, ReqMem: t.ReqMem, Run: t.Run, RunHow: t.RunHow}
}

// Cache is an open cache file.
type Cache struct {
	db   *sql.DB
	path string
}

// migrations take the schema from version i to i+1.
var migrations = []string{
	`CREATE TABLE tasks (
		key TEXT PRIMARY KEY,
		source TEXT NOT NULL,
		job_id TEXT NOT NULL DEFAULT '',
		process TEXT NOT NULL,
		name TEXT NOT NULL,
		workdir TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT '',
		exit TEXT NOT NULL DEFAULT '',
		submit_ms INTEGER NOT NULL DEFAULT 0,
		realtime_ms INTEGER NOT NULL DEFAULT -1,
		cpu_pct REAL NOT NULL DEFAULT -1,
		peak_rss INTEGER NOT NULL DEFAULT -1,
		req_cpus INTEGER NOT NULL DEFAULT -1,
		req_mem INTEGER NOT NULL DEFAULT -1,
		imported_ms INTEGER NOT NULL
	);
	CREATE INDEX tasks_process ON tasks(process);
	CREATE INDEX tasks_job ON tasks(job_id);`,
	// the paths imported (a launch dir, a trace report, a task dir), for
	// importing them again
	`CREATE TABLE sources (
		path TEXT PRIMARY KEY,
		imported_ms INTEGER NOT NULL,
		tasks INTEGER NOT NULL DEFAULT 0
	);`,
	// Nextflow runs (a launch dir's .nextflow/history), and each task's
	`CREATE TABLE runs (
		launch_dir TEXT NOT NULL,
		name TEXT NOT NULL,
		session TEXT NOT NULL DEFAULT '',
		start_ms INTEGER NOT NULL DEFAULT 0,
		duration_ms INTEGER NOT NULL DEFAULT -1,
		status TEXT NOT NULL DEFAULT '',
		revision TEXT NOT NULL DEFAULT '',
		command TEXT NOT NULL DEFAULT '',
		pipeline TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (launch_dir, name)
	);
	ALTER TABLE tasks ADD COLUMN launch_dir TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN run TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN run_how TEXT NOT NULL DEFAULT '';
	CREATE INDEX tasks_run ON tasks(launch_dir, run);`,
}

// SchemaVersion is the schema this build writes.
var SchemaVersion = len(migrations)

// Open opens the cache at path, creating it (and its directory) if needed,
// and brings its schema up to date. A cache made by a newer build is
// refused rather than changed.
func Open(path string) (*Cache, error) {
	if path == "" {
		return nil, errors.New("no cache path (set --db)")
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
	}
	// rollback journal, not WAL; wait up to 10 s for another's lock
	dsn := "file:" + path + "?_pragma=journal_mode(DELETE)&_pragma=busy_timeout(10000)&_pragma=synchronous(FULL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	c := &Cache{db: db, path: path}
	if err := c.migrate(); err != nil {
		db.Close()
		return nil, lockHint(path, err)
	}
	return c, nil
}

// lockHint adds what to do when SQLite could not lock or write the file,
// as can happen on a network file system.
func lockHint(path string, err error) error {
	msg := err.Error()
	if strings.Contains(msg, "locked") || strings.Contains(msg, "busy") || strings.Contains(msg, "I/O") {
		return fmt.Errorf("cache %s: %v (its file system may not support locking, as some NFS mounts don't; --db can put the cache on a local disk)", path, err)
	}
	return fmt.Errorf("cache %s: %w", path, err)
}

func (c *Cache) migrate() error {
	var v int
	if err := c.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v > SchemaVersion {
		return fmt.Errorf("it was written by a newer slurm-monitor (schema %d, this one knows %d)", v, SchemaVersion)
	}
	for ; v < SchemaVersion; v++ {
		tx, err := c.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[v]); err != nil {
			tx.Rollback()
			return err
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, v+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the cache.
func (c *Cache) Close() error { return c.db.Close() }

// Path is the cache's file.
func (c *Cache) Path() string { return c.path }

// JournalMode is SQLite's journal mode for the file (delete, for NFS).
func (c *Cache) JournalMode() (string, error) {
	var m string
	err := c.db.QueryRow(`PRAGMA journal_mode`).Scan(&m)
	return m, err
}

// Added counts what Put did.
type Added struct{ New, Updated, Skipped int }

// Put saves tasks, replacing earlier records of the same task. A Nextflow
// task replaces sacct's record of its job; a sacct record is skipped when
// a Nextflow record of that job exists, as the trace says more.
// Hold the writer's lock (Lock) around it.
func (c *Cache) Put(tasks []Task) (Added, error) {
	var a Added
	tx, err := c.db.Begin()
	if err != nil {
		return a, lockHint(c.path, err)
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	for _, t := range tasks {
		if t.Source == "sacct" && t.JobID != "" {
			var n int
			if err := tx.QueryRow(`SELECT count(*) FROM tasks WHERE job_id = ? AND source = 'nextflow'`, t.JobID).Scan(&n); err != nil {
				return a, err
			}
			if n > 0 {
				a.Skipped++
				continue
			}
		}
		if t.Source == "nextflow" && t.JobID != "" {
			if _, err := tx.Exec(`DELETE FROM tasks WHERE key = ?`, "job:"+t.JobID); err != nil {
				return a, err
			}
		}
		old, exists, err := get(tx, t.Key)
		if err != nil {
			return a, err
		}
		if exists {
			t = fill(t, old) // a trace report alone must not lose what a work dir gave
		}
		_, err = tx.Exec(`INSERT OR REPLACE INTO tasks
			(key, source, job_id, process, name, workdir, status, exit, submit_ms, realtime_ms, cpu_pct, peak_rss, req_cpus, req_mem, imported_ms,
			 launch_dir, run, run_how)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			t.Key, t.Source, t.JobID, t.Process, t.Name, t.WorkDir, t.Status, t.Exit, ms(t.Submit), durMs(t.Realtime),
			t.CPUPct, t.PeakRSS, t.ReqCPUs, t.ReqMem, now, t.LaunchDir, t.Run, t.RunHow)
		if err != nil {
			return a, err
		}
		if exists {
			a.Updated++
		} else {
			a.New++
		}
	}
	if err := tx.Commit(); err != nil {
		return a, lockHint(c.path, err)
	}
	return a, nil
}

func get(tx *sql.Tx, key string) (Task, bool, error) {
	var t Task
	var submit, real int64
	err := tx.QueryRow(`SELECT key, source, job_id, process, name, workdir, status, exit, submit_ms, realtime_ms,
		cpu_pct, peak_rss, req_cpus, req_mem, launch_dir, run, run_how FROM tasks WHERE key = ?`, key).Scan(&t.Key, &t.Source, &t.JobID, &t.Process,
		&t.Name, &t.WorkDir, &t.Status, &t.Exit, &submit, &real, &t.CPUPct, &t.PeakRSS, &t.ReqCPUs, &t.ReqMem,
		&t.LaunchDir, &t.Run, &t.RunHow)
	if errors.Is(err, sql.ErrNoRows) {
		return t, false, nil
	}
	if submit > 0 {
		t.Submit = time.UnixMilli(submit)
	}
	t.Realtime = time.Duration(real) * time.Millisecond
	if real < 0 {
		t.Realtime = -1
	}
	return t, err == nil, err
}

// linkRank orders how a task's run is known: a better link replaces a
// worse one, never the other way.
var linkRank = map[string]int{"time": 1, "trace": 2, "log": 3}

// fill takes from old what t does not know. A -resume's CACHED line for a
// task does not replace what the run that ran it said.
func fill(t, old Task) Task {
	str := func(a, b string) string {
		if a == "" {
			return b
		}
		return a
	}
	if t.Status == "CACHED" && old.Status != "" {
		t.Status = old.Status
	}
	if linkRank[t.RunHow] < linkRank[old.RunHow] || t.Run == "" {
		t.Run, t.RunHow = old.Run, old.RunHow
	}
	t.LaunchDir = str(t.LaunchDir, old.LaunchDir)
	t.JobID, t.Name, t.WorkDir = str(t.JobID, old.JobID), str(t.Name, old.Name), str(t.WorkDir, old.WorkDir)
	t.Status, t.Exit, t.Process = str(t.Status, old.Status), str(t.Exit, old.Exit), str(t.Process, old.Process)
	if t.Submit.IsZero() {
		t.Submit = old.Submit
	}
	if t.Realtime < 0 {
		t.Realtime = old.Realtime
	}
	if t.CPUPct < 0 {
		t.CPUPct = old.CPUPct
	}
	if t.PeakRSS < 0 {
		t.PeakRSS = old.PeakRSS
	}
	if t.ReqCPUs < 0 {
		t.ReqCPUs = old.ReqCPUs
	}
	if t.ReqMem < 0 {
		t.ReqMem = old.ReqMem
	}
	return t
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func durMs(d time.Duration) int64 {
	if d < 0 {
		return -1
	}
	return d.Milliseconds()
}

// Tasks are all the cached tasks, newest first.
func (c *Cache) Tasks() ([]Task, error) {
	rows, err := c.db.Query(`SELECT key, source, job_id, process, name, workdir, status, exit, submit_ms, realtime_ms,
		cpu_pct, peak_rss, req_cpus, req_mem, launch_dir, run, run_how FROM tasks ORDER BY submit_ms DESC, key`)
	if err != nil {
		return nil, lockHint(c.path, err)
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		var t Task
		var submit, real int64
		if err := rows.Scan(&t.Key, &t.Source, &t.JobID, &t.Process, &t.Name, &t.WorkDir, &t.Status, &t.Exit,
			&submit, &real, &t.CPUPct, &t.PeakRSS, &t.ReqCPUs, &t.ReqMem, &t.LaunchDir, &t.Run, &t.RunHow); err != nil {
			return nil, err
		}
		if submit > 0 {
			t.Submit = time.UnixMilli(submit)
		}
		t.Realtime = time.Duration(real) * time.Millisecond
		if real < 0 {
			t.Realtime = -1
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// HasJobs reports which of the job ids already have a Nextflow record.
func (c *Cache) HasJobs() (map[string]bool, error) {
	rows, err := c.db.Query(`SELECT job_id FROM tasks WHERE job_id != '' AND source = 'nextflow'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// Source is a path imported, and when.
type Source struct {
	Path     string
	Imported time.Time
	Tasks    int // how many tasks it held then
}

// AddSource records that path was imported now, with tasks tasks.
func (c *Cache) AddSource(path string, tasks int) error {
	_, err := c.db.Exec(`INSERT INTO sources (path, imported_ms, tasks) VALUES (?, ?, ?)
		ON CONFLICT(path) DO UPDATE SET imported_ms = excluded.imported_ms, tasks = excluded.tasks`,
		path, time.Now().UnixMilli(), tasks)
	return err
}

// Sources are the paths imported, the latest first.
func (c *Cache) Sources() ([]Source, error) {
	rows, err := c.db.Query(`SELECT path, imported_ms, tasks FROM sources ORDER BY imported_ms DESC, path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		var s Source
		var at int64
		if err := rows.Scan(&s.Path, &at, &s.Tasks); err != nil {
			return nil, err
		}
		s.Imported = time.UnixMilli(at)
		out = append(out, s)
	}
	return out, rows.Err()
}

// Run is a Nextflow run, as its launch dir's .nextflow/history says.
type Run = nftrace.Run

// PutRuns saves runs, replacing what was known of them (a run still going
// gets its duration and status when it ends).
func (c *Cache) PutRuns(runs []Run) error {
	tx, err := c.db.Begin()
	if err != nil {
		return lockHint(c.path, err)
	}
	defer tx.Rollback()
	for _, r := range runs {
		_, err := tx.Exec(`INSERT OR REPLACE INTO runs (launch_dir, name, session, start_ms, duration_ms, status, revision, command, pipeline)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.LaunchDir, r.Name, r.Session, ms(r.Start), durMs(r.Duration), r.Status,
			r.Revision, r.Command, r.Pipeline)
		if err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return lockHint(c.path, err)
	}
	return nil
}

// Runs are the runs known, the latest first.
func (c *Cache) Runs() ([]Run, error) {
	rows, err := c.db.Query(`SELECT launch_dir, name, session, start_ms, duration_ms, status, revision, command, pipeline
		FROM runs ORDER BY start_ms DESC, name`)
	if err != nil {
		return nil, lockHint(c.path, err)
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var r Run
		var start, d int64
		if err := rows.Scan(&r.LaunchDir, &r.Name, &r.Session, &start, &d, &r.Status, &r.Revision, &r.Command, &r.Pipeline); err != nil {
			return nil, err
		}
		if start > 0 {
			r.Start = time.UnixMilli(start)
		}
		r.Duration = time.Duration(d) * time.Millisecond
		if d < 0 {
			r.Duration = -1
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
