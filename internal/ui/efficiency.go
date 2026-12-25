package ui

import (
	"cmp"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dfornika/slurm-monitor/internal/cache"
	"github.com/dfornika/slurm-monitor/internal/nftrace"
	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// The Efficiency tab: what each process asked for against what its tasks
// used, from the cache (Nextflow traces, and sacct where the cluster
// records usage).

// Headroom for the suggested memory: the largest peak seen, plus a quarter.
const memHeadroom = 1.25

type procStat struct {
	process            string
	runs               int
	reqCPUs            int     // the most common request; -1 unknown
	cpuUse             float64 // median CPUs busy (%cpu/100); -1 unknown
	cpuEff             float64 // median busy/requested; -1 unknown
	suggestCPUs        int     // -1 unknown
	reqMem             int64   // the largest request; -1 unknown
	peakMed, peakMax   int64   // -1 unknown
	suggestMem         int64   // -1 unknown
	timeMed            time.Duration
	nextflow, fromAcct int // tasks from traces, from sacct
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return -1
	}
	s := slices.Clone(xs)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

func quantile(xs []float64, q float64) float64 {
	if len(xs) == 0 {
		return -1
	}
	s := slices.Clone(xs)
	sort.Float64s(s)
	return s[min(len(s)-1, int(math.Ceil(q*float64(len(s))))-1)]
}

// stats sums up one process's tasks.
func stats(process string, ts []cache.Task) procStat {
	p := procStat{process: process, runs: len(ts), reqCPUs: -1, cpuUse: -1, cpuEff: -1, suggestCPUs: -1,
		reqMem: -1, peakMed: -1, peakMax: -1, suggestMem: -1, timeMed: -1}
	reqs := map[int]int{}
	var use, eff, peaks, times []float64
	for _, t := range ts {
		if t.Source == "sacct" {
			p.fromAcct++
		} else {
			p.nextflow++
		}
		if t.ReqCPUs > 0 {
			reqs[t.ReqCPUs]++
		}
		if t.CPUPct >= 0 {
			use = append(use, t.CPUPct/100)
			if t.ReqCPUs > 0 {
				eff = append(eff, t.CPUPct/100/float64(t.ReqCPUs))
			}
		}
		if t.ReqMem > p.reqMem {
			p.reqMem = t.ReqMem
		}
		if t.PeakRSS >= 0 {
			peaks = append(peaks, float64(t.PeakRSS))
		}
		if t.Realtime >= 0 {
			times = append(times, float64(t.Realtime))
		}
	}
	best := 0
	for c, n := range reqs {
		if n > best || n == best && c > p.reqCPUs {
			p.reqCPUs, best = c, n
		}
	}
	p.cpuUse, p.cpuEff = median(use), median(eff)
	if len(use) > 0 {
		p.suggestCPUs = max(1, int(math.Ceil(quantile(use, 0.95)-0.05)))
	}
	if len(peaks) > 0 {
		p.peakMed, p.peakMax = int64(median(peaks)), int64(slices.Max(peaks))
		p.suggestMem = roundUpGiB(float64(p.peakMax) * memHeadroom)
	}
	if len(times) > 0 {
		p.timeMed = time.Duration(median(times))
	}
	return p
}

// roundUpGiB rounds bytes up to whole GiB (at least 1).
func roundUpGiB(b float64) int64 {
	return int64(max(1, math.Ceil(b/(1<<30)))) << 30
}

// effTasks are the cached tasks that match the filter.
func (m Model) effTasks() []cache.Task {
	var out []cache.Task
	for _, t := range m.eff {
		if matches(m.query, t.Process, t.Name, t.JobID) {
			out = append(out, t)
		}
	}
	return out
}

var effSorts = []struct {
	name string
	cmp  func(a, b procStat) int
}{
	{"memory to spare", func(a, b procStat) int {
		return cmp.Or(cmp.Compare(spare(b), spare(a)), cmp.Compare(a.process, b.process))
	}},
	{"runs", func(a, b procStat) int { return cmp.Or(cmp.Compare(b.runs, a.runs), cmp.Compare(a.process, b.process)) }},
	{"process", func(a, b procStat) int { return cmp.Compare(a.process, b.process) }},
	{"CPU efficiency", func(a, b procStat) int {
		return cmp.Or(cmp.Compare(a.cpuEff, b.cpuEff), cmp.Compare(a.process, b.process))
	}},
}

// spare is how much more memory the process asks for than it is suggested.
func spare(p procStat) int64 {
	if p.reqMem < 0 || p.suggestMem < 0 {
		return math.MinInt64
	}
	return p.reqMem - p.suggestMem
}

func (m Model) computeEff() []procStat {
	by := map[string][]cache.Task{}
	for _, t := range m.effTasks() {
		by[t.Process] = append(by[t.Process], t)
	}
	out := make([]procStat, 0, len(by))
	for p, ts := range by {
		out = append(out, stats(p, ts))
	}
	slices.SortStableFunc(out, effSorts[m.sorts[effTab]%len(effSorts)].cmp)
	return out
}

func (m Model) computeEffTasks() []cache.Task {
	var out []cache.Task
	for _, t := range m.eff {
		if t.Process == m.effProc && matches(m.query, t.Name, t.JobID, t.Status) {
			out = append(out, t)
		}
	}
	return out
}

func gib(b int64) string {
	switch {
	case b < 0:
		return ""
	case b < 1<<30:
		return fmt.Sprintf("%dM", b>>20)
	}
	g := float64(b) / (1 << 30)
	if g >= 100 || g == math.Trunc(g) {
		return fmt.Sprintf("%.0fG", g)
	}
	return fmt.Sprintf("%.1fG", g)
}

func pct(f float64) string {
	if f < 0 {
		return ""
	}
	return fmt.Sprintf("%.0f%%", 100*f)
}

func cpus(f float64) string {
	if f < 0 {
		return ""
	}
	return fmt.Sprintf("%.1f", f)
}

func intOrBlank(n int) string {
	if n < 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func clock(d time.Duration) string {
	if d < 0 {
		return ""
	}
	s := int64(d.Round(time.Second).Seconds())
	if s >= 86400 {
		return fmt.Sprintf("%d-%02d:%02d:%02d", s/86400, s/3600%24, s/60%60, s%60)
	}
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, s/60%60, s%60)
}

var effColumns = []column{
	{name: "PROCESS", w: 16, flex: true, mid: true},
	{name: "RUNS", w: 5, right: true, rank: 95},
	{name: "CPUS", w: 4, right: true, rank: 90},
	{name: "CPU USE", w: 7, right: true, rank: 80},
	{name: "EFF", w: 4, right: true, rank: 85},
	{name: "→ CPUS", w: 6, right: true, rank: 88},
	{name: "MEM", w: 6, right: true, rank: 92},
	{name: "PEAK MED", w: 8, right: true, rank: 60},
	{name: "PEAK MAX", w: 8, right: true, rank: 87},
	{name: "→ MEM", w: 6, right: true, rank: 89},
	{name: "TIME MED", w: 10, right: true, rank: 50},
}

var effTaskColumns = []column{
	{name: "TASK", w: 16, flex: true, mid: true},
	{name: "JOBID", w: 10, rank: 70},
	{name: "FROM", w: 8, rank: 30},
	{name: "STATUS", w: 9, rank: 60},
	{name: "CPUS", w: 4, right: true, rank: 90},
	{name: "CPU USE", w: 7, right: true, rank: 85},
	{name: "MEM", w: 6, right: true, rank: 88},
	{name: "PEAK RSS", w: 8, right: true, rank: 95},
	{name: "TIME", w: 10, right: true, rank: 80},
	{name: "SUBMITTED", w: 12, rank: 40},
}

func effVals(p procStat) map[string]string {
	return map[string]string{
		"PROCESS": p.process, "RUNS": strconv.Itoa(p.runs), "CPUS": intOrBlank(p.reqCPUs), "CPU USE": cpus(p.cpuUse),
		"EFF": pct(p.cpuEff), "→ CPUS": intOrBlank(p.suggestCPUs), "MEM": gib(p.reqMem), "PEAK MED": gib(p.peakMed),
		"PEAK MAX": gib(p.peakMax), "→ MEM": gib(p.suggestMem), "TIME MED": clock(p.timeMed),
	}
}

func effTaskVals(t cache.Task) map[string]string {
	use := ""
	if t.CPUPct >= 0 {
		use = cpus(t.CPUPct / 100)
	}
	sub := ""
	if !t.Submit.IsZero() {
		sub = t.Submit.Format("Jan 02 15:04")
	}
	return map[string]string{
		"TASK": t.Name, "JOBID": t.JobID, "FROM": t.Source, "STATUS": t.Status, "CPUS": intOrBlank(t.ReqCPUs),
		"CPU USE": use, "MEM": gib(t.ReqMem), "PEAK RSS": gib(t.PeakRSS), "TIME": clock(t.Realtime), "SUBMITTED": sub,
	}
}

// ---- loading and importing ----

type (
	effMsg struct {
		tasks []cache.Task
		err   error
	}
	importMsg struct {
		note string
		err  error
	}
)

func (m Model) loadEff() tea.Cmd {
	path := m.cachePath
	return func() tea.Msg {
		c, err := cache.Open(path)
		if err != nil {
			return effMsg{err: err}
		}
		defer c.Close()
		ts, err := c.Tasks()
		return effMsg{ts, err}
	}
}

// put saves tasks in the cache, as the one writer.
func put(path string, tasks []cache.Task) (cache.Added, error) {
	c, err := cache.Open(path)
	if err != nil {
		return cache.Added{}, err
	}
	defer c.Close()
	unlock, err := c.Lock()
	if err != nil {
		return cache.Added{}, err
	}
	defer unlock()
	return c.Put(tasks)
}

// importPath reads the Nextflow traces under p into the cache.
func (m Model) importPath(p string) tea.Cmd {
	path, files := m.cachePath, m.files
	return func() tea.Msg {
		note, err := Import(path, files, p)
		return importMsg{note, err}
	}
}

// Import reads the Nextflow traces under p into the cache at db, and says
// what it did. files is where p is read; nil is the file system, where a
// relative p is taken from the current directory.
func Import(db string, files fs.FS, p string) (string, error) {
	if files == nil {
		files = os.DirFS("/")
		if a, err := filepath.Abs(p); err == nil {
			p = a
		}
	}
	found, err := nftrace.Find(files, p)
	if err != nil {
		return "", err
	}
	tasks := make([]cache.Task, len(found.Tasks))
	for i, t := range found.Tasks {
		tasks[i] = cache.FromTrace(t)
	}
	a, err := put(db, tasks)
	if err != nil {
		return "", err
	}
	return importNote(a, found.TraceFiles, found.TaskDirs, found.Unreadable, p), nil
}

func importNote(a cache.Added, traces, dirs, bad int, from string) string {
	n := fmt.Sprintf("imported %s (%d new, %d updated)", countText(a.New+a.Updated, "task", "tasks"), a.New, a.Updated)
	var parts []string
	if traces > 0 {
		parts = append(parts, countText(traces, "trace report", "trace reports"))
	}
	if dirs > 0 {
		parts = append(parts, countText(dirs, "work dir", "work dirs"))
	}
	if len(parts) > 0 {
		n += " from " + strings.Join(parts, " and ")
	}
	if from != "" {
		n += " in " + from
	}
	if bad > 0 {
		n += fmt.Sprintf("; %d not readable", bad)
	}
	return n
}

// importHistory reads the Nextflow traces in the work dirs of History's
// finished jobs (sacct's WorkDir), for jobs the cache does not have yet.
func (m Model) importHistory() tea.Cmd {
	path, files := m.cachePath, m.files
	if files == nil {
		files = os.DirFS("/")
	}
	var jobs []slurm.HistJob
	for _, j := range m.hist {
		if j.Finished() && j.WorkDir != "" {
			jobs = append(jobs, j)
		}
	}
	return func() tea.Msg {
		if len(jobs) == 0 {
			return importMsg{err: fmt.Errorf("History has no finished jobs with a work dir yet (open History first)")}
		}
		c, err := cache.Open(path)
		if err != nil {
			return importMsg{err: err}
		}
		have, err := c.HasJobs()
		c.Close()
		if err != nil {
			return importMsg{err: err}
		}
		var tasks []cache.Task
		dirs, missing := 0, 0
		for _, j := range jobs {
			if have[j.ID] {
				continue
			}
			t, err := nftrace.ReadTaskDir(files, strings.TrimPrefix(j.WorkDir, "/"))
			if err != nil {
				missing++
				continue
			}
			dirs++
			t.JobID = j.ID
			if t.Name == "" {
				t.Name = j.Name
			}
			if t.Submit.IsZero() {
				t.Submit = j.Submit
			}
			if t.Status == "" {
				t.Status = j.BaseState()
			}
			if t.ReqCPUs < 0 {
				t.ReqCPUs = j.CPUs
			}
			if t.ReqMem < 0 {
				t.ReqMem = j.ReqMemBytes()
			}
			tasks = append(tasks, cache.FromTrace(t))
		}
		if len(tasks) == 0 {
			return importMsg{note: fmt.Sprintf("nothing new: %d of History's jobs had no readable .command.trace in their work dir", missing)}
		}
		a, err := put(path, tasks)
		if err != nil {
			return importMsg{err: err}
		}
		note := importNote(a, 0, dirs, 0, "")
		if missing > 0 {
			note += fmt.Sprintf("; %d jobs had no trace", missing)
		}
		return importMsg{note: note + " (History's jobs)"}
	}
}

// saveAcct keeps sacct's usage of History's finished jobs in the cache,
// on clusters that record it, so Efficiency can use them too. A busy cache
// is left alone: the next History load tries again.
func (m Model) saveAcct(jobs []slurm.HistJob) tea.Cmd {
	if m.usage != usageRecorded || m.cachePath == "" {
		return nil
	}
	var tasks []cache.Task
	for _, j := range jobs {
		if !j.Finished() || j.MaxRSS < 0 && j.TotalCPU == 0 {
			continue
		}
		pct := -1.0
		if j.Elapsed > 0 {
			pct = 100 * j.TotalCPU.Seconds() / j.Elapsed.Seconds()
		}
		tasks = append(tasks, cache.Task{Key: "job:" + j.ID, Source: "sacct", JobID: j.ID, Process: nftrace.Process(j.Name),
			Name: j.Name, WorkDir: j.WorkDir, Status: j.BaseState(), Exit: j.ExitCode, Submit: j.Submit,
			Realtime: j.Elapsed, CPUPct: pct, PeakRSS: j.MaxRSS, ReqCPUs: j.CPUs, ReqMem: j.ReqMemBytes()})
	}
	if len(tasks) == 0 {
		return nil
	}
	path := m.cachePath
	return func() tea.Msg {
		put(path, tasks) // best effort
		return nil
	}
}

// ---- keys and view ----

// effKey handles the Efficiency tab's own keys; ok is false for the rest.
func (m Model) effKey(key string, text string) (tea.Model, tea.Cmd, bool) {
	if m.importing {
		switch key {
		case "enter":
			m.importing = false
			p := strings.TrimSpace(m.importText)
			if p == "" {
				return m, nil, true
			}
			m.effNote, m.effBusy = "importing "+p+"…", true
			return m, m.importPath(p), true
		case "esc":
			m.importing, m.importText = false, ""
		case "backspace":
			if r := []rune(m.importText); len(r) > 0 {
				m.importText = string(r[:len(r)-1])
			}
		default:
			m.importText += text
		}
		return m, nil, true
	}
	switch key {
	case "i":
		m.importing = true
		return m, nil, true
	case "h":
		if !m.effBusy {
			m.effNote, m.effBusy = "importing the traces of History's jobs…", true
			return m, m.importHistory(), true
		}
		return m, nil, true
	case "enter":
		if m.effProc == "" && m.rowCount() > 0 {
			m.effProc = m.keyAt(m.cursor())
			m.selKey[effTab], m.selIdx[effTab], m.top[effTab] = "", 0, 0
		}
		return m, nil, true
	case "esc", "backspace":
		if m.effProc != "" {
			proc := m.effProc
			m.effProc = ""
			m.selKey[effTab] = proc
			return m, nil, true
		}
	}
	return m, nil, false
}

func (m Model) effView(width, rows int) (string, string) {
	ttl := title.Render("Efficiency")
	if m.effProc != "" {
		ttl += "  " + bold.Render(m.effProc)
	}
	if n := m.failNote(effTab, "The cache keeps Nextflow traces and sacct usage; --db sets where it is."); n != "" {
		return ttl, n
	}
	cols := m.columns(effTab)
	sel := m.cursor()
	n := m.rowCount()
	start, end := window(m.top[effTab], sel, n, rows)
	lines := []string{headings(cols, m.curCol(effTab))}
	if m.effProc == "" {
		ps := m.memo(effTab).rows.([]procStat)
		ttl += "  " + countText(len(ps), "process", "processes") + dim.Render(fmt.Sprintf(" · %d tasks · → is the suggested request · sort: %s",
			len(m.effTasks()), effSorts[m.sorts[effTab]%len(effSorts)].name))
		for i := start; i < end; i++ {
			v := effVals(ps[i])
			if i == sel {
				lines = append(lines, selSty.Render(padR(cells(cols, v), width)))
				continue
			}
			p := ps[i]
			if p.suggestMem > 0 && p.reqMem > 0 && p.suggestMem < p.reqMem {
				v["→ MEM"] = colored("ok", v["→ MEM"])
			} else if p.suggestMem > p.reqMem && p.reqMem > 0 {
				v["→ MEM"] = colored("bad", v["→ MEM"])
			}
			if p.suggestCPUs > 0 && p.reqCPUs > 0 && p.suggestCPUs < p.reqCPUs {
				v["→ CPUS"] = colored("ok", v["→ CPUS"])
			}
			lines = append(lines, cells(cols, v))
		}
	} else {
		ts := m.memo(effTab).rows.([]cache.Task)
		ttl += "  " + countText(len(ts), "task", "tasks") + dim.Render(" · esc back")
		for i := start; i < end; i++ {
			v := effTaskVals(ts[i])
			if i == sel {
				lines = append(lines, selSty.Render(padR(cells(cols, v), width)))
				continue
			}
			if ts[i].Status != "" && ts[i].Status != "COMPLETED" && ts[i].Status != "CACHED" {
				v["STATUS"] = colored("bad", v["STATUS"])
			}
			lines = append(lines, cells(cols, v))
		}
	}
	ttl += scrollNote(start, end, n)
	if n == 0 {
		note := "nothing in the cache yet: press i to import a Nextflow run (its trace.txt, launch dir or work dir), or h for History's jobs"
		if m.query != "" {
			note = "nothing matches (esc clears the filter)"
		} else if m.feeds[effTab].at.IsZero() {
			note = "loading…"
		}
		lines = append(lines, dim.Render(note))
	}
	return ttl, strings.Join(lines, "\n")
}
