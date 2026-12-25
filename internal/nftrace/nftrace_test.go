package nftrace

import (
	"testing"
	"testing/fstest"
	"time"
)

// The fixtures here are synthetic, written in the formats Nextflow's
// source describes.

const commandTrace = "nextflow.trace/v2\nrealtime=86123\n%cpu=7452\ncpu_model=Synthetic CPU\nrchar=1\nwchar=2\nsyscr=3\nsyscw=4\nread_bytes=5\nwrite_bytes=6\n%mem=12\nvmem=40000000\nrss=20000000\npeak_vmem=41000000\npeak_rss=21000000\nvol_ctxt=1\ninv_ctxt=2\n"

const commandRun = "#!/bin/bash\n#SBATCH -J nf-QC_MINIMAP2_ALIGN_(S1)\n#SBATCH -o /w/ab/1234567890/.command.log\n#SBATCH --no-requeue\n#SBATCH -c 12\n#SBATCH -t 04:00:00\n#SBATCH --mem 73728M\n### ---\n### name: 'QC:MINIMAP2_ALIGN (S1)'\n### ...\nset -e\n"

func TestCommandTraceAndRun(t *testing.T) {
	fsys := fstest.MapFS{
		"w/ab/1234567890/.command.trace": {Data: []byte(commandTrace)},
		"w/ab/1234567890/.command.run":   {Data: []byte(commandRun)},
		"w/ab/1234567890/.exitcode":      {Data: []byte("0\n")},
	}
	task, err := ReadTaskDir(fsys, "w/ab/1234567890")
	if err != nil {
		t.Fatal(err)
	}
	want := Task{Hash: "ab/123456", WorkDir: "/w/ab/1234567890", Name: "QC:MINIMAP2_ALIGN (S1)", Status: "COMPLETED",
		Exit: "0", Realtime: 86123 * time.Millisecond, CPUPct: 745.2, PeakRSS: 21000000 * 1024, PeakVMem: 41000000 * 1024,
		ReqCPUs: 12, ReqMem: 73728 << 20}
	if task != want {
		t.Errorf("got  %+v\nwant %+v", task, want)
	}
	if p := Process(task.Name); p != "QC_MINIMAP2_ALIGN" {
		t.Errorf("process %q", p)
	}
	if p := Process("nf-QC_MINIMAP2_ALIGN_(S1)"); p != "QC_MINIMAP2_ALIGN" {
		t.Errorf("job-name process %q", p)
	}
	if p := Process("nf-THRESHOLD_ALIGNMENT_QC_MINIMAP2_ALIGN(BC26D118A)"); p != "THRESHOLD_ALIGNMENT_QC_MINIMAP2_ALIGN" {
		t.Errorf("Dan's job name: %q", p)
	}
}

func TestOneCPUAndMemPerCPU(t *testing.T) {
	task := unknown()
	ParseCommandRun([]byte("#SBATCH -J nf-X\n#SBATCH --mem-per-cpu 2048M\n"), &task)
	if task.ReqCPUs != 1 || task.ReqMem != 2048<<20 {
		t.Errorf("%+v", task)
	}
}

func TestTraceTxt(t *testing.T) {
	human := "task_id\thash\tnative_id\tname\tstatus\texit\tsubmit\tduration\trealtime\t%cpu\tpeak_rss\tpeak_vmem\trchar\twchar\n" +
		"1\tab/123456\t17114661\tQC:MINIMAP2_ALIGN (S1)\tCOMPLETED\t0\t2026-12-25 11:44:02.123\t1m 30s\t1m 26s\t745.2%\t20.1 GB\t39.1 GB\t1 MB\t2 MB\n" +
		"2\tcd/654321\t17114662\tQC:FASTP (S1)\tFAILED\t1\t2026-12-25 11:44:03.000\t12.5s\t9.8s\t98.0%\t512 MB\t-\t0\t0\n"
	ts, err := ParseTraceTxt([]byte(human))
	if err != nil || len(ts) != 2 {
		t.Fatalf("%v, %v", ts, err)
	}
	a, b := ts[0], ts[1]
	if a.JobID != "17114661" || a.Realtime != 86*time.Second || a.CPUPct != 745.2 || a.PeakRSS != 21582210662 || a.ReqCPUs != -1 {
		t.Errorf("a: %+v", a)
	}
	if b.Status != "FAILED" || b.PeakRSS != 512<<20 || b.PeakVMem != -1 || b.Realtime != 9800*time.Millisecond {
		t.Errorf("b: %+v", b)
	}
	raw := "name\trealtime\t%cpu\tpeak_rss\tcpus\tmemory\n" + "QC:FASTP (S2)\t9800\t98.0\t536870912\t4\t8589934592\n"
	ts, _ = ParseTraceTxt([]byte(raw))
	if r := ts[0]; r.Realtime != 9800*time.Millisecond || r.PeakRSS != 512<<20 || r.ReqCPUs != 4 || r.ReqMem != 8<<30 {
		t.Errorf("raw: %+v", r)
	}
	if _, err := ParseTraceTxt([]byte("hello\n")); err == nil {
		t.Error("not a trace")
	}
}

func TestDurations(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"123ms": 123 * time.Millisecond, "4.5s": 4500 * time.Millisecond, "1h 2m 3s": time.Hour + 2*time.Minute + 3*time.Second,
		"2d 3h": 51 * time.Hour, "1500": 1500 * time.Millisecond, "soon": -1,
	} {
		if got := ParseDuration(in); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

func TestFindARunDir(t *testing.T) {
	trace := "task_id\thash\tnative_id\tname\tstatus\texit\trealtime\t%cpu\tpeak_rss\n" +
		"1\tab/123456\t17114661\tQC:MINIMAP2_ALIGN (S1)\tCOMPLETED\t0\t1m 26s\t745.2%\t20.1 GB\n"
	fsys := fstest.MapFS{
		"run/pipeline_info/execution_trace_2026-12-25.txt": {Data: []byte(trace)},
		"run/work/ab/1234567890/.command.trace":            {Data: []byte(commandTrace)},
		"run/work/ab/1234567890/.command.run":              {Data: []byte(commandRun)},
		"run/work/cd/9999999999/.command.trace":            {Data: []byte("garbage\n")},
	}
	f, err := Find(fsys, "/run")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Tasks) != 1 || f.TraceFiles != 1 || f.TaskDirs != 1 || f.Unreadable != 1 {
		t.Fatalf("%+v", f)
	}
	// the trace's job id and the work dir's request, in one task
	if task := f.Tasks[0]; task.JobID != "17114661" || task.ReqCPUs != 12 || task.ReqMem != 73728<<20 {
		t.Errorf("merged: %+v", task)
	}
	if _, err := Find(fsys, "/run/nothing"); err == nil {
		t.Error("a missing path")
	}
}
