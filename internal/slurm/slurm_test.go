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
	b, _ = r.Run(context.Background(), JobCmd("48107"))
	if rec := JobRecord(ParseOneliner(b), "48107"); rec.Get("StdOut") == "" {
		t.Errorf("no StdOut for 48107: %v", rec)
	}
	b, _ = r.Run(context.Background(), HistoryCmd("alice", 24))
	if hist, err := ParseHistory(b); err != nil || len(hist) < 40 {
		t.Errorf("%d history jobs, %v", len(hist), err)
	}
	b, _ = r.Run(context.Background(), PriorityCmd)
	if ps, err := ParsePriority(b); err != nil || len(ps) != 15 {
		t.Errorf("%d priorities, %v", len(ps), err)
	}
	if out, err := r.Tail("/home/alice/projects/assemble_ecoli/slurm-48107.out", 1<<20); err != nil || len(out) == 0 {
		t.Errorf("demo log: %d bytes, %v", len(out), err)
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
	for _, c := range []Cmd{VersionCmd, QueueCmd, NodesCmd, JobCmd(""), HistoryCmd("", 24), PriorityCmd, ConfigCmd} {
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

func TestParseHistory(t *testing.T) {
	in := "100|100|COMPLETED|0:0|alice|lab|cpu|2026-12-25T08:00:00|2026-12-25T08:01:00|2026-12-25T09:01:00|01:00:00|00:00:00|4|1|8Gn||node01|/w/ab/cd|qc|run\n" +
		"100.batch|100.batch|COMPLETED|0:0||lab||2026-12-25T08:00:00|2026-12-25T08:01:00|2026-12-25T09:01:00|01:00:00|01:30:00.500|4|1|8Gn|2048K|node01||batch\n" +
		"100.0|100.0|COMPLETED|0:0||lab||2026-12-25T08:00:00|2026-12-25T08:01:00|2026-12-25T09:01:00|01:00:00|30:00.250|4|1|8Gn|1.5G|node01||bwa\n" +
		"101|200_3|CANCELLED by 1001|0:15|bob|lab|gpu|2026-12-25T08:00:00|None|2026-12-25T08:10:00|00:00:00|00:00:00|8|1|2Gc||None assigned||x\n" +
		"102|102|RUNNING|0:0|bob|lab|gpu|2026-12-25T08:00:00|2026-12-25T08:00:00|Unknown|1-02:00:00|00:00:00|8|1|2Gc||gpu01||y\n"
	jobs, err := ParseHistory([]byte(in))
	if err != nil || len(jobs) != 3 {
		t.Fatalf("%d jobs, %v", len(jobs), err)
	}
	a, b, c := jobs[0], jobs[1], jobs[2]
	if a.WorkDir != "/w/ab/cd" || a.ReqMemBytes() != 8<<30 {
		t.Errorf("job a: workdir %q, reqmem %d", a.WorkDir, a.ReqMemBytes())
	}
	if a.Name != "qc|run" || a.MaxRSS != 3<<29 || a.TotalCPU != 2*time.Hour || a.Elapsed != time.Hour || !a.Finished() {
		t.Errorf("job a: %+v", a)
	}
	if b.DisplayID != "200_3" || b.BaseState() != "CANCELLED" || b.MaxRSS != -1 || !b.Start.IsZero() || b.NodeList != "None assigned" {
		t.Errorf("job b: %+v", b)
	}
	if c.Finished() || c.Elapsed != 26*time.Hour {
		t.Errorf("job c: %+v", c)
	}
}

func TestSize(t *testing.T) {
	for in, want := range map[string]int64{"": -1, "0": 0, "2048K": 2 << 20, "1.5G": 3 << 29, "12M": 12 << 20, "x": -1} {
		if got := Size(in); got != want {
			t.Errorf("Size(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParsePriority(t *testing.T) {
	ps, err := ParsePriority([]byte("48200|cpu|carol|6120|947|0|0|887|4285|0|cpu=532,mem=354\n"))
	if err != nil || len(ps) != 1 {
		t.Fatalf("%v, %v", ps, err)
	}
	if p := ps[0]; p.ID != "48200" || p.Priority != 6120 || p.Age != 947 || p.PartPrio != 4285 || p.TRES != "cpu=532,mem=354" {
		t.Errorf("%+v", p)
	}
}

func TestJobRecord(t *testing.T) {
	recs := ParseOneliner([]byte("JobId=200 ArrayJobId=200 ArrayTaskId=5-9 JobName=a\nJobId=201 ArrayJobId=200 ArrayTaskId=1 JobName=a\n"))
	if r := JobRecord(recs, "201"); r.Get("ArrayTaskId") != "1" {
		t.Errorf("got %v", r)
	}
	if JobRecord(recs, "999") != nil {
		t.Error("found a job that is not there")
	}
}

func TestTailFile(t *testing.T) {
	p := t.TempDir() + "/out"
	os.WriteFile(p, []byte("one\ntwo\nthree\n"), 0o644)
	if b, err := tailFile(p, 1<<10); err != nil || string(b) != "one\ntwo\nthree\n" {
		t.Errorf("%q, %v", b, err)
	}
	if b, _ := tailFile(p, 8); string(b) != "three\n" { // the cut line is dropped
		t.Errorf("tail 8: %q", b)
	}
	if _, err := tailFile(p+"-missing", 8); !os.IsNotExist(err) {
		t.Errorf("missing: %v", err)
	}
}

func TestConfig(t *testing.T) {
	c := ParseConfig([]byte("Configuration data as of 2026-12-25T11:00:00\nJobAcctGatherFrequency  = 30\nJobAcctGatherType       = jobacct_gather/none\nJobAcctGatherParams     = (null)\n"))
	if rec, ok := c.UsageRecorded(); rec || !ok {
		t.Errorf("none: %v %v", rec, ok)
	}
	c = ParseConfig([]byte("JobAcctGatherType = jobacct_gather/cgroup\n"))
	if rec, ok := c.UsageRecorded(); !rec || !ok {
		t.Errorf("cgroup: %v %v", rec, ok)
	}
	if _, ok := ParseConfig(nil).UsageRecorded(); ok {
		t.Error("nothing known")
	}
	h := HistJob{ReqMem: "500Mc", CPUs: 4}
	if h.ReqMemBytes() != 2000<<20 {
		t.Errorf("500Mc on 4 CPUs: %d", h.ReqMemBytes())
	}
}
