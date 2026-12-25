package cache

import (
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
