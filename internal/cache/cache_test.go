package cache

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func open(t *testing.T) *Cache {
	t.Helper()
	c, err := Open(filepath.Join(t.TempDir(), "sub", "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestNFSSafeSettings(t *testing.T) {
	c := open(t)
	if m, err := c.JournalMode(); err != nil || m != "delete" {
		t.Errorf("journal mode %q, %v: want delete (no WAL on NFS)", m, err)
	}
	var busy int
	c.db.QueryRow(`PRAGMA busy_timeout`).Scan(&busy)
	if busy < 5000 {
		t.Errorf("busy timeout %d ms", busy)
	}
	var v int
	c.db.QueryRow(`PRAGMA user_version`).Scan(&v)
	if v != SchemaVersion {
		t.Errorf("schema %d, want %d", v, SchemaVersion)
	}
}

func TestNewerSchemaRefused(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cache.db")
	c, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	c.db.Exec(`PRAGMA user_version = 99`)
	c.Close()
	if _, err := Open(p); err == nil {
		t.Error("a newer cache was opened")
	}
}

func TestLock(t *testing.T) {
	c := open(t)
	unlock, err := c.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Lock(); !errors.Is(err, ErrBusy) {
		t.Errorf("second writer: %v", err)
	}
	unlock()
	unlock2, err := c.Lock()
	if err != nil {
		t.Fatalf("after unlock: %v", err)
	}
	unlock2()
	// a lock left by a writer that died long ago is taken over
	os.WriteFile(c.path+".lock", []byte("oldhost 1 2026-01-01T00:00:00Z\n"), 0o644)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(c.path+".lock", old, old)
	if unlock3, err := c.Lock(); err != nil {
		t.Errorf("stale lock: %v", err)
	} else {
		unlock3()
	}
}

func TestPutAndSources(t *testing.T) {
	c := open(t)
	sacct := Task{Key: "job:100", Source: "sacct", JobID: "100", Process: "WF_ALIGN", Name: "nf-WF_ALIGN_(s1)",
		Realtime: time.Minute, CPUPct: 350, PeakRSS: 1 << 30, ReqCPUs: 4, ReqMem: 8 << 30}
	if a, err := c.Put([]Task{sacct}); err != nil || a.New != 1 {
		t.Fatalf("%+v %v", a, err)
	}
	nf := Task{Key: "nf:ab/123456", Source: "nextflow", JobID: "100", Process: "WF_ALIGN", Name: "WF:ALIGN (s1)",
		Realtime: time.Minute, CPUPct: 360, PeakRSS: 1 << 30, ReqCPUs: 4, ReqMem: 8 << 30}
	c.Put([]Task{nf})
	if a, _ := c.Put([]Task{sacct}); a.Skipped != 1 {
		t.Errorf("sacct over a trace: %+v", a)
	}
	ts, err := c.Tasks()
	if err != nil || len(ts) != 1 || ts[0].Source != "nextflow" || ts[0].CPUPct != 360 {
		t.Errorf("tasks %+v, %v", ts, err)
	}
	if a, _ := c.Put([]Task{nf}); a.Updated != 1 {
		t.Errorf("again: %+v", a)
	}
}

func TestAReportAloneKeepsTheRequest(t *testing.T) {
	c := open(t)
	full := Task{Key: "nf:ab/123456", Source: "nextflow", Process: "P", Name: "P (1)", Realtime: time.Minute,
		CPUPct: 300, PeakRSS: 1 << 30, ReqCPUs: 4, ReqMem: 8 << 30}
	c.Put([]Task{full})
	report := full
	report.ReqCPUs, report.ReqMem, report.JobID = -1, -1, "123"
	c.Put([]Task{report})
	ts, _ := c.Tasks()
	if ts[0].ReqCPUs != 4 || ts[0].ReqMem != 8<<30 || ts[0].JobID != "123" {
		t.Errorf("%+v", ts[0])
	}
}

func TestSources(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c.AddSource("/runs/a", 10)
	time.Sleep(5 * time.Millisecond)
	c.AddSource("/runs/b", 3)
	time.Sleep(5 * time.Millisecond)
	c.AddSource("/runs/a", 12) // again: now the latest, with its new count
	s, err := c.Sources()
	if err != nil || len(s) != 2 || s[0].Path != "/runs/a" || s[0].Tasks != 12 || s[1].Path != "/runs/b" {
		t.Errorf("%+v, %v", s, err)
	}
	c.Close()
}

// A cache from the first schema gains the later tables and columns, and
// keeps its tasks.
func TestMigrateFromSchema1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{migrations[0],
		`INSERT INTO tasks (key, source, process, name, imported_ms) VALUES ('nf:ab/123456', 'nextflow', 'P', 'P (s1)', 1)`,
		`PRAGMA user_version = 1`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ts, err := c.Tasks()
	if err != nil || len(ts) != 1 || ts[0].Run != "" {
		t.Errorf("after the migration: %+v, %v", ts, err)
	}
	if err := c.AddSource("/x", 1); err != nil {
		t.Error(err)
	}
	if err := c.PutRuns([]Run{{LaunchDir: "/r", Name: "big_bassi", Duration: -1}}); err != nil {
		t.Error(err)
	}
}

func TestRunsAndLinks(t *testing.T) {
	c := open(t)
	start := time.Date(2026, 12, 25, 10, 25, 41, 0, time.Local)
	runs := []Run{{LaunchDir: "/r", Name: "stupefied_celsius", Session: "s", Start: start, Duration: time.Hour, Status: "OK",
		Pipeline: "/code/threshold"}, {LaunchDir: "/r", Name: "big_bassi", Start: start.Add(2 * time.Hour), Duration: -1}}
	if err := c.PutRuns(runs); err != nil {
		t.Fatal(err)
	}
	got, err := c.Runs()
	if err != nil || len(got) != 2 || got[0].Name != "big_bassi" || got[0].Duration != -1 || !got[1].Start.Equal(start) ||
		got[1].Pipeline != "/code/threshold" {
		t.Errorf("%+v, %v", got, err)
	}
	task := func(run, how, status string) Task {
		return Task{Key: "nf:ab/123456", Source: "nextflow", Process: "P", Name: "P (s1)", Status: status,
			Realtime: -1, CPUPct: -1, PeakRSS: -1, ReqCPUs: -1, ReqMem: -1, LaunchDir: "/r", Run: run, RunHow: how}
	}
	c.Put([]Task{task("stupefied_celsius", "log", "COMPLETED")})
	// a resumed run's trace lists it as CACHED, linked by time to itself:
	// the run that ran it, and its status, stay
	c.Put([]Task{task("big_bassi", "time", "CACHED")})
	ts, _ := c.Tasks()
	if ts[0].Run != "stupefied_celsius" || ts[0].RunHow != "log" || ts[0].Status != "COMPLETED" {
		t.Errorf("%+v", ts[0])
	}
	// a better link replaces a worse one
	c.Put([]Task{task("big_bassi", "time", "")})
	c.Put([]Task{task("x", "trace", "")})
	if ts, _ := c.Tasks(); ts[0].Run != "stupefied_celsius" {
		t.Errorf("a trace link should not replace a log link: %+v", ts[0])
	}
}

func TestLockWait(t *testing.T) {
	c := open(t)
	unlock, err := c.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.LockWait(100 * time.Millisecond); !errors.Is(err, ErrBusy) {
		t.Errorf("held: %v", err)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		unlock()
	}()
	start := time.Now()
	u2, err := c.LockWait(5 * time.Second)
	if err != nil || time.Since(start) < 250*time.Millisecond {
		t.Errorf("waited %v: %v", time.Since(start), err)
	} else {
		u2()
	}
}
