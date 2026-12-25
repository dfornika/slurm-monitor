package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/dfornika/slurm-monitor/internal/cache"
	"github.com/dfornika/slurm-monitor/internal/nftrace"
)

// Efficiency's scope: a time window, and one run or one pipeline's runs.

// effWindows are the time windows `+` and `-` step through, in days (0:
// all time).
var effWindows = []int{7, 30, 90, 365, 0}

// defaultEffDays is the window when the settings give none.
const defaultEffDays = 30

// runKey names a run: its launch dir and its name.
type runKey struct{ dir, name string }

// effScope is what Efficiency counts: one run, one pipeline's runs, or all.
type effScope struct {
	run      runKey // a run, if set
	pipeline string // a pipeline's runs, if set
}

func (s effScope) all() bool { return s.run == (runKey{}) && s.pipeline == "" }

// inScope: task t is in the window and the scope.
func (m Model) inScope(t cache.Task) bool {
	if m.effDays > 0 && !t.Submit.IsZero() && t.Submit.Before(m.now.AddDate(0, 0, -m.effDays)) {
		return false
	}
	s := m.effScope
	switch {
	case s.run != (runKey{}):
		return t.LaunchDir == s.run.dir && t.Run == s.run.name
	case s.pipeline != "":
		r, ok := m.runIndex()[runKey{t.LaunchDir, t.Run}]
		return ok && r.Pipeline == s.pipeline
	}
	return true
}

// runIndex is the runs by key.
func (m Model) runIndex() map[runKey]cache.Run {
	out := make(map[runKey]cache.Run, len(m.runs))
	for _, r := range m.runs {
		out[runKey{r.LaunchDir, r.Name}] = r
	}
	return out
}

// scopeText is the title's word on the window and the scope.
func (m Model) scopeText() string {
	w := "all time"
	if m.effDays > 0 {
		w = fmt.Sprintf("last %d days", m.effDays)
	}
	switch s := m.effScope; {
	case s.run != (runKey{}):
		w += " · run " + s.run.name
		if r, ok := m.runIndex()[s.run]; ok && r.Pipeline != "" {
			w += " (" + nftrace.PipelineName(r.Pipeline) + ")"
		}
	case s.pipeline != "":
		w += " · " + nftrace.PipelineName(s.pipeline) + "'s runs"
	}
	return w
}

// runEntry is a line of the runs list: everything, a pipeline's runs, or
// a run.
type runEntry struct {
	scope    effScope
	run      *cache.Run
	pipeline string
	tasks    int
}

// runEntries are the runs list's lines: all, then each pipeline's runs,
// then each run, the latest first, with how many cached tasks each has.
func (m Model) runEntries() []runEntry {
	count := map[runKey]int{}
	for _, t := range m.eff {
		if t.Run != "" {
			count[runKey{t.LaunchDir, t.Run}]++
		}
	}
	out := []runEntry{{tasks: len(m.eff)}}
	seen := map[string]int{}
	for _, r := range m.runs {
		if r.Pipeline == "" {
			continue
		}
		if _, ok := seen[r.Pipeline]; !ok {
			seen[r.Pipeline] = len(out)
			out = append(out, runEntry{scope: effScope{pipeline: r.Pipeline}, pipeline: r.Pipeline})
		}
		out[seen[r.Pipeline]].tasks += count[runKey{r.LaunchDir, r.Name}]
	}
	if len(seen) < 2 { // one pipeline: its line says no more than "all"
		out = out[:1]
	}
	for i := range m.runs {
		r := &m.runs[i]
		out = append(out, runEntry{scope: effScope{run: runKey{r.LaunchDir, r.Name}}, run: r, tasks: count[runKey{r.LaunchDir, r.Name}]})
	}
	return out
}

func (m Model) runsKey(key string) (tea.Model, tea.Cmd) {
	es := m.runEntries()
	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc", "R", "backspace":
		m.runsOpen = false
	case "down", "j":
		m.runsCur = min(len(es)-1, m.runsCur+1)
	case "up", "k":
		m.runsCur = max(0, m.runsCur-1)
	case "pgdown", "space":
		m.runsCur = min(len(es)-1, m.runsCur+m.tableRows())
	case "pgup":
		m.runsCur = max(0, m.runsCur-m.tableRows())
	case "home", "g":
		m.runsCur = 0
	case "end", "G":
		m.runsCur = len(es) - 1
	case "enter":
		if m.runsCur < len(es) {
			m.effScope = es[m.runsCur].scope
		}
		m.runsOpen, m.effProc = false, ""
		m.selKey[effTab], m.selIdx[effTab], m.top[effTab] = "", 0, 0
	}
	return m, nil
}

func (m Model) runsView(width, rows int) (string, string) {
	es := m.runEntries()
	ttl := title.Render("Runs") + "  " + countText(len(m.runs), "run", "runs") + dim.Render(" imported · enter shows only it · esc back")
	if len(m.runs) == 0 {
		return ttl, dim.Render("No runs yet: importing a launch dir (where `nextflow run` was started, with its .nextflow/history) brings its runs.")
	}
	sel := min(m.runsCur, len(es)-1)
	start, end := window(0, sel, len(es), rows-1)
	lines := []string{head.Render(padR(fmt.Sprintf("%-22s %-16s %9s %-6s %6s  %s", "RUN", "STARTED", "TOOK", "STATUS", "TASKS", "PIPELINE · LAUNCH DIR"), width))}
	for i := start; i < end; i++ {
		e := es[i]
		var line string
		switch {
		case e.run != nil:
			r := e.run
			took := "running"
			if r.Duration >= 0 {
				took = clock(r.Duration)
			}
			line = fmt.Sprintf("%-22s %-16s %9s %-6s %6d  %s · %s", trunc(r.Name, 22), r.Start.Format("2006-01-02 15:04"), took,
				r.Status, e.tasks, nftrace.PipelineName(r.Pipeline), r.LaunchDir)
		case e.pipeline != "":
			line = fmt.Sprintf("%-22s %-16s %9s %-6s %6d  %s", "all its runs", "", "", "", e.tasks, e.pipeline)
		default:
			line = fmt.Sprintf("%-22s %-16s %9s %-6s %6d  %s", "all", "", "", "", e.tasks, "every task in the cache")
		}
		line = truncANSI(line, width)
		if i == sel {
			lines = append(lines, selSty.Render(padR(line, width)))
		} else if e.scope == m.effScope {
			lines = append(lines, accentSty.Render(line))
		} else {
			lines = append(lines, line)
		}
	}
	return ttl, strings.Join(lines, "\n")
}

func trunc(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// linkNote says how many of the shown tasks were linked to their run by
// when they ran, not by the run's own log or trace.
func linkNote(ts []cache.Task) string {
	n := 0
	for _, t := range ts {
		if t.RunHow == nftrace.LinkTime {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(" · %d linked to their run by time (~)", n)
}

// stepWindow is the next window, wider (+) or narrower.
func stepWindow(days int, wider bool) int {
	k := 1
	for i, d := range effWindows {
		if d == days {
			k = i
		}
	}
	if wider {
		k = min(len(effWindows)-1, k+1)
	} else {
		k = max(0, k-1)
	}
	return effWindows[k]
}

// runsNote is an import's word on the runs it found.
func runsNote(f nftrace.Found) string {
	if len(f.Runs) == 0 {
		return ""
	}
	linked, byTime := 0, 0
	for _, t := range f.Tasks {
		if t.Run != "" {
			linked++
		}
		if t.RunHow == nftrace.LinkTime {
			byTime++
		}
	}
	n := fmt.Sprintf("; %s, %d tasks linked to theirs", countText(len(f.Runs), "run", "runs"), linked)
	if byTime > 0 {
		n += fmt.Sprintf(" (%d by when they ran)", byTime)
	}
	return n
}
