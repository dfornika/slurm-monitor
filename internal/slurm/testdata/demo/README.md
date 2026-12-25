# Synthetic demo fixtures

These files are **made up**. They were written by hand (with a small
generator) in the format that Slurm 20.11 prints for the commands in
`internal/slurm/commands.go`; no real cluster's users, jobs or nodes are in
them. `slurm-monitor --demo` shows them, and the tests read them.

To replay real output instead, capture it with `scripts/capture-fixtures.sh`
and run `slurm-monitor --fixtures DIR`. Captured files hold real user names,
job names and node names: review them before sharing or committing any.

`scontrol-jobs.txt`, `sacct.txt`, `sprio.txt` and the files in `logs/`
(the demo's job output, shown by `l` and `e` in a job's details) are made up
the same way.

`nextflow/qc-run/` is a made-up Nextflow run (its trace report, and each
task's `.command.trace`, `.command.run` and `.exitcode`), in the formats
Nextflow writes, for the demo's Efficiency tab.
