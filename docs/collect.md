# Collecting snapshots

`slurm-monitor collect` runs in the background and does the polling once,
for any number of views:

```bash
slurm-monitor collect                # until stopped; --once for one round
slurm-monitor --from -               # a view of what it wrote
slurm-monitor --from /shared/lab/slurm-monitor
```

It runs `squeue`, `sinfo` and `sprio` at the `[poll]` intervals, and
`sacct` for every user's jobs of the last 24 hours every 10 minutes, and
writes each as a JSON file ([the format](snapshots.md)) in its directory,
`~/.local/share/slurm-monitor/snapshots` unless `--dir` or `collect.dir`
says otherwise. Each file is written whole to a temporary file and then
renamed, so a reader never sees half of one. A command that fails leaves
the file as it was, with the error in the manifest.

It is also the cache's routine writer: finished jobs' CPU time and MaxRSS
(where the cluster records them), and the `.command.trace` in the work dir
of each finished Nextflow task (a job named `nf-…`) that the cache does not
have yet. It writes only while holding the cache's lock file, and waits
for an `import` that holds it (as `import` waits for it).

## One collect per directory

 collect holds `collect.lock` in its
directory (host, process, user, start), refreshed every 30 seconds. A
second collect for the directory stops at once and names the first. A lock
left by a collect that died is taken over: at once on the same host, and
after 5 minutes without a refresh from another host, as when the directory is on NFS and collect ran on another
login node.

## Views of snapshots

Views of snapshots (`--from DIR`, or `from` in the settings) read the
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

## As a systemd user service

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
