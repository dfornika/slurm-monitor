# Development

## Layout

```
main.go                flags: --demo, --fixtures DIR, --from DIR, --db FILE, --config FILE, --theme, --no-mouse, --version; import, collect
term.go                Bubble Tea options for tmux/screen (from fleur)
internal/config        the settings file
internal/slurm         the commands, a Runner (exec, or fixtures), the parsers
internal/nftrace        Nextflow's trace.txt, .command.trace and .command.run
internal/cache         the SQLite cache (schema, migrations, lock file)
internal/collect       collect: the snapshots' files, their lock, the loop
contrib/               a systemd user unit for collect
internal/ui            the Bubble Tea model: tabs, polling, the views
cmd/snapshot           render frames to HTML or text (docs, screenshots)
scripts/capture-fixtures.sh
```

## Tests

```bash
go vet ./... && go test ./...
```

CI runs `gofmt`, `go vet` and `go test`, then builds the static binary.

## The commands

All in `internal/slurm/commands.go`:

```bash
sinfo --version
squeue --noheader -O 'JobID:|,JobArrayID:|,Partition:|,UserName:|,...,ReasonList:|,Name:|'
sinfo --noheader -N -O 'NodeList:|,PartitionName:|,StateLong:|,CPUsState:|,...,Reason:|'
scontrol -o show job ID
sacct --noheader --parsable2 --starttime now-24hours --user ME --format 'JobIDRaw,JobID,State,...,WorkDir,JobName'
scontrol show config
sprio --noheader -o '%i|%r|%u|%Y|%A|%B|%F|%J|%P|%Q|%T'
```

In Slurm 20.11 a long-format field written `Field:|` has size 0, which
prints the value whole and unpadded, followed by `|` (see `src/squeue/opts.c`
and `print.c` at tag `slurm-20-11-8-1`). The one field a person writes freely
(the job name; a node's reason) comes last, so a `|` inside it is kept.

## Fixtures from a real cluster

`scripts/capture-fixtures.sh` saves what these commands print (all jobs'
details, and every user's history for the last 24 hours), plus a few more
for later views (`scontrol -o show node|partition`, `scontrol show config`).
Every command in it only reads, and it copies no job output files.

```bash
scripts/capture-fixtures.sh                # into slurm-fixtures-<host>-<date>/
./slurm-monitor --fixtures slurm-fixtures-<host>-<date>
```

The captured files hold real user names, job names, paths and node names,
and this repository is public: review or scrub them before committing any. (The
`.gitignore` leaves `slurm-fixtures-*/` out.) A failed command leaves its
error in `stderr.txt` and the others still run; `commands.txt` lists how each
one ended.

The files in `internal/slurm/testdata/demo/` are synthetic: made up for
`--demo` and the tests, not taken from any cluster. With them (or with
replayed fixtures), History shows the same jobs whatever the window. So is
the Nextflow run in `nextflow/qc-run/`, which `--demo` imports into a
throwaway cache.

## Rendering frames

```bash
go run ./cmd/snapshot -o frames.html 'Queue|queue' 'My jobs|queue|alice' 'Nodes|nodes'
go run ./cmd/snapshot -text -width 100 'Nodes by state|nodes|||1' 'A job|queue||||6|detail'
```

Each argument is `Title|TAB|WHO|FILTER|SORT|SELECT|FLAGS|ERROR`, FLAGS
being any of `help`, `picker`, `detail`, `max`, `process`, `stdout`,
`stderr`, `sub=NAME` (a job detail sub-tab: `info`, `script`, `files`,
`out`, `err`) and `hours=N`; see `cmd/snapshot/main.go`. Add `-fixtures DIR` to render captured output.

`-svg DIR` writes each frame as `DIR/TITLE.svg` instead: the TUI's own
rendering as an image, each word placed on the terminal's grid, so the
columns line up in any monospaced font.

## Screenshots

The images in these docs and the README are drawn from the `--demo` data:

```bash
scripts/screenshots.sh     # rewrites docs/images/*.svg
```

Run it after a change to how a view looks, and look at the images before
committing them.

## These docs

The site is built with [Zensical](https://zensical.org), which reads
`mkdocs.yml`, as fleur's docs are. Preview it with:

```bash
uv run --no-project --with-requirements requirements-docs.txt zensical serve
```

The Docs workflow builds the site on every pull request (a broken link
fails it) and publishes it to GitHub Pages from `main`.
Publishing needs Settings > Pages > Source set to "GitHub Actions", and the
`github-pages` environment (Settings > Environments) to allow `main` under
its deployment branches. Actions > Docs > Run workflow builds and
publishes it again.

## Licence

MIT. `term.go`, the theme and the text helpers in `internal/ui`, and the
HTML conversion in `cmd/snapshot` come from fleur (MIT).
