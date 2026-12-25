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
// stderr (with detail: the job's output file) and hours=N (History's
// window). Every part after the title may be left empty. With -text,
// frames are printed as plain text instead.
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

// toHTML converts SGR-coloured text to HTML spans.
func toHTML(s string) string {
	var b strings.Builder
	fg, bgc := "", "" // CSS colours, "" = the default
	bold, faint, rev, under := false, false, false, false
	open := false
	last := 0
	flush := func(text string) {
		if text == "" {
			return
		}
		if open {
			b.WriteString("</span>")
			open = false
		}
		color, bg := defaultFg, bgc
		if fg != "" {
			color = fg
		}
		if rev {
			color, bg = defaultBg, color
		}
		style := "color:" + color
		if bg != "" {
			style += ";background:" + bg
		}
		if bold {
			style += ";font-weight:bold"
		}
		if faint {
			style += ";opacity:.6"
		}
		if under {
			style += ";text-decoration:underline"
		}
		b.WriteString(`<span style="` + style + `">`)
		open = true
		b.WriteString(html.EscapeString(text))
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
				fg, bgc, bold, faint, rev, under = "", "", false, false, false, false
			case n == 1:
				bold = true
			case n == 2:
				faint = true
			case n == 4:
				under = true
			case n == 7:
				rev = true
			case n == 22:
				bold, faint = false, false
			case n == 24:
				under = false
			case n == 27:
				rev = false
			case n >= 30 && n <= 37:
				fg = palette[n-30]
			case n == 39:
				fg = ""
			case n >= 90 && n <= 97:
				fg = palette[n-90+8]
			case n == 49:
				bgc = ""
			case (n == 38 || n == 48) && i+4 < len(params) && params[i+1] == "2":
				r, _ := strconv.Atoi(params[i+2])
				g, _ := strconv.Atoi(params[i+3])
				b, _ := strconv.Atoi(params[i+4])
				if c := fmt.Sprintf("#%02x%02x%02x", r, g, b); n == 38 {
					fg = c
				} else {
					bgc = c
				}
				i += 4
			case n == 38 && i+2 < len(params) && params[i+1] == "5":
				c, _ := strconv.Atoi(params[i+2])
				if c < 16 {
					fg = palette[c]
				}
				i += 2
			}
		}
	}
	flush(s[last:])
	if open {
		b.WriteString("</span>")
	}
	return b.String()
}

func main() {
	out := flag.String("o", "frames.html", "output HTML file")
	width := flag.Int("width", 120, "terminal columns")
	height := flag.Int("height", 30, "terminal rows")
	light := flag.Bool("light", false, "the theme for a light background")
	fixtures := flag.String("fixtures", "", "read the command output saved in `DIR` (default: the demo data)")
	text := flag.Bool("text", false, "print the frames as plain text instead")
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
		page.WriteString("<h2>" + html.EscapeString(f[0]) + "</h2><pre>" + toHTML(frame) + "</pre>\n")
	}
	if *text {
		return
	}
	if err := os.WriteFile(*out, []byte(page.String()), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
