# Mini Host, for developers

What Mini Host is stands in the [README](../../README.md). This page is for a person who changes it. Commands run from the folder of Mini Host, the one with `go.mod`, unless a line says otherwise.

`minihost` is the desired-state CLI for a Mac mini at home and the machines around it. It declares, imports, verifies, converges, rolls back, upgrades, manages fleet devices, and rebuilds hosts from one file, `minihost.toml` (`schema_version = 2`, version 1 still loads). Every root mutation goes through `estate-root`. `Mini Host.app` reads the CLI, such as `minihost status --json`.

## Layout

| Folder | What is in it |
|---|---|
| `cmd/minihost/`, `internal/` | The CLI, in Go with the standard library only |
| `app/` | The Mac app, in Swift. `app/docs/design/` holds its design and the boards |
| `sim/` | The simulator of the state machines, in Python |
| `docs/` | Design documents, figures, decisions |
| `examples/noa/` | The made-up home of Noa, settings to copy |
| `scripts/` | `build-test-cli`, `private-facts` |
| `site/` | The website: words, pictures, build, test and deploy ([site/README.md](../../site/README.md)) |

`contract.json` is what scripts of a host may lean on, a Go test keeps it current.

## Tests

```bash
go test -count=1 ./...                                                # Linux
taskpolicy -d utility -c utility nice -n 10 go test -count=1 ./...    # on a Mac, so the Mac stays free for you
cd app && swift test
```

`swift test` on Linux needs Swift 6 from swift.org: there the package holds only `MiniHostCore`, on a Mac the same command tests the app too.

A test never sees the HOME, the settings or the PATH of the person: each package with tests imports `internal/testenv`, and a test starts a shell with `testenv.Shell`. Name a stand-in for a program with its path.

## A test copy of the CLI

`scripts/build-test-cli /tmp/minihost` builds it. Do not use a bare `go build` for a copy you run: the script signs every build with one identity, so Little Snitch sees a rebuild as the same program.

Commands that only look: `status --json`, `doctor --json --no-sudo`, `plan --json`, `apply --dry-run --json`, `rollback --latest --dry-run --json`, `topology --json`, `import --json`, `device list --live --json`, `things --json`. All commands: [CLI-DESIGN.md](../design/CLI-DESIGN.md).

## Private facts

`scripts/private-facts` finds private facts in these files, the app included. It finds forms and words, not a sentence that describes a real home. Run it before a commit. The names of people, clients and machines are words that only you know. Keep them in a file outside this folder and give its path:

```bash
scripts/private-facts --words ~/my-private-words.txt
```

Its self-test is `scripts/tests/test_private_facts.py`. `scripts/private-facts.todo` lists the files that still fail and may only get shorter. A line with `private-data: allow <reason>` may hold a form such as a private address, but never a word of that list. `--shapes-only --tree DIR` is the base check for CI: script and list come from here, the files from `DIR`, and a longer list there is red. Without `--tree` the check cannot hold that rule against a deleted list with `--write`, or against a hand edit: only the diff shows a longer list, so look at it in the review.

## Overview

The way of a fact, of a change and of a question of an agent, with a picture: [HOW-IT-WORKS.md](HOW-IT-WORKS.md).

## Let an AI agent look

`minihost agent serve` answers an agent (MCP over standard input and output, no network port). In the app, Settings has a part "AI Agents" with all of this as switches and buttons.

```bash
minihost agent connect          # shows the command for Claude Code and how it stands, changes nothing
minihost agent connect --apply  # runs that command
minihost agent text             # the same facts as Markdown, 12 KB at most, for any chat
```

`~/.local/state/minihost/agent.json` says what an agent may read. Without the file, or with one that cannot be read, nothing is shared and the agent has no tool. The first press on Connect or Copy on the page writes it. `minihost agent connect` does not, so write it by hand when you do not use the app. A change counts at the next question; a part that comes back is in the list of tools when the agent starts again.

```json
{"schema_version": 1, "read": {"machines": true, "jobs": true, "logs": false, "services": true, "backups": true, "devices_at_home": false}, "prepare": false}
```

With `prepare` the agent has one more tool, `prepare_change`. It writes a title, a why and steps that `minihost plan` knows to `agent-change.json` and runs nothing. The app shows it in Needs You. Only "Apply Plan..." in Setup changes the Mac, and it applies the plan of that moment, not a list of the agent.

Steps and errors of a part that is off stay on this Mac, and the agent gets only their number.

Passwords and keys have no switch: a text that looks like one is left out. `logs`, the end of a log, is off until a person turns it on, and it counts only while `jobs` is on. Then the last 64 KB are checked and whole lines of the last 32 KB go out. One word like "password" keeps all of it here. No list of words finds every password, so keep it off when you do not know what your jobs write. The reason of a failure and other errors have the same check. `agent-asked.jsonl` beside it holds the last 200 questions: time, tool, part and size, never the content.

### Say who works on a failed job

An agent that looks into a failed job can run `minihost follow <job> working --by <name>`, then `waits` with `--todo` when a person must act, and `clear` when the job works again. The person reads these texts in the menu of Mini Host, so use plain words and put no password or key in them. All flags: `minihost follow --help`, and [CLI-DESIGN.md](../design/CLI-DESIGN.md#minihost-follow).

## Design pack index

| File | Purpose |
|---|---|
| [HOW-IT-WORKS.md](HOW-IT-WORKS.md) | The first page to read: what is read, how a change is made and undone, other machines, agents |
| [SYSTEM-DESIGN.md](../SYSTEM-DESIGN.md) | Context, containers, components, `minihost.toml` model, flows, and state sheets |
| [CLI-DESIGN.md](../design/CLI-DESIGN.md) | Verbs (incl. `import`, `device list\|add\|remove`, `rollback`), flags, `--json` schemas, exit codes, and `estate-root` privilege boundary |
| [STATE-MACHINES.md](../design/STATE-MACHINES.md) | Complete transition tables (`sm-host`, `sm-job`, `sm-apply`, `sm-device`), guards, rollback edges, and impossible pairs |
| [TEST-CASES.md](../specs/TEST-CASES.md) | Invariants (`I1..I11`), test matrix per machine and verb, and negative-control table |
| [FEATURES.md](../FEATURES.md) | Phased delivery registry of the CLI and the app |
| [decisions/README.md](../decisions/README.md) | Decision records index |
| [sim/run.py](../../sim/run.py) | Pure standard-library Python simulator driving every state machine and test case |
| [sim/explore.py](../../sim/explore.py) | Walks every path of the hand-to-agent machine, restarts included, and prints the shortest one that breaks a rule. `sim/run.py` runs it as `TC-VERB-22` |
| [sim/trace.py](../../sim/trace.py) | Writes [TEST-MATRIX.md](../specs/TEST-MATRIX.md): which test proves each move of each machine. A move with no test is a gap |
| [sim/flow_map.py](../../sim/flow_map.py) | Writes [FLOW-MAP.md](../design/FLOW-MAP.md): the board, the test and the way in for every state and move, the journeys, and the gaps in order of harm. The boards stand in [sim/flow_boards.py](../../sim/flow_boards.py) |

## The design of the app

The app is in `app/`. Its design is drawn on the [canvas](../../app/docs/design/canvas/README.md). The rules of the look stand in [BRAND.md](../../app/docs/design/BRAND.md).

## Run the simulator

```bash
python3 sim/run.py
python3 sim/run.py --break-guard root_verb_guard
python3 sim/run.py --self-test
```

`sim/run.py` exits `0` when every machine is complete, `STATE-MACHINES.md` and `SYSTEM-DESIGN.md` match `sim/machines.py` with zero drift, and every test case passes. `--break-guard <name>` injects a single broken guard and exits `1` when the suite catches it. `--self-test` verifies the green baseline, every breakable guard control, and the doc-drift control.
