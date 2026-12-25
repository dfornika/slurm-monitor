// Package ui is the Bubble Tea model of slurm-monitor: a tab bar, the
// visible tab's table in a pane of steady size, and a status bar.
package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

type tab int

const (
	queueTab tab = iota
	nodesTab
	nTabs
)

var tabNames = [nTabs]string{"Queue", "Nodes"}

// How often each tab's command runs while the tab is shown, and the longest
// wait after errors.
var (
	pollEvery  = [nTabs]time.Duration{15 * time.Second, 30 * time.Second}
	maxBackoff = 5 * time.Minute
)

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
	Runner slurm.Runner
	Me     string // the user whose jobs "my jobs" shows
	Mode   string // shown in the status bar ("demo", "fixtures"), or ""
}

// Model is the monitor's state. Create it with New.
type Model struct {
	runner slurm.Runner
	me     string
	mode   string

	tab     tab
	version string
	jobs    []slurm.Job
	nodes   []slurm.Node
	feeds   [nTabs]feed

	who       string // queue: "" all users, else one user's jobs
	query     string // filter text, per the shown tab
	searching bool   // typing the filter
	jobSort   int    // index into jobSorts
	nodeSort  int    // index into nodeSorts
	selKey    [nTabs]string
	selIdx    [nTabs]int
	top       [nTabs]int
	picking   bool // the user picker (u) is shown
	pick      int
	help      bool

	width, height int
	now           time.Time
	light, plain  bool
}

// New is the monitor reading through o.Runner.
func New(o Options) Model {
	return Model{runner: o.Runner, me: o.Me, mode: o.Mode, now: time.Now(), width: 100, height: 30}
}

type (
	tickMsg    time.Time
	versionMsg string
	queueMsg   struct {
		jobs []slurm.Job
		err  error
	}
	nodesMsg struct {
		nodes []slurm.Node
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

func (m Model) fetch(t tab) tea.Cmd {
	r := m.runner
	switch t {
	case queueTab:
		return func() tea.Msg {
			b, err := r.Run(context.Background(), slurm.QueueCmd)
			if err != nil {
				return queueMsg{err: err}
			}
			jobs, err := slurm.ParseQueue(b)
			return queueMsg{jobs, err}
		}
	case nodesTab:
		return func() tea.Msg {
			b, err := r.Run(context.Background(), slurm.NodesCmd)
			if err != nil {
				return nodesMsg{err: err}
			}
			nodes, err := slurm.ParseNodes(b)
			return nodesMsg{nodes, err}
		}
	}
	return nil
}

// poll runs the shown tab's command if it is due and not running already.
// Only the shown tab is polled.
func (m *Model) poll() tea.Cmd {
	f := &m.feeds[m.tab]
	if f.busy || m.now.Before(f.next) {
		return nil
	}
	f.busy = true
	return m.fetch(m.tab)
}

// done records how a run of t's command ended and when to run it next:
// after the tab's interval, or after a backoff that doubles with each error
// in a row (up to maxBackoff). It reports whether the data can be used.
func (m *Model) done(t tab, err error) bool {
	f := &m.feeds[t]
	f.busy = false
	var pe *slurm.ParseError
	if err != nil && !errors.As(err, &pe) {
		f.fails++
		f.err = err.Error()
		f.next = m.now.Add(backoff(pollEvery[t], f.fails))
		return false
	}
	f.fails, f.err, f.warn = 0, "", ""
	if pe != nil {
		f.warn = pe.Error()
	}
	f.at = m.now
	f.next = m.now.Add(pollEvery[t])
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
	return tea.Batch(m.fetchVersion(), tick(), tea.RequestBackgroundColor, func() tea.Msg { return tickMsg(time.Now()) })
}

// Update handles keys, the clock and command results.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	nm := next.(Model)
	// keep the table where it is, with the selection in view
	nm.top[nm.tab], _ = window(nm.top[nm.tab], nm.cursor(), nm.rowCount(), nm.tableRows())
	return nm, cmd
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		m.light = !msg.IsDark()
		applyTheme(!m.light, !m.plain)
	case tea.ColorProfileMsg:
		m.plain = !richProfile(msg.Profile)
		applyTheme(!m.light, !m.plain)
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		m.now = time.Time(msg)
		cmd := m.poll() // before m is returned: poll changes it
		return m, tea.Batch(tick(), cmd)
	case versionMsg:
		m.version = string(msg)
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
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" {
		return m, tea.Quit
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
	n := m.rowCount()
	i := m.cursor()
	switch key {
	case "q":
		return m, tea.Quit
	case "?":
		m.help = true
	case "tab", "shift+tab", "1", "2":
		switch key {
		case "1":
			m.tab = queueTab
		case "2":
			m.tab = nodesTab
		default:
			m.tab = (m.tab + 1) % nTabs
		}
		m.query = ""
		cmd := m.poll()
		return m, cmd
	case "r":
		m.feeds[m.tab].next = m.now
		cmd := m.poll()
		return m, cmd
	case "/":
		m.searching = true
	case "esc":
		m.query = ""
		if m.tab == queueTab {
			m.who = ""
		}
	case "s":
		if m.tab == queueTab {
			m.jobSort = (m.jobSort + 1) % len(jobSorts)
		} else {
			m.nodeSort = (m.nodeSort + 1) % len(nodeSorts)
		}
	case "m":
		if m.tab == queueTab && m.me != "" {
			if m.who == m.me {
				m.who = ""
			} else {
				m.who = m.me
			}
			m.selKey[queueTab], m.selIdx[queueTab] = "", 0
		}
	case "u":
		if m.tab == queueTab {
			m.picking, m.pick = true, 0
			for k, u := range m.users() {
				if u.name == m.who {
					m.pick = k + 1
				}
			}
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

// rowCount, keyAt: the shown tab's rows after filtering and sorting.
func (m Model) rowCount() int {
	if m.tab == queueTab {
		return len(m.shownJobs())
	}
	return len(m.shownNodes())
}

func (m Model) keyAt(i int) string {
	if m.tab == queueTab {
		if js := m.shownJobs(); i >= 0 && i < len(js) {
			return js[i].ID
		}
		return ""
	}
	if ns := m.shownNodes(); i >= 0 && i < len(ns) {
		return ns[i].Name
	}
	return ""
}

// cursor is the selected row: the selected job or node where it is now,
// else the row at its last position.
func (m Model) cursor() int {
	n := m.rowCount()
	if n == 0 {
		return 0
	}
	if k := m.selKey[m.tab]; k != "" {
		for i := 0; i < n; i++ {
			if m.keyAt(i) == k {
				return i
			}
		}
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
func (m Model) tableRows() int { return max(1, m.paneH()-3) }

// View renders the screen.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "slurm-monitor"
	return v
}

func (m Model) render() string {
	w := m.width
	if w < 40 || m.height < 8 {
		return "slurm-monitor needs a terminal of at least 40×8"
	}
	inner := w - 4
	var ttl, body string
	switch {
	case m.help:
		ttl, body = title.Render("Keys"), helpText
	case m.picking:
		ttl, body = m.pickerView(m.paneH() - 2)
	case m.tab == queueTab:
		ttl, body = m.queueView(inner, m.tableRows())
	default:
		ttl, body = m.nodesView(inner, m.tableRows())
	}
	lines := []string{
		truncANSI(m.tabBar(), w),
		pane(ttl, body, w, m.paneH()-2),
		truncANSI(m.statusBar(), w),
		truncANSI(m.keysLine(), w),
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (m Model) tabBar() string {
	out := title.Render("slurm-monitor") + "  "
	for t := range nTabs {
		label := fmt.Sprintf(" %d %s ", t+1, tabNames[t])
		if t == m.tab {
			out += tabOn.Render(label)
		} else {
			out += dim.Render(label)
		}
		out += " "
	}
	return out
}

// statusBar: Slurm's version, when the shown tab was refreshed, and errors.
func (m Model) statusBar() string {
	f := m.feeds[m.tab]
	parts := []string{}
	if m.version != "" {
		parts = append(parts, "Slurm "+m.version)
	}
	if m.mode != "" {
		parts = append(parts, accentSty.Render(m.mode))
	}
	cmd := "squeue"
	if m.tab == nodesTab {
		cmd = "sinfo"
	}
	switch {
	case !f.at.IsZero():
		parts = append(parts, fmt.Sprintf("%s refreshed %s, every %s", cmd, f.at.Format("15:04:05"), short(pollEvery[m.tab])))
	case f.busy:
		parts = append(parts, "running "+cmd+"…")
	}
	out := dim.Render(strings.Join(parts, " · "))
	if f.err != "" {
		wait := f.next.Sub(m.now).Round(time.Second)
		msg := f.err
		if f.busy {
			msg += " · retrying now"
		} else if wait > 0 {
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
	case m.searching:
		return bold.Render("filter: "+m.query+"▏") + "  " + dim.Render("enter keep · esc clear")
	case m.picking:
		return dim.Render("↑/↓ select · enter show · esc back")
	case m.help:
		return dim.Render("any key: back · q quit")
	case m.tab == queueTab:
		return dim.Render("↑/↓ move · m my jobs · u user · / filter · s sort · r refresh · tab nodes · ? help · q quit")
	}
	return dim.Render("↑/↓ move · / filter · s sort · r refresh · tab queue · ? help · q quit")
}

var helpText = strings.Join([]string{
	"tab, 1, 2      switch between the Queue and Nodes tabs",
	"↑/↓, j/k       move the selection; pgup/pgdn, g/G a page, the ends",
	"/              filter the rows by text (enter keeps it, esc clears it)",
	"s              change the sort order",
	"r              refresh now",
	"m              Queue: my jobs only, or everyone's again",
	"u              Queue: pick a user whose jobs to show",
	"esc            clear the filter and the user",
	"?              this help",
	"q, ctrl+c      quit",
	"",
	"Only the tab on screen is refreshed: the queue every 15 seconds, the",
	"nodes every 30. After an error the wait doubles, up to 5 minutes.",
	"slurm-monitor only reads (squeue, sinfo); it never changes a job.",
}, "\n")
