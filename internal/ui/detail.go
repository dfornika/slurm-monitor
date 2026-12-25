package ui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// The job detail pane refreshes the job every detailEvery, and the output
// file it shows every logEvery. logMax is how much of the file's end is read.
const (
	detailEvery = 15 * time.Second
	logEvery    = 3 * time.Second
	logMax      = 256 << 10
)

// detailState is the job detail pane: one job's `scontrol show job`, and
// optionally the end of its stdout or stderr file.
type detailState struct {
	open   bool
	id     string // JobId
	rec    slurm.Record
	feed   feed
	scroll int // fields: lines down from the top; log: lines up from the end

	log     string // "", "stdout" or "stderr"
	logPath string
	logText string
	logErr  string
	logBusy bool
	logNext time.Time
	logAt   time.Time
}

type (
	jobMsg struct {
		id  string
		rec slurm.Record
		err error
	}
	logMsg struct {
		id, stream, path, text string
		err                    error
	}
)

func (m Model) openDetail(id string) (tea.Model, tea.Cmd) {
	m.detail = detailState{open: true, id: id}
	m.detail.feed.next = m.now
	cmd := m.pollDetail()
	return m, cmd
}

// The job's details show in a panel under the queue, panelShare of the
// pane and at least panelMin lines (borders included), when the pane has
// panelRoom lines; else, or when maximised (z), they take the whole pane.
const (
	panelMin  = 9
	panelRoom = 18
)

// split: the details are a panel under the queue.
func (m Model) split() bool {
	return m.tab == queueTab && m.detail.open && !m.detailMax && m.paneH() >= panelRoom
}

// full: the details take the whole pane.
func (m Model) full() bool { return m.tab == queueTab && m.detail.open && !m.split() }

// panelH is the detail panel's height (borders included), 0 without it. It
// follows the terminal's height only, so the layout stays steady.
func (m Model) panelH() int {
	if !m.split() {
		return 0
	}
	return max(panelMin, m.paneH()/3)
}

// mainH is the height of the tab's own pane (borders included).
func (m Model) mainH() int { return m.paneH() - m.panelH() }

// detailRows is how many lines of details show.
func (m Model) detailRows() int {
	if m.split() {
		return m.panelH() - 2
	}
	return m.paneH() - 2
}

// followMsg asks for the job the panel now shows, once the selection has
// stayed on it for followDelay (so scrolling through the queue does not
// run scontrol for every row passed).
type followMsg struct{ id string }

const followDelay = 200 * time.Millisecond

// follow points the panel at the selected job when the selection has moved
// to another one, keeping the stream (stdout, stderr) shown.
func (m *Model) follow() tea.Cmd {
	if !m.split() || m.rowCount() == 0 {
		return nil
	}
	id := m.keyAt(m.cursor())
	if id == "" || id == m.detail.id {
		return nil
	}
	log := m.detail.log
	m.detail = detailState{open: true, id: id, log: log}
	m.detail.feed.next = m.now.Add(followDelay) // the tick waits for the delay too
	m.detail.logNext = m.now.Add(followDelay)
	return tea.Tick(followDelay, func(time.Time) tea.Msg { return followMsg{id} })
}

// gotFollow fetches the job if the panel still shows it.
func (m *Model) gotFollow(msg followMsg) tea.Cmd {
	d := &m.detail
	if !d.open || d.id != msg.id {
		return nil
	}
	d.feed.next, d.logNext = m.now, m.now
	return m.pollDetail()
}

func (m Model) fetchJob(id string) tea.Cmd {
	r := m.runner
	return func() tea.Msg {
		b, err := r.Run(context.Background(), slurm.JobCmd(id))
		if err != nil {
			return jobMsg{id: id, err: err}
		}
		rec := slurm.JobRecord(slurm.ParseOneliner(b), id)
		if rec == nil {
			return jobMsg{id: id, err: fmt.Errorf("scontrol: job %s not found (finished jobs leave after a few minutes)", id)}
		}
		return jobMsg{id: id, rec: rec}
	}
}

// pollDetail fetches the job and its output file when they are due.
func (m *Model) pollDetail() tea.Cmd {
	d := &m.detail
	if !d.open {
		return nil
	}
	var cmds []tea.Cmd
	if !d.feed.busy && !m.now.Before(d.feed.next) {
		d.feed.busy = true
		cmds = append(cmds, m.fetchJob(d.id))
	}
	if d.log != "" && !d.logBusy && !m.now.Before(d.logNext) && d.rec != nil {
		d.logBusy = true
		cmds = append(cmds, m.fetchLog())
	}
	return tea.Batch(cmds...)
}

func (m *Model) gotJob(msg jobMsg) {
	d := &m.detail
	if !d.open || msg.id != d.id {
		return
	}
	f := &d.feed
	f.busy = false
	if msg.err != nil {
		f.fails++
		f.err = msg.err.Error()
		f.next = m.now.Add(backoff(m.detailEvery, f.fails))
		return
	}
	f.fails, f.err, f.at, f.next = 0, "", m.now, m.now.Add(m.detailEvery)
	d.rec = msg.rec
}

// logPath is the job's stdout or stderr path, or why there is none.
func logPath(rec slurm.Record, stream string) (string, error) {
	key := "StdOut"
	if stream == "stderr" {
		key = "StdErr"
	}
	p := rec.Get(key)
	switch {
	case p == "":
		return "", fmt.Errorf("this job has no %s file (not a batch job)", stream)
	case strings.Contains(p, "%"):
		return p, fmt.Errorf("%s holds a pattern Slurm did not fill in: %s", stream, p)
	}
	return p, nil
}

func (m Model) fetchLog() tea.Cmd {
	d := m.detail
	id, stream := d.id, d.log
	path, err := logPath(d.rec, stream)
	t, ok := m.runner.(slurm.Tailer)
	return func() tea.Msg {
		if err != nil {
			return logMsg{id: id, stream: stream, path: path, err: err}
		}
		if !ok {
			return logMsg{id: id, stream: stream, path: path, err: errors.New("files cannot be read here")}
		}
		b, err := t.Tail(path, logMax)
		return logMsg{id: id, stream: stream, path: path, text: string(b), err: err}
	}
}

func (m *Model) gotLog(msg logMsg) {
	d := &m.detail
	if !d.open || msg.id != d.id || msg.stream != d.log {
		d.logBusy = false
		return
	}
	d.logBusy, d.logPath, d.logNext, d.logAt = false, msg.path, m.now.Add(logEvery), m.now
	if msg.err != nil {
		d.logErr = readError(msg.err)
		return
	}
	d.logErr, d.logText = "", msg.text
}

// readError says why a file could not be read, in a few words.
func readError(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "not found here (it may be on a node's local disk, or not written yet)"
	case errors.Is(err, fs.ErrPermission):
		return "you are not allowed to read it"
	}
	return err.Error()
}

// detailKey handles a key in the job detail pane. ok is false for keys it
// leaves to the rest of the monitor (tabs, help, quit, and in the panel the
// queue's own keys: moving the selection follows it with the panel).
func (m Model) detailKey(key string) (tea.Model, tea.Cmd, bool) {
	d := &m.detail
	page := max(1, m.detailRows()-2)
	if m.split() {
		switch key {
		case "J", "shift+down":
			key = "down"
		case "K", "shift+up":
			key = "up"
		case "esc", "backspace", "enter", "d", "z", "l", "e", "r":
		default:
			return m, nil, false
		}
	}
	switch key {
	case "tab", "shift+tab", "1", "2", "3", "4", "5", "?", "q":
		return m, nil, false
	case "enter", "d":
		m.detail = detailState{}
		return m, nil, true
	case "z":
		m.detailMax = !m.detailMax
		d.scroll = 0
	case "esc", "backspace":
		if d.log != "" {
			d.log, d.scroll = "", 0
		} else {
			m.detail = detailState{}
		}
	case "l", "e":
		stream := "stdout"
		if key == "e" {
			stream = "stderr"
		}
		if d.log == stream {
			d.log = ""
		} else {
			d.log, d.logText, d.logErr, d.logPath, d.logNext = stream, "", "", "", m.now
		}
		d.scroll = 0
	case "r":
		d.feed.next, d.logNext = m.now, m.now
		if m.split() {
			m.refetch(queueTab)
			cmd := m.poll()
			return m, cmd, true
		}
	case "down", "j":
		d.scroll += m.scrollDir()
	case "up", "k":
		d.scroll -= m.scrollDir()
	case "pgdown", "ctrl+d", "space":
		d.scroll += page * m.scrollDir()
	case "pgup", "ctrl+u":
		d.scroll -= page * m.scrollDir()
	case "home", "g":
		d.scroll = 0
		if d.log != "" {
			d.scroll = 1 << 30
		}
	case "end", "G":
		d.scroll = 1 << 30
		if d.log != "" {
			d.scroll = 0
		}
	}
	d.scroll = max(0, d.scroll)
	cmd := m.pollDetail()
	return m, cmd, true
}

// scrollDir: down moves forward in the fields but back toward the end in a
// log (whose scroll counts lines up from the end).
func (m Model) scrollDir() int {
	if m.detail.log != "" {
		return -1
	}
	return 1
}

// detailGroups are the fields shown, by group, in `scontrol show job`'s names.
var detailGroups = []struct {
	name   string
	fields []string
}{
	{"Job", []string{"JobId", "ArrayJobId", "ArrayTaskId", "JobName", "UserId", "Account", "QOS", "Partition",
		"JobState", "Reason", "Dependency", "Priority", "ExitCode"}},
	{"Times", []string{"SubmitTime", "EligibleTime", "StartTime", "EndTime", "RunTime", "TimeLimit"}},
	{"Resources", []string{"NumNodes", "NumCPUs", "NumTasks", "CPUs/Task", "MinMemoryNode", "MinMemoryCPU",
		"TRES", "TresPerNode", "Features", "NodeList", "BatchHost"}},
	{"Files", []string{"WorkDir", "Command", "StdOut", "StdErr", "StdIn"}},
}

// groupLines are the fields of the groups, one per line, under their
// names (fields Slurm leaves empty are left out).
func groupLines(rec slurm.Record, groups []int, skip map[string]bool) []string {
	var out []string
	for _, gi := range groups {
		g := detailGroups[gi]
		var lines []string
		for _, k := range g.fields {
			v := rec.Get(k)
			if skip[k] || v == "" || v == "(null)" || v == "None" && k != "Reason" || k == "ArrayJobId" && v == rec.Get("JobId") {
				continue
			}
			if k == "JobState" {
				v = colored(jobKind(v), v)
			}
			lines = append(lines, "  "+dim.Render(fmt.Sprintf("%-14s", k))+" "+v)
		}
		if len(lines) > 0 {
			if len(out) > 0 {
				out = append(out, "")
			}
			out = append(out, head.Render(g.name))
			out = append(out, lines...)
		}
	}
	return out
}

// inQueueRow are the fields the panel leaves out: the queue's row above
// it, and the panel's title, show them.
var inQueueRow = map[string]bool{"JobId": true, "JobName": true, "UserId": true, "Partition": true}

// detailLines lay the groups out for a pane `width` wide: Job, Times and
// Resources side by side when there is room (Job and Times one above the
// other when there is less), the files (long paths) below. skip are fields
// to leave out.
func detailLines(rec slurm.Record, width int, skip map[string]bool) []string {
	g := func(groups ...int) []string { return groupLines(rec, groups, skip) }
	var cols [][]string
	switch {
	case width >= 150:
		cols = [][]string{g(0), g(1), g(2)}
	case width >= 100:
		cols = [][]string{g(0, 1), g(2)}
	default:
		return g(0, 1, 2, 3)
	}
	colW := width / len(cols)
	var out []string
	for i := 0; ; i++ {
		line, any := "", false
		for c, lines := range cols {
			l := ""
			if i < len(lines) {
				l, any = lines[i], true
			}
			if c < len(cols)-1 {
				line += padR(truncANSI(l, colW-1), colW)
			} else {
				line += truncANSI(l, width-colW*c)
			}
		}
		if !any {
			break
		}
		out = append(out, strings.TrimRight(line, " "))
	}
	return append(append(out, ""), g(3)...)
}

func (m Model) detailView(width, rows int) (string, string) {
	d := m.detail
	name := d.rec.Get("JobName")
	ttl := title.Render("Job "+d.id) + "  " + bold.Render(name)
	if s := d.rec.Get("JobState"); s != "" {
		ttl += dim.Render(" · ") + colored(jobKind(s), s)
	}
	if d.log != "" {
		return m.logView(ttl, width, rows)
	}
	if d.rec == nil {
		note := "loading…"
		if d.feed.err != "" {
			note = d.feed.err
		}
		return ttl, dim.Render(note)
	}
	var skip map[string]bool
	if m.split() {
		skip = inQueueRow
	}
	lines := detailLines(d.rec, width, skip)
	start := min(d.scroll, max(0, len(lines)-rows))
	end := min(len(lines), start+rows)
	return ttl + scrollNote(start, end, len(lines)), strings.Join(lines[start:end], "\n")
}

func (m Model) logView(ttl string, width, rows int) (string, string) {
	d := m.detail
	ttl += dim.Render(" · ") + accentSty.Render(d.log)
	path := d.logPath
	if path == "" {
		path, _ = logPath(d.rec, d.log)
	}
	head := dim.Render(truncANSI(path, width))
	rows-- // the path's line
	switch {
	case d.logErr != "":
		return ttl, head + "\n" + colored("bad", "can't show it: "+d.logErr)
	case d.logAt.IsZero():
		return ttl, head + "\n" + dim.Render("reading…")
	case d.logText == "":
		return ttl, head + "\n" + dim.Render("empty so far")
	}
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(d.logText, "\r\n", "\n"), "\n"), "\n")
	for i, l := range lines { // carriage returns redraw a line (progress bars)
		if j := strings.LastIndexByte(l, '\r'); j >= 0 {
			lines[i] = l[j+1:]
		}
		lines[i] = strings.ReplaceAll(ansi.Strip(lines[i]), "\t", "    ")
	}
	end := max(0, len(lines)-d.scroll)
	start := max(0, end-rows)
	if end-start < rows { // scrolled past the top
		end = min(len(lines), start+rows)
	}
	note := dim.Render(fmt.Sprintf(" · lines %d–%d of the last %d", start+1, end, len(lines)))
	if len(lines) <= rows {
		note = ""
	}
	return ttl + note, head + "\n" + strings.Join(lines[start:end], "\n")
}
