# slurm-monitor

A terminal view of a Slurm cluster: the job queue, the nodes, finished jobs,
the priority of pending ones, and how much of what Nextflow tasks requested
they used. It only reads, through Slurm's usual client commands (`squeue`,
`sinfo`, `scontrol`, `sacct`, `sprio`), so any user can run it, with no
special privileges. It targets Slurm 20.11 (no `--json` needed).

![The Queue tab, with a running Nextflow task's details below](docs/images/queue.svg)

**Documentation:** https://dfornika.github.io/slurm-monitor/

## Install

Each CI run builds a static linux/amd64 binary, the
`slurm-monitor-linux-amd64` artifact on the run's page under Actions. Copy
it to a login node as it is. Or build it:

```bash
CGO_ENABLED=0 go build -o slurm-monitor .
```

## Quick start

```bash
./slurm-monitor --demo     # made-up data, no Slurm needed
./slurm-monitor            # on a login node, as yourself
```

`tab` or `1`-`5` switch tabs (Queue, Nodes, History, Priority, Efficiency),
`enter` opens a job's details, `/` filters, `?` lists the keys, `q` quits.

![The Nodes tab, with the LOAD meter](docs/images/nodes.svg)

## More

- [Tabs and keys](https://dfornika.github.io/slurm-monitor/views/): job
  details, Nextflow tasks' work dirs, the file viewer
- [Efficiency and Nextflow runs](https://dfornika.github.io/slurm-monitor/efficiency/)
- [Collecting snapshots](https://dfornika.github.io/slurm-monitor/collect/)
  (`slurm-monitor collect`, `--from`) and their
  [JSON format](https://dfornika.github.io/slurm-monitor/snapshots/)
- [Settings](https://dfornika.github.io/slurm-monitor/config/),
  [Troubleshooting](https://dfornika.github.io/slurm-monitor/troubleshooting/),
  [Development](https://dfornika.github.io/slurm-monitor/development/)

The same pages are in [`docs/`](docs/).

## Licence

MIT. `term.go`, the theme and the text helpers in `internal/ui`, and the
HTML conversion in `cmd/snapshot` come from
[fleur](https://github.com/fleur-cwl/fleur) (MIT).
