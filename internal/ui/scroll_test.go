package ui

import (
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// bigHistory is a History tab holding n finished jobs, sized like a real
// terminal.
func bigHistory(n int) Model {
	m := New(Options{Runner: slurm.Demo(), Me: "alice", Mouse: true})
	m.width, m.height, m.sized, m.tab = 187, 45, true, historyTab
	end := time.Date(2026, 12, 25, 11, 0, 0, 0, time.Local)
	m.hist = make([]slurm.HistJob, n)
	for i := range m.hist {
		m.hist[i] = slurm.HistJob{ID: fmt.Sprint(17100000 + i), DisplayID: fmt.Sprint(17100000 + i), State: "COMPLETED",
			ExitCode: "0:0", User: "alice", Partition: "prod", End: end.Add(-time.Duration(i) * time.Second),
			Elapsed: time.Duration(i%500) * time.Second, CPUs: 6, Nodes: "1", ReqMem: "12Gn", MaxRSS: -1,
			NodeList: "lnxgeno02", Name: fmt.Sprintf("nf-THRESHOLD_ALIGNMENT_QC_MINIMAP2_ALIGN(BC26D%04dA)", i)}
	}
	m.feeds[historyTab].at, m.feeds[historyTab].next = end, never
	return m
}

// Spinning the wheel over a big History, then q: every event is handled
// quickly, nothing is fetched, and q quits.
func TestWheelOnABigHistoryThenQuit(t *testing.T) {
	m := bigHistory(20000)
	m.selectRow(0)
	start := time.Now()
	for i := 0; i < 500; i++ {
		next, cmd := m.Update(tea.MouseWheelMsg{X: 50, Y: 10, Button: tea.MouseWheelDown})
		if cmd != nil {
			t.Fatalf("event %d: the wheel started a command", i)
		}
		m = next.(Model)
		_ = m.View()
	}
	if d := time.Since(start); d > 3*time.Second && !raceEnabled {
		t.Errorf("500 wheel events took %v", d)
	}
	if got := m.cursor(); got != 1500 {
		t.Errorf("selection at %d, want 1500", got)
	}
	_, cmd := m.Update(press("q"))
	if cmd == nil || cmd() != tea.Quit() {
		t.Error("q did not quit")
	}
}

func BenchmarkWheelOnABigHistory(b *testing.B) {
	m := bigHistory(20000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		next, _ := m.Update(tea.MouseWheelMsg{X: 50, Y: 10, Button: tea.MouseWheelDown})
		m = next.(Model)
		_ = m.View()
	}
}
