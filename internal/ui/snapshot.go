package ui

import (
	"context"
	"time"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// SnapshotOptions describe one rendered frame (for docs, screenshots and
// tests).
type SnapshotOptions struct {
	Width, Height int
	Now           time.Time
	Me, Mode      string
	Tab           string // "queue" (default) or "nodes"
	Who           string // queue: one user's jobs
	Query         string // filter
	Sort          int    // index into the tab's sort orders
	Select        int    // the selected row
	Help, Picker  bool   // show the help or the user picker
	Light         bool   // the theme for a light background
	Error         string // show this as the tab's command error
}

// Snapshot renders one frame of the monitor as it would appear on screen
// (ANSI text), reading everything through r first.
func Snapshot(r slurm.Runner, o SnapshotOptions) string {
	applyTheme(!o.Light, true)
	m := New(Options{Runner: r, Me: o.Me, Mode: o.Mode})
	m.width, m.height, m.now = o.Width, o.Height, o.Now
	if o.Tab == "nodes" {
		m.tab = nodesTab
	}
	ctx := context.Background()
	if b, err := r.Run(ctx, slurm.VersionCmd); err == nil {
		m.version = slurm.ParseVersion(b)
	}
	for t := range nTabs {
		var err error
		switch t {
		case queueTab:
			var b []byte
			if b, err = r.Run(ctx, slurm.QueueCmd); err == nil {
				m.jobs, err = slurm.ParseQueue(b)
			}
		case nodesTab:
			var b []byte
			if b, err = r.Run(ctx, slurm.NodesCmd); err == nil {
				m.nodes, err = slurm.ParseNodes(b)
			}
		}
		m.done(t, err)
	}
	if o.Error != "" {
		f := &m.feeds[m.tab]
		f.err, f.fails, f.next = o.Error, 2, o.Now.Add(backoff(pollEvery[m.tab], 2))
	}
	m.who, m.query, m.help, m.picking = o.Who, o.Query, o.Help, o.Picker
	if m.tab == queueTab {
		m.jobSort = o.Sort % len(jobSorts)
	} else {
		m.nodeSort = o.Sort % len(nodeSorts)
	}
	m.selectRow(o.Select)
	return m.render()
}
