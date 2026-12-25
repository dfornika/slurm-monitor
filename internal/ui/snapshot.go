package ui

import (
	"context"
	"io/fs"
	"time"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// SnapshotOptions describe one rendered frame (for docs, screenshots and
// tests).
type SnapshotOptions struct {
	Width, Height int
	Now           time.Time
	Me, Mode      string
	Tab           string // queue (default), nodes, history or priority
	Who           string // Queue, History: one user's jobs; "*" all users
	Hours         int    // History: the window (default 24)
	Query         string // filter
	Sort          int    // index into the tab's sort orders
	Select        int    // the selected row
	Detail        bool   // Queue: open the selected job's details
	DetailMax     bool   // with Detail: in the whole pane, not a panel
	Log           string // with Detail: "stdout" or "stderr"
	Sub           string // with Detail: the sub-tab, "info", "script", "files", "out" or "err"
	Help, Picker  bool   // show the help or the user picker
	Light         bool   // the theme for a light background
	NoLoadMeter   bool   // Nodes: LOAD as a number only
	Error         string // show this as the tab's command error
	Cache         string // the cache file, for Efficiency
	Files         fs.FS  // for imports (nil: the file system)
	Process       bool   // Efficiency: open the selected process's tasks
}

// Snapshot renders one frame of the monitor as it would appear on screen
// (ANSI text), reading everything through r first.
func Snapshot(r slurm.Runner, o SnapshotOptions) string {
	applyTheme(!o.Light, true)
	m := New(Options{Runner: r, Me: o.Me, Mode: o.Mode, LoadMeter: !o.NoLoadMeter, Cache: o.Cache, Files: o.Files, EffDays: -1})
	m.width, m.height, m.now, m.sized = o.Width, o.Height, o.Now, true
	for t, name := range tabNames {
		if o.Tab == name || o.Tab == lower(name) {
			m.tab = tab(t)
		}
	}
	switch o.Who {
	case "":
	case "*":
		m.histWho = ""
	default:
		m.queueWho, m.histWho = o.Who, o.Who
	}
	if o.Hours > 0 {
		m.histHours = o.Hours
	}
	if b, err := r.Run(context.Background(), slurm.VersionCmd); err == nil {
		m.version = slurm.ParseVersion(b)
	}
	if next, _ := m.Update(m.fetchConfig()()); true {
		m = next.(Model)
	}
	for t := range nTabs {
		msg := m.fetch(t)()
		switch msg := msg.(type) {
		case queueMsg:
			if m.done(t, msg.err) {
				m.jobs = msg.jobs
			}
		case nodesMsg:
			if m.done(t, msg.err) {
				m.nodes = msg.nodes
			}
		case histMsg:
			if m.done(t, msg.err) {
				m.hist = msg.jobs
			}
		case prioMsg:
			if m.done(t, msg.err) {
				m.prios = msg.prios
			}
		case effMsg:
			if m.done(t, msg.err) {
				m.eff = msg.tasks
			}
		}
	}
	if o.Error != "" {
		f := &m.feeds[m.tab]
		f.err, f.fails = o.Error, 2
		if m.every[m.tab] > 0 {
			f.next = o.Now.Add(backoff(m.every[m.tab], 2))
		}
	}
	m.query, m.help = o.Query, o.Help
	m.sorts[m.tab] = o.Sort % m.sortCount()
	m.selectRow(o.Select)
	if o.Process && m.tab == effTab && m.rowCount() > 0 {
		m.effProc = m.keyAt(m.cursor())
		m.selKey[effTab], m.selIdx[effTab] = "", 0
	}
	if o.Picker {
		m = m.openPicker()
	}
	if o.Detail && m.tab == queueTab {
		m.detail, m.detailMax = detailState{open: true, id: m.keyAt(m.cursor())}, o.DetailMax
		m.gotJob(m.fetchJob(m.detail.id)().(jobMsg))
		if m.detail.rec != nil {
			m.gotWork(m.fetchWork()().(workMsg))
		}
		for s, name := range subNames {
			if o.Sub != "" && lower(name) == o.Sub {
				m.setSub(s)
				if m.detail.log != "" {
					m.gotLog(m.fetchLog()().(logMsg))
				}
			}
		}
		if o.Log != "" {
			m.detail.log = o.Log
			m.gotLog(m.fetchLog()().(logMsg))
		}
	}
	return m.render()
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
