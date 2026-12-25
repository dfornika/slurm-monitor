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
		{slurm.Node{Load: 32, CPUsTotal: 64}, "━━━───  32.0", "32.0"},
		{slurm.Node{Load: 0.1, CPUsTotal: 64}, "━─────   0.1", "0.1"}, // a little load shows
		{slurm.Node{Load: 0, CPUsTotal: 64}, "──────   0.0", "0.0"},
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
	if hot.loadCell(n, false) != loadSty[3].Render("━━━━")+trackSty.Render("──")+"  40.0" {
		t.Errorf("not red: %q", hot.loadCell(n, false))
	}
	if on.loadCell(n, false) != loadSty[0].Render("━━━━")+trackSty.Render("──")+"  40.0" {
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
				if has := strings.Contains(l, "─  37.5") || strings.Contains(l, "━  37.5"); has != meter {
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

// The bars line up whatever the number of digits in the load (Dan saw
// 16.2's bar sit left of 7.3's), and the selected row keeps its colours.
func TestLoadMeterLinesUp(t *testing.T) {
	m := New(Options{Runner: slurm.Demo(), LoadMeter: true})
	m.width, m.height, m.sized = 140, 30, true
	m.tab = nodesTab
	nodes := []slurm.Node{
		{Name: "a01", State: "mixed", CPUsAlloc: 60, CPUsTotal: 256, Load: 16.2, MemoryMB: 1024},
		{Name: "a02", State: "mixed", CPUsAlloc: 48, CPUsTotal: 256, Load: 7.3, MemoryMB: 1024},
		{Name: "a03", State: "mixed", CPUsAlloc: 48, CPUsTotal: 64, Load: 128, MemoryMB: 1024},
		{Name: "a04", State: "idle", CPUsTotal: 8, Load: 0.05, MemoryMB: 1024},
	}
	next, _ := m.Update(nodesMsg{nodes: nodes})
	m = next.(Model)
	at := map[string][2]int{}
	for _, l := range strings.Split(screen(m), "\n") {
		for _, n := range nodes {
			if strings.Contains(l, n.Name+" ") {
				r := []rune(l)
				// where the LOAD bar starts and where its number ends
				memAt := strings.Index(l, "1G")
				bar := -1
				for i := len(r) - 1; i > 0; i-- {
					if (r[i] == '━' || r[i] == '─') && r[i-1] == ' ' {
						bar = i
						break
					}
				}
				at[n.Name] = [2]int{bar, len([]rune(l[:memAt]))}
			}
		}
	}
	if len(at) != len(nodes) {
		t.Fatalf("rows found: %v\n%s", at, screen(m))
	}
	for name, p := range at {
		if p != at["a01"] {
			t.Errorf("%s: bar at %d, memory at %d; a01's at %v\n%s", name, p[0], p[1], at["a01"], screen(m))
		}
	}
	sel := strings.Split(m.render(), "\n")[3] // the first row, selected
	green, _, _ := strings.Cut(loadSty[0].Render("━"), "━")
	if !strings.Contains(sel, green+"━") {
		t.Errorf("the selected row's LOAD bar lost its colour: %q", sel)
	}
}

func TestDetailPanelFollowsTheSelection(t *testing.T) {
	m := loaded(t)
	m.height = 40
	first := m.keyAt(m.cursor())
	m = send(m, "enter")
	if !m.split() || m.detail.id != first {
		t.Fatalf("enter: split %v, id %q", m.split(), m.detail.id)
	}
	h := strings.Count(screen(m), "\n")
	// down: the panel moves to the next job, and asks for it after a pause
	next, cmd := m.Update(press("down"))
	m = next.(Model)
	second := m.keyAt(m.cursor())
	if second == first || m.detail.id != second || m.detail.rec != nil || cmd == nil {
		t.Fatalf("after down: id %q (want %q), cmd %v", m.detail.id, second, cmd != nil)
	}
	// a late answer for the first job is dropped
	next, _ = m.Update(m.fetchJob(first)())
	if m = next.(Model); m.detail.rec != nil {
		t.Error("the first job's details showed for the second")
	}
	next, cmd = m.Update(followMsg{second})
	if m = next.(Model); cmd == nil || !m.detail.feed.busy {
		t.Fatal("the follow did not fetch the job")
	}
	next, _ = m.Update(m.fetchJob(second)())
	m = next.(Model)
	if m.detail.rec.Get("JobId") != second || !strings.Contains(screen(m), "Job "+second) {
		t.Errorf("panel:\n%s", screen(m))
	}
	// a follow for a job no longer shown does nothing
	if _, cmd := m.Update(followMsg{first}); cmd != nil {
		t.Error("a stale follow fetched")
	}
	// steady: the screen keeps its height, and the panel its share
	if got := strings.Count(screen(m), "\n"); got != h || m.panelH() != max(panelMin, m.paneH()/3) {
		t.Errorf("%d lines, then %d; panel %d", h, got, m.panelH())
	}
	// the queue's keys still work: a filter, then the panel closes
	m = send(m, "/", "x", "enter")
	if m.query != "x" || !m.detail.open {
		t.Errorf("filter %q, open %v", m.query, m.detail.open)
	}
	m = send(m, "d")
	if m.detail.open {
		t.Error("d should close the panel")
	}
}

func TestDetailOnASmallTerminalTakesThePane(t *testing.T) {
	m := loaded(t)
	m.height = 20 // too short for a panel
	m = send(m, "enter")
	if !m.full() || m.split() {
		t.Error("a short terminal should show the details in the whole pane")
	}
	m.height = 40
	if !m.split() {
		t.Error("taller: a panel again")
	}
}

func TestWheelOverThePanelScrollsIt(t *testing.T) {
	m := loaded(t)
	m.height, m.mouse = 40, true
	m = send(m, "enter")
	next, _ := m.Update(m.fetchJob(m.detail.id)())
	m = next.(Model)
	sel := m.cursor()
	below := 1 + m.mainH() + 2
	next, _ = m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, Y: below})
	m = next.(Model)
	if m.detail.scroll != 3 || m.cursor() != sel {
		t.Errorf("over the panel: scroll %d, selection %d (was %d)", m.detail.scroll, m.cursor(), sel)
	}
	next, _ = m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, Y: 5})
	if m = next.(Model); m.cursor() != sel+3 {
		t.Errorf("over the queue: selection %d", m.cursor())
	}
}
