package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	c, err := Parse("x", `
mouse = false
theme = "light"
db = "/tmp/me.db"

[poll]
queue = "20s"
priority = "10m"

[nodes]
load_meter = false
load_levels = [0.5, 0.8, 1.2]
`)
	if err != nil {
		t.Fatal(err)
	}
	if c.Mouse || c.Theme != "light" || c.DB != "/tmp/me.db" || c.Poll.Queue != 20*time.Second || c.Poll.Priority != 10*time.Minute ||
		c.Poll.Nodes != 30*time.Second || c.Poll.Job != 15*time.Second || c.Nodes.LoadMeter ||
		c.Nodes.LoadLevels[2] != 1.2 {
		t.Errorf("got %+v", c)
	}
}

func TestParseRefuses(t *testing.T) {
	for text, want := range map[string]string{
		`poll.queue = "2s"`:                     "the shortest is 5s",
		`theme = "blue"`:                        "use auto, dark or light",
		`mouse = true` + "\nmoose = 1":          "unknown setting moose",
		`[nodes]` + "\nload_level = [1]":        "unknown setting nodes.load_level",
		`[nodes]` + "\nload_levels = [1,0.5,2]": "three rising numbers",
		`poll.queue = 15`:                       "x:",
	} {
		_, err := Parse("x", text)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", text, err, want)
		}
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "none.toml")
	if c, err := Load(missing, false); err != nil || !c.Mouse {
		t.Errorf("a missing default file: %+v, %v", c, err)
	}
	if _, err := Load(missing, true); err == nil {
		t.Error("a missing --config file should be an error")
	}
	p := filepath.Join(dir, "config.toml")
	os.WriteFile(p, []byte("theme = \"dark\"\n"), 0o644)
	if c, err := Load(p, true); err != nil || c.Theme != "dark" || !c.Nodes.LoadMeter {
		t.Errorf("got %+v, %v", c, err)
	}
	t.Setenv("XDG_CONFIG_HOME", dir)
	if DefaultPath() != filepath.Join(dir, "slurm-monitor", "config.toml") {
		t.Error(DefaultPath())
	}
}

func TestDBUnderHome(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	c, err := Parse("x", `db = "~/scratch/cache.db"`)
	if err != nil || c.DB != "/home/me/scratch/cache.db" {
		t.Errorf("%q, %v", c.DB, err)
	}
}
