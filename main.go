// slurm-monitor is a terminal view of a Slurm cluster: the job queue and the
// nodes. It only reads, through the usual client commands (squeue, sinfo),
// and needs no special privileges.
//
//	slurm-monitor                  watch this cluster
//	slurm-monitor --demo           made-up data, to try it without Slurm
//	slurm-monitor --fixtures DIR   replay output saved by scripts/capture-fixtures.sh
//	slurm-monitor import PATH...   keep a Nextflow run's traces in the cache
//
// Settings are read from ~/.config/slurm-monitor/config.toml when it exists
// (see the README); flags win over it.
package main

import (
	"cmp"
	"flag"
	"fmt"
	iofs "io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/dfornika/slurm-monitor/internal/cache"
	"github.com/dfornika/slurm-monitor/internal/config"
	"github.com/dfornika/slurm-monitor/internal/slurm"
	"github.com/dfornika/slurm-monitor/internal/ui"
)

// version is set when a release is built (-ldflags "-X main.version=...").
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "import" {
		os.Exit(importCmd(os.Args[2:]))
	}
	demo := flag.Bool("demo", false, "show made-up data instead of running Slurm's commands")
	fixtures := flag.String("fixtures", "", "replay the command output saved in `DIR` by scripts/capture-fixtures.sh")
	db := flag.String("db", "", "the cache `FILE` (Efficiency; default "+cache.DefaultPath()+"); best on a local disk if NFS locking fails")
	noMouse := flag.Bool("no-mouse", false, "leave the mouse to the terminal (M switches it in the monitor too)")
	confPath := flag.String("config", "", "read settings from `FILE` (default "+config.DefaultPath()+", if it exists)")
	theme := flag.String("theme", "", "colours for a `THEME`: auto (follow the terminal), dark or light")
	showVersion := flag.Bool("version", false, "show the version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: slurm-monitor [--demo | --fixtures DIR] [--db FILE] [--config FILE]\n"+
			"       slurm-monitor import [--db FILE] [--config FILE] PATH...\n\n"+
			"Watch a Slurm cluster: queue, nodes, history, priority, and what Nextflow\n"+
			"processes asked for against what they used. Only reads from Slurm.\n\n")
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
	conf, err := loadConfig(*confPath)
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

	o := ui.Options{Me: currentUser(), Mouse: conf.Mouse, Theme: conf.Theme, Cache: cmp.Or(*db, conf.DB, cache.DefaultPath()),
		QueueEvery: conf.Poll.Queue, NodesEvery: conf.Poll.Nodes, PriorityEvery: conf.Poll.Priority, JobEvery: conf.Poll.Job,
		LoadMeter: conf.Nodes.LoadMeter, LoadLevels: [3]float64(conf.Nodes.LoadLevels)}
	switch {
	case *demo && *fixtures != "":
		fail(fmt.Errorf("use --demo or --fixtures, not both"))
	case *demo:
		o.Runner, o.Me, o.Mode = slurm.Demo(), slurm.DemoUser, "demo: made-up data"
		// a cache of its own, with the made-up Nextflow run in it
		dir, err := os.MkdirTemp("", "slurm-monitor-demo-")
		if err != nil {
			fail(err)
		}
		defer os.RemoveAll(dir)
		o.Cache, o.Files = filepath.Join(dir, "cache.db"), slurm.DemoFiles()
		if _, err := importInto(o.Cache, o.Files, slurm.DemoRun); err != nil {
			fail(err)
		}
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

// importCmd is `slurm-monitor import`: read the Nextflow traces under each
// path (a trace.txt, a run's launch or work dir, a task's work dir) into
// the cache.
func importCmd(args []string) int {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	db := fs.String("db", "", "the cache `FILE` (default "+cache.DefaultPath()+")")
	confPath := fs.String("config", "", "read settings (db) from `FILE` (default "+config.DefaultPath()+", if it exists)")
	again := fs.Bool("again", false, "import every path imported before again (for new tasks in runs still going)")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: slurm-monitor import [--db FILE] [--config FILE] PATH...\n"+
			"       slurm-monitor import [--db FILE] [--config FILE] --again\n\n"+
			"Keep the Nextflow traces under each PATH (a trace.txt, a run's launch or work dir,\n"+
			"or a task's work dir) in the cache, for the Efficiency tab.\n\n")
		fs.PrintDefaults()
	}
	fs.Parse(args)
	if fs.NArg() == 0 && !*again {
		fs.Usage()
		return 2
	}
	conf, err := loadConfig(*confPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "slurm-monitor:", err)
		return 1
	}
	path := cmp.Or(*db, conf.DB, cache.DefaultPath())
	status := 0
	if *again {
		note, err := ui.ImportAgain(path, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, "slurm-monitor:", err)
			status = 1
		} else {
			fmt.Println(note)
		}
	}
	for _, p := range fs.Args() {
		note, err := importInto(path, nil, p)
		if err != nil {
			fmt.Fprintln(os.Stderr, "slurm-monitor:", err)
			status = 1
			continue
		}
		fmt.Println(note)
	}
	return status
}

// importInto reads the traces under p (in files, or the file system when
// nil) into the cache at db.
func importInto(db string, files iofs.FS, p string) (string, error) {
	return ui.Import(db, files, p)
}

// loadConfig reads the settings file at path, or at the usual place when
// path is "" (where it need not exist).
func loadConfig(path string) (config.Config, error) {
	return config.Load(cmp.Or(path, config.DefaultPath()), path != "")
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
