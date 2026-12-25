# slurm-monitor

A terminal view of a Slurm cluster: the job queue and the nodes. It only
reads, through the usual client commands (`squeue`, `sinfo`), so any user
can run it, with no special privileges. Built with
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
| `tab`, `1`, `2` | Queue / Nodes |
| `↑`/`↓`, `j`/`k`, `pgup`/`pgdn`, `g`/`G` | move the selection |
| `m` | Queue: my jobs only, or everyone's again |
| `u` | Queue: pick a user whose jobs to show |
| `/` | filter the rows by text (`enter` keeps it, `esc` clears it) |
| `s` | change the sort order |
| `r` | refresh now |
| `?` | help |
| `q` | quit |

**Queue** (the default tab) shows the whole queue: job id (`1234_5` for an
array task), user, partition, name, state, time used and limit, nodes, CPUs,
memory requested, and why a pending job waits or where a running one runs.
By default running jobs come first, then pending ones by priority.

**Nodes** shows each node once, with all its partitions: state (with
Slurm's flags, such as `*` for not responding), CPUs allocated, load, memory
allocated, GRES, and the reason a node is down or drained.

## How it behaves

- **Only the tab on screen is polled**: `squeue` every 15 s while Queue is
  shown, `sinfo` every 30 s while Nodes is. After a failed command the wait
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
- The mouse is left to the terminal, so text (a job id) can be selected and
  copied as usual.

## The commands

All in `internal/slurm/commands.go`:

```bash
sinfo --version
squeue --noheader -O 'JobID:|,JobArrayID:|,Partition:|,UserName:|,...,ReasonList:|,Name:|'
sinfo --noheader -N -O 'NodeList:|,PartitionName:|,StateLong:|,CPUsState:|,...,Reason:|'
```

In Slurm 20.11 a long-format field written `Field:|` has size 0, which
prints the value whole and unpadded, followed by `|` (see `src/squeue/opts.c`
and `print.c` at tag `slurm-20-11-8-1`). The one field a person writes freely
(the job name; a node's reason) comes last, so a `|` inside it is kept.

## Fixtures from a real cluster

`scripts/capture-fixtures.sh` saves what these commands print, plus a few
more for later views (`scontrol show job|node|partition -o`,
`scontrol show config`, `sacct`, `sprio`). Every command in it only reads.

```bash
scripts/capture-fixtures.sh                # into slurm-fixtures-<host>-<date>/
./slurm-monitor --fixtures slurm-fixtures-<host>-<date>
```

The captured files hold real user names, job names and node names, and this
repository is public: review or scrub them before committing any. (The
`.gitignore` leaves `slurm-fixtures-*/` out.) A failed command leaves its
error in `stderr.txt` and the others still run; `commands.txt` lists how each
one ended.

The files in `internal/slurm/testdata/demo/` are synthetic: made up for
`--demo` and the tests, not taken from any cluster.

## Layout

```
main.go                flags: --demo, --fixtures DIR, --version
term.go                Bubble Tea options for tmux/screen (from fleur)
internal/slurm         the commands, a Runner (exec, or fixtures), the parsers
internal/ui            the Bubble Tea model: tabs, polling, Queue and Nodes views
cmd/snapshot           render frames to HTML or text (docs, screenshots)
scripts/capture-fixtures.sh
```

`internal/slurm` also has a parser for `scontrol show ... -o` for the job
detail view to come.

## Rendering frames

```bash
go run ./cmd/snapshot -o frames.html 'Queue|queue' 'My jobs|queue|alice' 'Nodes|nodes'
go run ./cmd/snapshot -text -width 100 'Nodes by state|nodes|||1'
```

Each argument is `Title|TAB|WHO|FILTER|SORT|SELECT|help|picker|ERROR`; see
`cmd/snapshot/main.go`. Add `-fixtures DIR` to render captured output.

## Tests

```bash
go vet ./... && go test ./...
```

## Licence

MIT. `term.go`, the theme and the text helpers in `internal/ui`, and the
HTML conversion in `cmd/snapshot` come from fleur (MIT).
