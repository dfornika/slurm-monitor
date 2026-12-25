package ui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

func TestLoadLevel(t *testing.T) {
	lv := defaultLoadLevels
	for per, want := range map[float64]int{0: 0, 0.69: 0, 0.7: 1, 0.89: 1, 0.9: 2, 0.99: 2, 1: 3, 3.5: 3} {
		if got := loadLevel(per, lv); got != want {
			t.Errorf("%v: level %d, want %d", per, got, want)
		}
	}
}

func TestLoadCell(t *testing.T) {
	on := New(Options{LoadMeter: true})
	off := New(Options{})
	for _, c := range []struct {
		n       slurm.Node
		on, off string
	}{
		{slurm.Node{Load: 32, CPUsTotal: 64}, "━━━─── 32.0", "32.0"},
		{slurm.Node{Load: 0.1, CPUsTotal: 64}, "━───── 0.1", "0.1"}, // a little load shows
		{slurm.Node{Load: 0, CPUsTotal: 64}, "────── 0.0", "0.0"},
		{slurm.Node{Load: 200, CPUsTotal: 64}, "━━━━━━ 200.0", "200.0"}, // full, not past it
		{slurm.Node{Load: 3, CPUsTotal: 0}, "3.0", "3.0"},               // no CPU count: the number
		{slurm.Node{Load: -1, CPUsTotal: 64}, "-", "-"},
	} {
		if got := ansi.Strip(on.loadCell(c.n, false)); got != c.on {
			t.Errorf("%+v with the meter: %q, want %q", c.n, got, c.on)
		}
		if got := on.loadCell(c.n, true); got != c.on {
			t.Errorf("%+v plain: %q, want %q", c.n, got, c.on)
		}
		if got := off.loadCell(c.n, false); got != c.off {
			t.Errorf("%+v without the meter: %q, want %q", c.n, got, c.off)
		}
	}
	// the colour follows the levels given
	n := slurm.Node{Load: 40, CPUsTotal: 64} // 0.625 per CPU
	hot := New(Options{LoadMeter: true, LoadLevels: [3]float64{0.3, 0.5, 0.6}})
	if hot.loadCell(n, false) != loadSty[3].Render("━━━━")+trackSty.Render("──")+" 40.0" {
		t.Errorf("not red: %q", hot.loadCell(n, false))
	}
	if on.loadCell(n, false) != loadSty[0].Render("━━━━")+trackSty.Render("──")+" 40.0" {
		t.Errorf("not green: %q", on.loadCell(n, false))
	}
}

func TestNodesWithTheLoadMeter(t *testing.T) {
	for _, meter := range []bool{true, false} {
		m := New(Options{Runner: slurm.Demo(), LoadMeter: meter})
		m.width, m.height, m.sized = 140, 30, true
		m.tab = nodesTab
		next, _ := m.Update(m.fetch(nodesTab)())
		m = next.(Model)
		s := screen(m)
		for _, l := range strings.Split(s, "\n") {
			if strings.Contains(l, "node01 ") {
				if has := strings.Contains(l, "─ 37.5") || strings.Contains(l, "━ 37.5"); has != meter {
					t.Errorf("meter %v: %q", meter, l)
				}
			}
		}
		if w := width(m, "LOAD"); meter && w != loadMeterW+6 || !meter && w != 6 {
			t.Errorf("meter %v: LOAD %d wide", meter, w)
		}
	}
}

func TestPollIntervals(t *testing.T) {
	m := New(Options{QueueEvery: 20 * time.Second, PriorityEvery: time.Minute, JobEvery: 30 * time.Second})
	if m.every[queueTab] != 20*time.Second || m.every[nodesTab] != pollEvery[nodesTab] ||
		m.every[priorityTab] != time.Minute || m.every[historyTab] != 0 || m.detailEvery != 30*time.Second {
		t.Errorf("got %v, details %v", m.every, m.detailEvery)
	}
	m = New(Options{Runner: slurm.Demo(), NodesEvery: 45 * time.Second})
	m.now = time.Now()
	m.tab = nodesTab
	next, _ := m.Update(m.fetch(nodesTab)())
	m = next.(Model)
	if got := m.feeds[nodesTab].next.Sub(m.now); got != 45*time.Second {
		t.Errorf("next poll in %v", got)
	}
}

func TestAFixedThemeIgnoresTheBackground(t *testing.T) {
	defer applyTheme(true, true)
	m := New(Options{Theme: "light"})
	next, _ := m.Update(tea.BackgroundColorMsg{Color: color.Black}) // a black background
	if m = next.(Model); !m.light || dim.Render("x") != fgStyle(lightPalette.muted).Render("x") {
		t.Error("a light theme should stay light on a dark background")
	}
	m = New(Options{})
	next, _ = m.Update(tea.BackgroundColorMsg{Color: color.Black})
	if m = next.(Model); m.light {
		t.Error("auto should follow a dark background")
	}
}

func TestPriorityColumnsFollowTheQueue(t *testing.T) {
	var names []string
	for _, c := range prioColumns {
		names = append(names, c.name)
	}
	got := strings.Join(names, " ")
	if !strings.HasPrefix(got, "JOBID USER PARTITION NAME PRIORITY") || !strings.HasSuffix(got, "REASON") {
		t.Errorf("Priority's columns: %s", got)
	}
}
