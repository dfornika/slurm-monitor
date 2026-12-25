# The snapshot files

`slurm-monitor collect` writes these files; `--from` views, and other
programs (a web page, a report), read them.

All are UTF-8 JSON. Times are RFC 3339 (`2026-12-25T10:30:00-08:00`), and
`""` when unknown; a field may be added within a schema, so a reader
should ignore fields it does not know. `schema` goes up only when a change
would break a reader.

`manifest.json`, rewritten after each read:

```json
{
  "schema": 1,
  "updated": "2026-12-25T10:30:05-08:00",
  "host": "login1", "user": "analysis", "pid": 41211,
  "started": "2026-12-25T08:00:00-08:00",
  "slurm_version": "20.11.8",
  "job_acct_gather_type": "jobacct_gather/none",
  "files": {
    "queue":    {"file": "queue.json", "taken": "2026-12-25T10:30:05-08:00", "every_seconds": 15},
    "priority": {"file": "priority.json", "taken": "2026-12-25T10:25:00-08:00", "every_seconds": 300,
                 "error": "sprio: error: ...", "error_at": "2026-12-25T10:30:00-08:00"}
  }
}
```

`error` and `error_at` are there while the last read failed; `taken` is
then the time of the data the file still holds.

Each of `queue.json`, `nodes.json`, `priority.json` and `history.json`
starts with `schema`, `kind` (its name), `taken`, `host`, `slurm_version`
and `every_seconds`, then holds its rows:

- **`queue.json`**, `jobs`: `id` (unique, also per array task),
  `display_id` (`1234_5`, `1234_[6-10]`), `partition`, `user`, `account`,
  `qos`, `state`, `time_used` and `time_limit` (as Slurm prints them),
  `used_seconds`, `limit_seconds` (`-1`: none), `nodes`, `cpus`,
  `min_memory` (`4G`, `500M`, per node or per CPU as requested), `submit`,
  `start` (expected, while pending), `priority`, `reason` (`(Priority)`
  while pending, else the node list), `name`.
- **`nodes.json`**, `nodes`: `name`, `partitions` (a list), `state` (with
  Slurm's flags: `mixed~`, `drained*`), `cpus_alloc`, `cpus_idle`,
  `cpus_other`, `cpus_total`, `load` (`-1`: not reported), `memory_mb`,
  `alloc_mem_mb`, `free_mem_mb` (`-1`: not reported), `gres`, `features`,
  `reason`.
- **`priority.json`**, `priority`: `id`, `partition`, `user`, `priority`,
  and the weighted factors `age`, `assoc`, `fairshare`, `jobsize`,
  `partition_prio`, `qos`, and `tres` as printed (`cpu=12,mem=3`).
- **`history.json`**, `hours` (the window) and `history`: `id`,
  `display_id`, `state` (`COMPLETED`, `CANCELLED by 1001`), `exit_code`
  (`code:signal`), `user`, `account`, `partition`, `submit`, `start`, `end`,
  `elapsed_seconds`, `total_cpu_seconds`, `cpus`, `nodes`, `req_mem` (as
  sacct prints it: `4000Mn`, `2Gc`), `max_rss_bytes` (`-1`: no step says),
  `node_list`, `work_dir`, `name`. Running jobs are in it too.

The files hold every user's job names, paths and node names: put the
directory where those who read it may see them.
