package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// windowText is a window in hours as "24 hours", "3 days", "30 days".
func windowText(h int) string {
	if h%24 == 0 && h > 24 {
		return fmt.Sprintf("%d days", h/24)
	}
	return fmt.Sprintf("%d hours", h)
}

// histKind is the colour kind of a finished job's state.
func histKind(base string) string {
	switch base {
	case "COMPLETED":
		return "ok"
	case "CANCELLED":
		return "off"
	}
	return jobKind(base)
}

var histSorts = []struct {
	name string
	cmp  func(a, b slurm.HistJob) int
}{
	{"ended", func(a, b slurm.HistJob) int { return cmp.Or(b.End.Compare(a.End), cmp.Compare(b.ID, a.ID)) }},
	{"job id", func(a, b slurm.HistJob) int { return cmp.Compare(idNum(a.ID), idNum(b.ID)) }},
	{"elapsed", func(a, b slurm.HistJob) int { return cmp.Or(cmp.Compare(b.Elapsed, a.Elapsed), b.End.Compare(a.End)) }},
	{"max RSS", func(a, b slurm.HistJob) int { return cmp.Or(cmp.Compare(b.MaxRSS, a.MaxRSS), b.End.Compare(a.End)) }},
	{"state", func(a, b slurm.HistJob) int {
		return cmp.Or(cmp.Compare(a.BaseState(), b.BaseState()), b.End.Compare(a.End))
	}},
}

func idNum(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

// shownHist are the finished jobs that match the filter, sorted. (sacct
// already chose the user; with replayed fixtures it may not have.)
func (m Model) computeHist() []slurm.HistJob {
	var out []slurm.HistJob
	for _, j := range m.hist {
		if !j.Finished() || m.histWho != "" && j.User != m.histWho {
			continue
		}
		if !matches(m.query, j.DisplayID, j.Name, j.User, j.Partition, j.State, j.ExitCode, j.NodeList, j.Account) {
			continue
		}
		out = append(out, j)
	}
	slices.SortStableFunc(out, histSorts[m.sorts[historyTab]].cmp)
	return out
}

// dur is a duration as Slurm prints it: [days-]hours:minutes:seconds.
func dur(j slurm.HistJob, which string) string {
	d := j.Elapsed
	if which == "cpu" {
		if j.TotalCPU == 0 { // sacct reported none (or none was used)
			return "-"
		}
		d = j.TotalCPU
	}
	s := int64(d.Seconds())
	days, h, mi, sec := s/86400, s/3600%24, s/60%60, s%60
	if days > 0 {
		return fmt.Sprintf("%d-%02d:%02d:%02d", days, h, mi, sec)
	}
	return fmt.Sprintf("%02d:%02d:%02d", h, mi, sec)
}

// bytes is a size as 512K, 3.2G.
func bytes(n int64) string {
	switch {
	case n < 0:
		return ""
	case n < 1<<10:
		return fmt.Sprintf("%dB", n)
	case n < 1<<20:
		return fmt.Sprintf("%dK", n>>10)
	case n < 1<<30:
		return fmt.Sprintf("%dM", n>>20)
	}
	return fmt.Sprintf("%.1fG", float64(n)/(1<<30))
}

var histColumns = []column{
	{name: "JOBID", w: 13, rank: 100},
	{name: "USER", w: 9, rank: 60},
	{name: "PARTITION", w: 9, rank: 40},
	{name: "NAME", w: 12, flex: true, mid: true},
	{name: "STATE", w: 11, rank: 95},
	{name: "EXIT", w: 5, right: true, rank: 90},
	{name: "ENDED", w: 12, rank: 70},
	{name: "ELAPSED", w: 11, right: true, rank: 85},
	{name: "CPU TIME", w: 11, right: true, rank: 50},
	{name: "CPUS", w: 4, right: true, rank: 55},
	{name: "REQMEM", w: 9, right: true, rank: 75},
	{name: "MAXRSS", w: 7, right: true, rank: 80},
	{name: "NODELIST", w: 12, rank: 45},
}

// noUsage: no job shown has a CPU time or a MaxRSS from sacct, as when the
// cluster does not gather job accounting (JobAcctGatherType=none).
func noUsage(jobs []slurm.HistJob) bool {
	for _, j := range jobs {
		if j.TotalCPU > 0 || j.MaxRSS >= 0 {
			return false
		}
	}
	return len(jobs) > 0
}

// reqMem writes sacct's ReqMem plainly: 16Gn is 16G a node, 500Mc 500M a
// CPU (Slurm 20.11 marks which with n or c).
func reqMem(s string) string {
	switch {
	case strings.HasSuffix(s, "n"):
		return strings.TrimSuffix(s, "n") + "/node"
	case strings.HasSuffix(s, "c"):
		return strings.TrimSuffix(s, "c") + "/cpu"
	}
	return s
}

// histVals are a finished job's cells, as plain text.
func histVals(j slurm.HistJob) map[string]string {
	code := j.ExitCode
	if c, sig, ok := strings.Cut(code, ":"); ok && sig == "0" {
		code = c
	}
	ended := ""
	if !j.End.IsZero() {
		ended = j.End.Format("Jan 02 15:04")
	}
	return map[string]string{
		"JOBID": j.DisplayID, "USER": j.User, "PARTITION": j.Partition, "NAME": j.Name,
		"STATE": j.State, "EXIT": code, "ENDED": ended, "ELAPSED": dur(j, "elapsed"),
		"CPU TIME": dur(j, "cpu"), "CPUS": strconv.Itoa(j.CPUs), "REQMEM": reqMem(j.ReqMem),
		"MAXRSS": bytes(j.MaxRSS), "NODELIST": j.NodeList,
	}
}

func (m Model) historyView(width, rows int) (string, string) {
	jobs := m.shownHist()
	who := "all users"
	if m.histWho != "" {
		who = m.histWho
		if m.histWho == m.me {
			who = "my jobs (" + m.me + ")"
		}
	}
	ttl := title.Render("History") + "  " + bold.Render(who) + dim.Render(" · last "+windowText(m.histHours)+m.fromWindow()+" · ") +
		countText(len(jobs), "finished job", "finished jobs") + dim.Render(" · sort: "+histSorts[m.sorts[historyTab]].name)
	if m.query != "" {
		ttl += dim.Render(" · filter: ") + accentSty.Render(m.query)
	}
	switch {
	case m.usage == usageNone:
		ttl += dim.Render(" · no CPU time or MaxRSS: not recorded here (" + m.acctType + ")")
	case noUsage(jobs):
		ttl += dim.Render(" · sacct gave no CPU time or MaxRSS for these jobs")
	}
	if n := m.failNote(historyTab, "Job history comes from Slurm's accounting database (slurmdbd), through sacct."); n != "" {
		return ttl, n
	}
	cols := m.columns(historyTab)
	sel := m.cursor()
	start, end := window(m.top[historyTab], sel, len(jobs), rows)
	ttl += scrollNote(start, end, len(jobs))
	lines := []string{headings(cols, m.curCol(historyTab))}
	for i := start; i < end; i++ {
		j := jobs[i]
		vals := histVals(j)
		code := vals["EXIT"]
		if i == sel {
			lines = append(lines, selSty.Render(padR(cells(cols, vals), width)))
			continue
		}
		vals["STATE"] = colored(histKind(j.BaseState()), j.State)
		if code != "0" {
			vals["EXIT"] = colored("bad", code)
		}
		lines = append(lines, cells(cols, vals))
	}
	if len(jobs) == 0 {
		lines = append(lines, dim.Render(m.emptyNote(historyTab)))
	}
	return ttl, strings.Join(lines, "\n")
}
