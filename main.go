// slurm-monitor is a terminal view of a Slurm cluster: the job queue and the
// nodes. It only reads, through the usual client commands (squeue, sinfo),
// and needs no special privileges.
//
//	slurm-monitor                  watch this cluster
//	slurm-monitor --demo           made-up data, to try it without Slurm
//	slurm-monitor --fixtures DIR   replay output saved by scripts/capture-fixtures.sh
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/user"

	tea "charm.land/bubbletea/v2"

	"github.com/dfornika/slurm-monitor/internal/slurm"
	"github.com/dfornika/slurm-monitor/internal/ui"
)

// version is set when a release is built (-ldflags "-X main.version=...").
var version = "dev"

func main() {
	demo := flag.Bool("demo", false, "show made-up data instead of running Slurm's commands")
	fixtures := flag.String("fixtures", "", "replay the command output saved in `DIR` by scripts/capture-fixtures.sh")
	noMouse := flag.Bool("no-mouse", false, "leave the mouse to the terminal (M switches it in the monitor too)")
	showVersion := flag.Bool("version", false, "show the version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: slurm-monitor [--demo | --fixtures DIR]\n\n"+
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

	o := ui.Options{Me: currentUser(), Mouse: !*noMouse}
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
