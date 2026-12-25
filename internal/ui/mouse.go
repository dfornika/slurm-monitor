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
	if ms.Y == 0 && !m.picking && !m.searching {
		if t := tabAt(ms.X); t >= 0 {
			m.help = false
			cmd := m.switchTab(t)
			return m, cmd
		}
		return m, nil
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
	// over the panel (below the queue's pane, which starts under the tab bar)
	if m.full() || m.split() && ms.Y >= 1+m.mainH() {
		m.detail.scroll = max(0, m.detail.scroll+step*m.scrollDir())
		return
	}
	m.selectRow(m.cursor() + step)
}
