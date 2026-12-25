#!/usr/bin/env bash
# Draws the screenshots in docs/images from the --demo data, as SVG images
# (the TUI's own rendering, so they match the code they come from):
#
#   scripts/screenshots.sh            # into docs/images
#   scripts/screenshots.sh DIR
#
# Each frame is TITLE|TAB|WHO|FILTER|SORT|SELECT|FLAGS (see cmd/snapshot).
set -euo pipefail
cd "$(dirname "$0")/.."
out=${1:-docs/images}
mkdir -p "$out"
shot() { # height, then frames
	local h=$1
	shift
	go run ./cmd/snapshot -svg "$out" -width 120 -height "$h" "$@"
}
shot 36 'queue|queue||||13|sub=info'   # Queue, a Nextflow task's details below
shot 22 'nodes|nodes'                  # Nodes, the LOAD meter
shot 11 'efficiency|efficiency'        # Efficiency by process
shot 17 'task-files|queue||||13|max,sub=files' # a task's work dir
