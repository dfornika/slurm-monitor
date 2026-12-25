package slurm

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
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
	t := c.Timeout
	if t == 0 {
		t = r.Timeout
	}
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

// Tailer reads the end of a job's output file.
type Tailer interface {
	Tail(path string, max int64) ([]byte, error)
}

// Tail reads the last max bytes of the file at path, as this user.
func (ExecRunner) Tail(path string, max int64) ([]byte, error) {
	return tailFile(path, max)
}

func tailFile(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, fmt.Errorf("%s is a directory", path)
	}
	off := max64(0, st.Size()-max)
	b := make([]byte, st.Size()-off)
	n, err := f.ReadAt(b, off)
	if err != nil && n < len(b) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	b = b[:n]
	if off > 0 { // drop the partial first line
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	return b, nil
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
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

// Tail reads logs/<the path's base name> from FS.
func (r FakeRunner) Tail(path string, max int64) ([]byte, error) {
	b, err := fs.ReadFile(r.FS, "logs/"+filepath.Base(path))
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, fs.ErrNotExist)
	}
	if int64(len(b)) > max {
		b = b[int64(len(b))-max:]
	}
	return b, nil
}

//go:embed all:testdata/demo
var demoFiles embed.FS

// Demo is a FakeRunner with the synthetic fixtures in testdata/demo.
func Demo() FakeRunner {
	sub, err := fs.Sub(demoFiles, "testdata/demo")
	if err != nil {
		panic(err)
	}
	return FakeRunner{FS: sub}
}

// DemoFiles are the demo's files, for imports: nextflow/qc-run is a
// made-up Nextflow run.
func DemoFiles() fs.FS { return Demo().FS }

// DemoRun is the demo's Nextflow run, in DemoFiles.
const DemoRun = "nextflow/qc-run"

// DemoUser is the user whose jobs are "mine" in the demo.
const DemoUser = "alice"

// NoSlurm is a Runner for a machine without Slurm's commands (a view of
// collect's snapshots, say): every command fails, saying so.
type NoSlurm struct{}

func (NoSlurm) Run(_ context.Context, c Cmd) ([]byte, error) {
	return nil, fmt.Errorf("%s is not on this machine", c.Name)
}
