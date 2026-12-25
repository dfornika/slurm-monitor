package slurm

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDuration(t *testing.T) {
	for _, c := range []struct {
		in   string
		want time.Duration
		ok   bool
	}{
		{"0:00", 0, true},
		{"5:07", 5*time.Minute + 7*time.Second, true},
		{"2:31:28", 2*time.Hour + 31*time.Minute + 28*time.Second, true},
		{"1-23:24:58", 47*time.Hour + 24*time.Minute + 58*time.Second, true},
		{"7-00:00:00", 7 * 24 * time.Hour, true},
		{"UNLIMITED", 0, false},
		{"INVALID", 0, false},
		{"N/A", 0, false},
		{"", 0, false},
	} {
		got, ok := Duration(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("Duration(%q) = %v, %v; want %v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestParseQueue(t *testing.T) {
	in := "101|101|cpu|alice|lab|normal|RUNNING|1:02:03|UNLIMITED|2|16|8G|2026-12-25T08:00:00|2026-12-25T08:01:00|5000|node[01-02]|align|reads|\n" +
		"200|200_[3-9]|gpu|bob|lab|high|PENDING|0:00|1-00:00:00|1-4|4|2G|2026-12-25T09:00:00|N/A|4000|(Priority)|scan|\n" +
		"\n" +
		"broken line\n"
	jobs, err := ParseQueue([]byte(in))
	if pe, ok := err.(*ParseError); !ok || pe.Bad != 1 {
		t.Fatalf("err = %v, want 1 bad line", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("got %d jobs", len(jobs))
	}
	a, b := jobs[0], jobs[1]
	if a.Name != "align|reads" {
		t.Errorf("a name with | in it: %q", a.Name)
	}
	if a.Limit != -1 || a.Used != time.Hour+2*time.Minute+3*time.Second || a.CPUs != 16 || a.Reason != "node[01-02]" {
		t.Errorf("job a: %+v", a)
	}
	if b.DisplayID != "200_[3-9]" || b.NodeCount() != 1 || !b.Start.IsZero() || b.Priority != 4000 || b.QOS != "high" {
		t.Errorf("job b: %+v", b)
	}
}

func TestParseNodes(t *testing.T) {
	in := "n1|cpu|mixed|8/8/0/16|7.50|64000|32000|20000|(null)|avx2|none|\n" +
		"n1|debug|mixed|8/8/0/16|7.50|64000|32000|20000|(null)|avx2|none|\n" +
		"n2|cpu|drained*|0/0/16/16|N/A|64000|0|N/A|gpu:2|avx2|disk | errors [root@2026-12-23T09:14:02]|\n"
	nodes, err := ParseNodes([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 {
		t.Fatalf("got %d nodes", len(nodes))
	}
	n1, n2 := nodes[0], nodes[1]
	if strings.Join(n1.Partitions, ",") != "cpu,debug" || n1.CPUsAlloc != 8 || n1.CPUsTotal != 16 || n1.Load != 7.5 || n1.Gres != "" || n1.Reason != "" {
		t.Errorf("n1: %+v", n1)
	}
	if n2.BaseState() != "drained" || n2.Load != -1 || n2.FreeMemMB != -1 || n2.CPUsOther != 16 || n2.Gres != "gpu:2" ||
		n2.Reason != "disk | errors [root@2026-12-23T09:14:02]" {
		t.Errorf("n2: %+v", n2)
	}
}

func TestParseOneliner(t *testing.T) {
	in := "NodeName=n2 Arch=x86_64 CoresPerSocket=8 State=DOWN* OS=Linux 3.10.0-1160.el7 #1 SMP Reason=Not responding [slurm@2026-12-24T22:05:11]\n"
	recs := ParseOneliner([]byte(in))
	if len(recs) != 1 {
		t.Fatalf("got %d records", len(recs))
	}
	r := recs[0]
	if r.Get("NodeName") != "n2" || r.Get("OS") != "Linux 3.10.0-1160.el7 #1 SMP" || r.Get("Reason") != "Not responding [slurm@2026-12-24T22:05:11]" {
		t.Errorf("record: %+v", r)
	}
}

func TestParseVersion(t *testing.T) {
	if v := ParseVersion([]byte("slurm 20.11.8\n")); v != "20.11.8" {
		t.Errorf("got %q", v)
	}
}

// The demo fixtures read cleanly.
func TestDemo(t *testing.T) {
	r := Demo()
	b, err := r.Run(context.Background(), QueueCmd)
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := ParseQueue(b)
	if err != nil || len(jobs) < 30 {
		t.Fatalf("%d jobs, %v", len(jobs), err)
	}
	b, err = r.Run(context.Background(), NodesCmd)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := ParseNodes(b)
	if err != nil || len(nodes) != 16 {
		t.Fatalf("%d nodes, %v", len(nodes), err)
	}
	b, _ = r.Run(context.Background(), VersionCmd)
	if v := ParseVersion(b); v != "20.11.8" {
		t.Errorf("version %q", v)
	}
}

// scripts/capture-fixtures.sh asks for exactly what the monitor asks for,
// so its files can be replayed with --fixtures.
func TestCaptureScriptMatches(t *testing.T) {
	b, err := os.ReadFile("../../scripts/capture-fixtures.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(b)
	for _, c := range []Cmd{VersionCmd, QueueCmd, NodesCmd} {
		var args []string
		for _, a := range c.Args {
			if strings.ContainsAny(a, "|,") {
				a = "'" + a + "'"
			}
			args = append(args, a)
		}
		line := c.Name + " " + strings.Join(args, " ") + " > \"$out/" + c.Fixture + "\""
		if !strings.Contains(script, line) {
			t.Errorf("the capture script has no line\n  %s", line)
		}
	}
}

func TestExecRunner(t *testing.T) {
	r := ExecRunner{}
	out, err := r.Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "echo $SLURM_TIME_FORMAT"}})
	if err != nil || strings.TrimSpace(string(out)) != "standard" {
		t.Errorf("got %q, %v", out, err)
	}
	_, err = r.Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "echo 'squeue: error: slurm_load_jobs error' >&2; exit 1"}})
	if err == nil || err.Error() != "sh: squeue: error: slurm_load_jobs error" {
		t.Errorf("error: %v", err)
	}
	_, err = ExecRunner{Timeout: 50 * time.Millisecond}.Run(context.Background(), Cmd{Name: "sleep", Args: []string{"5"}})
	if err == nil || !strings.Contains(err.Error(), "no answer after") {
		t.Errorf("timeout: %v", err)
	}
}
