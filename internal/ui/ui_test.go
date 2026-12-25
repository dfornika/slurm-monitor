package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dfornika/slurm-monitor/internal/cache"
	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// press is the key press for a key name as Bubble Tea writes it.
func press(k string) tea.KeyPressMsg {
	switch k {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	}
	r := []rune(k)[0]
	return tea.KeyPressMsg{Code: r, Text: k}
}

// loaded is a model with the demo data loaded, as after its first polls.
func loaded(t *testing.T) Model {
	t.Helper()
	m := New(Options{Runner: slurm.Demo(), Me: slurm.DemoUser})
	m.width, m.height, m.sized = 120, 30, true
	for _, tb := range []tab{queueTab, nodesTab, historyTab, priorityTab} {
		msg := m.fetch(tb)()
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m
}

func send(m Model, keys ...string) Model {
	for _, k := range keys {
		next, _ := m.Update(press(k))
		m = next.(Model)
	}
	return m
}

func screen(m Model) string { return ansi.Strip(m.render()) }

func TestMyJobsAndUserPicker(t *testing.T) {
	m := loaded(t)
	all := len(m.shownJobs())
	m = send(m, "m")
	if m.queueWho != "alice" || len(m.shownJobs()) >= all {
		t.Fatalf("m: who %q, %d of %d jobs", m.queueWho, len(m.shownJobs()), all)
	}
	for _, j := range m.shownJobs() {
		if j.User != "alice" {
			t.Errorf("job of %s shown", j.User)
		}
	}
	m = send(m, "m")
	if m.queueWho != "" {
		t.Errorf("m again: who %q", m.queueWho)
	}
	// the picker lists users by job count; the first after "all users" is
	// the one with most jobs (carol in the demo)
	m = send(m, "u", "down", "enter")
	if m.queueWho != "carol" {
		t.Errorf("picked %q", m.queueWho)
	}
	if !strings.Contains(screen(m), "Queue  carol") {
		t.Errorf("title:\n%s", screen(m))
	}
	m = send(m, "esc")
	if m.queueWho != "" {
		t.Errorf("esc: who %q", m.queueWho)
	}
}

func TestFilterAndSort(t *testing.T) {
	m := loaded(t)
	m = send(m, "/", "k", "r", "a", "k", "enter")
	if m.query != "krak" || m.searching {
		t.Fatalf("query %q, searching %v", m.query, m.searching)
	}
	for _, j := range m.shownJobs() {
		if !strings.Contains(j.Name, "kraken") {
			t.Errorf("%s (%s) shown for krak", j.ID, j.Name)
		}
	}
	m = send(m, "esc", "s")
	if jobSorts[m.sorts[queueTab]].name != "job id" {
		t.Errorf("sort %q", jobSorts[m.sorts[queueTab]].name)
	}
	js := m.shownJobs()
	for i := 1; i < len(js); i++ {
		if jobNum(js[i-1]) > jobNum(js[i]) {
			t.Errorf("not by job id: %s before %s", js[i-1].ID, js[i].ID)
		}
	}
}

func TestSelectionFollowsTheJob(t *testing.T) {
	m := loaded(t)
	m = send(m, "down", "down")
	id := m.selKey[queueTab]
	m = send(m, "s", "s") // by user: the job moves
	if got := m.keyAt(m.cursor()); got != id {
		t.Errorf("selection moved from %s to %s", id, got)
	}
}

func TestOnlyTheShownTabPolls(t *testing.T) {
	m := New(Options{Runner: slurm.Demo()})
	m.now = time.Now()
	if m.poll() == nil || !m.feeds[queueTab].busy {
		t.Fatal("the queue should poll first")
	}
	if m.poll() != nil {
		t.Error("polled again while busy")
	}
	if m.feeds[nodesTab].busy {
		t.Error("the nodes tab polled while hidden")
	}
	next, cmd := m.Update(press("tab"))
	m = next.(Model)
	if m.tab != nodesTab || cmd == nil || !m.feeds[nodesTab].busy {
		t.Errorf("switching to nodes: tab %d, cmd %v", m.tab, cmd != nil)
	}
}

func TestBackoff(t *testing.T) {
	m := New(Options{Runner: slurm.Demo()})
	m.now = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	fail := errors.New("squeue: Socket timed out on send/recv operation")
	var waits []time.Duration
	for range 6 {
		m.feeds[queueTab].busy = true
		m.done(queueTab, fail)
		waits = append(waits, m.feeds[queueTab].next.Sub(m.now))
	}
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 5 * time.Minute, 5 * time.Minute}
	for i := range want {
		if waits[i] != want[i] {
			t.Errorf("waits %v, want %v", waits, want)
			break
		}
	}
	if !strings.Contains(screen(m), "Socket timed out") || !strings.Contains(screen(m), "retrying in 5m") {
		t.Errorf("status bar:\n%s", screen(m))
	}
	// a parse problem is a warning: the data is used
	if !m.done(queueTab, &slurm.ParseError{Cmd: "squeue", Bad: 2}) || m.feeds[queueTab].err != "" || m.feeds[queueTab].next.Sub(m.now) != 15*time.Second {
		t.Errorf("after a partly read run: %+v", m.feeds[queueTab])
	}
}

type failing struct{}

func (failing) Run(context.Context, slurm.Cmd) ([]byte, error) {
	return nil, errors.New("squeue: command not found")
}

func TestErrorBeforeData(t *testing.T) {
	m := New(Options{Runner: failing{}})
	m.width, m.height, m.sized = 100, 20, true
	next, _ := m.Update(m.fetch(queueTab)())
	s := screen(next.(Model))
	if !strings.Contains(s, "no data yet") || !strings.Contains(s, "command not found") {
		t.Errorf("screen:\n%s", s)
	}
}

func TestSteadyLayout(t *testing.T) {
	m := loaded(t)
	for _, keys := range [][]string{{}, {"tab"}, {"3"}, {"4"}, {"enter"}, {"?"}, {"u"}, {"3", "u"}, {"/", "x", "y", "z"}} {
		s := screen(send(m, keys...))
		lines := strings.Split(s, "\n")
		if len(lines) != m.height {
			t.Errorf("%v: %d lines, want %d", keys, len(lines), m.height)
		}
		for i, l := range lines {
			if w := ansi.StringWidth(l); w > m.width {
				t.Errorf("%v: line %d is %d wide", keys, i, w)
			}
		}
	}
}

func TestShort(t *testing.T) {
	for d, want := range map[time.Duration]string{
		15 * time.Second: "15s", 30 * time.Second: "30s", time.Minute: "1m",
		150 * time.Second: "2m30s", 5 * time.Minute: "5m", 65 * time.Minute: "1h5m",
	} {
		if got := short(d); got != want {
			t.Errorf("short(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestNatural(t *testing.T) {
	if natural("node2", "node10") >= 0 || natural("node10", "node2") <= 0 || natural("bm01", "node01") >= 0 {
		t.Error("natural order")
	}
}

func TestLayoutColumns(t *testing.T) {
	cols := layoutColumns(queueColumns, 80, nil)
	need := len(cols) - 1
	names := []string{}
	for _, c := range cols {
		need += c.w
		names = append(names, c.name)
	}
	if need != 80 {
		t.Errorf("columns take %d of 80: %v", need, names)
	}
	if strings.Contains(strings.Join(names, ","), "MEM") {
		t.Errorf("MEM kept at 80 columns: %v", names)
	}
}

func TestJobDetailAndLog(t *testing.T) {
	m := loaded(t)
	m = send(m, "m") // alice's jobs: the first is 48107, which has a demo log
	id := m.keyAt(m.cursor())
	next, cmd := m.Update(press("enter"))
	m = next.(Model)
	if !m.detail.open || m.detail.id != id || cmd == nil {
		t.Fatalf("enter: %+v", m.detail)
	}
	next, _ = m.Update(m.fetchJob(id)())
	m = next.(Model)
	s := screen(m)
	if !m.split() || !strings.Contains(s, "Job "+id) || !strings.Contains(s, "JobState") || !strings.Contains(s, "JOBID") || strings.Contains(s, "  JobName ") {
		t.Fatalf("the panel, under the queue:\n%s", s)
	}
	m = send(m, "z") // the whole pane
	s = screen(m)
	if !m.full() || !strings.Contains(s, "StdOut") || !strings.Contains(s, "WorkDir") || strings.Contains(s, "JOBID") {
		t.Fatalf("maximised:\n%s", s)
	}
	m = send(m, "l")
	next, _ = m.Update(m.fetchLog()())
	m = next.(Model)
	if s := screen(m); !strings.Contains(s, "slurm-48107.out") || !strings.Contains(s, "sample_") || m.detail.sub != subOut {
		t.Errorf("stdout:\n%s", s)
	}
	m = send(m, "e")
	next, _ = m.Update(m.fetchLog()())
	m = next.(Model)
	if s := screen(m); !strings.Contains(s, "low coverage") {
		t.Errorf("stderr:\n%s", s)
	}
	m = send(m, "esc")
	next, cmd = m.Update(press("esc"))
	if m = next.(Model); m.detail.open || cmd != nil {
		t.Error("esc twice should close the details, and fetch nothing")
	}
}

func TestDetailOfAJobWithNoLog(t *testing.T) {
	m := loaded(t)
	m, _ = mustUpdate(m.openDetail("48101")) // carol's: no demo log
	next, _ := m.Update(m.fetchJob("48101")())
	m = send(next.(Model), "l")
	next, _ = m.Update(m.fetchLog()())
	if s := screen(next.(Model)); !strings.Contains(s, "can't show it: not found here") {
		t.Errorf("screen:\n%s", s)
	}
}

func mustUpdate(tm tea.Model, cmd tea.Cmd) (Model, tea.Cmd) { return tm.(Model), cmd }

func TestHistory(t *testing.T) {
	m := loaded(t)
	m = send(m, "3")
	if m.tab != historyTab || m.histWho != "alice" {
		t.Fatalf("tab %d, who %q", m.tab, m.histWho)
	}
	for _, j := range m.shownHist() {
		if j.User != "alice" || !j.Finished() {
			t.Errorf("shown: %s of %s, %s", j.ID, j.User, j.State)
		}
	}
	gen := m.histGen
	next, _ := m.Update(press("+"))
	m = next.(Model)
	if m.histHours != 72 || m.histGen == gen {
		t.Errorf("+: %d hours, gen %d→%d", m.histHours, gen, m.histGen)
	}
	// an answer for the old window is dropped, and the new one fetched
	next, cmd := m.Update(histMsg{gen: gen})
	if next.(Model).feeds[historyTab].busy != true || cmd == nil {
		t.Error("the stale answer should start a new fetch")
	}
	m = send(m, "m")
	if m.histWho != "" {
		t.Errorf("m: who %q", m.histWho)
	}
	if !strings.Contains(screen(m), "all users · last 3 days") {
		t.Errorf("title:\n%s", screen(m))
	}
}

type failSacct struct{ slurm.FakeRunner }

func (f failSacct) Run(ctx context.Context, c slurm.Cmd) ([]byte, error) {
	if c.Name == "sacct" || c.Name == "sprio" {
		return nil, errors.New(c.Name + ": Slurm accounting storage is disabled")
	}
	return f.FakeRunner.Run(ctx, c)
}

func TestHistoryWithoutAccounting(t *testing.T) {
	m := New(Options{Runner: failSacct{slurm.Demo()}, Me: "alice"})
	m.width, m.height, m.sized = 120, 20, true
	m.tab = historyTab
	next, _ := m.Update(m.fetch(historyTab)())
	m = next.(Model)
	s := screen(m)
	if !strings.Contains(s, "accounting storage is disabled") || !strings.Contains(s, "slurmdbd") {
		t.Errorf("screen:\n%s", s)
	}
	if m.feeds[historyTab].next != never {
		t.Error("History should not retry by itself")
	}
}

func TestPriority(t *testing.T) {
	m := send(loaded(t), "4")
	ps := m.shownPrios()
	if len(ps) != 15 {
		t.Fatalf("%d rows", len(ps))
	}
	for i := 1; i < len(ps); i++ {
		if ps[i-1].Priority < ps[i].Priority {
			t.Errorf("not by priority: %v before %v", ps[i-1].Priority, ps[i].Priority)
		}
	}
	if s := screen(m); !strings.Contains(s, "48200_[5-48") || !strings.Contains(s, "kraken2_db") {
		t.Errorf("the queue's id and name should show:\n%s", s)
	}
}

func TestNoFrameBeforeTheSize(t *testing.T) {
	m := New(Options{Runner: slurm.Demo()})
	if c := m.View().Content; c != "" {
		t.Errorf("drew %d bytes before knowing the size", len(c))
	}
}

func TestMidTrunc(t *testing.T) {
	name := "nf-THRESHOLD_READ_QC_AND_DEHOSTING_DEHOST(BC26-S0412)"
	got := midTrunc(name, 30)
	if ansi.StringWidth(got) != 30 || !strings.HasPrefix(got, "nf-THRESHOLD") || !strings.HasSuffix(got, "(BC26-S0412)") {
		t.Errorf("midTrunc = %q", got)
	}
	if midTrunc("short", 30) != "short" {
		t.Error("a short name changed")
	}
}

// width is a column's width as laid out now.
func width(m Model, name string) int {
	for _, c := range m.columns(m.tab) {
		if c.name == name {
			return c.w
		}
	}
	return -1
}

func TestResizeKeepsTheTableWidth(t *testing.T) {
	m := loaded(t)
	name := width(m, "NAME")
	m = send(m, ">", ">") // the cursor starts on NAME
	if got := width(m, "NAME"); got != name+4 {
		t.Errorf("NAME %d → %d, want +4", name, got)
	}
	if n := need(m.columns(queueTab)); n != m.tableWidth() {
		t.Errorf("the table takes %d of %d", n, m.tableWidth())
	}
	m = send(m, "]", "<") // STATE, narrower: the room goes to the last column
	if width(m, "STATE") != 8 || need(m.columns(queueTab)) != m.tableWidth() {
		t.Errorf("STATE %d, table %d", width(m, "STATE"), need(m.columns(queueTab)))
	}
	m = send(m, "esc")
	if m.colMode || m.colW[queueTab] == nil {
		t.Error("esc should hide the column cursor and keep the widths")
	}
}

func TestDragStateRightWidensName(t *testing.T) {
	m := loaded(t)
	cols := m.columns(queueTab)
	x := tableX
	for _, c := range cols {
		if c.name == "STATE" {
			break
		}
		x += c.w + 1
	}
	name := width(m, "NAME")
	next, _ := m.Update(tea.MouseClickMsg{X: x + 2, Y: headingY, Button: tea.MouseLeft})
	next, _ = next.(Model).Update(tea.MouseMotionMsg{X: x + 12, Y: headingY, Button: tea.MouseLeft})
	next, _ = next.(Model).Update(tea.MouseReleaseMsg{X: x + 12, Y: headingY, Button: tea.MouseLeft})
	m = next.(Model)
	if got := width(m, "NAME"); got != name+10 {
		t.Errorf("NAME %d → %d, want +10", name, got)
	}
	if n := need(m.columns(queueTab)); n != m.tableWidth() {
		t.Errorf("the table takes %d of %d", n, m.tableWidth())
	}
	// and back left, past where it started: narrower
	next, _ = m.Update(tea.MouseClickMsg{X: x + 12, Y: headingY, Button: tea.MouseLeft})
	next, _ = next.(Model).Update(tea.MouseMotionMsg{X: x + 7, Y: headingY, Button: tea.MouseLeft})
	if got := width(next.(Model), "NAME"); got != name+5 {
		t.Errorf("NAME back to %d, want %d", got, name+5)
	}
}

func TestAutoFit(t *testing.T) {
	m := loaded(t)
	m.width = 200
	m = send(m, "=")
	if !m.fit[queueTab] {
		t.Fatal("= should fit the columns")
	}
	// the longest demo job name fits whole at 200 columns
	longest := 0
	for _, j := range m.shownJobs() {
		longest = max(longest, len(j.Name))
	}
	if w := width(m, "NAME"); w < longest {
		t.Errorf("NAME %d, the longest name %d", w, longest)
	}
	if n := need(m.columns(queueTab)); n != m.tableWidth() {
		t.Errorf("the table takes %d of %d", n, m.tableWidth())
	}
	m = send(m, "=")
	if m.fit[queueTab] || m.colW[queueTab] != nil {
		t.Error("= again should go back to the usual widths")
	}
}

func TestMouseIsOptional(t *testing.T) {
	m := New(Options{Runner: slurm.Demo(), Mouse: true})
	m.sized = true
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Error("mouse on: no cell motion")
	}
	m = send(m, "M")
	if m.View().MouseMode != tea.MouseModeNone {
		t.Error("M should give the mouse back to the terminal")
	}
}

func TestClickATab(t *testing.T) {
	m := loaded(t)
	for want := range nTabs {
		x := len(appName) + 2
		for t := range want {
			x += len(tabLabel(t)) + 1
		}
		next, _ := m.Update(tea.MouseClickMsg{X: x + 2, Y: 0, Button: tea.MouseLeft})
		if got := next.(Model).tab; got != want {
			t.Errorf("a click at %d opened tab %d, want %d", x+2, got, want)
		}
	}
	if tabAt(1) != -1 {
		t.Error("the name is not a tab")
	}
}

func TestHistoryCells(t *testing.T) {
	if reqMem("16Gn") != "16G/node" || reqMem("500Mc") != "500M/cpu" || reqMem("4G") != "4G" {
		t.Errorf("reqMem: %q %q %q", reqMem("16Gn"), reqMem("500Mc"), reqMem("4G"))
	}
	j := slurm.HistJob{Elapsed: 86 * time.Second, MaxRSS: -1}
	if v := histVals(j); v["CPU TIME"] != "-" || v["MAXRSS"] != "" || v["ELAPSED"] != "00:01:26" {
		t.Errorf("no usage: %v", v)
	}
	if !noUsage([]slurm.HistJob{j}) || noUsage([]slurm.HistJob{{TotalCPU: time.Second, MaxRSS: -1}}) {
		t.Error("noUsage")
	}
}

// withCache is the demo model with its made-up Nextflow run in a cache.
func withCache(t *testing.T) Model {
	t.Helper()
	db := t.TempDir() + "/cache.db"
	if _, err := Import(db, slurm.DemoFiles(), slurm.DemoRun); err != nil {
		t.Fatal(err)
	}
	m := New(Options{Runner: slurm.Demo(), Me: slurm.DemoUser, Cache: db, Files: slurm.DemoFiles(), EffDays: -1})
	m.width, m.height, m.sized = 150, 30, true
	next, _ := m.Update(press("5"))
	m = next.(Model)
	next, _ = m.Update(m.loadEff()())
	return next.(Model)
}

func TestEfficiency(t *testing.T) {
	m := withCache(t)
	ps := m.memo(effTab).rows.([]procStat)
	if len(ps) != 5 {
		t.Fatalf("%d processes", len(ps))
	}
	var minimap procStat
	for _, p := range ps {
		if p.process == "QC_MINIMAP2_ALIGN" {
			minimap = p
		}
	}
	// 12 tasks asking for 12 CPUs and 72G, peaking near 14G
	if minimap.runs != 12 || minimap.reqCPUs != 12 || minimap.reqMem != 72<<30 ||
		minimap.suggestMem < minimap.peakMax || minimap.suggestMem >= minimap.reqMem || minimap.suggestCPUs >= 12 {
		t.Errorf("minimap2: %+v", minimap)
	}
	m = send(m, "enter")
	if m.effProc == "" || m.rowCount() == 0 {
		t.Fatalf("enter: %q, %d rows", m.effProc, m.rowCount())
	}
	m = send(m, "esc")
	if m.effProc != "" {
		t.Error("esc should go back to the processes")
	}
}

func TestImportPromptTakesQ(t *testing.T) {
	m := withCache(t)
	m = send(m, "i")
	if m.importText != slurm.DemoRun {
		t.Errorf("the prompt should start from the path imported last: %q", m.importText)
	}
	next0, _ := m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = send(next0.(Model), "q", "c")
	if !m.importing || m.importText != "qc" {
		t.Fatalf("typing: %v %q", m.importing, m.importText)
	}
	next, cmd := m.Update(press("enter"))
	if cmd == nil || !next.(Model).effBusy {
		t.Fatal("enter should start the import")
	}
	if msg := cmd().(importMsg); msg.err == nil {
		t.Errorf("importing qc (not there): %+v", msg)
	}
	_, cmd = next.(Model).Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil || cmd() != tea.Quit() {
		t.Error("ctrl+c should quit")
	}
}

func TestStats(t *testing.T) {
	var ts []cache.Task
	for i := 0; i < 10; i++ {
		ts = append(ts, cache.Task{Source: "nextflow", ReqCPUs: 8, ReqMem: 32 << 30, CPUPct: float64(200 + 10*i),
			PeakRSS: int64(4+i/2) << 30, Realtime: time.Minute})
	}
	p := stats("P", ts)
	if p.reqCPUs != 8 || p.suggestCPUs != 3 || p.peakMax != 8<<30 || p.suggestMem != 10<<30 || p.cpuEff < 0.25 || p.cpuEff > 0.32 {
		t.Errorf("%+v", p)
	}
	none := stats("Q", []cache.Task{{Source: "sacct", ReqCPUs: -1, ReqMem: -1, CPUPct: -1, PeakRSS: -1, Realtime: -1}})
	if none.suggestCPUs != -1 || none.suggestMem != -1 || effVals(none)["→ MEM"] != "" {
		t.Errorf("unknown: %+v", none)
	}
}

func TestNoUsageHidesColumns(t *testing.T) {
	m := loaded(t)
	m.tab, m.width = historyTab, 187
	next, _ := m.Update(configMsg(slurm.ParseConfig([]byte("JobAcctGatherType = jobacct_gather/none\n"))))
	m = next.(Model)
	for _, c := range m.columns(historyTab) {
		if c.name == "CPU TIME" || c.name == "MAXRSS" {
			t.Errorf("%s shown", c.name)
		}
	}
	if !strings.Contains(screen(m), "not recorded here (jobacct_gather/none)") {
		t.Errorf("no reason given:\n%s", screen(m))
	}
}
