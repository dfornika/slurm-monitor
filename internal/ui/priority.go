package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

var prioSorts = []struct {
	name string
	cmp  func(a, b slurm.Prio) int
}{
	{"priority", func(a, b slurm.Prio) int {
		return cmp.Or(cmp.Compare(b.Priority, a.Priority), cmp.Compare(idNum(a.ID), idNum(b.ID)))
	}},
	{"job id", func(a, b slurm.Prio) int {
		return cmp.Or(cmp.Compare(idNum(a.ID), idNum(b.ID)), cmp.Compare(a.Partition, b.Partition))
	}},
	{"user", func(a, b slurm.Prio) int {
		return cmp.Or(cmp.Compare(a.User, b.User), cmp.Compare(b.Priority, a.Priority))
	}},
	{"age", func(a, b slurm.Prio) int {
		return cmp.Or(cmp.Compare(b.Age, a.Age), cmp.Compare(b.Priority, a.Priority))
	}},
}

func (m Model) computePrios() []slurm.Prio {
	byID := m.jobByID()
	var out []slurm.Prio
	for _, p := range m.prios {
		j := byID[p.ID]
		if matches(m.query, p.ID, p.User, p.Partition, j.Name, j.Reason, j.DisplayID) {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, prioSorts[m.sorts[priorityTab]].cmp)
	return out
}

// jobByID: the queue's jobs, by JobID, to name the jobs sprio lists.
func (m Model) jobByID() map[string]slurm.Job {
	out := make(map[string]slurm.Job, len(m.jobs))
	for _, j := range m.jobs {
		out[j.ID] = j
	}
	return out
}

func num(v float64) string { return fmt.Sprintf("%.0f", v) }

var prioColumns = []column{
	{name: "JOBID", w: 13, rank: 100},
	{name: "USER", w: 9, rank: 90},
	{name: "PARTITION", w: 9, rank: 70},
	{name: "NAME", w: 10, flex: true, mid: true},
	{name: "PRIORITY", w: 9, right: true, rank: 95},
	{name: "AGE", w: 7, right: true, rank: 85},
	{name: "FAIRSHARE", w: 9, right: true, rank: 60},
	{name: "JOBSIZE", w: 7, right: true, rank: 65},
	{name: "PART", w: 7, right: true, rank: 55},
	{name: "QOS", w: 7, right: true, rank: 75},
	{name: "ASSOC", w: 6, right: true, rank: 40},
	{name: "TRES", w: 10, rank: 30},
	{name: "REASON", w: 16, rank: 80},
}

// prioVals are a pending job's cells, as plain text; j is its queue line,
// for its array id, name and reason.
func prioVals(p slurm.Prio, j slurm.Job) map[string]string {
	id := p.ID
	if j.DisplayID != "" {
		id = j.DisplayID
	}
	return map[string]string{
		"JOBID": id, "USER": p.User, "PARTITION": p.Partition, "PRIORITY": num(p.Priority),
		"AGE": num(p.Age), "FAIRSHARE": num(p.FairShare), "JOBSIZE": num(p.JobSize),
		"PART": num(p.PartPrio), "QOS": num(p.QOS), "ASSOC": num(p.Assoc), "TRES": p.TRES,
		"NAME": j.Name, "REASON": strings.Trim(j.Reason, "()"),
	}
}

func (m Model) priorityView(width, rows int) (string, string) {
	ps := m.shownPrios()
	ttl := title.Render("Priority") + "  " + countText(len(ps), "pending job", "pending jobs") +
		dim.Render(" · the factors are weighted, and add up to PRIORITY · sort: "+prioSorts[m.sorts[priorityTab]].name)
	if m.query != "" {
		ttl += dim.Render(" · filter: ") + accentSty.Render(m.query)
	}
	if n := m.failNote(priorityTab, "sprio needs Slurm's multifactor priority plugin (PriorityType=priority/multifactor)."); n != "" {
		return ttl, n
	}
	byID := m.jobByID()
	cols := m.columns(priorityTab)
	sel := m.cursor()
	start, end := window(m.top[priorityTab], sel, len(ps), rows)
	ttl += scrollNote(start, end, len(ps))
	lines := []string{headings(cols, m.curCol(priorityTab))}
	for i := start; i < end; i++ {
		p := ps[i]
		vals := prioVals(p, byID[p.ID])
		if i == sel {
			lines = append(lines, selSty.Render(padR(cells(cols, vals), width)))
			continue
		}
		vals["PRIORITY"] = accentSty.Render(vals["PRIORITY"])
		vals["REASON"] = dim.Render(vals["REASON"])
		lines = append(lines, cells(cols, vals))
	}
	if len(ps) == 0 {
		lines = append(lines, dim.Render(m.emptyNote(priorityTab)))
	}
	return ttl, strings.Join(lines, "\n")
}
