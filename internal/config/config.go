// Package config reads slurm-monitor's optional settings file, a TOML file
// at $XDG_CONFIG_HOME/slurm-monitor/config.toml (~/.config/... by default).
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// MinPoll is the shortest poll interval allowed, to keep the load on
// slurmctld low.
const MinPoll = 5 * time.Second

// Config holds the settings. Load fills in defaults for what the file leaves
// out.
type Config struct {
	Mouse bool   `toml:"mouse"`
	Theme string `toml:"theme"` // auto, dark or light
	DB    string `toml:"db"`    // the cache file, or "" for the usual place
	From  string `toml:"from"`  // views: show collect's snapshots in this directory
	// Nextflow: "auto" (a job whose work dir holds .command.run is a
	// Nextflow task: its details show its script and files), "on", "off"
	Nextflow   string     `toml:"nextflow"`
	Poll       Poll       `toml:"poll"`
	Nodes      Nodes      `toml:"nodes"`
	Collect    Collect    `toml:"collect"`
	Efficiency Efficiency `toml:"efficiency"`
	Viewer     Viewer     `toml:"viewer"`
}

// Viewer is the file viewer's settings.
type Viewer struct {
	MaxMB int `toml:"max_mb"` // how much of a file's end it reads
}

// Efficiency are the Efficiency tab's settings.
type Efficiency struct {
	Days int `toml:"days"` // the window it starts with, in days; 0 for all time
}

// Collect are `slurm-monitor collect`'s settings (it polls at Poll's
// intervals too).
type Collect struct {
	Dir          string `toml:"dir"`           // where the snapshots go, "" for the usual place
	HistoryHours int    `toml:"history_hours"` // the history snapshot's window
}

// Poll is how often each view reruns its command while it is shown.
type Poll struct {
	Queue    time.Duration `toml:"queue"`
	Nodes    time.Duration `toml:"nodes"`
	Priority time.Duration `toml:"priority"`
	Job      time.Duration `toml:"job"`     // an open job's details
	History  time.Duration `toml:"history"` // collect: sacct for every user's jobs
}

// Nodes are the Nodes tab's settings.
type Nodes struct {
	LoadMeter bool `toml:"load_meter"`
	// LoadLevels are where the meter turns from green to yellow, yellow to
	// orange and orange to red, as load divided by the node's CPUs.
	LoadLevels []float64 `toml:"load_levels"`
}

// Default is the settings with no file.
func Default() Config {
	return Config{
		Mouse: true,
		Theme: "auto",
		Poll: Poll{Queue: 15 * time.Second, Nodes: 30 * time.Second, Priority: 5 * time.Minute, Job: 15 * time.Second,
			History: 10 * time.Minute},
		Collect:    Collect{HistoryHours: 24},
		Efficiency: Efficiency{Days: 30},
		Nextflow:   "auto",
		Viewer:     Viewer{MaxMB: 4},
		Nodes:      Nodes{LoadMeter: true, LoadLevels: []float64{0.7, 0.9, 1.0}},
	}
}

// DefaultPath is where Load looks when no path is given, or "" when there
// is no home directory.
func DefaultPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "slurm-monitor", "config.toml")
}

// Load reads the file at path over the defaults. A missing file is no
// error when must is false (the default path); it is when the path was
// asked for.
func Load(path string, must bool) (Config, error) {
	c := Default()
	if path == "" {
		return c, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) && !must {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	return Parse(path, string(b))
}

// Parse reads settings from text (from the file named name) over the
// defaults, and checks them.
func Parse(name, text string) (Config, error) {
	c := Default()
	md, err := toml.Decode(text, &c)
	if err != nil {
		return Default(), fmt.Errorf("%s: %w", name, err)
	}
	if u := md.Undecoded(); len(u) > 0 {
		keys := make([]string, len(u))
		for i, k := range u {
			keys[i] = k.String()
		}
		return Default(), fmt.Errorf("%s: unknown setting %s", name, strings.Join(keys, ", "))
	}
	for _, p := range []*string{&c.DB, &c.From, &c.Collect.Dir} {
		if rest, ok := strings.CutPrefix(*p, "~/"); ok {
			if home, err := os.UserHomeDir(); err == nil {
				*p = filepath.Join(home, rest)
			}
		}
	}
	if err := c.check(); err != nil {
		return Default(), fmt.Errorf("%s: %w", name, err)
	}
	return c, nil
}

func (c Config) check() error {
	switch c.Theme {
	case "auto", "dark", "light":
	default:
		return fmt.Errorf("theme = %q: use auto, dark or light", c.Theme)
	}
	for _, p := range []struct {
		key string
		d   time.Duration
	}{{"poll.queue", c.Poll.Queue}, {"poll.nodes", c.Poll.Nodes}, {"poll.priority", c.Poll.Priority}, {"poll.job", c.Poll.Job}, {"poll.history", c.Poll.History}} {
		if p.d < MinPoll {
			return fmt.Errorf("%s = %s: the shortest is %s", p.key, p.d, MinPoll)
		}
	}
	if h := c.Collect.HistoryHours; h < 1 || h > 24*31 {
		return fmt.Errorf("collect.history_hours = %d: give 1 to 744", h)
	}
	switch c.Nextflow {
	case "auto", "on", "off":
	default:
		return fmt.Errorf("nextflow = %q: use auto, on or off", c.Nextflow)
	}
	if c.Viewer.MaxMB < 1 || c.Viewer.MaxMB > 1024 {
		return fmt.Errorf("viewer.max_mb = %d: give 1 to 1024", c.Viewer.MaxMB)
	}
	if c.Efficiency.Days < 0 {
		return fmt.Errorf("efficiency.days = %d: give 0 (all time) or more", c.Efficiency.Days)
	}
	l := c.Nodes.LoadLevels
	if len(l) != 3 || !(0 < l[0] && l[0] <= l[1] && l[1] <= l[2]) {
		return fmt.Errorf("nodes.load_levels = %v: give three rising numbers above 0, such as [0.7, 0.9, 1.0]", l)
	}
	return nil
}

// DefaultSnapshotDir is where collect writes, and --from looks, by default:
// $XDG_DATA_HOME/slurm-monitor/snapshots (~/.local/share/...).
func DefaultSnapshotDir() string {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dir, "slurm-monitor", "snapshots")
}
