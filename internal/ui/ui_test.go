package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// press is the key press for a key name as Bubble Tea writes it.
func press(k string) tea.KeyPressMsg {
	switch k {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	}
	r := []rune(k)[0]
	return tea.KeyPressMsg{Code: r, Text: k}
}

// loaded is a model with the demo data loaded, as after its first polls.
func loaded(t *testing.T) Model {
	t.Helper()
	m := New(Options{Runner: slurm.Demo(), Me: slurm.DemoUser})
	m.width, m.height = 120, 30
	for _, tb := range []tab{queueTab, nodesTab} {
		msg := m.fetch(tb)()
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m
}

func send(m Model, keys ...string) Model {
	for _, k := range keys {
		next, _ := m.Update(press(k))
		m = next.(Model)
	}
	return m
}

func screen(m Model) string { return ansi.Strip(m.render()) }

func TestMyJobsAndUserPicker(t *testing.T) {
	m := loaded(t)
	all := len(m.shownJobs())
	m = send(m, "m")
	if m.who != "alice" || len(m.shownJobs()) >= all {
		t.Fatalf("m: who %q, %d of %d jobs", m.who, len(m.shownJobs()), all)
	}
	for _, j := range m.shownJobs() {
		if j.User != "alice" {
			t.Errorf("job of %s shown", j.User)
		}
	}
	m = send(m, "m")
	if m.who != "" {
		t.Errorf("m again: who %q", m.who)
	}
	// the picker lists users by job count; the first after "all users" is
	// the one with most jobs (carol in the demo)
	m = send(m, "u", "down", "enter")
	if m.who != "carol" {
		t.Errorf("picked %q", m.who)
	}
	if !strings.Contains(screen(m), "Queue  carol") {
		t.Errorf("title:\n%s", screen(m))
	}
	m = send(m, "esc")
	if m.who != "" {
		t.Errorf("esc: who %q", m.who)
	}
}

func TestFilterAndSort(t *testing.T) {
	m := loaded(t)
	m = send(m, "/", "k", "r", "a", "k", "enter")
	if m.query != "krak" || m.searching {
		t.Fatalf("query %q, searching %v", m.query, m.searching)
	}
	for _, j := range m.shownJobs() {
		if !strings.Contains(j.Name, "kraken") {
			t.Errorf("%s (%s) shown for krak", j.ID, j.Name)
		}
	}
	m = send(m, "esc", "s")
	if jobSorts[m.jobSort].name != "job id" {
		t.Errorf("sort %q", jobSorts[m.jobSort].name)
	}
	js := m.shownJobs()
	for i := 1; i < len(js); i++ {
		if jobNum(js[i-1]) > jobNum(js[i]) {
			t.Errorf("not by job id: %s before %s", js[i-1].ID, js[i].ID)
		}
	}
}

func TestSelectionFollowsTheJob(t *testing.T) {
	m := loaded(t)
	m = send(m, "down", "down")
	id := m.selKey[queueTab]
	m = send(m, "s", "s") // by user: the job moves
	if got := m.keyAt(m.cursor()); got != id {
		t.Errorf("selection moved from %s to %s", id, got)
	}
}

func TestOnlyTheShownTabPolls(t *testing.T) {
	m := New(Options{Runner: slurm.Demo()})
	m.now = time.Now()
	if m.poll() == nil || !m.feeds[queueTab].busy {
		t.Fatal("the queue should poll first")
	}
	if m.poll() != nil {
		t.Error("polled again while busy")
	}
	if m.feeds[nodesTab].busy {
		t.Error("the nodes tab polled while hidden")
	}
	next, cmd := m.Update(press("tab"))
	m = next.(Model)
	if m.tab != nodesTab || cmd == nil || !m.feeds[nodesTab].busy {
		t.Errorf("switching to nodes: tab %d, cmd %v", m.tab, cmd != nil)
	}
}

func TestBackoff(t *testing.T) {
	m := New(Options{Runner: slurm.Demo()})
	m.now = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	fail := errors.New("squeue: Socket timed out on send/recv operation")
	var waits []time.Duration
	for range 6 {
		m.feeds[queueTab].busy = true
		m.done(queueTab, fail)
		waits = append(waits, m.feeds[queueTab].next.Sub(m.now))
	}
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 5 * time.Minute, 5 * time.Minute}
	for i := range want {
		if waits[i] != want[i] {
			t.Errorf("waits %v, want %v", waits, want)
			break
		}
	}
	if !strings.Contains(screen(m), "Socket timed out") || !strings.Contains(screen(m), "retrying in 5m") {
		t.Errorf("status bar:\n%s", screen(m))
	}
	// a parse problem is a warning: the data is used
	if !m.done(queueTab, &slurm.ParseError{Cmd: "squeue", Bad: 2}) || m.feeds[queueTab].err != "" || m.feeds[queueTab].next.Sub(m.now) != 15*time.Second {
		t.Errorf("after a partly read run: %+v", m.feeds[queueTab])
	}
}

type failing struct{}

func (failing) Run(context.Context, slurm.Cmd) ([]byte, error) {
	return nil, errors.New("squeue: command not found")
}

func TestErrorBeforeData(t *testing.T) {
	m := New(Options{Runner: failing{}})
	m.width, m.height = 100, 20
	next, _ := m.Update(m.fetch(queueTab)())
	s := screen(next.(Model))
	if !strings.Contains(s, "no data yet") || !strings.Contains(s, "command not found") {
		t.Errorf("screen:\n%s", s)
	}
}

func TestSteadyLayout(t *testing.T) {
	m := loaded(t)
	for _, keys := range [][]string{{}, {"tab"}, {"?"}, {"u"}, {"/", "x", "y", "z"}} {
		s := screen(send(m, keys...))
		lines := strings.Split(s, "\n")
		if len(lines) != m.height {
			t.Errorf("%v: %d lines, want %d", keys, len(lines), m.height)
		}
		for i, l := range lines {
			if w := ansi.StringWidth(l); w > m.width {
				t.Errorf("%v: line %d is %d wide", keys, i, w)
			}
		}
	}
}

func TestShort(t *testing.T) {
	for d, want := range map[time.Duration]string{
		15 * time.Second: "15s", 30 * time.Second: "30s", time.Minute: "1m",
		150 * time.Second: "2m30s", 5 * time.Minute: "5m", 65 * time.Minute: "1h5m",
	} {
		if got := short(d); got != want {
			t.Errorf("short(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestNatural(t *testing.T) {
	if natural("node2", "node10") >= 0 || natural("node10", "node2") <= 0 || natural("bm01", "node01") >= 0 {
		t.Error("natural order")
	}
}

func TestLayoutColumns(t *testing.T) {
	cols := layoutColumns(queueColumns, 80)
	need := len(cols) - 1
	names := []string{}
	for _, c := range cols {
		need += c.w
		names = append(names, c.name)
	}
	if need != 80 {
		t.Errorf("columns take %d of 80: %v", need, names)
	}
	if strings.Contains(strings.Join(names, ","), "MEM") {
		t.Errorf("MEM kept at 80 columns: %v", names)
	}
}
