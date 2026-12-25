package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dfornika/slurm-monitor/internal/collect"
	"github.com/dfornika/slurm-monitor/internal/slurm"
)

func snapshots(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	err := collect.Run(context.Background(), collect.Options{Dir: dir, Runner: slurm.Demo(), Once: true,
		Every: map[string]time.Duration{collect.KindQueue: 15 * time.Second, collect.KindNodes: 30 * time.Second,
			collect.KindPriority: 5 * time.Minute, collect.KindHistory: 10 * time.Minute}})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// fromModel is a view of dir's snapshots, with every tab read once.
func fromModel(t *testing.T, dir string) Model {
	t.Helper()
	m := New(Options{Runner: slurm.NoSlurm{}, Me: slurm.DemoUser, From: dir})
	m.width, m.height, m.sized, m.now = 140, 30, true, time.Now()
	for _, tb := range []tab{queueTab, nodesTab, historyTab, priorityTab} {
		next, _ := m.Update(m.fetch(tb)())
		m = next.(Model)
	}
	return m
}

func TestViewOfSnapshots(t *testing.T) {
	dir := snapshots(t)
	m := fromModel(t, dir)
	if len(m.jobs) != 42 || len(m.nodes) == 0 || len(m.hist) == 0 || len(m.prios) != 15 || m.version != "20.11.8" {
		t.Fatalf("read: %d jobs, %d nodes, %d history, %d priority, version %q", len(m.jobs), len(m.nodes), len(m.hist), len(m.prios), m.version)
	}
	if s := screen(m); !strings.Contains(s, "snapshot of") || !strings.Contains(s, "48101") {
		t.Errorf("queue:\n%s", s)
	}
	if m.every[queueTab] != fromEvery || m.every[historyTab] != fromEvery {
		t.Errorf("a view of snapshots looks every %v", fromEvery)
	}
	// History: one user's jobs, from everyone's in the snapshot
	m = send(m, "3")
	if n := m.rowCount(); n == 0 || n == len(m.hist) {
		t.Errorf("alice's jobs: %d of %d", n, len(m.hist))
	}
	if !strings.Contains(screen(m), "collect's window") {
		t.Error("History should say the window is collect's")
	}
	// nothing newer: the file is not read again
	msg := m.fetchFrom(queueTab)().(fromMsg)
	if msg.err != nil || msg.snap != nil {
		t.Errorf("unchanged: %+v", msg)
	}
	// newer: read
	if err := collect.Run(context.Background(), collect.Options{Dir: dir, Runner: slurm.Demo(), Once: true,
		Every: map[string]time.Duration{collect.KindQueue: 15 * time.Second}}); err != nil {
		t.Fatal(err)
	}
	if msg := m.fetchFrom(queueTab)().(fromMsg); msg.snap == nil {
		t.Error("a newer snapshot should be read")
	}
}

func TestStaleSnapshots(t *testing.T) {
	m := fromModel(t, snapshots(t))
	m.now = m.now.Add(5 * time.Minute) // the queue is read every 15 s
	if n := m.fromNote(); !strings.Contains(n, "collect may have stopped") {
		t.Errorf("note: %q", n)
	}
	m = send(m, "2") // nodes: every 30 s
	m.now = m.snapTaken[nodesTab].Add(20 * time.Second)
	if n := m.fromNote(); strings.Contains(n, "stopped") || !strings.Contains(n, "20s old") {
		t.Errorf("note: %q", n)
	}
}

func TestNoSnapshotsYet(t *testing.T) {
	dir := t.TempDir()
	m := New(Options{Runner: slurm.NoSlurm{}, From: dir})
	msg := m.fetch(queueTab)().(fromMsg)
	if msg.err == nil || !strings.Contains(msg.err.Error(), "is slurm-monitor collect running") {
		t.Errorf("%v", msg.err)
	}
	os.WriteFile(filepath.Join(dir, collect.ManifestFile), []byte(`{"schema":1,"files":{"priority":{"file":"priority.json","error":"sprio: no"}}}`), 0o644)
	msg = m.fetch(priorityTab)().(fromMsg)
	if msg.err == nil || !strings.Contains(msg.err.Error(), "sprio: no") {
		t.Errorf("%v", msg.err)
	}
}
