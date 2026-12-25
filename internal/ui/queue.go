package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// stateOrder ranks job states for the default sort: running first, then
// those finishing, then pending.
func stateOrder(s string) int {
	switch s {
	case "RUNNING":
		return 0
	case "COMPLETING", "CONFIGURING", "SIGNALING", "STAGE_OUT", "RESIZING":
		return 1
	case "SUSPENDED", "PREEMPTED", "STOPPED":
		return 2
	case "PENDING":
		return 3
	}
	return 4
}

// jobNum is a job id's number (array task ids are numbers too).
func jobNum(j slurm.Job) int64 {
	n, _ := strconv.ParseInt(j.ID, 10, 64)
	return n
}

var jobSorts = []struct {
	name string
	cmp  func(a, b slurm.Job) int
}{
	// running first, by job id; pending by priority, highest first
	{"state", func(a, b slurm.Job) int {
		c := cmp.Compare(stateOrder(a.State), stateOrder(b.State))
		if c == 0 && a.State == "PENDING" {
			c = cmp.Compare(b.Priority, a.Priority)
		}
		return cmp.Or(c, cmp.Compare(jobNum(a), jobNum(b)))
	}},
	{"job id", func(a, b slurm.Job) int { return cmp.Compare(jobNum(a), jobNum(b)) }},
	{"user", func(a, b slurm.Job) int {
		return cmp.Or(cmp.Compare(a.User, b.User), cmp.Compare(jobNum(a), jobNum(b)))
	}},
	{"time used", func(a, b slurm.Job) int {
		return cmp.Or(cmp.Compare(b.Used, a.Used), cmp.Compare(jobNum(a), jobNum(b)))
	}},
	{"priority", func(a, b slurm.Job) int {
		return cmp.Or(cmp.Compare(b.Priority, a.Priority), cmp.Compare(jobNum(a), jobNum(b)))
	}},
	{"partition", func(a, b slurm.Job) int {
		return cmp.Or(cmp.Compare(a.Partition, b.Partition), cmp.Compare(stateOrder(a.State), stateOrder(b.State)),
			cmp.Compare(jobNum(a), jobNum(b)))
	}},
}

// matches: the filter text is in one of the job's fields (any case).
func matches(q string, fields ...string) bool {
	if q == "" {
		return true
	}
	q = strings.ToLower(q)
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

// shownJobs are the jobs of the user shown (or all) that match the filter,
// sorted.
func (m Model) computeJobs() []slurm.Job {
	var out []slurm.Job
	for _, j := range m.jobs {
		if m.queueWho != "" && j.User != m.queueWho {
			continue
		}
		if !matches(m.query, j.DisplayID, j.ID, j.Name, j.User, j.Partition, j.State, j.Reason, j.Account, j.QOS) {
			continue
		}
		out = append(out, j)
	}
	slices.SortStableFunc(out, jobSorts[m.sorts[queueTab]].cmp)
	return out
}

// counts by state: running, pending, other.
func stateCounts(jobs []slurm.Job) (running, pending, other int) {
	for _, j := range jobs {
		switch j.State {
		case "RUNNING":
			running++
		case "PENDING":
			pending++
		default:
			other++
		}
	}
	return
}

func countText(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func summary(jobs []slurm.Job) string {
	r, p, o := stateCounts(jobs)
	s := countText(len(jobs), "job", "jobs")
	if len(jobs) == 0 {
		return s
	}
	parts := []string{colored("busy", fmt.Sprintf("%d running", r)), colored("wait", fmt.Sprintf("%d pending", p))}
	if o > 0 {
		parts = append(parts, fmt.Sprintf("%d other", o))
	}
	return s + " (" + strings.Join(parts, ", ") + ")"
}

var queueColumns = []column{
	{name: "JOBID", w: 13, rank: 100},
	{name: "USER", w: 9, rank: 90},
	{name: "PARTITION", w: 9, rank: 50},
	{name: "NAME", w: 12, flex: true, mid: true},
	{name: "STATE", w: 10, rank: 95},
	{name: "TIME", w: 10, right: true, rank: 80},
	{name: "LIMIT", w: 10, right: true, rank: 40},
	{name: "NODES", w: 5, right: true, rank: 60},
	{name: "CPUS", w: 4, right: true, rank: 70},
	{name: "MEM", w: 5, right: true, rank: 30},
	{name: "REASON / NODELIST", w: 18, rank: 85},
}

// queueView is the Queue pane: its title and body (column headings, then
// rows) for a pane `width` cells wide with `rows` rows for jobs.
func (m Model) queueView(width, rows int) (string, string) {
	jobs := m.shownJobs()
	who := "all users"
	if m.queueWho != "" {
		who = m.queueWho
		if m.queueWho == m.me {
			who = "my jobs (" + m.me + ")"
		}
	}
	ttl := title.Render("Queue") + "  " + bold.Render(who) + dim.Render(" · ") + summary(jobs) +
		dim.Render(" · sort: "+jobSorts[m.sorts[queueTab]].name)
	if m.query != "" {
		ttl += dim.Render(" · filter: ") + accentSty.Render(m.query)
	}
	cols := m.columns(queueTab)
	sel := m.cursor()
	start, end := window(m.top[queueTab], sel, len(jobs), rows)
	ttl += scrollNote(start, end, len(jobs))

	lines := []string{headings(cols, m.curCol(queueTab))}
	for i := start; i < end; i++ {
		j := jobs[i]
		vals := jobVals(j)
		if i == sel {
			lines = append(lines, selSty.Render(padR(cells(cols, vals), width)))
			continue
		}
		vals["STATE"] = colored(jobKind(j.State), j.State)
		if j.State == "PENDING" {
			vals["REASON / NODELIST"] = dim.Render(j.Reason)
		}
		lines = append(lines, cells(cols, vals))
	}
	if len(jobs) == 0 {
		lines = append(lines, dim.Render(m.emptyNote(queueTab)))
	}
	return ttl, strings.Join(lines, "\n")
}

// jobVals are a job's cells, as plain text.
func jobVals(j slurm.Job) map[string]string {
	return map[string]string{
		"JOBID": j.DisplayID, "USER": j.User, "PARTITION": j.Partition, "NAME": j.Name,
		"STATE": j.State, "TIME": j.TimeUsed, "LIMIT": j.TimeLimit, "NODES": j.Nodes,
		"CPUS": strconv.Itoa(j.CPUs), "MEM": j.MinMemory, "REASON / NODELIST": j.Reason,
	}
}

// emptyNote says why a table has no rows.
func (m Model) emptyNote(t tab) string {
	f := m.feeds[t]
	switch {
	case f.at.IsZero() && f.err != "":
		return "no data yet: see the error below"
	case f.at.IsZero():
		return "loading…"
	case m.query != "" || t == queueTab && m.queueWho != "":
		return "nothing matches (esc clears the filter)"
	case t == queueTab:
		return "the queue is empty"
	case t == historyTab:
		return fmt.Sprintf("no finished jobs in the last %s", windowText(m.histHours))
	case t == priorityTab:
		return "no jobs are pending right now, so there is nothing to rank"
	}
	return "no nodes"
}

// failNote is the pane's text when t's command failed before any data came:
// the error itself, which may be why the tab cannot work on this cluster.
func (m Model) failNote(t tab, why string) string {
	f := m.feeds[t]
	if f.err == "" || !f.at.IsZero() {
		return ""
	}
	return colored("bad", f.err) + "\n\n" + dim.Render(why)
}
