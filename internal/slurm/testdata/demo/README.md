# Synthetic demo fixtures

These files are **made up**. They were written by hand (with a small
generator) in the format that Slurm 20.11 prints for the commands in
`internal/slurm/commands.go`; no real cluster's users, jobs or nodes are in
them. `slurm-monitor --demo` shows them, and the tests read them.

To replay real output instead, capture it with `scripts/capture-fixtures.sh`
and run `slurm-monitor --fixtures DIR`. Captured files hold real user names,
job names and node names: review them before sharing or committing any.

`scontrol-jobs.txt`, `sacct.txt`, `sprio.txt` and the job output under
`home/` (at the paths the jobs' StdOut and StdErr name, as the demo reads
these files as if this directory were `/`) are made up the same way.

`scratch/dmitri/qc-run/work/5a/…` is the work dir of job 48114, a made-up
running Nextflow task (QC:SPADES (S07)): its `.command.sh`, `.command.run`,
output and staged inputs. go:embed cannot hold symbolic links, so a file
`NAME.symlink` shows in the demo as a link `NAME` to where its contents
say.

`nextflow/qc-run/` is a made-up Nextflow run (its trace report, and each
task's `.command.trace`, `.command.run` and `.exitcode`), in the formats
Nextflow writes, for the demo's Efficiency tab.
