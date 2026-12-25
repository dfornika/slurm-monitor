# Efficiency and Nextflow runs

**Efficiency** groups the tasks of Nextflow runs by process (the task name
without its `(sample)` tag): how many ran, the CPUs and memory they asked
for, the CPUs they used (median) and the CPU efficiency, the median and
largest peak memory, and a suggested request. The suggestion is the 95th
percentile of CPUs used, rounded up, and the largest peak memory plus 25%,
rounded up to a whole GB.

![The Efficiency tab](images/efficiency.svg){ .shot }

`enter` lists the process's tasks. 
## Importing runs

The numbers come from a cache that you fill:

```bash
slurm-monitor import path/to/launch-dir      # or a trace.txt, or one task's work dir
```

or `i` on the tab, with the same path. A launch dir is read for its trace
report (`trace.txt`, `pipeline_info/*trace*.txt`) and its `work/*/*/`
task dirs; in each task dir, `.command.trace` gives the usage and
`.command.run` the `#SBATCH` request. `h` reads the work dirs of the jobs on
History (`sacct` reports a job's WorkDir) for any that are Nextflow tasks.
Where the cluster records usage, History's CPU time and MaxRSS go into the
cache too, so jobs that are not Nextflow tasks show up under their job name.
Importing again updates what is there and adds nothing twice. `r` on the
tab only reads the cache again; to pick up tasks a run has finished since,
import it again: `I` imports every path imported before (the cache keeps
them), as does `slurm-monitor import --again`. In the `i` prompt, Tab
completes a path (twice: lists what fits), `~` is your home directory, a
paste works, ↑/↓ go through the paths imported before (it starts on the
latest), and ctrl+u clears it.

## Runs

A launch dir (where `nextflow run` was started) keeps a line per
run in `.nextflow/history`: when it started, how long it took, its name
(`stupefied_celsius`), OK or ERR, the session (one session is shared by a
run and the `-resume` runs after it) and the command, from which the
pipeline is read. Importing a launch dir, or a trace report or task dir in
one, keeps its runs and links each task to the run that executed it, in
this order of trust:

1. the run's own log (`.nextflow.log`, and `.log.1` to `.9` for the runs
   before it), which says which tasks it submitted;
2. a trace report named for the run's start (`execution_trace_2026-12-25_10-25-41.txt`,
   as nf-core names them), for its tasks that were not `CACHED`;
3. otherwise, the run that was running when the task was submitted. A link
   made this way is shown with `~` before the run, and the tab's title
   counts them.

A task a `-resume` run took from an earlier one stays with the run that ran
it, and a later `CACHED` line does not change what is known of it. Nextflow
keeps ten logs, so the oldest runs of a busy launch dir are linked by time.

## The time window and one run's tasks

The tab counts the tasks of the last 30 days (`efficiency.days`; `+` and
`-` step through 7, 30, 90 and 365 days and all time). `R` lists the runs
imported, each with its tasks; `enter` on one shows only its tasks, and
on `all` everything again. When runs of more than one pipeline are
imported, each pipeline gets a line too, for all its runs.

## The cache

The cache is one SQLite file, `~/.local/share/slurm-monitor/cache.db`
(under `$XDG_DATA_HOME` when that is set), or `--db PATH`. As home
directories are often on NFS, it uses SQLite's rollback journal, not WAL
(which needs shared memory that NFS does not give), waits up to 10 s for a
lock, and writes only while holding a lock file, `cache.db.lock`, which
says who holds it. If locking fails on your file system, `--db` a path on
local disk, such as `/tmp/$USER-slurm-monitor.db`, or set `db` in the
[settings](config.md). The SQLite driver is pure Go (`modernc.org/sqlite`), so the
binary stays static.

`slurm-monitor collect` also writes finished jobs' usage into the cache as
it goes: see [Collecting snapshots](collect.md).
