# Run history in `minihost status`

Per-job run history, duration, and next scheduled run. Zero new daemons and zero network calls. One file is written: `~/.local/state/minihost/runs.json`.

## Sources evaluated

| Source | Used | What it provides | Limit |
|---|---|---|---|
| `mini-jobs --json` | yes | Live latest run, exit code, duration, and next due for every active stage (already invoked by `minihost status`) | Latest run only (1 sample) |
| `~/.local/state/homelab-runs/YYYY-MM.jsonl` | yes | More runs of each stage, when a job of this Mac writes such a list, via `job-<sha256(["launchd", "local", stage])[:24]>` | Refreshes every 6h; stores only `ok`/`fail` (`exit_code` stays `null`) |
| Structured parent runner log tail | yes | Start, end, duration, and exact `rc` of the stages of a runner, from its log | Only runners emitting `start` / `done (rc=N)` |
| Launchd plists (`StartCalendarInterval`) | yes | `next_run` for calendar jobs (Day+Weekday follows cron OR rule) | No past runs; unanchored `StartInterval` omitted |
| Watchkeeper heartbeat files (`*-heartbeat-url`) | no | Protected secret URLs, no timestamps | Never read |
| Watchkeeper Worker D1 (`/v1/runs`) | no | Remote network + bearer token | Violates offline fast status |
| `runs`, `pid` and the last exit in `launchctl print` | yes | The run counter of every whole job | No start times. The answer also holds the environment of the job, so `ReadJob` takes only numbers out of it in memory |
| Raw unstructured log `mtime` | no | Last write time only | Silent clean jobs look stale |
| New history daemon | no | Would collect arbitrary non-stage runs | Rejected: reuse existing sources |

## Schema additions on `minihost status --json`

Optional fields on each `JobRow` (omitted when no real source exists):

```json
{
  "last_runs": [
    {"start": "2026-12-22T06:33:56Z", "end": "2026-12-22T06:34:02Z", "status": "ok", "exit_code": 0, "duration_sec": 6, "source": "mini-jobs"}
  ],
  "next_run": "2026-12-23T06:30:00Z",
  "last_duration_sec": 6,
  "start_mode": "scheduled"
}
```

- `last_runs`: up to 5 runs, oldest to newest, deduplicated when spans overlap or starts are within `max(durA, durB) + 10s` (priority: `mini-jobs` > `runner-log` > `homelab-runs`). `status` is `ok`, `failed`, or `unknown`; `exit_code` is `null` when the source only knows `ok`/`fail`.
- `next_run`: future-only RFC3339 UTC timestamp from `mini-jobs` `next_due` or plist `StartCalendarInterval` (never anchored on log mtime or stage finish times; omitted if not after `now`).
- `last_duration_sec`: integer seconds of the newest run when known.
- `start_mode`: how launchd starts the job, read from its plist: `scheduled` (`StartInterval` or `StartCalendarInterval`), `always_on` (`KeepAlive`), or `on_demand` for neither. It does not change while the job runs. Omitted for a stage and for a plist that cannot be read.

## One day of runs: `day_runs`

```text
launchd counter ---+
                   +--> compare with runs.json --> run_count, last_result, day_runs, failure
runs.json (0600) --+            |
                                +--> runs.json, under a lock, random temp name, rename
```

```json
{"from": "2026-12-22T01:00:00Z", "to": "2026-12-22T01:01:00Z", "end": "2026-12-22T01:01:00Z", "runs": 1, "status": "failed", "exit_code": 1}
```

- A whole job has a counter and no start times. Its run began after `from`, the read before, and at `to` at the latest. When nothing read the status for hours, the two are hours apart. A step has its exact start in both.
- `end` is when a read first saw that it had ended. It is missing for a run in progress, and for a step without a known length.
- `status` is `ok`, `failed`, `running`, or `unknown`. `unknown` is a run between two reads: the counter proves it, and nobody saw how it ended.
- Equal runs in the same quarter of an hour are one entry with a higher `runs`. A run that began before the local midnight is never put together with one of the new day.
- Only a read fills it, so a day without the app or a `minihost status` has the number of runs, and no results in between.

| Rule of `runs.json` | Value | Why |
|---|---|---|
| Entries per job | 200, see [Above a limit](#above-a-limit) | A quarter of an hour each gives 96 a day, twice that when good and bad runs alternate |
| Runs of a step | The start, the length and the exit code of each, 300 at most. Good runs go before failures of today, and the newest failure stays | A step runs every 5 minutes at the most. Its runs are put together in the answer only, so they can be compared with the other sources |
| Entries in one answer | 1500. Above it the limit of every row is halved | The app hands the answer to `fleet status`, which takes 1 MiB. A full answer stays under half of that |
| File size | 256 KiB. Above it the limit of every job is halved. `cut` keeps when runs of today had to go | The same |
| Runs | One day | The Today strip |
| A job that is gone | 30 days | Its last result is still there when it comes back |
| Damaged, or another schema | Starts again, one line in `errors` | It must never stop `status` |
| Two readers at once | A lock of the kernel between load and save, 2 seconds at most. The time since the Mac started says which look is the newer one | A clock that moves cannot turn the order round |
| Clock moved back | A time in the future becomes now. The counts for a crash loop use the time since the Mac started and do not change | A run that was seen did not happen later |

## Above a limit

A row loses as little of today as it can:

1. The days before today go first.
2. Entries of today older than an hour are joined by 30 minutes, then 1, 2 and 4 hours.
3. Then the oldest of one status are joined, whatever their exit code. The newest exit code stays.
4. Last, entries are dropped, never a failure.

Steps 2 and 3 keep every run in `runs`. Nothing is joined across local midnight.

`day_runs_cut: true` on a row says that runs of today are missing from `day_runs`, so a count of them is a floor. A reader shows it as "at least". It is omitted otherwise. It is set when an entry or a stored run of today had to go, and when a runner log was not read back to midnight.

## The Today strip of the app

- A mark stands for 10 minutes. A run stands at its `to`, so after hours without a read several runs stand at one place.
- An entry that began more than 10 minutes before midnight does not count. Only a failure that was first seen today counts once, because it must never be hidden. The first read of all has every run since the Mac started in one entry.
- What is still to come is `later_today`. A job with `interval_sec` counts from its last run that was seen, which is good enough for a mark of 10 minutes. A step counts once, at its `next_run`.
- A job that always runs has no mark. One that is off, not loaded or not read has nothing to come.
- Pale green is a run that nobody saw end, or that still runs.

## Retention and cost on a busy host

| Knob | Limit | Effect |
|---|---|---|
| Per-job history emitted | 5 runs | Bounded JSON payload even with thousands of history rows |
| `homelab-runs` files read | Current UTC month (plus prior month on days 1-5) | Skips files > 32 MiB; byte-filters `"launchd"` before `json.Unmarshal` |
| Structured runner log tail | 64 KiB via `Seek`, doubled until it reaches 24 hours back or the local midnight, whichever is earlier, 4 MiB at most | A busy runner writes about 700 KiB a day. Refuses protected secret paths via `checkProtectedReadPath` |
| Subprocesses added | One `launchctl print` per whole job, four at a time, 8 seconds for all | It runs next to `mini-jobs --json`, and takes the place of `mini-jobs status` for root jobs |
| Measured scan cost | ~12.9 ms Python on 4.8 MiB / 8,848 lines | Streaming Go `bufio.Scanner` is faster and stays well under 60s poll budget |

## Known limits

- Plain non-stage jobs without structured runner logs have no `last_runs`, which needs start times. They have `day_runs`.
- Stage `homelab-runs` records refresh every 6h and leave `exit_code` as `null` with `status` set to `ok`/`failed`/`unknown`; live `mini-jobs` and `runner-log` preserve exact exit codes.
- Root daemons whose logs are unreadable to the GUI user omit `last_runs` silently.
- The runner log has no time zone. In a zone with summer time, the hour that comes twice counts its runs once, and `day_runs_cut` does not say so.
