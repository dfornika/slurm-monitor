package ui

import tea "charm.land/bubbletea/v2"

// Where the table is on screen: the tab bar is row 0 and the pane's top
// border row 1, so the column headings are on row 2 and the rows start on
// row 3; a row's cells start at column 2, inside the border and its blank.
const (
	headingY  = 2
	firstRowY = 3
	tableX    = 2
)

// dragState is a column heading being dragged: column `name` is resized
// by how far the mouse has moved from x, from the widths at the start.
type dragState struct {
	on    bool
	tab   tab
	name  string
	x     int
	start map[string]int
	mode  bool // the column cursor was shown before the drag
}

// tableShown: the shown tab's table is on screen (not help, the picker or
// a job's details).
func (m Model) tableShown() bool {
	return !m.help && !m.picking && !m.full()
}

// columnAt is the index of the shown column at screen column x (the space
// after a column counts as the column's), or -1.
func (m Model) columnAt(x int) int {
	at := tableX
	for i, c := range m.columns(m.tab) {
		if x >= at && x <= at+c.w {
			return i
		}
		at += c.w + 1
	}
	return -1
}

func flexIndex(cols []column) int {
	for i, c := range cols {
		if c.flex {
			return i
		}
	}
	return 0
}

// mouseClick: on a tab in the top line, open it; on a column heading, start dragging the boundary on its left
// (the column to the left resizes; the first column resizes itself); on a
// row, select it.
func (m Model) mouseClick(ms tea.Mouse) (tea.Model, tea.Cmd) {
	if ms.Button != tea.MouseLeft {
		return m, nil
	}
	if m.viewer.open {
		return m, nil
	}
	if ms.Y == 0 && !m.picking && !m.searching {
		if t := tabAt(ms.X); t >= 0 {
			m.help = false
			cmd := m.switchTab(t)
			return m, cmd
		}
		return m, nil
	}
	if top := m.detailTop(); top >= 0 && ms.Y >= top {
		cmd := m.detailClick(ms.X-2, ms.Y-top)
		return m, cmd
	}
	if !m.tableShown() {
		return m, nil
	}
	if ms.Y == headingY {
		i := m.columnAt(ms.X)
		if i < 0 {
			return m, nil
		}
		cols := m.columns(m.tab)
		owner := max(0, i-1)
		start := map[string]int{}
		for k, v := range m.colW[m.tab] {
			start[k] = v
		}
		m.drag = dragState{on: true, tab: m.tab, name: cols[owner].name, x: ms.X, start: start, mode: m.colMode}
		m.colMode, m.colCur[m.tab] = true, owner
		return m, nil
	}
	if row := ms.Y - firstRowY; row >= 0 && row < m.tableRows() {
		m.selectRow(m.top[m.tab] + row)
	}
	return m, nil
}

// mouseDrag resizes the dragged column, from its width when the drag began.
func (m *Model) mouseDrag(ms tea.Mouse) {
	d := m.drag
	if !d.on || d.tab != m.tab {
		return
	}
	fit := m.fit[m.tab]
	m.colW[m.tab] = d.start
	m.resize(m.tab, d.name, ms.X-d.x)
	if ms.X == d.x {
		m.fit[m.tab] = fit
	}
	m.colMode = true
}

// mouseRelease ends a drag; the column cursor shown for it goes too.
func (m *Model) mouseRelease() {
	if m.drag.on && !m.drag.mode {
		m.colMode = false
	}
	m.drag = dragState{}
}

// wheel moves the selection, or scrolls a job's details.
func (m *Model) wheel(ms tea.Mouse) {
	step := 3
	if ms.Button == tea.MouseWheelUp {
		step = -3
	} else if ms.Button != tea.MouseWheelDown {
		return
	}
	if m.help || m.picking {
		return
	}
	if v := &m.viewer; v.open {
		v.top = max(0, min(v.top+step, len(v.lines)-m.viewRows()))
		if step < 0 {
			v.follow = false
		}
		return
	}
	// over the panel (below the queue's pane, which starts under the tab bar)
	if top := m.detailTop(); top >= 0 && ms.Y >= top {
		if d := &m.detail; d.sub == subFiles {
			d.fileCur = max(0, min(len(d.work.entries)-1, d.fileCur+step/3))
		} else {
			d.scroll = max(0, d.scroll+step*m.scrollDir())
		}
		return
	}
	m.selectRow(m.cursor() + step)
}

// detailTop is the screen line of the job details' first line (their
// sub-tab bar), or -1 when they are not shown.
func (m Model) detailTop() int {
	switch {
	case m.viewer.open || m.help || m.picking:
		return -1
	case m.full():
		return 2 // the tab bar, the pane's top border
	case m.split():
		return 2 + m.mainH()
	}
	return -1
}

// detailClick: on a sub-tab, open it; on an entry in Files, select it, and
// open it if it was selected already. x and y are within the details.
func (m *Model) detailClick(x, y int) tea.Cmd {
	d := &m.detail
	if y == 0 {
		if s := m.subAt(x); s >= 0 {
			m.setSub(s)
			return m.pollDetail()
		}
		return nil
	}
	if d.sub != subFiles || y < 2 {
		return nil
	}
	n, rows := len(d.work.entries), m.detailRows()-2
	top := 0
	if n > rows {
		top, _ = window(0, d.fileCur, n, rows)
	}
	i := top + y - 2
	if i < 0 || i >= n {
		return nil
	}
	if i != d.fileCur {
		d.fileCur = i
		return nil
	}
	cmd, _ := m.openFile(false)
	return cmd
}
