# slurm-monitor

A terminal view of a Slurm cluster: the job queue, the nodes, finished jobs
and the priority of pending ones. It only reads, through the usual client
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
| `tab`, `1`-`4` | Queue / Nodes / History / Priority (or click the tab) |
| `↑`/`↓`, `j`/`k`, `pgup`/`pgdn`, `g`/`G` | move the selection |
| `m` | Queue, History: my jobs only, or everyone's |
| `u` | Queue, History: pick a user whose jobs to show |
| `enter` | Queue: the selected job's details (`esc` back) |
| `l`, `e` | job details: the end of the job's stdout, stderr |
| `+`, `-` | History: a longer or shorter time window |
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

**Job details** (`enter` on a Queue row) are the job's `scontrol show job`:
state and reason, dependency, times, resources (TRES, memory, nodes), work
directory, command and output files. `l` and `e` show the end of its stdout
and stderr files (the last 256 KB, reread every 3 s) when they can be read
from where slurm-monitor runs, as you; a file on a node's local disk cannot.

**History** shows finished jobs from `sacct`: your own by default (`m` for
everyone's, `u` for one user), over the last 24 hours (`+` widens it to
3, 7 or 30 days). It shows state, exit code, elapsed and CPU time, CPUs,
memory requested (`16G/node`, `500M/cpu`) and the largest MaxRSS of any of
the job's steps. sacct reports CPU time and MaxRSS only where the cluster
gathers job accounting (`JobAcctGatherType` other than `jobacct_gather/none`);
without it they show as `-` and blank, and the tab's title says so. It runs
when the tab is opened and on `r`, not on a timer. Without job accounting
(slurmdbd), the tab shows sacct's error instead.

**Priority** shows pending jobs from `sprio`, highest priority first, with
the weighted factors (age, fair-share, job size, partition, QOS, TRES) that
add up to it, and the job's name and reason from the queue. Its columns
start as Queue's do: job id, user, partition, name. It refreshes every 5
minutes while shown. sprio needs the multifactor priority plugin;
without it the tab shows sprio's error.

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

# how often each view reruns its command while it is shown (5s at least,
# to go easy on slurmctld). History runs only when opened and on r.
[poll]
queue = "15s"     # squeue
nodes = "30s"     # sinfo
priority = "5m"   # sprio
job = "15s"       # an open job's details (scontrol show job)

[nodes]
# LOAD as a meter of load per CPU, beside the number
load_meter = true
# where the meter turns yellow, orange and red, as load per CPU
load_levels = [0.7, 0.9, 1.0]
```

Durations are written like `"30s"`, `"2m"` or `"1m30s"`. A setting that
is not one of these, or a value out of range, stops slurm-monitor with an
error naming it, so a typo does not go unnoticed.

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
sacct --noheader --parsable2 --starttime now-24hours --user ME --format 'JobIDRaw,JobID,State,...,JobName'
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
replayed fixtures), History shows the same jobs whatever the window.

## Layout

```
main.go                flags: --demo, --fixtures DIR, --config FILE, --theme, --no-mouse, --version
term.go                Bubble Tea options for tmux/screen (from fleur)
internal/config        the settings file
internal/slurm         the commands, a Runner (exec, or fixtures), the parsers
internal/ui            the Bubble Tea model: tabs, polling, Queue and Nodes views
cmd/snapshot           render frames to HTML or text (docs, screenshots)
scripts/capture-fixtures.sh
```

## Rendering frames

```bash
go run ./cmd/snapshot -o frames.html 'Queue|queue' 'My jobs|queue|alice' 'Nodes|nodes'
go run ./cmd/snapshot -text -width 100 'Nodes by state|nodes|||1' 'A job|queue||||6|detail'
```

Each argument is `Title|TAB|WHO|FILTER|SORT|SELECT|FLAGS|ERROR`, FLAGS
being any of `help`, `picker`, `detail`, `stdout`, `stderr`, `hours=N`; see
`cmd/snapshot/main.go`. Add `-fixtures DIR` to render captured output.

## Tests

```bash
go vet ./... && go test ./...
```

## Licence

MIT. `term.go`, the theme and the text helpers in `internal/ui`, and the
HTML conversion in `cmd/snapshot` come from fleur (MIT).
