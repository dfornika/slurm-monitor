# Troubleshooting

## tmux and screen

Inside tmux or screen, slurm-monitor tells Bubble Tea the terminal is a
plain `vt100` (it keeps the real colours), so that it sends only basic
cursor commands: old versions, such as tmux 2.7 on RHEL 8, ignore some
newer ones and leave text in the wrong place. If text still lands in the
wrong place, say which tmux version (`tmux -V`) and `TERM` it was.

Clicking and the wheel need tmux's mouse mode (`set -g mouse on`). To
select text with the mouse while slurm-monitor has it, hold Shift (in most
terminals), or press `M`, or start it with `--no-mouse`.

## Slurm's commands fail

The error shows in the tab's title, and the next try in the status bar;
after a failure the wait doubles each time, up to 5 minutes.

- **History is empty or shows an error:** `sacct` needs job accounting
  (slurmdbd). Without it, History has nothing to show.
- **Priority shows an error:** `sprio` needs the multifactor priority
  plugin.
- **No CPU time or MaxRSS:** where the cluster's `JobAcctGatherType` is
  `jobacct_gather/none`, Slurm records neither, so History leaves those
  columns out and says why, and Efficiency has only Nextflow's own numbers
  (`.command.trace`).

## The cache on NFS

The Efficiency cache is one SQLite file in your home directory, which is
often on NFS. It uses SQLite's rollback journal (not WAL, which NFS cannot
share), waits up to 10 s for a lock, and writes only while holding a lock
file, `cache.db.lock`, which names who holds it. If locking still fails,
keep the cache on a local disk:

```bash
slurm-monitor --db /tmp/$USER-slurm-monitor.db
```

or set `db` in the [settings](config.md).

## A job's files cannot be shown

Job details read a job's work dir and output as you, from the machine
slurm-monitor runs on. A file on a compute node's local disk, or one you
may not read (another user's work dir), cannot be shown: the sub-tab shows
the error instead. Nothing in a work dir is ever written.

## collect

- **It stops at once, naming another collect:** only one collect may write
  to a directory; the message names the host and process that holds
  `collect.lock`. A lock left by a collect that died is taken over (at once
  on the same host, after 5 minutes from another).
- **The status bar says collect may have stopped:** the snapshot is more
  than three of collect's intervals late. Check that it is still running
  (`journalctl --user -u slurm-monitor-collect` for the systemd service).
- **The systemd service stops when you log out:** a user service runs only
  while you are logged in unless lingering is on
  (`loginctl enable-linger $USER`), which many clusters leave to admins.

## Settings stop it from starting

A setting slurm-monitor does not know, or a value out of range, stops it
with an error naming the setting, so that a typo does not go unnoticed.
