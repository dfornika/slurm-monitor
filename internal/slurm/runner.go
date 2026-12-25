package slurm

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Runner runs a command and returns what it printed.
type Runner interface {
	Run(ctx context.Context, c Cmd) ([]byte, error)
}

// ExecRunner runs the real commands, which must be on PATH.
type ExecRunner struct {
	Timeout time.Duration // per command; 0 = 30 s
}

func (r ExecRunner) Run(ctx context.Context, c Cmd) ([]byte, error) {
	t := r.Timeout
	if t == 0 {
		t = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	// times as 2026-12-25T10:00:00 whatever the user's own setting
	cmd.Env = append(os.Environ(), "SLURM_TIME_FORMAT=standard")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, fmt.Errorf("%s: no answer after %s", c.Name, t)
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if i := strings.IndexByte(msg, '\n'); i >= 0 {
			msg = msg[:i]
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s: %s", c.Name, msg)
	}
	return stdout.Bytes(), nil
}

// FakeRunner answers each command with its fixture file from FS (as saved by
// scripts/capture-fixtures.sh), for the demo and for tests.
type FakeRunner struct {
	FS fs.FS
}

func (r FakeRunner) Run(_ context.Context, c Cmd) ([]byte, error) {
	b, err := fs.ReadFile(r.FS, c.Fixture)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: no fixture %s", c.Name, c.Fixture)
	}
	return b, err
}

//go:embed testdata/demo
var demoFiles embed.FS

// Demo is a FakeRunner with the synthetic fixtures in testdata/demo.
func Demo() FakeRunner {
	sub, err := fs.Sub(demoFiles, "testdata/demo")
	if err != nil {
		panic(err)
	}
	return FakeRunner{FS: sub}
}

// DemoUser is the user whose jobs are "mine" in the demo.
const DemoUser = "alice"
