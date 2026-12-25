# slurm-monitor

A terminal view of a Slurm cluster: the job queue, the nodes, finished jobs,
the priority of pending ones, and how much of what Nextflow tasks requested
they used. It only reads, through the usual client
commands (`squeue`, `sinfo`, `scontrol`, `sacct`, `sprio`), so any user can
run it, with no special privileges. Built with
[Bubble Tea](https://github.com/charmbracelet/bubbletea) v2 and
[Lip Gloss](https://github.com/charmbracelet/lipgloss) v2, following the
TUI of [fleur](https://github.com/fleur-cwl/fleur).

It targets Slurm 20.11, which has no `--json` output: it asks `squeue` and
`sinfo` for delimited text and parses that.

## Try it

```bash
go build -o slurm-monitor .
./slurm-monitor --demo        # made-up data, no Slurm needed
./slurm-monitor               # on a cluster login node
```

CI also builds a static linux/amd64 binary (the `slurm-monitor-linux-amd64`
artifact of each run), which can be copied to the cluster as it is.

| Key | |
|---|---|
| `tab`, `1`-`5` | Queue / Nodes / History / Priority / Efficiency (or click the tab) |
| `↑`/`↓`, `j`/`k`, `pgup`/`pgdn`, `g`/`G` | move the selection |
| `m` | Queue, History: my jobs only, or everyone's |
| `u` | Queue, History: pick a user whose jobs to show |
| `enter`, `d` | Queue: the selected job's details, in a panel (again, or `esc`: close it) |
| `J`, `K` | job details: scroll them |
| `z` | job details: the whole pane, or back to a panel |
| `←`, `→` | job details: the sub-tabs Info, Script, Files, Out, Err (or `i`, `c`, `w`, `l`, `e`) |
| `v`, `o` | job details: the file shown (or selected in Files) full screen; in `$PAGER` |
| `d` | job details: close them |
| `+`, `-` | History: a longer or shorter time window |
| `i` | Efficiency: import a Nextflow run (a path) |
| `I` | Efficiency: import every path imported before again |
| `R` | Efficiency: the runs imported; pick one (or a pipeline's) to show only it |
| `+`, `-` | Efficiency: a longer or shorter time window |
| `h` | Efficiency: import the work dirs of History's jobs |
| `enter`, `esc` | Efficiency: a process's tasks, and back |
| `/` | filter the rows by text (`enter` keeps it, `esc` clears it) |
| `s` | change the sort order |
| `r` | refresh now |
| `[`, `]`, `<`, `>` | pick a column, make it narrower or wider |
| `=` | fit the columns to what they hold (again: back to the usual widths) |
| `M` | mouse on or off |
| `?` | help |
| `q` | quit |

**Queue** (the default tab) shows the whole queue: job id (`1234_5` for an
array task), user, partition, name, state, time used and limit, nodes, CPUs,
memory requested, and why a pending job waits or where a running one runs.
By default running jobs come first, then pending ones by priority.

**Job details** (`enter` or `d` on a Queue row) are the job's `scontrol
show job`: state and reason, dependency, times, resources (TRES, memory,
nodes), work directory, command and output files. They show in a panel
under the queue, a third of the screen's height, which follows the
selected job: move through the queue and the panel shows each job you stop
on. `J`/`K` (or the wheel over the panel) scroll it, and `z` gives the
details the whole pane, and back. On a terminal too short for both, the
details take the whole pane.

The details have sub-tabs (`←`/`→`, or a click):

- **Info:** the fields above.
- **Script** (Nextflow tasks): `.command.sh`, the command the task runs
  (`.command.run` is Nextflow's wrapper around it).
- **Files:** what is in the work dir, with sizes; a symbolic link shows
  where it points, and in a Nextflow task's dir is marked as a staged
  input. `enter` opens a file in the viewer or lists a dir (`backspace` goes
  back up).
- **Out** and **Err:** the end of the job's output (the last 256 KB, read
  again every 3 s). A Nextflow task's are `.command.out` and
  `.command.err`, kept apart; Slurm's StdOut and StdErr are both
  `.command.log` for them. For other jobs, Err says so when StdErr goes to
  the same file as StdOut.

**Nextflow tasks** are found by their work dir: one that holds a
`.command.run` (as every Nextflow task's does). Their details also show
Info's Nextflow lines: the process and tag (`.command.run`'s `### name:`),
the exit code (`.exitcode`), what the task used (`.command.trace`, both
written when it ends), what it asked for and its container. Other jobs'
details are as they were. `nextflow = "off"` in the settings turns this
off, and `"on"` treats every job's work dir as a task's.

**The viewer** (`v`, or `enter` on a file in Files) shows a file over the
whole screen: `↑`/`↓`, `pgup`/`pgdn`, `g`/`G` move, `/` searches (case
aside; `n`/`N` for the next and previous match), `f` follows the file as
it grows (reading it again every 2 s, as file system events may not reach
an NFS client; moving up stops it), `o` hands it to `$PAGER` (`less` if
unset) until you quit that, `r` reads it again, and `esc` goes back. It
reads the last 4 MB of a big file (`viewer.max_mb`), and does not show a
binary one. `o` also works from the sub-tabs.

All of this only reads: nothing in a work dir is written or changed. A
file is read as you, from where slurm-monitor runs, so one on a node's
local disk, or one you may not read, cannot be shown.

**History** shows finished jobs from `sacct`: your own by default (`m` for
everyone's, `u` for one user), over the last 24 hours (`+` widens it to
3, 7 or 30 days). It shows state, exit code, elapsed and CPU time, CPUs,
memory requested (`16G/node`, `500M/cpu`) and the largest MaxRSS of any of
the job's steps. sacct reports CPU time and MaxRSS only where the cluster
gathers job accounting (`JobAcctGatherType` other than `jobacct_gather/none`);
slurm-monitor reads that setting from `scontrol show config` at startup, and
where it is `none` it leaves the two columns out and the tab's title says
why. It runs
when the tab is opened and on `r`, not on a timer. Without job accounting
(slurmdbd), the tab shows sacct's error instead.

**Priority** shows pending jobs from `sprio`, highest priority first, with
the weighted factors (age, fair-share, job size, partition, QOS, TRES) that
add up to it, and the job's name and reason from the queue. Its columns
start as Queue's do: job id, user, partition, name. It refreshes every 5
minutes while shown. sprio needs the multifactor priority plugin;
without it the tab shows sprio's error.

**Efficiency** groups the tasks of Nextflow runs by process (the task name
without its `(sample)` tag): how many ran, the CPUs and memory they asked
for, the CPUs they used (median) and the CPU efficiency, the median and
largest peak memory, and a suggested request. The suggestion is the 95th
percentile of CPUs used, rounded up, and the largest peak memory plus 25%,
rounded up to a whole GB. `enter` lists the process's tasks. The numbers
come from a cache that you fill:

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

**Runs.** A launch dir (where `nextflow run` was started) keeps a line per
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

The tab counts the tasks of the last 30 days (`efficiency.days`; `+` and
`-` step through 7, 30, 90 and 365 days and all time). `R` lists the runs
imported, each with its tasks; `enter` on one shows only its tasks, and
on `all` everything again. When runs of more than one pipeline are
imported, each pipeline gets a line too, for all its runs.

The cache is one SQLite file, `~/.local/share/slurm-monitor/cache.db`
(under `$XDG_DATA_HOME` when that is set), or `--db PATH`. As home
directories are often on NFS, it uses SQLite's rollback journal, not WAL
(which needs shared memory that NFS does not give), waits up to 10 s for a
lock, and writes only while holding a lock file, `cache.db.lock`, which
says who holds it. If locking fails on your file system, `--db` a path on
local disk, such as `/tmp/$USER-slurm-monitor.db`, or set `db` in the
settings file. The SQLite driver is pure Go (`modernc.org/sqlite`), so the
binary stays static.

**Nodes** shows each node once, with all its partitions: state (with
Slurm's flags, such as `*` for not responding), CPUs allocated, load, memory
allocated, GRES, and the reason a node is down or drained. LOAD is a meter
of the load per CPU, beside the load itself: green below 0.7 per CPU, yellow
below 0.9, orange below 1.0, and red at 1.0 and above, when the node is
running more than it has CPUs for. The levels can be set, and the meter
turned off (see Settings).

## Settings

Settings are optional. slurm-monitor reads them from
`~/.config/slurm-monitor/config.toml` (`$XDG_CONFIG_HOME/slurm-monitor/`
when that is set) if the file exists, or from `--config FILE`. A flag given
on the command line wins over the file. Every setting, with its default:

```toml
# capture the mouse (clicking tabs and rows, dragging headings, the wheel);
# --no-mouse turns it off, and M switches it while running
mouse = true

# colours for the terminal's background: "auto" (ask the terminal),
# "dark" or "light"; --theme does the same
theme = "auto"

# the Efficiency cache, "~/" being your home directory; --db wins.
# Unset, it is ~/.local/share/slurm-monitor/cache.db.
# db = "/local/scratch/me/slurm-monitor.db"

# show the snapshots slurm-monitor collect writes here, instead of running
# Slurm's commands (as --from does; "-" is collect's usual directory)
# from = "-"

# Nextflow tasks' details (their script, work dir, exit code and usage):
# "auto" for jobs whose work dir holds .command.run, "on", "off"
nextflow = "auto"

# how often each view reruns its command while it is shown (5s at least,
# to go easy on slurmctld). History runs only when opened and on r.
[poll]
queue = "15s"     # squeue
nodes = "30s"     # sinfo
priority = "5m"   # sprio
job = "15s"       # an open job's details (scontrol show job)
history = "10m"   # collect only: sacct for every user's jobs

# slurm-monitor collect
[collect]
# where the snapshots go; unset, ~/.local/share/slurm-monitor/snapshots
# dir = "/shared/lab/slurm-monitor"
history_hours = 24   # the history snapshot's window

[viewer]
max_mb = 4   # how much of a big file's end the viewer reads

[efficiency]
days = 30   # the time window it starts with; 0 for all time

[nodes]
# LOAD as a meter of load per CPU, beside the number
load_meter = true
# where the meter turns yellow, orange and red, as load per CPU
load_levels = [0.7, 0.9, 1.0]
```

Durations are written like `"30s"`, `"2m"` or `"1m30s"`. A setting that
is not one of these, or a value out of range, stops slurm-monitor with an
error naming it, so a typo does not go unnoticed.

## Collecting snapshots

`slurm-monitor collect` runs in the background and does the polling once,
for any number of views:

```bash
slurm-monitor collect                # until stopped; --once for one round
slurm-monitor --from -               # a view of what it wrote
slurm-monitor --from /shared/lab/slurm-monitor
```

It runs `squeue`, `sinfo` and `sprio` at the `[poll]` intervals, and
`sacct` for every user's jobs of the last 24 hours every 10 minutes, and
writes each as a JSON file (below) in its directory,
`~/.local/share/slurm-monitor/snapshots` unless `--dir` or `collect.dir`
says otherwise. Each file is written whole to a temporary file and then
renamed, so a reader never sees half of one. A command that fails leaves
the file as it was, with the error in the manifest.

It is also the cache's routine writer: finished jobs' CPU time and MaxRSS
(where the cluster records them), and the `.command.trace` in the work dir
of each finished Nextflow task (a job named `nf-…`) that the cache does not
have yet. It writes only while holding the cache's lock file, and waits
for an `import` that holds it (as `import` waits for it).

**One collect per directory.** collect holds `collect.lock` in its
directory (host, process, user, start), refreshed every 30 seconds. A
second collect for the directory stops at once and names the first. A lock
left by a collect that died is taken over: at once on the same host, and
after 5 minutes without a refresh from another host, as when the directory is on NFS and collect ran on another
login node.

**Views of snapshots** (`--from DIR`, or `from` in the settings) read the
files instead of running Slurm's commands, looking for newer ones every 5
seconds (they read the small manifest, and a file only when it is newer).
The status bar says when the shown snapshot was taken and how old it is,
and changes colour, saying collect may have stopped, when it is more than
three of collect's intervals (and a minute) late. History shows collect's 24 hours (`m`, `u` and
`/` still choose whose jobs and which), and `+`/`-` do nothing. A job's
details and output files are still read when you open them, as they are
not in the snapshots; on a machine without Slurm's commands, the details
say so.

Views read only, so any number can run at once, as one user or many. On a
shared account (one many people log in to), each person runs their own
view as usual, or `--from` the account's collect, so that extra viewers add
nothing to what Slurm is asked. One shared tmux pane is not a good fit: all
who attach share the one view, and press each other's keys.

### As a systemd user service

`contrib/slurm-monitor-collect.service` runs collect as a user service:

```bash
mkdir -p ~/.config/systemd/user
cp contrib/slurm-monitor-collect.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now slurm-monitor-collect
journalctl --user -u slurm-monitor-collect
```

Edit `ExecStart` to where the binary is, and `PATH` so Slurm's commands
are on it. A user service stops when its user's last session ends, unless
lingering is on (`loginctl enable-linger $USER`), which many clusters let
only admins turn on; without it, collect runs while you are logged in (or
in tmux), and a cron `@reboot` line or a job of the cluster's own are the
other ways. Run it on one login node.

### The files

All are UTF-8 JSON. Times are RFC 3339 (`2026-12-25T10:30:00-08:00`), and
`""` when unknown; a field may be added within a schema, so a reader
should ignore fields it does not know. `schema` goes up only when a change
would break a reader.

`manifest.json`, rewritten after each read:

```json
{
  "schema": 1,
  "updated": "2026-12-25T10:30:05-08:00",
  "host": "login1", "user": "analysis", "pid": 41211,
  "started": "2026-12-25T08:00:00-08:00",
  "slurm_version": "20.11.8",
  "job_acct_gather_type": "jobacct_gather/none",
  "files": {
    "queue":    {"file": "queue.json", "taken": "2026-12-25T10:30:05-08:00", "every_seconds": 15},
    "priority": {"file": "priority.json", "taken": "2026-12-25T10:25:00-08:00", "every_seconds": 300,
                 "error": "sprio: error: ...", "error_at": "2026-12-25T10:30:00-08:00"}
  }
}
```

`error` and `error_at` are there while the last read failed; `taken` is
then the time of the data the file still holds.

Each of `queue.json`, `nodes.json`, `priority.json` and `history.json`
starts with `schema`, `kind` (its name), `taken`, `host`, `slurm_version`
and `every_seconds`, then holds its rows:

- **`queue.json`**, `jobs`: `id` (unique, also per array task),
  `display_id` (`1234_5`, `1234_[6-10]`), `partition`, `user`, `account`,
  `qos`, `state`, `time_used` and `time_limit` (as Slurm prints them),
  `used_seconds`, `limit_seconds` (`-1`: none), `nodes`, `cpus`,
  `min_memory` (`4G`, `500M`, per node or per CPU as requested), `submit`,
  `start` (expected, while pending), `priority`, `reason` (`(Priority)`
  while pending, else the node list), `name`.
- **`nodes.json`**, `nodes`: `name`, `partitions` (a list), `state` (with
  Slurm's flags: `mixed~`, `drained*`), `cpus_alloc`, `cpus_idle`,
  `cpus_other`, `cpus_total`, `load` (`-1`: not reported), `memory_mb`,
  `alloc_mem_mb`, `free_mem_mb` (`-1`: not reported), `gres`, `features`,
  `reason`.
- **`priority.json`**, `priority`: `id`, `partition`, `user`, `priority`,
  and the weighted factors `age`, `assoc`, `fairshare`, `jobsize`,
  `partition_prio`, `qos`, and `tres` as printed (`cpu=12,mem=3`).
- **`history.json`**, `hours` (the window) and `history`: `id`,
  `display_id`, `state` (`COMPLETED`, `CANCELLED by 1001`), `exit_code`
  (`code:signal`), `user`, `account`, `partition`, `submit`, `start`, `end`,
  `elapsed_seconds`, `total_cpu_seconds`, `cpus`, `nodes`, `req_mem` (as
  sacct prints it: `4000Mn`, `2Gc`), `max_rss_bytes` (`-1`: no step says),
  `node_list`, `work_dir`, `name`. Running jobs are in it too.

The files hold every user's job names, paths and node names: put the
directory where those who read it may see them.

## How it behaves

- **Only the tab on screen is polled**: `squeue` every 15 s while Queue is
  shown, `sinfo` every 30 s while Nodes is, `sprio` every 5 minutes while
  Priority is; a job's details every 15 s while open (all can be changed:
  see Settings). After a failed command the wait
  doubles each time, up to 5 minutes; the error and the next try are shown
  in the status bar, which also gives Slurm's version and the last refresh.
- **Steady layout.** Column widths come from the terminal's width, not from
  the data, so nothing shifts between refreshes. On a narrow terminal the
  less important columns are left out.
- **tmux and screen.** Inside them it sends only basic cursor commands
  (`term.go`, from fleur), as old versions (tmux 2.7 on RHEL 8) ignore some
  newer ones and misplace text.
- **Times** are read with `SLURM_TIME_FORMAT=standard`, whatever the user's
  own setting.
- **Column widths.** The job name takes the room the other columns leave,
  and a name too long for it is cut in the middle, so its end (often a
  sample id) still shows. `[`/`]` and `<`/`>` resize a column; with the
  mouse, drag a column's heading: dragging STATE right widens NAME, the
  column on its left. A wider column takes its room from the name, else
  from the columns to its right. `=` fits the columns to what they hold
  (once: widths do not follow the data), and `=` again goes back. Widths
  change only when you change them or the terminal is resized.
- **The mouse** is captured for clicking tabs and rows, dragging headings
  and the wheel, using standard SGR mouse reporting. Inside tmux this needs tmux's
  `mouse on`. To select text while it is on, hold Shift in most terminals;
  `M` (or `--no-mouse`) leaves the mouse to the terminal.

## The commands

All in `internal/slurm/commands.go`:

```bash
sinfo --version
squeue --noheader -O 'JobID:|,JobArrayID:|,Partition:|,UserName:|,...,ReasonList:|,Name:|'
sinfo --noheader -N -O 'NodeList:|,PartitionName:|,StateLong:|,CPUsState:|,...,Reason:|'
scontrol -o show job ID
sacct --noheader --parsable2 --starttime now-24hours --user ME --format 'JobIDRaw,JobID,State,...,WorkDir,JobName'
scontrol show config
sprio --noheader -o '%i|%r|%u|%Y|%A|%B|%F|%J|%P|%Q|%T'
```

In Slurm 20.11 a long-format field written `Field:|` has size 0, which
prints the value whole and unpadded, followed by `|` (see `src/squeue/opts.c`
and `print.c` at tag `slurm-20-11-8-1`). The one field a person writes freely
(the job name; a node's reason) comes last, so a `|` inside it is kept.

## Fixtures from a real cluster

`scripts/capture-fixtures.sh` saves what these commands print (all jobs'
details, and every user's history for the last 24 hours), plus a few more
for later views (`scontrol -o show node|partition`, `scontrol show config`).
Every command in it only reads, and it copies no job output files.

```bash
scripts/capture-fixtures.sh                # into slurm-fixtures-<host>-<date>/
./slurm-monitor --fixtures slurm-fixtures-<host>-<date>
```

The captured files hold real user names, job names, paths and node names,
and this repository is public: review or scrub them before committing any. (The
`.gitignore` leaves `slurm-fixtures-*/` out.) A failed command leaves its
error in `stderr.txt` and the others still run; `commands.txt` lists how each
one ended.

The files in `internal/slurm/testdata/demo/` are synthetic: made up for
`--demo` and the tests, not taken from any cluster. With them (or with
replayed fixtures), History shows the same jobs whatever the window. So is
the Nextflow run in `nextflow/qc-run/`, which `--demo` imports into a
throwaway cache.

## Layout

```
main.go                flags: --demo, --fixtures DIR, --from DIR, --db FILE, --config FILE, --theme, --no-mouse, --version; import, collect
term.go                Bubble Tea options for tmux/screen (from fleur)
internal/config        the settings file
internal/slurm         the commands, a Runner (exec, or fixtures), the parsers
internal/nftrace        Nextflow's trace.txt, .command.trace and .command.run
internal/cache         the SQLite cache (schema, migrations, lock file)
internal/collect       collect: the snapshots' files, their lock, the loop
contrib/               a systemd user unit for collect
internal/ui            the Bubble Tea model: tabs, polling, the views
cmd/snapshot           render frames to HTML or text (docs, screenshots)
scripts/capture-fixtures.sh
```

## Rendering frames

```bash
go run ./cmd/snapshot -o frames.html 'Queue|queue' 'My jobs|queue|alice' 'Nodes|nodes'
go run ./cmd/snapshot -text -width 100 'Nodes by state|nodes|||1' 'A job|queue||||6|detail'
```

Each argument is `Title|TAB|WHO|FILTER|SORT|SELECT|FLAGS|ERROR`, FLAGS
being any of `help`, `picker`, `detail`, `process`, `stdout`, `stderr`,
`hours=N`; see
`cmd/snapshot/main.go`. Add `-fixtures DIR` to render captured output.

## Tests

```bash
go vet ./... && go test ./...
```

## Licence

MIT. `term.go`, the theme and the text helpers in `internal/ui`, and the
HTML conversion in `cmd/snapshot` come from fleur (MIT).
