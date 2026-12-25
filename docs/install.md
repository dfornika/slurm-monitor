# Getting started

## Get the binary

Each CI run builds a static linux/amd64 binary, the
`slurm-monitor-linux-amd64` artifact of the run on the repository's Actions
page. It needs nothing else, so it can be copied to a cluster's login node
as it is:

```bash
chmod +x slurm-monitor
./slurm-monitor --version
```

Or build it with Go (the version in `go.mod`):

```bash
git clone https://github.com/dfornika/slurm-monitor
cd slurm-monitor
CGO_ENABLED=0 go build -o slurm-monitor .
```

## Try it without a cluster

```bash
./slurm-monitor --demo
```

`--demo` shows made-up jobs, nodes and Nextflow runs, and runs no Slurm
command, so it works anywhere. Press `?` for the keys, `tab` or `1`-`5`
for the tabs, and `q` to quit.

## On a cluster

```bash
./slurm-monitor
```

Run it on a login node, as yourself, where `squeue` and the other client
commands work. It opens on the Queue tab with everyone's jobs; `m` shows
only yours. See [Tabs and keys](views.md) for the rest.

## Command line

```text
slurm-monitor [--demo | --fixtures DIR | --from DIR] [--db FILE] [--config FILE]
              [--theme auto|dark|light] [--no-mouse] [--version]
slurm-monitor import [--again] [--db FILE] [--config FILE] PATH...
slurm-monitor collect [--dir DIR] [--db FILE] [--config FILE] [--once] [--demo]
```

| Flag | |
|---|---|
| `--demo` | made-up data, no Slurm needed |
| `--fixtures DIR` | replay output saved by `scripts/capture-fixtures.sh` ([Development](development.md#fixtures-from-a-real-cluster)) |
| `--from DIR` | show the snapshots that [collect](collect.md) writes (`-` for its usual directory) |
| `--db FILE` | the [Efficiency](efficiency.md) cache |
| `--config FILE` | the [settings](config.md) file |
| `--theme` | colours for a dark or light terminal (`auto` asks the terminal) |
| `--no-mouse` | leave the mouse to the terminal |

`import` reads Nextflow runs into the cache ([Efficiency](efficiency.md));
`collect` writes JSON snapshots for views and other readers
([Collecting snapshots](collect.md)).
