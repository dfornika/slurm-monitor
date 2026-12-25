package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// The file viewer: a job's file over the whole screen, read from its end
// (the last viewMax bytes), to scroll, search, follow as it grows, or
// hand to $PAGER. It only reads.

// followEvery is how often a followed file is read again (polling, as
// file system events may not reach an NFS client).
const followEvery = 2 * time.Second

// defaultViewMax is how much of a file's end the viewer reads.
const defaultViewMax = 4 << 20

type viewerState struct {
	open   bool
	path   string // absolute
	title  string
	lines  []string
	size   int64 // the whole file's
	read   int64 // how much of its end was read
	binary bool
	err    string
	at     time.Time
	busy   bool
	gen    int // reads asked for since it opened (a late one is dropped)

	top    int  // the first line shown
	follow bool // stay on the end, reading it again every followEvery

	search    string // the text searched for
	searching bool   // typing it
	match     int    // the line of the match shown, -1 none
}

type viewMsg struct {
	path string
	gen  int
	text []byte
	size int64
	err  error
}

type pagerMsg struct{ err error }

func (m *Model) openViewer(p, title string) tea.Cmd {
	m.viewer = viewerState{open: true, path: p, title: title, match: -1}
	return m.readViewer()
}

func (m *Model) readViewer() tea.Cmd {
	v := &m.viewer
	v.busy = true
	v.gen++
	p, gen, files, max := v.path, v.gen, m.jobFiles, m.viewMax
	return func() tea.Msg {
		b, size, err := slurm.TailFS(files, p, max)
		return viewMsg{p, gen, b, size, err}
	}
}

func (m *Model) gotView(msg viewMsg) tea.Cmd {
	v := &m.viewer
	if !v.open || msg.path != v.path || msg.gen != v.gen {
		return nil
	}
	v.busy, v.at = false, m.now
	if msg.err != nil {
		v.err = readError(msg.err)
		return m.followTick()
	}
	atEnd := v.top >= len(v.lines)-m.viewRows()
	v.err, v.size, v.read = "", msg.size, int64(len(msg.text))
	if v.binary = isBinary(msg.text); v.binary {
		v.lines = nil
		return nil
	}
	text := msg.text
	if v.read < v.size { // the first line read is likely cut: drop it
		if i := strings.IndexByte(string(text), '\n'); i >= 0 {
			text = text[i+1:]
		}
	}
	first := v.lines == nil
	v.lines = textLines(string(text))
	switch {
	case v.follow || first && v.read < v.size:
		v.top = max(0, len(v.lines)-m.viewRows()) // the end
	case atEnd && !first:
		v.top = max(0, len(v.lines)-m.viewRows())
	}
	v.top = min(v.top, max(0, len(v.lines)-m.viewRows()))
	return m.followTick()
}

// viewTickMsg reads a followed file again.
type viewTickMsg struct{ gen int }

func (m Model) followTick() tea.Cmd {
	if !m.viewer.follow {
		return nil
	}
	gen := m.viewer.gen
	return tea.Tick(followEvery, func(time.Time) tea.Msg { return viewTickMsg{gen} })
}

// viewRows is how many of the file's lines show.
func (m Model) viewRows() int { return max(1, m.paneH()-2) }

// pager runs $PAGER (less if unset) on p, giving it the terminal until it
// ends. Only a file on this machine can be paged.
func (m *Model) pager(p string) tea.Cmd {
	if !m.realFiles {
		m.note = "$PAGER needs a file on this machine (not the demo's or fixtures')"
		return nil
	}
	args := strings.Fields(os.Getenv("PAGER"))
	if len(args) == 0 {
		args = []string{"less"}
	}
	if _, err := exec.LookPath(args[0]); err != nil {
		m.note = fmt.Sprintf("$PAGER: %s is not on PATH", args[0])
		return nil
	}
	c := exec.Command(args[0], append(args[1:], p)...)
	return tea.ExecProcess(c, func(err error) tea.Msg { return pagerMsg{err} })
}

// viewerKey handles a key while the viewer is open; all keys are its but q.
func (m Model) viewerKey(key, text string) (tea.Model, tea.Cmd) {
	v := &m.viewer
	rows := m.viewRows()
	last := max(0, len(v.lines)-rows)
	if v.searching {
		switch key {
		case "enter":
			v.searching = false
			m.findNext(v.top, 1)
		case "esc":
			v.searching, v.search = false, ""
		case "backspace":
			if r := []rune(v.search); len(r) > 0 {
				v.search = string(r[:len(r)-1])
			}
		default:
			v.search += text
		}
		return m, nil
	}
	follow := v.follow
	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc", "backspace":
		if v.search != "" {
			v.search, v.match = "", -1
		} else {
			m.viewer = viewerState{}
		}
		return m, nil
	case "down", "j":
		v.top++
	case "up", "k":
		v.top--
	case "pgdown", "space", "ctrl+d":
		v.top += rows - 1
	case "pgup", "ctrl+u", "b":
		v.top -= rows - 1
	case "home", "g":
		v.top = 0
	case "end", "G":
		v.top = last
	case "/":
		v.searching, v.search = true, ""
	case "n":
		m.findNext(v.top+1, 1)
	case "N":
		m.findNext(v.top-1, -1)
	case "f":
		v.follow = !v.follow
		if v.follow {
			v.top = last
			if !v.busy {
				return m, m.readViewer()
			}
		}
		return m, nil
	case "r":
		if !v.busy {
			return m, m.readViewer()
		}
	case "o":
		return m, m.pager(v.path)
	}
	v.top = max(0, min(v.top, last))
	if v.follow && follow && v.top < last { // moving up stops following
		v.follow = false
	}
	return m, nil
}

// findNext shows the next line from line `from` (going dir) that holds the
// search, wrapping round.
func (m *Model) findNext(from, dir int) {
	v := &m.viewer
	if v.search == "" || len(v.lines) == 0 {
		return
	}
	q := strings.ToLower(v.search)
	n := len(v.lines)
	for k := 0; k < n; k++ {
		i := ((from+dir*k)%n + n) % n
		if strings.Contains(strings.ToLower(v.lines[i]), q) {
			v.match = i
			v.top = max(0, min(i-m.viewRows()/3, len(v.lines)-m.viewRows()))
			v.follow = false
			return
		}
	}
	v.match = -1
}

func (m Model) viewerView(width, rows int) (string, string) {
	v := m.viewer
	ttl := title.Render(v.title) + "  " + dim.Render(truncANSI(v.path, max(10, width-len(v.title)-40)))
	if v.size > 0 {
		ttl += dim.Render(" · " + humanSize(v.size))
		if v.read < v.size {
			ttl += dim.Render(", its last " + humanSize(v.read))
		}
	}
	if v.follow {
		ttl += " " + accentSty.Render("following")
	}
	switch {
	case v.err != "":
		return ttl, colored("bad", "can't show it: "+v.err)
	case v.at.IsZero():
		return ttl, dim.Render("reading…")
	case v.binary:
		return ttl, dim.Render(fmt.Sprintf("A binary file (%s): not shown. o opens it in $PAGER.", humanSize(v.size)))
	case len(v.lines) == 0 || len(v.lines) == 1 && v.lines[0] == "":
		return ttl, dim.Render("empty so far")
	}
	end := min(len(v.lines), v.top+rows)
	ttl += scrollNote(v.top, end, len(v.lines))
	out := make([]string, 0, end-v.top)
	for i := v.top; i < end; i++ {
		l := truncANSI(v.lines[i], width)
		if v.search != "" && !v.searching {
			l = mark(l, v.search, i == v.match)
		}
		out = append(out, l)
	}
	return ttl, strings.Join(out, "\n")
}

// mark highlights where q is in line (case aside).
func mark(line, q string, current bool) string {
	low, lq := strings.ToLower(line), strings.ToLower(q)
	if lq == "" || !strings.Contains(low, lq) || len(low) != len(line) {
		return line
	}
	st := accentSty.Reverse(true)
	if current {
		st = selSty
	}
	var b strings.Builder
	for {
		i := strings.Index(low, lq)
		if i < 0 {
			b.WriteString(line)
			return b.String()
		}
		b.WriteString(line[:i])
		b.WriteString(st.Render(line[i : i+len(lq)]))
		line, low = line[i+len(lq):], low[i+len(lq):]
	}
}

// viewerKeys is the keys line while the viewer is open.
func (m Model) viewerKeys() string {
	v := m.viewer
	if v.searching {
		return bold.Render("search: "+v.search+"▏") + "  " + dim.Render("enter find · esc cancel")
	}
	f := "f follow"
	if v.follow {
		f = "f stop following"
	}
	s := ""
	if v.search != "" {
		s = " · n/N next, previous " + v.search
	}
	return dim.Render("↑/↓ pgup/pgdn g/G move · / search" + s + " · " + f + " · o $PAGER · r reread · esc back · q quit")
}
