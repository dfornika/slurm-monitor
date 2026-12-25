package ui

import (
	tea "charm.land/bubbletea/v2"
	"strings"
	"testing"
	"time"

	"github.com/dfornika/slurm-monitor/internal/cache"
)

func TestRunsListAndScope(t *testing.T) {
	m := withCache(t)
	if len(m.runs) != 2 {
		t.Fatalf("runs: %+v", m.runs)
	}
	m = send(m, "R")
	s := screen(m)
	if !m.runsOpen || !strings.Contains(s, "brave_hopper") || !strings.Contains(s, "tender_curie") || !strings.Contains(s, "qc-pipeline") {
		t.Fatalf("runs list:\n%s", s)
	}
	// the list: all, then the runs, latest first (one pipeline: no line of its own)
	es := m.runEntries()
	if len(es) != 3 || es[1].run.Name != "brave_hopper" || es[1].tasks != 20 || es[2].tasks != 29 {
		t.Fatalf("entries: %+v", es)
	}
	m = send(m, "down", "down", "enter") // tender_curie
	if m.runsOpen || m.effScope.run.name != "tender_curie" {
		t.Fatalf("scope: %+v", m.effScope)
	}
	if n := len(m.effTasks()); n != 29 {
		t.Errorf("tender_curie's tasks: %d", n)
	}
	if s := screen(m); !strings.Contains(s, "run tender_curie (qc-pipeline)") {
		t.Errorf("title:\n%s", s)
	}
	if _, cmd := m.Update(press("R")); cmd != nil {
		t.Error("R opens the list, nothing more")
	}
	if next, _ := send(m, "R").Update(press("q")); next == nil {
		t.Error("q")
	} else if _, cmd := send(m, "R").Update(press("q")); cmd == nil || cmd() != tea.Quit() {
		t.Error("q in the runs list should quit")
	}
	m = send(m, "R", "g", "enter")
	if !m.effScope.all() || len(m.effTasks()) != 49 {
		t.Errorf("all again: %+v, %d", m.effScope, len(m.effTasks()))
	}
}

func TestPipelineScope(t *testing.T) {
	m := withCache(t)
	other := m.runs[0]
	other.Name, other.Pipeline, other.LaunchDir = "fuzzy_kirch", "nf-core/mag", "/elsewhere"
	m.runs = append(m.runs, other)
	es := m.runEntries()
	if len(es) != 6 || es[1].pipeline == "" || es[2].pipeline == "" {
		t.Fatalf("two pipelines should each have a line: %+v", es)
	}
	for _, e := range es {
		if e.pipeline == "/opt/pipelines/qc-pipeline" {
			m.effScope = e.scope
		}
	}
	if n := len(m.effTasks()); n != 49 || !strings.Contains(m.scopeText(), "qc-pipeline's runs") {
		t.Errorf("qc-pipeline's tasks: %d, %q", n, m.scopeText())
	}
}

func TestWindow(t *testing.T) {
	m := withCache(t)
	m.effDays = 30
	m.now = time.Date(2027, 2, 1, 12, 0, 0, 0, time.Local) // the run was on Dec 24
	if n := len(m.effTasks()); n != 0 {
		t.Errorf("30 days from Feb 1: %d tasks", n)
	}
	m = send(m, "+")
	if m.effDays != 90 || len(m.effTasks()) != 49 || !strings.Contains(m.scopeText(), "last 90 days") {
		t.Errorf("+: %d days, %d tasks", m.effDays, len(m.effTasks()))
	}
	m = send(m, "+", "+")
	if m.effDays != 0 || m.scopeText() != "all time" {
		t.Errorf("all time: %d", m.effDays)
	}
	m = send(m, "-", "-", "-", "-", "-")
	if m.effDays != 7 {
		t.Errorf("the narrowest: %d", m.effDays)
	}
}

func TestLinkedByTime(t *testing.T) {
	ts := []cache.Task{{Run: "a", RunHow: "log"}, {Run: "b", RunHow: "time"}, {}}
	if n := linkNote(ts); !strings.Contains(n, "1 linked to their run by time") {
		t.Errorf("%q", n)
	}
	if runText(ts[1]) != "~b" || runText(ts[0]) != "a" || runText(ts[2]) != "" {
		t.Error("runText")
	}
}
