// slurm-monitor is a terminal view of a Slurm cluster: the job queue and the
// nodes. It only reads, through the usual client commands (squeue, sinfo),
// and needs no special privileges.
//
//	slurm-monitor                  watch this cluster
//	slurm-monitor --demo           made-up data, to try it without Slurm
//	slurm-monitor --fixtures DIR   replay output saved by scripts/capture-fixtures.sh
//
// Settings are read from ~/.config/slurm-monitor/config.toml when it exists
// (see the README); flags win over it.
package main

import (
	"cmp"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/user"

	tea "charm.land/bubbletea/v2"

	"github.com/dfornika/slurm-monitor/internal/config"
	"github.com/dfornika/slurm-monitor/internal/slurm"
	"github.com/dfornika/slurm-monitor/internal/ui"
)

// version is set when a release is built (-ldflags "-X main.version=...").
var version = "dev"

func main() {
	demo := flag.Bool("demo", false, "show made-up data instead of running Slurm's commands")
	fixtures := flag.String("fixtures", "", "replay the command output saved in `DIR` by scripts/capture-fixtures.sh")
	noMouse := flag.Bool("no-mouse", false, "leave the mouse to the terminal (M switches it in the monitor too)")
	confPath := flag.String("config", "", "read settings from `FILE` (default "+config.DefaultPath()+", if it exists)")
	theme := flag.String("theme", "", "colours for a `THEME`: auto (follow the terminal), dark or light")
	showVersion := flag.Bool("version", false, "show the version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: slurm-monitor [--demo | --fixtures DIR] [--config FILE]\n\n"+
			"Watch a Slurm cluster's queue and nodes. Only reads (squeue, sinfo).\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() > 0 {
		fail(fmt.Errorf("unexpected argument %q", flag.Arg(0)))
	}
	if *showVersion {
		fmt.Println("slurm-monitor", version)
		return
	}

	set := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { set[f.Name] = true })
	conf, err := config.Load(cmp.Or(*confPath, config.DefaultPath()), *confPath != "")
	if err != nil {
		fail(err)
	}
	if set["no-mouse"] {
		conf.Mouse = !*noMouse
	}
	if set["theme"] {
		switch *theme {
		case "auto", "dark", "light":
			conf.Theme = *theme
		default:
			fail(fmt.Errorf("--theme %q: use auto, dark or light", *theme))
		}
	}

	o := ui.Options{Me: currentUser(), Mouse: conf.Mouse, Theme: conf.Theme,
		QueueEvery: conf.Poll.Queue, NodesEvery: conf.Poll.Nodes, PriorityEvery: conf.Poll.Priority, JobEvery: conf.Poll.Job,
		LoadMeter: conf.Nodes.LoadMeter, LoadLevels: [3]float64(conf.Nodes.LoadLevels)}
	switch {
	case *demo && *fixtures != "":
		fail(fmt.Errorf("use --demo or --fixtures, not both"))
	case *demo:
		o.Runner, o.Me, o.Mode = slurm.Demo(), slurm.DemoUser, "demo: made-up data"
	case *fixtures != "":
		if _, err := os.Stat(*fixtures); err != nil {
			fail(err)
		}
		o.Runner, o.Mode = slurm.FakeRunner{FS: os.DirFS(*fixtures)}, "replaying "+*fixtures
	default:
		if _, err := exec.LookPath("squeue"); err != nil {
			fail(fmt.Errorf("squeue is not on PATH; on a laptop, try --demo"))
		}
		o.Runner = slurm.ExecRunner{}
	}

	if _, err := tea.NewProgram(ui.New(o), programOptions(os.Environ())...).Run(); err != nil {
		fail(err)
	}
}

func currentUser() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return os.Getenv("USER")
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "slurm-monitor:", err)
	os.Exit(1)
}
