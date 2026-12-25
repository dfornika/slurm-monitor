// Package ui is the Bubble Tea model of slurm-monitor: a tab bar, the
// visible tab's table in a pane of steady size, and a status bar.
package ui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/dfornika/slurm-monitor/internal/cache"
	"github.com/dfornika/slurm-monitor/internal/collect"
	"github.com/dfornika/slurm-monitor/internal/slurm"
)

type tab int

const (
	queueTab tab = iota
	nodesTab
	historyTab
	priorityTab
	effTab
	nTabs
)

var tabNames = [nTabs]string{"Queue", "Nodes", "History", "Priority", "Efficiency"}

// tabCmds name each tab's command in the status bar.
var tabCmds = [nTabs]string{"squeue", "sinfo", "sacct", "sprio", "cache"}

// How often each tab's command runs while the tab is shown (0: only when
// the tab is opened or r is pressed), and the longest wait after errors.
var (
	pollEvery  = [nTabs]time.Duration{15 * time.Second, 30 * time.Second, 0, 5 * time.Minute, 0} // the defaults
	maxBackoff = 5 * time.Minute
)

// History's time windows, in hours (+ and - step through them).
var histWindows = []int{24, 72, 7 * 24, 30 * 24}

// never is a time no poll is due by.
var never = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// feed is the polling state of one tab's command.
type feed struct {
	next  time.Time // when to run it next
	busy  bool      // running now
	fails int       // errors in a row
	err   string    // the last error, until a run succeeds
	warn  string    // lines that could not be read in the last good run
	at    time.Time // the last good run
}

// Options configure New.
type Options struct {
	Runner  slurm.Runner
	Me      string // the user whose jobs "my jobs" shows
	Mode    string // shown in the status bar ("demo", "fixtures"), or ""
	Mouse   bool   // capture the mouse (dragging column headers, the wheel)
	Cache   string // the cache file (Efficiency)
	EffDays int    // Efficiency's window in days: 0 for 30, -1 for all time
	From    string // a directory of collect's snapshots to show, instead of running Slurm's commands
	Files   fs.FS  // where imports read paths from: the file system, as this user

	Nextflow  string // "auto" (or ""): Nextflow extras for jobs whose work dir has .command.run; "on", "off"
	ViewMaxMB int    // how much of a file's end the viewer reads, in MB (0: 4)
	JobFiles  fs.FS  // where jobs' files are read (rooted at /); nil: the file system, or a FakeRunner's files

	// How often Queue, Nodes and Priority, and an open job's details, are
	// polled while shown; zero for the usual.
	QueueEvery, NodesEvery, PriorityEvery, JobEvery time.Duration

	Theme      string     // "dark" or "light", or "" (or "auto") for the terminal's background
	LoadMeter  bool       // Nodes: LOAD as a meter of load per CPU
	LoadLevels [3]float64 // where the meter turns yellow, orange, red; zero for 0.7, 0.9, 1.0
}

// What the cluster records of jobs' usage (JobAcctGatherType).
const (
	usageUnknown = iota
	usageRecorded
	usageNone
)

// Model is the monitor's state. Create it with New.
type Model struct {
	runner slurm.Runner
	me     string
	mode   string

	tab     tab
	version string
	jobs    []slurm.Job
	nodes   []slurm.Node
	hist    []slurm.HistJob
	prios   []slurm.Prio
	feeds   [nTabs]feed

	queueWho  string // Queue: "" all users, else one user's jobs
	histWho   string // History: likewise; starts as me
	histHours int    // History: the window, in hours
	histGen   int    // History: bumped when the user or window changes
	query     string // filter text, per the shown tab
	searching bool   // typing the filter
	sorts     [nTabs]int
	selKey    [nTabs]string
	selIdx    [nTabs]int
	top       [nTabs]int
	picking   bool // the user picker (u) is shown
	pick      int
	help      bool
	detail    detailState // Queue: the job detail pane (enter)
	detailMax bool        // the details take the whole pane (z), not a panel

	colW    [nTabs]map[string]int // column widths the user set, by name
	fit     [nTabs]bool           // the widths are auto-fitted (=)
	colMode bool                  // the column cursor is shown ([ ] < >)
	colCur  [nTabs]int            // its column, among those shown
	mouse   bool                  // the mouse is captured, for dragging headers

	every       [nTabs]time.Duration
	jobFiles    fs.FS  // jobs' files (output, work dirs), rooted at /
	realFiles   bool   // jobFiles is this machine's file system ($PAGER can open them)
	nextflow    string // "auto", "on" or "off"
	viewMax     int64
	viewer      viewerState
	note        string                   // a passing word in the status bar (until the next key)
	from        string                   // showing collect's snapshots in this directory
	snapTaken   [nTabs]time.Time         // with from: when the shown snapshot was taken
	snapEntry   [nTabs]collect.FileEntry // each tab's poll interval (0: on demand)
	detailEvery time.Duration
	theme       string // "dark", "light" or "" (follow the terminal)
	loadMeter   bool
	loadLevels  [3]float64
	drag        dragState

	memos *[nTabs]rowMemo // each tab's filtered, sorted rows (shared by copies)

	usage      int    // usageUnknown, usageRecorded, usageNone
	acctType   string // JobAcctGatherType, as scontrol shows it
	cachePath  string
	files      fs.FS
	eff        []cache.Task
	effProc    string // Efficiency: the process whose tasks are shown, or ""
	importing  bool   // typing a path to import
	importText string
	importPick int            // which of sources the prompt shows (-1: none)
	importHint []string       // Tab's matches, when it could not choose
	sources    []cache.Source // the paths imported, the latest first
	runs       []cache.Run    // the Nextflow runs imported, the latest first
	effDays    int            // Efficiency: the window, in days (0: all time)
	effScope   effScope       // Efficiency: one run, a pipeline's runs, or all
	runsOpen   bool           // Efficiency: the runs list (R)
	runsCur    int
	effNote    string // what the last import did
	effBusy    bool   // an import is running

	sized         bool // the terminal's size is known
	width, height int
	now           time.Time
	light, plain  bool
}

// New is the monitor reading through o.Runner.
func New(o Options) Model {
	m := Model{runner: o.Runner, me: o.Me, mode: o.Mode, now: time.Now(), width: 100, height: 30,
		histWho: o.Me, histHours: histWindows[0], mouse: o.Mouse, memos: new([nTabs]rowMemo),
		every: pollEvery, detailEvery: detailEvery, loadMeter: o.LoadMeter, loadLevels: defaultLoadLevels,
		cachePath: o.Cache, files: o.Files}
	for t, d := range map[tab]time.Duration{queueTab: o.QueueEvery, nodesTab: o.NodesEvery, priorityTab: o.PriorityEvery} {
		if d > 0 {
			m.every[t] = d
		}
	}
	if o.JobEvery > 0 {
		m.detailEvery = o.JobEvery
	}
	m.nextflow, m.viewMax = "auto", int64(defaultViewMax)
	if o.Nextflow == "on" || o.Nextflow == "off" {
		m.nextflow = o.Nextflow
	}
	if o.ViewMaxMB > 0 {
		m.viewMax = int64(o.ViewMaxMB) << 20
	}
	switch fr, fake := o.Runner.(slurm.FakeRunner); {
	case o.JobFiles != nil:
		m.jobFiles = o.JobFiles
	case fake:
		m.jobFiles = fr.FS
	default:
		m.jobFiles, m.realFiles = os.DirFS("/"), true
	}
	m.effDays = defaultEffDays
	if o.EffDays > 0 {
		m.effDays = o.EffDays
	} else if o.EffDays < 0 {
		m.effDays = 0
	}
	if o.From != "" {
		m.from = o.From
		for t := range fromKinds {
			m.every[t] = fromEvery
		}
	}
	if o.LoadLevels != [3]float64{} {
		m.loadLevels = o.LoadLevels
	}
	if o.Theme == "dark" || o.Theme == "light" {
		m.theme, m.light = o.Theme, o.Theme == "light"
		applyTheme(!m.light, true)
	}
	return m
}

type (
	tickMsg    time.Time
	versionMsg string
	configMsg  slurm.Config
	queueMsg   struct {
		jobs []slurm.Job
		err  error
	}
	nodesMsg struct {
		nodes []slurm.Node
		err   error
	}
	histMsg struct {
		jobs []slurm.HistJob
		err  error
		gen  int
	}
	prioMsg struct {
		prios []slurm.Prio
		err   error
	}
)

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m Model) fetchVersion() tea.Cmd {
	r := m.runner
	return func() tea.Msg {
		b, err := r.Run(context.Background(), slurm.VersionCmd)
		if err != nil {
			return versionMsg("")
		}
		return versionMsg(slurm.ParseVersion(b))
	}
}

func (m Model) fetchConfig() tea.Cmd {
	r := m.runner
	return func() tea.Msg {
		b, err := r.Run(context.Background(), slurm.ConfigCmd)
		if err != nil {
			return configMsg(nil)
		}
		return configMsg(slurm.ParseConfig(b))
	}
}

func (m Model) fetch(t tab) tea.Cmd {
	if _, ok := fromKinds[t]; ok && m.from != "" {
		return m.fetchFrom(t)
	}
	r := m.runner
	ctx := context.Background()
	switch t {
	case queueTab:
		return func() tea.Msg {
			b, err := r.Run(ctx, slurm.QueueCmd)
			if err != nil {
				return queueMsg{err: err}
			}
			jobs, err := slurm.ParseQueue(b)
			return queueMsg{jobs, err}
		}
	case nodesTab:
		return func() tea.Msg {
			b, err := r.Run(ctx, slurm.NodesCmd)
			if err != nil {
				return nodesMsg{err: err}
			}
			nodes, err := slurm.ParseNodes(b)
			return nodesMsg{nodes, err}
		}
	case historyTab:
		c, gen := slurm.HistoryCmd(m.histWho, m.histHours), m.histGen
		return func() tea.Msg {
			b, err := r.Run(ctx, c)
			if err != nil {
				return histMsg{err: err, gen: gen}
			}
			jobs, err := slurm.ParseHistory(b)
			return histMsg{jobs, err, gen}
		}
	case effTab:
		return m.loadEff()
	case priorityTab:
		return func() tea.Msg {
			b, err := r.Run(ctx, slurm.PriorityCmd)
			if err != nil {
				return prioMsg{err: err}
			}
			prios, err := slurm.ParsePriority(b)
			return prioMsg{prios, err}
		}
	}
	return nil
}

// poll runs the shown tab's command if it is due and not running already.
// Only the shown tab is polled. The job detail pane polls on its own (and
// as a panel, beside the queue).
func (m *Model) poll() tea.Cmd {
	if m.full() {
		return m.pollDetail()
	}
	var detail tea.Cmd
	if m.split() {
		detail = m.pollDetail()
	}
	f := &m.feeds[m.tab]
	if f.busy || m.now.Before(f.next) {
		return detail
	}
	f.busy = true
	return tea.Batch(m.fetch(m.tab), detail)
}

// refetch makes t's command due now.
func (m *Model) refetch(t tab) {
	m.feeds[t].next = m.now
	if t == historyTab {
		m.histGen++
	}
}

// done records how a run of t's command ended and when to run it next:
// after the tab's interval, or after a backoff that doubles with each error
// in a row (up to maxBackoff). A tab with no interval runs again only when
// asked. It reports whether the data can be used.
func (m *Model) done(t tab, err error) bool {
	f := &m.feeds[t]
	f.busy = false
	var pe *slurm.ParseError
	if err != nil && !errors.As(err, &pe) {
		f.fails++
		f.err = err.Error()
		f.next = never
		if m.every[t] > 0 {
			f.next = m.now.Add(backoff(m.every[t], f.fails))
		}
		return false
	}
	f.fails, f.err, f.warn = 0, "", ""
	if pe != nil {
		f.warn = pe.Error()
	}
	f.at = m.now
	f.next = never
	if m.every[t] > 0 {
		f.next = m.now.Add(m.every[t])
	}
	return true
}

func backoff(every time.Duration, fails int) time.Duration {
	d := every
	for i := 0; i < fails && d < maxBackoff; i++ {
		d *= 2
	}
	return min(d, maxBackoff)
}

// Init asks for the Slurm version, the first tab's data, the clock and the
// terminal's background.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.fetchVersion(), m.fetchConfig(), tick(), tea.RequestBackgroundColor, func() tea.Msg { return tickMsg(time.Now()) })
}

// Update handles keys, the clock and command results.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	nm := next.(Model)
	if c := nm.follow(); c != nil {
		cmd = tea.Batch(cmd, c)
	}
	// keep the table where it is, with the selection in view
	nm.top[nm.tab], _ = window(nm.top[nm.tab], nm.cursor(), nm.rowCount(), nm.tableRows())
	return nm, cmd
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		if m.theme == "" {
			m.light = !msg.IsDark()
		}
		applyTheme(!m.light, !m.plain)
	case tea.ColorProfileMsg:
		m.plain = !richProfile(msg.Profile)
		applyTheme(!m.light, !m.plain)
	case tea.WindowSizeMsg:
		m.width, m.height, m.sized = msg.Width, msg.Height, true
	case tickMsg:
		m.now = time.Time(msg)
		cmd := m.poll() // before m is returned: poll changes it
		return m, tea.Batch(tick(), cmd)
	case versionMsg:
		m.version = string(msg)
	case configMsg:
		m.gotConfig(msg)
	case effMsg:
		m.now = time.Now()
		if m.done(effTab, msg.err) {
			m.eff, m.sources, m.runs = msg.tasks, msg.sources, msg.runs
		}
	case importMsg:
		m.effBusy = false
		if msg.err != nil {
			m.effNote = "import failed: " + msg.err.Error()
			return m, nil
		}
		m.effNote = msg.note
		m.refetch(effTab)
		if m.tab == effTab {
			cmd := m.poll()
			return m, cmd
		}
	case queueMsg:
		m.now = time.Now()
		if m.done(queueTab, msg.err) {
			m.jobs = msg.jobs
		}
	case nodesMsg:
		m.now = time.Now()
		if m.done(nodesTab, msg.err) {
			m.nodes = msg.nodes
		}
	case histMsg:
		m.now = time.Now()
		if msg.gen != m.histGen { // asked for another user or window since
			m.feeds[historyTab].busy = false
			cmd := m.poll()
			return m, cmd
		}
		if m.done(historyTab, msg.err) {
			m.hist = msg.jobs
			return m, m.saveAcct(msg.jobs)
		} else {
			m.hist = nil // not the user's or window's any more
		}
	case prioMsg:
		m.now = time.Now()
		if m.done(priorityTab, msg.err) {
			m.prios = msg.prios
		}
	case fromMsg:
		m.now = time.Now()
		m.gotFrom(msg)
	case followMsg:
		m.now = time.Now()
		cmd := m.gotFollow(msg)
		return m, cmd
	case jobMsg:
		m.now = time.Now()
		m.gotJob(msg)
	case logMsg:
		m.gotLog(msg)
	case workMsg:
		m.now = time.Now()
		m.gotWork(msg)
	case viewMsg:
		m.now = time.Now()
		cmd := m.gotView(msg)
		return m, cmd
	case viewTickMsg:
		if v := m.viewer; v.open && v.follow && v.gen == msg.gen && !v.busy {
			cmd := m.readViewer()
			return m, cmd
		}
	case pagerMsg:
		if msg.err != nil {
			m.note = "$PAGER: " + msg.err.Error()
		}
	case tea.PasteMsg: // a bracketed paste: into the line being typed, if any
		switch {
		case m.importing:
			m.importText += pasted(msg.Content)
			m.importHint = nil
		case m.searching:
			m.query += pasted(msg.Content)
			m.selKey[m.tab], m.selIdx[m.tab] = "", 0
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.key(msg)
	case tea.MouseClickMsg:
		return m.mouseClick(msg.Mouse())
	case tea.MouseMotionMsg:
		m.mouseDrag(msg.Mouse())
	case tea.MouseReleaseMsg:
		m.mouseRelease()
	case tea.MouseWheelMsg:
		m.wheel(msg.Mouse())
	}
	return m, nil
}

func (m Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" {
		return m, tea.Quit
	}
	m.note = ""
	if m.viewer.open {
		return m.viewerKey(key, msg.Text)
	}
	if m.searching {
		switch key {
		case "enter":
			m.searching = false
		case "esc":
			m.searching, m.query = false, ""
		case "backspace":
			if r := []rune(m.query); len(r) > 0 {
				m.query = string(r[:len(r)-1])
			}
		default:
			if msg.Text != "" {
				m.query += msg.Text
			}
		}
		m.selKey[m.tab], m.selIdx[m.tab] = "", 0
		return m, nil
	}
	if m.picking {
		return m.pickerKey(key)
	}
	if m.help {
		if key == "q" {
			return m, tea.Quit
		}
		m.help = false
		return m, nil
	}
	if m.tab == queueTab && m.detail.open {
		if nm, cmd, ok := m.detailKey(key); ok {
			return nm, cmd
		}
	}
	if m.tab == effTab {
		if nm, cmd, ok := m.effKey(key, msg.Text); ok {
			return nm, cmd
		}
	}
	n := m.rowCount()
	i := m.cursor()
	switch key {
	case "q":
		return m, tea.Quit
	case "?":
		m.help = true
	case "tab", "shift+tab", "1", "2", "3", "4", "5":
		t := m.tab
		switch key {
		case "tab":
			t = (m.tab + 1) % nTabs
		case "shift+tab":
			t = (m.tab + nTabs - 1) % nTabs
		default:
			t = tab(key[0] - '1')
		}
		cmd := m.switchTab(t)
		return m, cmd
	case "r":
		m.refetch(m.tab)
		cmd := m.poll()
		return m, cmd
	case "/":
		m.searching = true
	case "esc":
		if m.colMode {
			m.colMode = false
			break
		}
		m.query = ""
		if m.tab == queueTab {
			m.setWho("")
		}
	case "[", "]":
		cols := m.columns(m.tab)
		if !m.colMode {
			m.colMode, m.colCur[m.tab] = true, flexIndex(cols)
		} else if key == "[" {
			m.colCur[m.tab] = max(0, m.curCol(m.tab)-1)
		} else {
			m.colCur[m.tab] = min(len(cols)-1, m.curCol(m.tab)+1)
		}
	case "<", ">":
		cols := m.columns(m.tab)
		if !m.colMode {
			m.colMode, m.colCur[m.tab] = true, flexIndex(cols)
		}
		d := 2
		if key == "<" {
			d = -2
		}
		m.resize(m.tab, cols[m.curCol(m.tab)].name, d)
	case "=":
		if m.fit[m.tab] {
			m.colW[m.tab], m.fit[m.tab] = nil, false
		} else {
			m.autoFit(m.tab)
		}
	case "M":
		m.mouse, m.drag = !m.mouse, dragState{}
	case "s":
		m.sorts[m.tab] = (m.sorts[m.tab] + 1) % m.sortCount()
	case "m":
		if m.me != "" && (m.tab == queueTab || m.tab == historyTab) {
			if m.who() == m.me {
				m.setWho("")
			} else {
				m.setWho(m.me)
			}
			cmd := m.poll()
			return m, cmd
		}
	case "u":
		if m.tab == queueTab || m.tab == historyTab {
			m = m.openPicker()
		}
	case "+", "-":
		if m.tab == historyTab && m.from != "" {
			break // the window is collect's
		}
		if m.tab == historyTab {
			k := 0
			for j, h := range histWindows {
				if h == m.histHours {
					k = j
				}
			}
			if key == "-" {
				k = max(0, k-1)
			} else {
				k = min(len(histWindows)-1, k+1)
			}
			if histWindows[k] != m.histHours {
				m.histHours = histWindows[k]
				m.refetch(historyTab)
			}
			cmd := m.poll()
			return m, cmd
		}
	case "enter", "d":
		if m.tab == queueTab && n > 0 {
			return m.openDetail(m.keyAt(i))
		}
	case "down", "j":
		m.selectRow(i + 1)
	case "up", "k":
		m.selectRow(i - 1)
	case "pgdown", "ctrl+d", "space":
		m.selectRow(i + m.tableRows())
	case "pgup", "ctrl+u":
		m.selectRow(i - m.tableRows())
	case "home", "g":
		m.selectRow(0)
	case "end", "G":
		m.selectRow(n - 1)
	}
	return m, nil
}

// switchTab shows tab t, and runs its command if it is due (History's
// each time it is opened).
func (m *Model) switchTab(t tab) tea.Cmd {
	m.tab, m.query = t, ""
	if t == historyTab || t == effTab { // refreshed each time it is opened
		m.refetch(t)
	}
	return m.poll()
}

func (m Model) sortCount() int {
	switch m.tab {
	case queueTab:
		return len(jobSorts)
	case nodesTab:
		return len(nodeSorts)
	case historyTab:
		return len(histSorts)
	}
	return len(prioSorts)
}

// rowCount, keyAt: the shown tab's rows after filtering and sorting.
func (m Model) rowCount() int { return len(m.memo(m.tab).keys) }

func (m Model) keyAt(i int) string {
	if ks := m.memo(m.tab).keys; i >= 0 && i < len(ks) {
		return ks[i]
	}
	return ""
}

// cursor is the selected row: the selected item where it is now, else the
// row at its last position.
func (m Model) cursor() int {
	r := m.memo(m.tab)
	n := len(r.keys)
	if n == 0 {
		return 0
	}
	if i, ok := r.index[m.selKey[m.tab]]; ok && m.selKey[m.tab] != "" {
		return i
	}
	return min(max(0, m.selIdx[m.tab]), n-1)
}

func (m *Model) selectRow(i int) {
	n := m.rowCount()
	if n == 0 {
		return
	}
	i = min(max(0, i), n-1)
	m.selKey[m.tab], m.selIdx[m.tab] = m.keyAt(i), i
}

// Layout: one line for the tab bar, the pane, two lines for the status bar
// and the keys.
const chromeH = 3

func (m Model) paneH() int { return max(3, m.height-chromeH) }

// tableRows is how many data rows the pane shows (less its borders and the
// column headings).
func (m Model) tableRows() int { return max(1, m.mainH()-3) }

// View renders the screen.
func (m Model) View() tea.View {
	content := ""
	if m.sized { // nothing until the terminal's size is known
		content = m.render()
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.WindowTitle = "slurm-monitor"
	if m.mouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	return v
}

func (m Model) render() string {
	w := m.width
	if w < 40 || m.height < 8 {
		return "slurm-monitor needs a terminal of at least 40×8"
	}
	inner := w - 4
	mainH := m.mainH()
	if m.viewer.open {
		mainH = m.paneH()
	}
	var ttl, body string
	switch {
	case m.viewer.open:
		ttl, body = m.viewerView(inner, m.paneH()-2)
	case m.help:
		ttl, body = title.Render("Keys"), helpText
	case m.picking:
		ttl, body = m.pickerView(m.paneH() - 2)
	case m.full():
		ttl, body = m.detailView(inner, m.paneH()-2)
	case m.tab == queueTab:
		ttl, body = m.queueView(inner, m.tableRows())
	case m.tab == nodesTab:
		ttl, body = m.nodesView(inner, m.tableRows())
	case m.tab == historyTab:
		ttl, body = m.historyView(inner, m.tableRows())
	case m.tab == effTab:
		ttl, body = m.effView(inner, m.tableRows())
	default:
		ttl, body = m.priorityView(inner, m.tableRows())
	}
	lines := []string{
		truncANSI(m.tabBar(), w),
		pane(ttl, body, w, mainH-2),
	}
	if m.split() && !m.viewer.open {
		dt, db := m.detailView(inner, m.panelH()-2)
		lines = append(lines, pane(dt, db, w, m.panelH()-2))
	}
	lines = append(lines, truncANSI(m.statusBar(), w), truncANSI(m.keysLine(), w))
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

// tabBar is the top line: the name, then the tabs (which a click opens).
func (m Model) tabBar() string {
	out := title.Render(appName) + "  "
	for t := range nTabs {
		if t == m.tab {
			out += tabOn.Render(tabLabel(t))
		} else {
			out += dim.Render(tabLabel(t))
		}
		out += " "
	}
	return out
}

const appName = "slurm-monitor"

func tabLabel(t tab) string { return fmt.Sprintf(" %d %s ", t+1, tabNames[t]) }

// tabAt is the tab whose label is at screen column x of the top line, or -1.
func tabAt(x int) tab {
	at := len(appName) + 2
	for t := range nTabs {
		w := len(tabLabel(t))
		if x >= at && x < at+w {
			return t
		}
		at += w + 1
	}
	return -1
}

// statusBar: Slurm's version, when the shown tab was refreshed, and errors.
func (m Model) statusBar() string {
	f := m.feeds[m.tab]
	cmd := tabCmds[m.tab]
	if m.full() {
		f, cmd = m.detail.feed, "scontrol"
	}
	parts := []string{}
	if m.version != "" {
		parts = append(parts, "Slurm "+m.version)
	}
	if m.mode != "" {
		parts = append(parts, accentSty.Render(m.mode))
	}
	every := m.every[m.tab]
	if m.full() {
		every = m.detailEvery
	}
	fromNote := m.fromNote()
	switch {
	case fromNote != "":
		parts = append(parts, fromNote)
	case f.busy:
		parts = append(parts, "running "+cmd+"…")
	case !f.at.IsZero() && every > 0:
		parts = append(parts, fmt.Sprintf("%s refreshed %s, every %s", cmd, f.at.Format("15:04:05"), short(every)))
	case !f.at.IsZero() && m.tab == effTab:
		parts = append(parts, fmt.Sprintf("cache read %s (r reads it again; i, I read the runs' files)", f.at.Format("15:04:05")))
	case !f.at.IsZero():
		parts = append(parts, fmt.Sprintf("%s refreshed %s (r again)", cmd, f.at.Format("15:04:05")))
	}
	if m.tab == effTab {
		if m.cachePath != "" {
			parts = append(parts, "cache "+m.cachePath)
		}
		if m.effNote != "" {
			parts = append([]string{m.effNote}, parts...)
		}
	}
	if m.note != "" {
		parts = append([]string{m.note}, parts...)
	}
	out := dim.Render(strings.Join(parts, " · "))
	if f.err != "" {
		msg := f.err
		if wait := f.next.Sub(m.now).Round(time.Second); !f.busy && f.next != never && wait > 0 {
			msg += " · retrying in " + short(wait)
		}
		// the error first, where it is seen
		out = colored("bad", msg) + dim.Render(" · ") + out
	} else if f.warn != "" {
		out += "  " + colored("warn", f.warn)
	}
	return out
}

// short is a duration as 15s, 2m, 2m30s or 1h5m.
func short(d time.Duration) string {
	d = d.Round(time.Second)
	h, mi, sec := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	switch {
	case h > 0 && mi > 0:
		return fmt.Sprintf("%dh%dm", h, mi)
	case h > 0:
		return fmt.Sprintf("%dh", h)
	case mi > 0 && sec > 0:
		return fmt.Sprintf("%dm%ds", mi, sec)
	case mi > 0:
		return fmt.Sprintf("%dm", mi)
	}
	return fmt.Sprintf("%ds", sec)
}

func (m Model) keysLine() string {
	switch {
	case m.viewer.open:
		return m.viewerKeys()
	case m.searching:
		return bold.Render("filter: "+m.query+"▏") + "  " + dim.Render("enter keep · esc clear")
	case m.importing && len(m.importHint) > 0:
		return bold.Render("import from: "+m.importText+"▏") + "  " + dim.Render(strings.Join(m.importHint, "  "))
	case m.importing:
		return bold.Render("import from: "+m.importText+"▏") + "  " +
			dim.Render("a trace.txt, or a run's launch, work or task dir · tab complete · ↑/↓ earlier paths · ctrl+u clear · enter import · esc cancel")
	case m.picking:
		return dim.Render("↑/↓ select · enter show · esc back")
	case m.help:
		return dim.Render("any key: back · q quit")
	case m.colMode && !m.full():
		return dim.Render("[ ] column · < > narrower, wider · = fit to contents · esc done")
	case m.split() && m.detail.sub == subFiles:
		return dim.Render("↑/↓ jobs · J/K files · enter open · backspace up · o $PAGER · ←/→ i c w l e sub-tabs · z maximise · d close · q quit")
	case m.split():
		return dim.Render("↑/↓ jobs · J/K scroll · ←/→ i c w l e sub-tabs · v view · o $PAGER · z maximise · d close · / filter · q quit")
	case m.full() && m.detail.sub == subFiles:
		return dim.Render("↑/↓ files · enter open · backspace up · o $PAGER · ←/→ i c w l e sub-tabs · z panel · esc back · q quit")
	case m.full():
		return dim.Render("↑/↓ scroll · ←/→ i c w l e sub-tabs · v view · o $PAGER · z panel · r refresh · esc back · q quit")
	case m.tab == queueTab:
		return dim.Render("↑/↓ move · enter details · m my jobs · u user · / filter · s sort · r refresh · = fit · tab next · ? help · q quit")
	case m.tab == effTab && m.runsOpen:
		return dim.Render("↑/↓ move · enter show only it · esc back · q quit")
	case m.tab == effTab && m.effProc != "":
		return dim.Render("↑/↓ move · esc back to processes · R runs · +/- window · / filter · i import · I import all again · r reread · q quit")
	case m.tab == effTab:
		return dim.Render("↑/↓ move · enter tasks · R runs · +/- window · i import · I import all again · h History's jobs · / filter · s sort · r reread · q quit")
	case m.tab == historyTab:
		return dim.Render("↑/↓ move · m my jobs · u user · +/- time window · / filter · s sort · r refresh · ? help · q quit")
	}
	return dim.Render("↑/↓ move · / filter · s sort · r refresh · tab next · ? help · q quit")
}

var helpText = strings.Join([]string{
	"tab, 1-5       switch tabs: Queue, Nodes, History, Priority, Efficiency",
	"↑/↓, j/k       move the selection; pgup/pgdn, g/G a page, the ends",
	"/              filter the rows by text (enter keeps it, esc clears it)",
	"s              change the sort order",
	"r              refresh now",
	"m              Queue, History: my jobs only, or everyone's",
	"u              Queue, History: pick a user whose jobs to show",
	"enter, d       Queue: the selected job's details, in a panel that follows",
	"               the selection (enter, d or esc again: close it)",
	"J/K, z         job details: scroll them; the whole pane, or back to a panel",
	"←/→            job details: the sub-tabs Info, Script, Files, Out, Err (or",
	"               i, c, w, l, e; Script for a Nextflow task, its .command.sh)",
	"v, o           job details: the file shown (or selected) full screen; $PAGER",
	"               (in the viewer: / search, n/N, f follow, esc back)",
	"d              job details: close them",
	"+, -           History: a longer or shorter time window",
	"i, h           Efficiency: import a Nextflow run; History's jobs' traces",
	"I              Efficiency: import every path imported before again (new",
	"               tasks of runs still going); r only reads the cache again",
	"               (in the prompt: tab completes, ↑/↓ earlier paths, paste works)",
	"enter, esc     Efficiency: a process's tasks, and back",
	"R              Efficiency: the runs imported (enter: show only that run's tasks)",
	"+, -           Efficiency: a longer or shorter time window (7 days to all time)",
	"esc            clear the filter (and on Queue, the user)",
	"[ ], < >       pick a column, make it narrower or wider",
	"=              fit the columns to what they hold (again: as they were)",
	"               (or drag a column heading: the column on its left resizes)",
	"M              mouse on or off (hold Shift to select text while on)",
	"?              this help",
	"q, ctrl+c      quit",
	"",
	"Only the tab on screen is refreshed: Queue every 15 seconds, Nodes",
	"every 30, Priority every 5 minutes, History when opened or on r.",
	"After an error the wait doubles, up to 5 minutes.",
	"slurm-monitor only reads (squeue, sinfo, scontrol, sacct, sprio);",
	"it never changes a job.",
}, "\n")

// gotConfig notes whether the cluster records jobs' usage.
func (m *Model) gotConfig(msg configMsg) {
	if rec, ok := slurm.Config(msg).UsageRecorded(); ok {
		m.usage, m.acctType = usageNone, msg["JobAcctGatherType"]
		if rec {
			m.usage = usageRecorded
		}
	}
}
