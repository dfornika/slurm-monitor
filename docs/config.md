# Settings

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

## Every setting

| Setting | Default | Allowed | |
|---|---|---|---|
| `mouse` | `true` | `true`, `false` | capture the mouse; `--no-mouse`, `M` |
| `theme` | `"auto"` | `auto`, `dark`, `light` | colours; `--theme` |
| `db` | (unset) | a path | the Efficiency cache; `--db` |
| `from` | (unset) | a directory, or `-` | show collect's snapshots; `--from` |
| `nextflow` | `"auto"` | `auto`, `on`, `off` | Nextflow tasks' details |
| `poll.queue` | `"15s"` | `5s` or more | `squeue` |
| `poll.nodes` | `"30s"` | `5s` or more | `sinfo` |
| `poll.priority` | `"5m"` | `5s` or more | `sprio` |
| `poll.job` | `"15s"` | `5s` or more | an open job's details |
| `poll.history` | `"10m"` | `5s` or more | collect only: `sacct` |
| `collect.dir` | (unset) | a directory | where collect writes; `collect --dir` |
| `collect.history_hours` | `24` | 1 to 744 | the history snapshot's window |
| `viewer.max_mb` | `4` | 1 to 1024 | how much of a big file the viewer reads |
| `efficiency.days` | `30` | 0 (all time) or more | Efficiency's first time window |
| `nodes.load_meter` | `true` | `true`, `false` | LOAD as a meter |
| `nodes.load_levels` | `[0.7, 0.9, 1.0]` | three rising numbers above 0 | where the meter turns yellow, orange, red |
