package ui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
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

	sub int // the sub-tab shown: subInfo, subScript, ...

	log     string // the file shown: "", "script", "stdout" or "stderr"
	logPath string
	logText string
	logErr  string
	logSize int64 // the whole file's size
	logBusy bool
	logNext time.Time
	logAt   time.Time

	work     workInfo // the work dir: a listing, and Nextflow's files in it
	workBusy bool
	workNext time.Time
	filesSub string // Files: the dir shown, under the work dir ("" for it)
	fileCur  int    // Files: the selected entry
}

// The panel's sub-tabs. Script is for Nextflow tasks only.
const (
	subInfo = iota
	subScript
	subFiles
	subOut
	subErr
)

var subNames = []string{"Info", "Script", "Files", "Out", "Err"}

// subStream is the file a sub-tab shows.
var subStream = map[int]string{subScript: "script", subOut: "stdout", subErr: "stderr"}

// subs are the sub-tabs for the job shown.
func (d detailState) subs() []int {
	if d.work.nf {
		return []int{subInfo, subScript, subFiles, subOut, subErr}
	}
	return []int{subInfo, subFiles, subOut, subErr}
}

// setSub shows sub-tab s.
func (m *Model) setSub(s int) {
	d := &m.detail
	if s == subScript && !d.work.nf {
		s = subInfo
	}
	d.sub, d.scroll = s, 0
	if stream := subStream[s]; stream != d.log {
		d.log, d.logText, d.logErr, d.logPath, d.logSize, d.logAt, d.logNext = stream, "", "", "", 0, time.Time{}, m.now
	}
}

type (
	jobMsg struct {
		id  string
		rec slurm.Record
		err error
	}
	logMsg struct {
		id, stream, path, text string
		size                   int64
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
	sub := m.detail.sub
	m.detail = detailState{open: true, id: id, sub: sub, log: m.detail.log}
	m.detail.feed.next = m.now.Add(followDelay) // the tick waits for the delay too
	m.detail.logNext, m.detail.workNext = m.now.Add(followDelay), m.now.Add(followDelay)
	return tea.Tick(followDelay, func(time.Time) tea.Msg { return followMsg{id} })
}

// gotFollow fetches the job if the panel still shows it.
func (m *Model) gotFollow(msg followMsg) tea.Cmd {
	d := &m.detail
	if !d.open || d.id != msg.id {
		return nil
	}
	d.feed.next, d.logNext, d.workNext = m.now, m.now, m.now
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
	if d.log != "" && !d.logBusy && !m.now.Before(d.logNext) && d.rec != nil && (d.log != "script" || d.logAt.IsZero()) {
		d.logBusy = true
		cmds = append(cmds, m.fetchLog())
	}
	if d.rec != nil && d.rec.Get("WorkDir") != "" && !d.workBusy && !m.now.Before(d.workNext) {
		d.workBusy = true
		cmds = append(cmds, m.fetchWork())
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

// logPath is the path of the job's file for stream (script, stdout,
// stderr), or why there is none. A Nextflow task's are the ones its work
// dir keeps (.command.sh, .command.out, .command.err), not Slurm's StdOut,
// which Nextflow points at .command.log for both.
func logPath(rec slurm.Record, stream string, nf bool) (string, error) {
	if wd := rec.Get("WorkDir"); nf && wd != "" {
		return path.Join(wd, map[string]string{"script": ".command.sh", "stdout": ".command.out", "stderr": ".command.err"}[stream]), nil
	}
	if stream == "script" {
		return "", errors.New("only a Nextflow task has a script to show")
	}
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
	p, err := logPath(d.rec, stream, d.work.nf)
	files := m.jobFiles
	return func() tea.Msg {
		if err != nil {
			return logMsg{id: id, stream: stream, path: p, err: err}
		}
		b, size, err := slurm.TailFS(files, p, logMax)
		return logMsg{id: id, stream: stream, path: p, text: string(b), size: size, err: err}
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
	d.logErr, d.logText, d.logSize = "", msg.text, msg.size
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
	page := max(1, m.detailRows()-3)
	files := d.sub == subFiles
	if m.split() {
		switch key {
		case "J", "shift+down":
			key = "down"
		case "K", "shift+up":
			key = "up"
		case "enter":
			if !files {
				key = "d" // enter closes the panel, but opens a file in Files
			}
		case "esc", "backspace", "d", "z", "l", "e", "c", "w", "i", "v", "o", "left", "right", "r":
		default:
			return m, nil, false
		}
	}
	switch key {
	case "tab", "shift+tab", "1", "2", "3", "4", "5", "?", "q":
		return m, nil, false
	case "d":
		m.detail = detailState{}
		return m, nil, true
	case "enter", "v", "o":
		if cmd, ok := m.openFile(key == "o"); ok {
			return m, cmd, true
		}
		if key == "enter" && !m.split() {
			m.detail = detailState{}
		}
		return m, nil, true
	case "z":
		m.detailMax = !m.detailMax
		d.scroll = 0
	case "esc", "backspace":
		switch {
		case files && d.filesSub != "":
			d.filesSub, d.fileCur = path.Dir(d.filesSub), 0
			if d.filesSub == "." {
				d.filesSub = ""
			}
			d.workNext = m.now
		case d.sub != subInfo:
			m.setSub(subInfo)
		default:
			m.detail = detailState{}
		}
	case "left", "right":
		subs := d.subs()
		k := slices.Index(subs, d.sub)
		if key == "left" {
			k = (k - 1 + len(subs)) % len(subs)
		} else {
			k = (k + 1) % len(subs)
		}
		m.setSub(subs[k])
	case "i", "c", "w", "l", "e":
		s := map[string]int{"i": subInfo, "c": subScript, "w": subFiles, "l": subOut, "e": subErr}[key]
		if d.sub == s && s != subInfo { // again: back to Info, as l and e did
			s = subInfo
		}
		m.setSub(s)
	case "r":
		d.feed.next, d.logNext, d.workNext = m.now, m.now, m.now
		d.logAt = time.Time{}
		if m.split() {
			m.refetch(queueTab)
			cmd := m.poll()
			return m, cmd, true
		}
	case "down", "j":
		if files {
			d.fileCur = min(len(d.work.entries)-1, d.fileCur+1)
		} else {
			d.scroll += m.scrollDir()
		}
	case "up", "k":
		if files {
			d.fileCur = max(0, d.fileCur-1)
		} else {
			d.scroll -= m.scrollDir()
		}
	case "pgdown", "ctrl+d", "space":
		if files {
			d.fileCur = min(len(d.work.entries)-1, d.fileCur+page)
		} else {
			d.scroll += page * m.scrollDir()
		}
	case "pgup", "ctrl+u":
		if files {
			d.fileCur = max(0, d.fileCur-page)
		} else {
			d.scroll -= page * m.scrollDir()
		}
	case "home", "g":
		d.scroll, d.fileCur = 0, 0
		if m.scrollDir() < 0 {
			d.scroll = 1 << 30
		}
	case "end", "G":
		d.scroll, d.fileCur = 1<<30, max(0, len(d.work.entries)-1)
		if m.scrollDir() < 0 {
			d.scroll = 0
		}
	}
	d.scroll, d.fileCur = max(0, d.scroll), max(0, d.fileCur)
	cmd := m.pollDetail()
	return m, cmd, true
}

// scrollDir: down moves forward in the fields and the script, but back
// toward the end in an output file (whose scroll counts lines up from the
// end, so it stays on the end as the file grows).
func (m Model) scrollDir() int {
	if l := m.detail.log; l == "stdout" || l == "stderr" {
		return -1
	}
	return 1
}

// openFile opens the viewer on the file the sub-tab shows (Script, Out,
// Err) or the selected entry (Files; a directory is listed instead), or
// with pager, in $PAGER. ok is false when there is no file to open.
func (m *Model) openFile(pager bool) (tea.Cmd, bool) {
	d := &m.detail
	var p, title string
	switch {
	case d.sub == subFiles:
		if d.fileCur >= len(d.work.entries) {
			return nil, false
		}
		e := d.work.entries[d.fileCur]
		if e.Dir && !pager {
			d.filesSub, d.fileCur, d.workNext = path.Join(d.filesSub, e.Name), 0, m.now
			cmd := m.pollDetail()
			return cmd, true
		}
		p, title = path.Join(d.work.dir, e.Name), e.Name
	case d.log != "" && d.rec != nil:
		var err error
		if p, err = logPath(d.rec, d.log, d.work.nf); err != nil {
			return nil, false
		}
		title = path.Base(p)
	default:
		return nil, false
	}
	if pager {
		return m.pager(p), true
	}
	return m.openViewer(p, title), true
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
	if d.work.nf {
		ttl += dim.Render(" · Nextflow task")
	}
	bar := m.subBar()
	rows-- // the sub-tab bar
	if d.rec == nil {
		note := "loading…"
		if d.feed.err != "" {
			note = d.feed.err
		}
		return ttl, bar + "\n" + dim.Render(note)
	}
	var lines []string
	switch d.sub {
	case subScript, subOut, subErr:
		note, body := m.logView(width, rows)
		return ttl + note, bar + "\n" + body
	case subFiles:
		lines = m.filesLines(width)
		// keep the selected entry in view (the dir's line stays on top)
		if n := len(lines) - 1; n > rows-1 && rows > 1 {
			top, _ := window(0, d.fileCur, n, rows-1)
			return ttl + scrollNote(top, min(n, top+rows-1), n), bar + "\n" + strings.Join(append(lines[:1], lines[1+top:1+min(n, top+rows-1)]...), "\n")
		}
		return ttl, bar + "\n" + strings.Join(lines, "\n")
	}
	var skip map[string]bool
	if m.split() {
		skip = inQueueRow
	}
	lines = append(d.work.lines(), detailLines(d.rec, width, skip)...)
	start := min(d.scroll, max(0, len(lines)-rows))
	end := min(len(lines), start+rows)
	return ttl + scrollNote(start, end, len(lines)), bar + "\n" + strings.Join(lines[start:end], "\n")
}

// subBar is the line of the panel's sub-tabs, the shown one marked; a
// click on one opens it (subAt).
func (m Model) subBar() string {
	var parts []string
	for _, s := range m.detail.subs() {
		label := " " + subNames[s] + " "
		if s == m.detail.sub {
			parts = append(parts, tabOn.Render(label))
		} else {
			parts = append(parts, dim.Render(label))
		}
	}
	keys := "  ←/→ · v view · o $PAGER"
	if m.detail.sub == subFiles {
		keys = "  ←/→ · enter open · o $PAGER · backspace up"
	}
	return strings.Join(parts, " ") + dim.Render(keys)
}

// subAt is the sub-tab whose label is at column x of the sub-tab bar
// (counted from the bar's start), or -1.
func (m Model) subAt(x int) int {
	at := 0
	for _, s := range m.detail.subs() {
		w := len(subNames[s]) + 2
		if x >= at && x < at+w {
			return s
		}
		at += w + 1
	}
	return -1
}

// streamNote says which file a sub-tab shows when it is not plain: a
// plain job whose StdOut and StdErr are one file.
func streamNote(rec slurm.Record, stream string, nf bool) string {
	if nf || stream != "stderr" || rec.Get("StdErr") != rec.Get("StdOut") {
		return ""
	}
	return " (StdErr goes to the same file as StdOut)"
}

func (m Model) logView(width, rows int) (string, string) {
	d := m.detail
	p := d.logPath
	if p == "" {
		p, _ = logPath(d.rec, d.log, d.work.nf)
	}
	head := dim.Render(truncANSI(p+streamNote(d.rec, d.log, d.work.nf), width))
	rows-- // the path's line
	switch {
	case d.logErr != "":
		return "", head + "\n" + colored("bad", "can't show it: "+d.logErr)
	case d.logAt.IsZero():
		return "", head + "\n" + dim.Render("reading…")
	case d.logText == "":
		return "", head + "\n" + dim.Render("empty so far")
	case isBinary([]byte(d.logText)):
		return "", head + "\n" + dim.Render("a binary file: not shown")
	}
	lines := textLines(d.logText)
	var start, end int
	if m.scrollDir() > 0 { // from the top: the script
		start = min(d.scroll, max(0, len(lines)-rows))
		end = min(len(lines), start+rows)
	} else {
		end = max(0, len(lines)-d.scroll)
		start = max(0, end-rows)
		if end-start < rows { // scrolled past the top
			end = min(len(lines), start+rows)
		}
	}
	note := dim.Render(fmt.Sprintf(" · lines %d–%d of %d", start+1, end, len(lines)))
	if int64(len(d.logText)) < d.logSize {
		note = dim.Render(fmt.Sprintf(" · lines %d–%d of the last %d (of %s)", start+1, end, len(lines), humanSize(d.logSize)))
	}
	if len(lines) <= rows {
		note = ""
	}
	return note, head + "\n" + strings.Join(lines[start:end], "\n")
}

// textLines are a file's lines as shown: control sequences and carriage
// returns' overwritten text out (a progress bar keeps its last state),
// tabs as spaces.
func textLines(text string) []string {
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n")
	for i, l := range lines {
		if j := strings.LastIndexByte(l, '\r'); j >= 0 {
			l = l[j+1:]
		}
		lines[i] = strings.ReplaceAll(ansi.Strip(l), "\t", "    ")
	}
	return lines
}

// isBinary: b looks like a binary file's (a NUL in its first 8 KB).
func isBinary(b []byte) bool {
	return strings.IndexByte(string(b[:min(len(b), 8192)]), 0) >= 0
}
