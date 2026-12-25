package ui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dfornika/slurm-monitor/internal/collect"
)

// Views of a directory written by `slurm-monitor collect` (--from DIR):
// Queue, Nodes, History and Priority read its snapshots instead of running
// Slurm's commands, so any number of views add no load on Slurm. A job's
// details and output files are still read when asked for.

// fromEvery is how often a view of snapshots looks for newer ones (reading
// the small manifest; a file is read only when it is newer).
const fromEvery = 5 * time.Second

// fromKinds are the snapshot each tab reads.
var fromKinds = map[tab]string{queueTab: collect.KindQueue, nodesTab: collect.KindNodes,
	historyTab: collect.KindHistory, priorityTab: collect.KindPriority}

// fromMsg is what a look at the directory found for tab t.
type fromMsg struct {
	t       tab
	entry   collect.FileEntry // the manifest's line for the tab's file
	version string            // Slurm's, as collect saw it
	acct    string            // JobAcctGatherType, as collect saw it
	snap    *collect.Snapshot // nil: no newer data than shown
	queue   *collect.Snapshot // Priority: the queue too, for names and reasons
	err     error
}

// fetchFrom reads tab t's snapshot if it is newer than the one shown
// (taken at have).
func (m Model) fetchFrom(t tab) tea.Cmd {
	dir, kind, have := m.from, fromKinds[t], m.snapTaken[t]
	haveQueue := m.snapTaken[queueTab]
	return func() tea.Msg {
		man, err := collect.ReadManifest(dir)
		if err != nil {
			return fromMsg{t: t, err: fmt.Errorf("no snapshots in %s yet (%w): is slurm-monitor collect running?", dir, err)}
		}
		e, ok := man.Files[kind]
		if !ok || e.Taken.IsZero() {
			why := "collect does not collect it"
			if ok {
				why = "collect has not read it yet"
			}
			if e.Error != "" {
				why = "collect's last try failed: " + e.Error
			}
			return fromMsg{t: t, entry: e, version: man.SlurmVersion, err: fmt.Errorf("no %s snapshot in %s: %s", kind, dir, why)}
		}
		msg := fromMsg{t: t, entry: e, version: man.SlurmVersion, acct: man.AcctGather}
		if !e.Taken.Equal(have) {
			s, err := collect.Read(dir, kind)
			if err != nil {
				return fromMsg{t: t, entry: e, err: err}
			}
			msg.snap = &s
		}
		if t == priorityTab {
			if q, ok := man.Files[collect.KindQueue]; ok && !q.Taken.Equal(haveQueue) {
				if s, err := collect.Read(dir, collect.KindQueue); err == nil {
					msg.queue = &s
				}
			}
		}
		return msg
	}
}

// gotFrom shows what fetchFrom found.
func (m *Model) gotFrom(msg fromMsg) {
	m.snapEntry[msg.t] = msg.entry
	if msg.version != "" {
		m.version = msg.version
	}
	if m.usage == usageUnknown && msg.acct != "" {
		m.gotConfig(configMsg{"JobAcctGatherType": msg.acct})
	}
	if !m.done(msg.t, msg.err) {
		return
	}
	if q := msg.queue; q != nil {
		m.jobs, m.snapTaken[queueTab] = collect.ToJobs(q.Jobs), q.Taken
	}
	s := msg.snap
	if s == nil {
		return
	}
	m.snapTaken[msg.t] = s.Taken
	switch msg.t {
	case queueTab:
		m.jobs = collect.ToJobs(s.Jobs)
	case nodesTab:
		m.nodes = collect.ToNodes(s.Nodes)
	case historyTab:
		m.hist = collect.ToHist(s.History)
		if s.Hours > 0 {
			m.histHours = s.Hours
		}
	case priorityTab:
		m.prios = collect.ToPrios(s.Priority)
	}
}

// fromNote is the status bar's word on the shown snapshot: when collect
// took it, and whether that is late (stale: more than three of collect's
// intervals ago, and a minute).
func (m Model) fromNote() string {
	if _, ok := fromKinds[m.tab]; !ok || m.from == "" || m.full() {
		return ""
	}
	taken := m.snapTaken[m.tab]
	if taken.IsZero() {
		return dim.Render("snapshots in " + m.from)
	}
	e := m.snapEntry[m.tab]
	age := m.now.Sub(taken)
	note := fmt.Sprintf("snapshot of %s (%s old) in %s", taken.Local().Format("15:04:05"), short(max(0, age).Round(time.Second)), m.from)
	every := time.Duration(e.EverySeconds) * time.Second
	switch {
	case e.Error != "":
		return colored("bad", "collect: "+e.Error) + dim.Render(" · ") + colored("warn", note)
	case every > 0 && age > 3*every+time.Minute:
		return colored("warn", note+": collect may have stopped")
	}
	return dim.Render(note)
}

// fromWindow notes, on History's title, that the window is collect's.
func (m Model) fromWindow() string {
	if m.from == "" {
		return ""
	}
	return " (collect's window)"
}
