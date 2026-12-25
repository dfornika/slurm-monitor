# slurm-monitor

A terminal view of a Slurm cluster: the job queue, the nodes, finished jobs,
the priority of pending ones, and how much of what Nextflow tasks requested
they used. It only reads, through Slurm's usual client commands (`squeue`,
`sinfo`, `scontrol`, `sacct`, `sprio`), so any user can run it, with no
special privileges.

![The Queue tab, with a running Nextflow task's details in the panel below](images/queue.svg){ .shot }

It targets Slurm 20.11, which has no `--json` output: it asks Slurm's
commands for delimited text and parses that. It is built with
[Bubble Tea](https://github.com/charmbracelet/bubbletea) v2 and
[Lip Gloss](https://github.com/charmbracelet/lipgloss) v2, following the
terminal view of [fleur](https://github.com/fleur-cwl/fleur).

- **[Getting started](install.md):** build it or copy the static binary,
  and try it with made-up data.
- **[Tabs and keys](views.md):** Queue and a job's details, Nodes, History,
  Priority, and the file viewer.
- **[Efficiency and Nextflow runs](efficiency.md):** what tasks asked for
  and used, by process and by run.
- **[Collecting snapshots](collect.md):** one background reader for any
  number of views, and the JSON files it writes ([format](snapshots.md)).
- **[Settings](config.md)**, **[Troubleshooting](troubleshooting.md)** and
  **[Development](development.md)**.
