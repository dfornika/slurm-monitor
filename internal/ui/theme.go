package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// The palette and the way it is applied follow fleur's TUI
// (github.com/fleur-cwl/fleur, tui/internal/ui/theme.go, MIT licence).

// palette is the theme's colours for one terminal background. They are
// given in full; Bubble Tea reduces them to what the terminal can show (as
// in tmux without true colour).
type palette struct {
	accent, muted, border, track, selBg, selFg string
	kind                                       map[string]string
	load                                       [4]string
}

// The kinds of state, each with its colour: ok (idle node, finished job),
// busy (running, mixed), full (allocated node), wait (pending), warn
// (draining, suspended), bad (down, failed), off (cancelled, powered off).
// load is the LOAD meter's green, yellow, orange and red: fleur's green and
// red, with a yellow and an orange of ours that stay apart from them, and
// from each other, in 256 colours too.
var darkPalette = palette{
	accent: "#F5B83D", muted: "#8B93A7", border: "#4C566A", track: "#4C566A",
	selBg: "#323C55", selFg: "#FFFFFF",
	kind: map[string]string{
		"ok": "#8CC265", "busy": "#F5B83D", "full": "#5CC2B8", "wait": "#7AA2D6",
		"warn": "#C08BE0", "bad": "#F0716B", "off": "#8B93A7",
	},
	load: [4]string{"#8CC265", "#E8D25A", "#F08A4B", "#F0716B"},
}

var lightPalette = palette{
	accent: "#A86200", muted: "#667085", border: "#B4BBC8", track: "#C4CAD6",
	selBg: "#DCE4F5", selFg: "#111827",
	kind: map[string]string{
		"ok": "#3B7F2B", "busy": "#A86200", "full": "#13756F", "wait": "#3A6EA5",
		"warn": "#8746B0", "bad": "#C8322B", "off": "#667085",
	},
	load: [4]string{"#3B7F2B", "#9C7A00", "#C8540A", "#B91C1C"},
}

// The styles, set by applyTheme (from the event loop only).
var (
	bold = lipgloss.NewStyle().Bold(true)

	dim, title, head, selSty, tabOn, borderSty, trackSty, accentSty lipgloss.Style

	kindSty map[string]lipgloss.Style
	loadSty [4]lipgloss.Style
)

func init() { applyTheme(true, true) }

// applyTheme sets the styles for a dark or light background. Without at
// least 256 colours (rich false) selections use reverse video, as a
// background tint may be invisible or absent.
func applyTheme(dark, rich bool) {
	p := lightPalette
	if dark {
		p = darkPalette
	}
	fg := fgStyle
	dim, title, head = fg(p.muted), fg(p.accent).Bold(true), fg(p.muted).Bold(true)
	accentSty = fg(p.accent)
	borderSty, trackSty = fg(p.border), fg(p.track)
	selSty = fg(p.selFg).Background(lipgloss.Color(p.selBg)).Bold(true)
	tabOn = fg(p.accent).Background(lipgloss.Color(p.selBg)).Bold(true)
	if !rich {
		selSty = lipgloss.NewStyle().Reverse(true)
		tabOn = selSty
	}
	kindSty = map[string]lipgloss.Style{}
	for k, c := range p.kind {
		kindSty[k] = fg(c)
	}
	for i, c := range p.load {
		loadSty[i] = fg(c)
	}
}

// onSelection renders s, which may hold coloured parts, as the selected
// row: the selection's style is set again after each part ends, so the
// parts keep their colours on the selection's background.
func onSelection(s string) string {
	on, _, _ := strings.Cut(selSty.Render("x"), "x")
	if on == "" {
		return s
	}
	s = strings.ReplaceAll(s, "\x1b[0m", "\x1b[m")
	return on + strings.ReplaceAll(s, "\x1b[m", "\x1b[m"+on) + "\x1b[m"
}

// fgStyle is text in colour c.
func fgStyle(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }

// richProfile: the terminal has 256 colours or more.
func richProfile(p colorprofile.Profile) bool { return p >= colorprofile.ANSI256 }

func colored(kind, s string) string {
	if st, ok := kindSty[kind]; ok {
		return st.Render(s)
	}
	return s
}

// jobKind is the colour kind of a job state (squeue's long form).
func jobKind(state string) string {
	switch state {
	case "RUNNING":
		return "busy"
	case "PENDING":
		return "wait"
	case "COMPLETING", "CONFIGURING", "RESIZING", "SIGNALING", "STAGE_OUT":
		return "full"
	case "COMPLETED":
		return "ok"
	case "FAILED", "TIMEOUT", "NODE_FAIL", "OUT_OF_MEMORY", "BOOT_FAIL", "DEADLINE":
		return "bad"
	case "SUSPENDED", "PREEMPTED", "REQUEUED", "REQUEUE_FED", "REQUEUE_HOLD", "RESV_DEL_HOLD", "STOPPED", "SPECIAL_EXIT":
		return "warn"
	}
	return "off"
}

// nodeKind is the colour kind of a node's base state (slurm.BaseNodeState).
func nodeKind(base string) string {
	switch base {
	case "idle":
		return "ok"
	case "mixed":
		return "busy"
	case "allocated", "completing":
		return "full"
	case "draining", "drained", "reserved", "maint":
		return "warn"
	case "down", "fail", "failing", "unknown", "no_respond", "not_responding":
		return "bad"
	}
	return "off"
}
