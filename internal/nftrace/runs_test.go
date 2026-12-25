package nftrace

import (
	"testing"
	"testing/fstest"
	"time"
)

// Lines as in a real .nextflow/history (tab-separated), with made-up paths:
// three runs of one session (-resume), the second failed.
const history = "2026-12-25 10:25:41\t53m 44s\tstupefied_celsius\tOK\t35975f09272df72c1125ba8893401cc4\te228615f-9db3-4263-aa8e-c9db4d639a17\tnextflow run /home/someone/code/threshold -c memory.config -profile apptainer --input inputs/a.csv --outdir outputs/a -with-dag run.dag -resume\n" +
	"2026-12-25 11:41:17\t29m 21s\tbig_bassi\tERR\t35975f09272df72c1125ba8893401cc4\te228615f-9db3-4263-aa8e-c9db4d639a17\tnextflow run /home/someone/code/threshold -c memory.config -profile apptainer --input inputs/b.csv --outdir outputs/b -resume\n" +
	"2026-12-25 12:11:32\t-\tmighty_waddington\t-\t35975f09272df72c1125ba8893401cc4\te228615f-9db3-4263-aa8e-c9db4d639a17\tnextflow run /home/someone/code/threshold -profile apptainer --input inputs/b.csv -resume\n"

func TestParseHistory(t *testing.T) {
	runs, err := ParseHistory([]byte(history), "/runs/x")
	if err != nil || len(runs) != 3 {
		t.Fatalf("%d runs, %v", len(runs), err)
	}
	r := runs[0]
	want := time.Date(2026, 12, 25, 10, 25, 41, 0, time.Local)
	if r.Name != "stupefied_celsius" || !r.Start.Equal(want) || r.Duration != 53*time.Minute+44*time.Second ||
		r.Status != "OK" || r.Session != "e228615f-9db3-4263-aa8e-c9db4d639a17" || r.Pipeline != "/home/someone/code/threshold" ||
		r.LaunchDir != "/runs/x" {
		t.Errorf("%+v", r)
	}
	if runs[1].Status != "ERR" || runs[2].Status != "" || runs[2].Duration != -1 {
		t.Errorf("%+v %+v", runs[1], runs[2])
	}
	if _, err := ParseHistory([]byte("not a history\n"), ""); err == nil {
		t.Error("a file that is not a history should be an error")
	}
}

func TestPipeline(t *testing.T) {
	for cmd, want := range map[string]string{
		"nextflow run /home/a/code/threshold -c x.config -resume":  "/home/a/code/threshold",
		"nextflow run nf-core/rnaseq -r 3.14 -profile singularity": "nf-core/rnaseq",
		"nextflow run -profile slurm -r dev nf-core/mag --input x": "nf-core/mag",
		"nextflow -log my.log run main.nf --outdir out":            "main.nf",
		"nextflow log": "",
	} {
		if got := Pipeline(cmd); got != want {
			t.Errorf("%q: %q, want %q", cmd, got, want)
		}
	}
	for p, want := range map[string]string{"/home/a/code/threshold": "threshold", "nf-core/rnaseq": "nf-core/rnaseq",
		"main.nf": "main", "./pipelines/qc/": "qc"} {
		if got := PipelineName(p); got != want {
			t.Errorf("%q: %q, want %q", p, got, want)
		}
	}
}

func TestParseLog(t *testing.T) {
	log := `Dec-25 10:25:42.101 [main] DEBUG nextflow.cli.Launcher - $> nextflow run x -resume
Dec-25 10:25:42.512 [main] DEBUG nextflow.Session - Session UUID: e228615f-9db3-4263-aa8e-c9db4d639a17
Dec-25 10:25:42.513 [main] DEBUG nextflow.Session - Run name: stupefied_celsius
Dec-25 10:25:50.004 [Actor Thread 4] INFO  nextflow.processor.TaskProcessor - [3f/9b1c2d] Cached process > QC:FASTP (S01)
Dec-25 10:25:51.004 [Task submitter] INFO  nextflow.Session - [a1/0b2c3d] Submitted process > QC:FASTP (S02)
Dec-25 10:27:51.004 [Task submitter] INFO  nextflow.Session - [b2/0b2c3d] Re-submitted process > QC:FASTP (S03)
`
	r := ParseLog([]byte(log))
	if r.Name != "stupefied_celsius" || r.Session != "e228615f-9db3-4263-aa8e-c9db4d639a17" ||
		len(r.Submitted) != 2 || r.Submitted[1] != "b2/0b2c3d" || len(r.Cached) != 1 || r.Cached[0] != "3f/9b1c2d" {
		t.Errorf("%+v", r)
	}
}

const traceHead = "task_id\thash\tnative_id\tname\tstatus\texit\tsubmit\tduration\trealtime\t%cpu\tpeak_rss\tpeak_vmem\trchar\twchar\n"

func row(hash, name, status, submit string) string {
	return "1\t" + hash + "\t100\t" + name + "\t" + status + "\t0\t" + submit + "\t1m\t50s\t100%\t1 GB\t2 GB\t0\t0\n"
}

func TestLinkRuns(t *testing.T) {
	// three runs; the log of the first is gone (rotated away), the second's
	// trace report is named for its start, the third has neither
	fsys := fstest.MapFS{
		"r/.nextflow/history": {Data: []byte(history)},
		"r/.nextflow.log": {Data: []byte("x - Run name: mighty_waddington\n" +
			"y [Task submitter] INFO  nextflow.Session - [c3/000003] Submitted process > P (s3)\n" +
			"y [x] INFO  nextflow.processor.TaskProcessor - [a1/000001] Cached process > P (s1)\n")},
		"r/pipeline_info/execution_trace_2026-12-25_11-41-17.txt": {Data: []byte(traceHead +
			row("a1/000001", "P (s1)", "CACHED", "2026-12-25 10:30:00.000") +
			row("b2/000002", "P (s2)", "FAILED", "2026-12-25 11:45:00.000"))},
		"r/trace.txt": {Data: []byte(traceHead +
			row("a1/000001", "P (s1)", "COMPLETED", "2026-12-25 10:30:00.000") +
			row("b2/000002", "P (s2)", "FAILED", "2026-12-25 11:45:00.000") +
			row("c3/000003", "P (s3)", "COMPLETED", "2026-12-25 12:15:00.000") +
			row("d4/000004", "P (s4)", "COMPLETED", "2026-12-25 12:30:00.000"))},
	}
	now = func() time.Time { return time.Date(2026, 12, 25, 13, 0, 0, 0, time.Local) }
	defer func() { now = time.Now }()
	f, err := Find(fsys, "r")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Runs) != 3 || f.LaunchDir != "/r" {
		t.Fatalf("runs %d, launch dir %q", len(f.Runs), f.LaunchDir)
	}
	got := map[string][2]string{}
	for _, task := range f.Tasks {
		got[task.Hash] = [2]string{task.Run, task.RunHow}
		if task.Hash == "a1/000001" && task.Status != "COMPLETED" {
			t.Errorf("a -resume's CACHED line should not replace what the run that ran it says: %q", task.Status)
		}
	}
	want := map[string][2]string{
		"a1/000001": {"stupefied_celsius", LinkTime}, // its log is gone; submitted while it ran
		"b2/000002": {"big_bassi", LinkTrace},        // in the trace named for big_bassi's start
		"c3/000003": {"mighty_waddington", LinkLog},  // its log says it submitted it
		"d4/000004": {"mighty_waddington", LinkTime}, // the last run is still going (no duration)
	}
	for h, w := range want {
		if got[h] != w {
			t.Errorf("%s: %v, want %v", h, got[h], w)
		}
	}
	// from a task dir, the launch dir is found above it
	fsys["r/work/c3/000003abc/.command.trace"] = &fstest.MapFile{Data: []byte("nextflow.trace/v2\nrealtime=1000\n%cpu=1000\npeak_rss=1000\n")}
	if LaunchDir(fsys, "r/work/c3/000003abc") != "r" || LaunchDir(fsys, "r/trace.txt") != "r" || LaunchDir(fsys, "elsewhere") != "" {
		t.Error("LaunchDir")
	}
}
