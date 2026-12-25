// snapshot renders frames of slurm-monitor into one HTML page (ANSI
// colours as CSS), for docs and screenshots, from the demo data or from
// output saved by scripts/capture-fixtures.sh:
//
//	go run ./cmd/snapshot -o frames.html [-fixtures DIR] \
//	  'Title|TAB|WHO|FILTER|SORT|SELECT|FLAGS|ERROR'
//
// TAB is queue, nodes, history, priority or efficiency; WHO one user's jobs (* all
// users, on History); SORT and SELECT numbers (the sort order, the selected
// row); FLAGS a comma-separated list of help, picker, detail (the job
// detail panel), max (the details in the whole pane), process
// (Efficiency: the selected process's tasks), stdout,
// stderr (with detail: the job's output file), sub=NAME (with detail: the
// sub-tab info, script, files, out or err) and hours=N (History's window).
// Every part after the title may be left empty. With -text, frames are
// printed as plain text instead; with -svg DIR, each is written as
// DIR/TITLE.svg.
//
// The ANSI-to-HTML conversion is fleur's (github.com/fleur-cwl/fleur,
// tui/cmd/snapshot, MIT licence).
package main

import (
	"flag"
	"fmt"
	"html"
	iofs "io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/dfornika/slurm-monitor/internal/slurm"
	"github.com/dfornika/slurm-monitor/internal/ui"
)

var palette = []string{"#1d1f21", "#cc6666", "#7fb069", "#e6b450", "#6699cc", "#b294bb", "#5fb3b3", "#c5c8c6",
	"#707880", "#ff7b72", "#98c379", "#f0c674", "#81a2be", "#c397d8", "#8abeb7", "#ffffff"}

// the terminal's own colours
var defaultFg, defaultBg = "#c5c8c6", "#1d1f21"

var sgr = regexp.MustCompile(`\x1b\[([0-9;:]*)m|\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07`)

// style is the look of a run of text.
type style struct {
	fg, bg                  string // CSS colours, "" = the default
	bold, faint, rev, under bool
}

// colours gives the run's text and background colours ("" = none).
func (st style) colours() (fg, bg string) {
	fg, bg = defaultFg, st.bg
	if st.fg != "" {
		fg = st.fg
	}
	if st.rev {
		fg, bg = defaultBg, fg
	}
	return fg, bg
}

// runs splits SGR-coloured text into runs of one style.
func runs(s string, emit func(text string, st style)) {
	var st style
	last := 0
	flush := func(text string) {
		if text != "" {
			emit(text, st)
		}
	}
	for _, loc := range sgr.FindAllStringSubmatchIndex(s, -1) {
		flush(s[last:loc[0]])
		last = loc[1]
		if loc[2] < 0 {
			continue // not SGR
		}
		params := strings.FieldsFunc(s[loc[2]:loc[3]], func(r rune) bool { return r == ';' || r == ':' })
		if len(params) == 0 {
			params = []string{"0"}
		}
		for i := 0; i < len(params); i++ {
			n, _ := strconv.Atoi(params[i])
			switch {
			case n == 0:
				st = style{}
			case n == 1:
				st.bold = true
			case n == 2:
				st.faint = true
			case n == 4:
				st.under = true
			case n == 7:
				st.rev = true
			case n == 22:
				st.bold, st.faint = false, false
			case n == 24:
				st.under = false
			case n == 27:
				st.rev = false
			case n >= 30 && n <= 37:
				st.fg = palette[n-30]
			case n == 39:
				st.fg = ""
			case n >= 90 && n <= 97:
				st.fg = palette[n-90+8]
			case n >= 40 && n <= 47:
				st.bg = palette[n-40]
			case n >= 100 && n <= 107:
				st.bg = palette[n-100+8]
			case n == 49:
				st.bg = ""
			case (n == 38 || n == 48) && i+4 < len(params) && params[i+1] == "2":
				r, _ := strconv.Atoi(params[i+2])
				g, _ := strconv.Atoi(params[i+3])
				b, _ := strconv.Atoi(params[i+4])
				if c := fmt.Sprintf("#%02x%02x%02x", r, g, b); n == 38 {
					st.fg = c
				} else {
					st.bg = c
				}
				i += 4
			case n == 38 && i+2 < len(params) && params[i+1] == "5":
				c, _ := strconv.Atoi(params[i+2])
				if c < 16 {
					st.fg = palette[c]
				}
				i += 2
			}
		}
	}
	flush(s[last:])
}

// toHTML converts SGR-coloured text to HTML spans.
func toHTML(s string) string {
	var b strings.Builder
	runs(s, func(text string, st style) {
		color, bg := st.colours()
		css := "color:" + color
		if bg != "" {
			css += ";background:" + bg
		}
		if st.bold {
			css += ";font-weight:bold"
		}
		if st.faint {
			css += ";opacity:.6"
		}
		if st.under {
			css += ";text-decoration:underline"
		}
		b.WriteString(`<span style="` + css + `">` + html.EscapeString(text) + "</span>")
	})
	return b.String()
}

// pieces splits text into words, spaces and pieces of long words of up to
// 8 cells.
func pieces(text string) []string {
	var out []string
	cur, w, space := "", 0, false
	for _, r := range text {
		isSpace := r == ' '
		if cur != "" && (isSpace != space || (!space && w >= 8)) {
			out = append(out, cur)
			cur, w = "", 0
		}
		cur += string(r)
		w += ansi.StringWidth(string(r))
		space = isSpace
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// The SVG's grid: a cell's width and a line's height, in px, for a 14px
// monospaced font (whose advance is 0.6 of its size).
const (
	fontPx  = 14.0
	cellW   = fontPx * 0.6
	lineH   = fontPx * 1.164 // the font's ascent and descent, so box lines join
	padding = 12.0
)

// toSVG draws SGR-coloured text as an SVG image of a terminal. Each run of
// word is placed on the cell grid and stretched to its cells (textLength),
// so the columns line up in whatever monospaced font the viewer has.
func toSVG(s string, cols int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	w := float64(cols)*cellW + 2*padding
	h := float64(len(lines))*lineH + 2*padding
	var bgs, texts strings.Builder
	for y, line := range lines {
		col := 0
		top := padding + float64(y)*lineH
		runs(line, func(text string, st style) {
			n := ansi.StringWidth(text)
			x := padding + float64(col)*cellW
			col += n
			color, bg := st.colours()
			if bg != "" {
				fmt.Fprintf(&bgs, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"/>`+"\n", x, top, float64(n)*cellW+.3, lineH+.3, bg)
			}
			attrs := ""
			if st.bold {
				attrs += ` font-weight="bold"`
			}
			if st.faint {
				attrs += ` opacity=".6"`
			}
			if st.under {
				attrs += ` text-decoration="underline"`
			}
			// Each word, and each piece of up to 8 cells of a long one, has
			// its own place, so a font a little wider or narrower than the
			// grid cannot shift what follows it.
			at := 0
			for _, piece := range pieces(text) {
				if strings.TrimSpace(piece) != "" {
					pw := ansi.StringWidth(piece)
					fmt.Fprintf(&texts, `<text x="%.1f" y="%.1f" fill="%s" textLength="%.1f" lengthAdjust="spacingAndGlyphs"%s>%s</text>`+"\n",
						x+float64(at)*cellW, top+fontPx*0.928, color, float64(pw)*cellW, attrs, html.EscapeString(piece))
				}
				at += ansi.StringWidth(piece)
			}
		})
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f" font-family="'DejaVu Sans Mono',Menlo,Consolas,'Liberation Mono',monospace" font-size="%.0f" xml:space="preserve">
<rect width="100%%" height="100%%" rx="8" fill="%s"/>
%s%s</svg>
`, w, h, w, h, fontPx, defaultBg, bgs.String(), texts.String())
}

func main() {
	out := flag.String("o", "frames.html", "output HTML file")
	width := flag.Int("width", 120, "terminal columns")
	height := flag.Int("height", 30, "terminal rows")
	light := flag.Bool("light", false, "the theme for a light background")
	fixtures := flag.String("fixtures", "", "read the command output saved in `DIR` (default: the demo data)")
	text := flag.Bool("text", false, "print the frames as plain text instead")
	svgDir := flag.String("svg", "", "write each frame as an SVG image in `DIR`, named for its title, instead")
	flag.Parse()
	if *light {
		defaultFg, defaultBg = "#24292f", "#ffffff"
	}
	var r slurm.Runner = slurm.Demo()
	me, mode := slurm.DemoUser, "demo: made-up data"
	dir, err := os.MkdirTemp("", "slurm-monitor-snapshot-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer os.RemoveAll(dir)
	db := dir + "/cache.db"
	var files iofs.FS = slurm.DemoFiles()
	if _, err := ui.Import(db, files, slurm.DemoRun); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *fixtures != "" {
		r, me, mode, files = slurm.FakeRunner{FS: os.DirFS(*fixtures)}, "", "replaying "+*fixtures, nil
	}

	var page strings.Builder
	page.WriteString(`<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>slurm-monitor frames</title><style>
body{background:#111;color:#ddd;font-family:system-ui,sans-serif;margin:16px}
h2{font-size:15px;font-weight:600;margin:24px 0 8px}
pre{background:` + defaultBg + `;padding:12px;border-radius:8px;overflow-x:auto;font:12px/1.25 ui-monospace,Menlo,Consolas,monospace}
</style><h1 style="font-size:18px">slurm-monitor · rendered frames</h1>
<p style="font-size:13px;opacity:.7">Each frame is the TUI's own rendering of the data named above it.</p>`)
	for _, spec := range flag.Args() {
		f := strings.Split(spec, "|")
		for len(f) < 8 {
			f = append(f, "")
		}
		sortN, _ := strconv.Atoi(f[4])
		sel, _ := strconv.Atoi(f[5])
		o := ui.SnapshotOptions{
			Width: *width, Height: *height, Now: time.Date(2026, 12, 25, 10, 30, 0, 0, time.Local),
			Me: me, Mode: mode, Tab: f[1], Who: f[2], Query: f[3], Sort: sortN, Select: sel,
			Error: f[7], Light: *light, Cache: db, Files: files,
		}
		for _, flag := range strings.Split(f[6], ",") {
			switch {
			case flag == "help":
				o.Help = true
			case flag == "picker":
				o.Picker = true
			case flag == "process":
				o.Process = true
			case flag == "detail":
				o.Detail = true
			case flag == "max":
				o.Detail, o.DetailMax = true, true
			case strings.HasPrefix(flag, "sub="):
				o.Detail, o.Sub = true, strings.TrimPrefix(flag, "sub=")
			case flag == "stdout" || flag == "stderr":
				o.Detail, o.Log = true, flag
			case strings.HasPrefix(flag, "hours="):
				o.Hours, _ = strconv.Atoi(strings.TrimPrefix(flag, "hours="))
			}
		}
		frame := ui.Snapshot(r, o)
		if *text {
			fmt.Printf("== %s ==\n%s\n\n", f[0], ansi.Strip(frame))
			continue
		}
		if *svgDir != "" {
			name := filepath.Join(*svgDir, f[0]+".svg")
			if err := os.WriteFile(name, []byte(toSVG(frame, *width)), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println(name)
			continue
		}
		page.WriteString("<h2>" + html.EscapeString(f[0]) + "</h2><pre>" + toHTML(frame) + "</pre>\n")
	}
	if *text || *svgDir != "" {
		return
	}
	if err := os.WriteFile(*out, []byte(page.String()), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
