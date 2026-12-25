# Tabs and keys

There are five tabs: Queue, Nodes, History, Priority and Efficiency. Only
the tab on screen is polled. `?` shows the keys in the monitor too.

## Keys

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

## Queue

**Queue** (the default tab) shows the whole queue: job id (`1234_5` for an
array task), user, partition, name, state, time used and limit, nodes, CPUs,
memory requested, and why a pending job waits or where a running one runs.
By default running jobs come first, then pending ones by priority.

## Job details

**Job details** (`enter` or `d` on a Queue row) are the job's `scontrol
show job`: state and reason, dependency, times, resources (TRES, memory,
nodes), work directory, command and output files. They show in a panel
under the queue, a third of the screen's height, which follows the
selected job: move through the queue and the panel shows each job you stop
on. `J`/`K` (or the wheel over the panel) scroll it, and `z` gives the
details the whole pane, and back. On a terminal too short for both, the
details take the whole pane.

![A Nextflow task's work dir, in the Files sub-tab](images/task-files.svg){ .shot }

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

### Nextflow tasks

**Nextflow tasks** are found by their work dir: one that holds a
`.command.run` (as every Nextflow task's does). Their details also show
Info's Nextflow lines: the process and tag (`.command.run`'s `### name:`),
the exit code (`.exitcode`), what the task used (`.command.trace`, both
written when it ends), what it asked for and its container. Other jobs'
details are as they were. `nextflow = "off"` in the settings turns this
off, and `"on"` treats every job's work dir as a task's.

## The file viewer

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

## History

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

## Priority

**Priority** shows pending jobs from `sprio`, highest priority first, with
the weighted factors (age, fair-share, job size, partition, QOS, TRES) that
add up to it, and the job's name and reason from the queue. Its columns
start as Queue's do: job id, user, partition, name. It refreshes every 5
minutes while shown. sprio needs the multifactor priority plugin;
without it the tab shows sprio's error.

## Nodes

![The Nodes tab, with the LOAD meter](images/nodes.svg){ .shot }

**Nodes** shows each node once, with all its partitions: state (with
Slurm's flags, such as `*` for not responding), CPUs allocated, load, memory
allocated, GRES, and the reason a node is down or drained. LOAD is a meter
of the load per CPU, beside the load itself: green below 0.7 per CPU, yellow
below 0.9, orange below 1.0, and red at 1.0 and above, when the node is
running more than it has CPUs for. The levels can be set, and the meter
turned off (see [Settings](config.md)).

## Efficiency

What Nextflow tasks asked for and used, by process: see
[Efficiency and Nextflow runs](efficiency.md).

## How it behaves

- **Only the tab on screen is polled**: `squeue` every 15 s while Queue is
  shown, `sinfo` every 30 s while Nodes is, `sprio` every 5 minutes while
  Priority is; a job's details every 15 s while open (all can be changed:
  see [Settings](config.md)). After a failed command the wait
  doubles each time, up to 5 minutes; the error and the next try are shown
  in the status bar, which also gives Slurm's version and the last refresh.
- **Steady layout.** Column widths come from the terminal's width, not from
  the data, so nothing shifts between refreshes. On a narrow terminal the
  less important columns are left out.
- **tmux and screen.** Inside them it sends only basic cursor commands
  (see [Troubleshooting](troubleshooting.md#tmux-and-screen)), as old versions (tmux 2.7 on RHEL 8) ignore some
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
