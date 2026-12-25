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
# The files hold real user names, job names and node names. Review them
# before sharing or committing any of them.
#
# The squeue and sinfo lines must stay as slurm-monitor runs them
# (internal/slurm/commands.go); a test checks that they agree.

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

# For later views (job detail, history, priority) and settings.
$t scontrol show job -o > "$out/scontrol-jobs.txt" 2>> "$out/stderr.txt"
note $? scontrol-jobs.txt scontrol show job -o

$t scontrol show node -o > "$out/scontrol-nodes.txt" 2>> "$out/stderr.txt"
note $? scontrol-nodes.txt scontrol show node -o

$t scontrol show partition -o > "$out/scontrol-partitions.txt" 2>> "$out/stderr.txt"
note $? scontrol-partitions.txt scontrol show partition -o

$t scontrol show config > "$out/scontrol-config.txt" 2>> "$out/stderr.txt"
note $? scontrol-config.txt scontrol show config

$t sacct --allusers --allocations --parsable2 --starttime now-2hours --format JobIDRaw,JobID,JobName,User,Account,Partition,State,ExitCode,Submit,Start,End,Elapsed,NCPUS,NNodes,ReqMem,NodeList > "$out/sacct.txt" 2>> "$out/stderr.txt"
note $? sacct.txt sacct --allusers --allocations ...

$t sprio --noheader -o '%i|%r|%u|%Y|%A|%B|%F|%J|%P|%Q|%T' > "$out/sprio.txt" 2>> "$out/stderr.txt"
note $? sprio.txt sprio -o ...

echo "Done. These files hold real user, job and node names: review them before sharing."
