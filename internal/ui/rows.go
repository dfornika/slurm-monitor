package ui

import (
	"fmt"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// The rows each tab shows are filtered and sorted once, and kept until
// what they depend on changes (the data, the user, the filter or the sort),
// not again for every key, wheel step or frame. Without this, finding the
// selected row filtered and sorted the whole table once per row: with
// thousands of rows, every wheel step took long enough to back up the
// events behind it, q included.

// rowMemo is one tab's rows, for the inputs named by key.
type rowMemo struct {
	key   string
	rows  any // []slurm.Job, []slurm.Node, ...
	keys  []string
	index map[string]int
}

// memoKey names what tab t's rows depend on. Each fetch makes a new slice,
// so its address marks the data.
func (m Model) memoKey(t tab) string {
	switch t {
	case queueTab:
		return fmt.Sprintf("%p/%d|%s|%s|%d", m.jobs, len(m.jobs), m.queueWho, m.query, m.sorts[t])
	case nodesTab:
		return fmt.Sprintf("%p/%d|%s|%d", m.nodes, len(m.nodes), m.query, m.sorts[t])
	case historyTab:
		return fmt.Sprintf("%p/%d|%s|%s|%d", m.hist, len(m.hist), m.histWho, m.query, m.sorts[t])
	case effTab:
		return fmt.Sprintf("%p/%d|%s|%s|%d|%d|%v|%p/%d|%s", m.eff, len(m.eff), m.effProc, m.query, m.sorts[t],
			m.effDays, m.effScope, m.runs, len(m.runs), m.now.Format("2006-01-02"))
	}
	return fmt.Sprintf("%p/%d|%p/%d|%s|%d", m.prios, len(m.prios), m.jobs, len(m.jobs), m.query, m.sorts[t])
}

// memo is tab t's rows, worked out again only when their inputs changed.
func (m Model) memo(t tab) *rowMemo {
	if m.memos == nil { // a Model not made by New
		r := m.build(t)
		return &r
	}
	k := m.memoKey(t)
	if r := &m.memos[t]; r.key == k && r.index != nil {
		return r
	}
	m.memos[t] = m.build(t)
	m.memos[t].key = k
	return &m.memos[t]
}

func (m Model) build(t tab) rowMemo {
	var r rowMemo
	switch t {
	case queueTab:
		js := m.computeJobs()
		r.rows = js
		for _, j := range js {
			r.keys = append(r.keys, j.ID)
		}
	case nodesTab:
		ns := m.computeNodes()
		r.rows = ns
		for _, n := range ns {
			r.keys = append(r.keys, n.Name)
		}
	case historyTab:
		hs := m.computeHist()
		r.rows = hs
		for _, h := range hs {
			r.keys = append(r.keys, h.ID)
		}
	case effTab:
		if m.effProc == "" {
			ps := m.computeEff()
			r.rows = ps
			for _, p := range ps {
				r.keys = append(r.keys, p.process)
			}
		} else {
			ts := m.computeEffTasks()
			r.rows = ts
			for _, t := range ts {
				r.keys = append(r.keys, t.Key)
			}
		}
	default:
		ps := m.computePrios()
		r.rows = ps
		for _, p := range ps {
			r.keys = append(r.keys, p.ID+"/"+p.Partition)
		}
	}
	r.index = make(map[string]int, len(r.keys))
	for i, k := range r.keys {
		if _, dup := r.index[k]; !dup {
			r.index[k] = i
		}
	}
	return r
}

func (m Model) shownJobs() []slurm.Job     { return m.memo(queueTab).rows.([]slurm.Job) }
func (m Model) shownNodes() []slurm.Node   { return m.memo(nodesTab).rows.([]slurm.Node) }
func (m Model) shownHist() []slurm.HistJob { return m.memo(historyTab).rows.([]slurm.HistJob) }
func (m Model) shownPrios() []slurm.Prio   { return m.memo(priorityTab).rows.([]slurm.Prio) }
