#!/usr/bin/env bash
# capture-fixtures.sh: save what slurm-monitor's Slurm commands print on this
# cluster, for tests and for replaying with `slurm-monitor --fixtures DIR`.
#
#   scripts/capture-fixtures.sh [DIR]
#
# Every command here only reads: nothing is submitted, changed or cancelled,
# and no elevated privileges are needed. DIR defaults to
# slurm-fixtures-<host>-<date>. A command that fails leaves its error in
# DIR/stderr.txt and the rest still run.
#
# The files hold real user names, job names, paths and node names, and the
# slurm-monitor repository is public. Review or scrub them before sharing or
# committing any of them.
#
# The squeue, sinfo, scontrol job, sacct and sprio lines must stay as
# slurm-monitor runs them (internal/slurm/commands.go); a test checks that
# they agree. Job output files (stdout, stderr) are not copied.

set -u

out=${1:-slurm-fixtures-$(hostname -s)-$(date +%Y%m%d-%H%M%S)}
mkdir -p "$out"
: > "$out/stderr.txt"
: > "$out/commands.txt"

# times as 2026-12-25T10:00:00, as slurm-monitor asks for
export SLURM_TIME_FORMAT=standard

t=""
if command -v timeout > /dev/null; then
  t="timeout 120"
fi

# note records how a command ended: note STATUS FILE COMMAND...
note() {
  local status=$1 file=$2
  shift 2
  printf '%s\texit %s\t%s\n' "$file" "$status" "$*" >> "$out/commands.txt"
  if [ "$status" -ne 0 ]; then
    echo "  $file: exit $status (see stderr.txt)"
  else
    echo "  $file: $(wc -l < "$out/$file") lines"
  fi
}

echo "Saving into $out"

# Used by slurm-monitor now.
$t sinfo --version > "$out/sinfo-version.txt" 2>> "$out/stderr.txt"
note $? sinfo-version.txt sinfo --version

$t squeue --noheader -O 'JobID:|,JobArrayID:|,Partition:|,UserName:|,Account:|,QOS:|,State:|,TimeUsed:|,TimeLimit:|,NumNodes:|,NumCPUs:|,MinMemory:|,SubmitTime:|,StartTime:|,PriorityLong:|,ReasonList:|,Name:|' > "$out/squeue.txt" 2>> "$out/stderr.txt"
note $? squeue.txt squeue -O ...

$t sinfo --noheader -N -O 'NodeList:|,PartitionName:|,StateLong:|,CPUsState:|,CPUsLoad:|,Memory:|,AllocMem:|,FreeMem:|,Gres:|,Features:|,Reason:|' > "$out/sinfo-nodes.txt" 2>> "$out/stderr.txt"
note $? sinfo-nodes.txt sinfo -N -O ...

# Job details, history and priority, as slurm-monitor runs them (its own
# runs ask for one job, or one user's history; these ask for all of them
# over the last 24 hours).
$t scontrol -o show job > "$out/scontrol-jobs.txt" 2>> "$out/stderr.txt"
note $? scontrol-jobs.txt scontrol -o show job

$t sacct --noheader --parsable2 --starttime now-24hours --allusers --format 'JobIDRaw,JobID,State,ExitCode,User,Account,Partition,Submit,Start,End,Elapsed,TotalCPU,NCPUS,NNodes,ReqMem,MaxRSS,NodeList,WorkDir,JobName' > "$out/sacct.txt" 2>> "$out/stderr.txt"
note $? sacct.txt sacct --allusers ...

$t sprio --noheader -o '%i|%r|%u|%Y|%A|%B|%F|%J|%P|%Q|%T' > "$out/sprio.txt" 2>> "$out/stderr.txt"
note $? sprio.txt sprio -o ...

# For later views and settings.
$t scontrol -o show node > "$out/scontrol-nodes.txt" 2>> "$out/stderr.txt"
note $? scontrol-nodes.txt scontrol -o show node

$t scontrol -o show partition > "$out/scontrol-partitions.txt" 2>> "$out/stderr.txt"
note $? scontrol-partitions.txt scontrol -o show partition

$t scontrol show config > "$out/scontrol-config.txt" 2>> "$out/stderr.txt"
note $? scontrol-config.txt scontrol show config

echo "Done. These files hold real user, job and node names and paths, and the slurm-monitor"
echo "repository is public: review or scrub them before sharing or committing any."
