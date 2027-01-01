# minihost Feature Registry

What `minihost` and Mini Host.app can do, and in which phase each part came. Phases 1, 2 and 4 are built, but for the rows that say `In Progress`. Phase 3 (`restore`) waits for its rehearsal on a clean Mac. New rows also ship behind tests and a negative control.

Status values:

- `Planned`: designed here; no Go product code on `main`.
- `In Progress`: partial implementation on `main`.
- `Shipped`: merged on `main` and proven by recorded verification output.

## Phase roadmap

```text
  Phase 1a: Core read-only  parser, status --json, doctor
             |              (what the Mac is and does now; zero writes)
             v
  Phase 1b: Diff & graph    plan, topology (incl. live network telemetry)
             |              (desired-vs-live diff, unmanaged_allowlist, duplicate_root_slot,
             |               isolation rules, internet, DNS, Wi-Fi points, tunnels)
             v
  Phase 1c: Full config &   schema_version = 2, import, device list (all read-only)
             import         ([[devices]], full Brewfile/launchd/Tailscale/DNS/tunnel/Caddy/
             |               1P Connect+users/mounts/Little Snitch/system-settings; op:// only)
             v
  Phase 2: Mutate, fleet    apply, rollback, upgrade, device add|remove
             & undo         (apply.lock, tx journal, per-step rollback, estate-root verbs,
             |               sm-device join/drain/revoke/archive, APFS snapshot gate)
             v
  Phase 3: Restore (VM)     restore
             |              (8 phases, awaiting_human exit 5 gates, secrets phase before
             |               daemons; tried on a macOS virtual machine)
             v
  Phase 4: The app          Mini Host.app: the menu bar menu and a window with
                            Overview, Apps, Jobs, Network, Activity, Maintenance,
                            a page for each machine, and a Settings window
                            (reads the JSON of the CLI)
```

## Registry

| Feature | Phase | Status | Design ref | Replaces / wraps | Verification gate |
|---|---|---|---|---|---|
| `minihost.toml` parser and schema validator | Phase 1a | `Shipped` | [SYSTEM-DESIGN.md](SYSTEM-DESIGN.md) | One declared source; reads `systems.json` for the groups of jobs; adds `[jobs.unmanaged_allowlist]` | Table tests for valid, missing key, raw-secret refusal, unknown field |
| `minihost status [--json]` | Phase 1a | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md) | Jobs, disks, checks and load of this Mac | JSON schema contract test + env-scrub negative control + partial-probe resilience (`TC-VERB-01`) |
| `minihost doctor [--json] [--no-sudo] [--login-items]` | Phase 1a | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md) | Checks jobs that stand twice, Tailscale, the cable of a disk, 1Password Connect, the backup, stale plists, and optional `sudo -n estate-root verify` | Fixture tests for fast disk USB, dual tailnet drift, duplicate plist, stale `.prev`/`.retired`, root-wall gap (`TC-VERB-02`) |
| `minihost plan [--json]` | Phase 1b | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md), [STATE-MACHINES.md](design/STATE-MACHINES.md) | New desired-vs-live diff engine | Read-only proof, step risk & rollback classification, `duplicate_root_slot` check, exit `0` vs `1` (`TC-VERB-03`, `TC-APPLY-14`) |
| `minihost topology [--ascii\|--json\|--dot] [--no-network] [--speed-test]` | Phase 1b | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md#minihost-topology) | Reads the settings, `systems.json` and local probes | Schema test, no edge to a host that a rule keeps apart, degraded edge exit `1` (`TC-VERB-07`) |
| Live network and internet telemetry (`topology --json` `network` block) | Phase 1b | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md#minihost-topology) | Wraps `tailscale`, `networkQuality -c` (kept 6 h), `scutil --dns`, and the reader of a router when the settings name one | Read-only, 6 keys present, speed stays cached, counts-only mesh privacy, `blind` on unreachable router (`TC-VERB-10`) |
| Private networks (`private_networks`, `way_out` in the `network` block) | Phase 1b | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md#minihost-topology) | Both Tailscale clients, `scutil --nc list` and the table of routes. No root and no question to the internet | Go tests for each state, and that no e-mail address and no address of a member is told |
| Full setup config schema (`schema_version = 2`) and `[[devices]]` parser | Phase 1c | `Shipped` | [SYSTEM-DESIGN.md](SYSTEM-DESIGN.md) | Extends v1 parser with backward compatibility; covers fleet `[[devices]]`, full Brewfile, all launchd scopes, Tailscale, DNS, tunnels, Caddy, 1P Connect, users/groups, storage, Little Snitch, and `system-settings` | Table tests for v1 + v2 load, raw-secret refusal, `op://` enforcement, isolation rules |
| `minihost import [--section ...] [--include-unmanaged] [--lsrules <path>] [--json]` | Phase 1c | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md) | Writes a settings draft from what this Mac has now | Read-only proof, all sections emitted, zero raw secrets or `.xpl` reads, `op://` TODO warning exit `1` (`TC-VERB-11`) |
| `minihost device list [--role ...] [--state ...] [--include-removed] [--live] [--json]` | Phase 1c | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md) | Read-only fleet table joining `[[devices]]` with `tailscale status`, `ssh -G`, and Runnerpool node state | Read-only proof, isolation check, offline device exit `1` (`TC-VERB-12`) |
| `minihost fleet status [--node ...] [--last] [--mini-status -] [--json]` | Phase 1c | `Shipped` | [FLEET-DESIGN.md](design/FLEET-DESIGN.md), [CLI-DESIGN.md](design/CLI-DESIGN.md) | State of every node, with one saved file per node | Rights table, config checks, `sm-node` moves with a `// covers:` line, broken-guard controls |
| `minihost add`, `add ask\|check\|forget\|script`, `minihost added [--last]` | Phase 1c | `In Progress` | [CLI-DESIGN.md](design/CLI-DESIGN.md#minihost-add-and-minihost-added), [OTHER-MACHINES.md](../app/docs/design/OTHER-MACHINES.md) | Reads another Mac or Linux machine over SSH, with a key for one script | A throwaway SSH server: add twice, another command, a line without `command=`, a changed script, host key and line; made-up programs for Linux |
| `minihost things [--only ...] [--json]`, `things sample` | Phase 1c | `In Progress` | [CLI-DESIGN.md](design/CLI-DESIGN.md) | Joins the readers of `internal/things`. | Fake Mac, a crash, a stack overflow and a hang at once (`TC-VERB-31`) |
| `minihost apps [--json]` | Phase 1c | `In Progress` | [CLI-DESIGN.md](design/CLI-DESIGN.md#minihost-apps) | One row for each app that runs, in `internal/apps`: it joins programs, ports, jobs and web addresses. It only looks. | Made-up Mac: helpers, children of a job, Terminal, orphans, used numbers, dev servers, each source broken and hanging, nothing private in the answer |
| `minihost storage [--json]`, `storage measure` | Phase 1c | `In Progress` | [CLI-DESIGN.md](design/CLI-DESIGN.md) | What fills the inside disk: a fixed list of places in `internal/storage`, and those of `[[storage.places]]`. It only looks. | Made-up homes: nested places, links, no time, no access, 8 days, open folders, the word of the owner, no program but `lsof` |
| `minihost storage clean [--to-trash]`, `--apply --plan-id` | Phase 1c | `In Progress` | [CLI-DESIGN.md](design/CLI-DESIGN.md) | A list of what a program makes again and nobody uses, then the removal of only that. | Made-up homes: links, swaps, another disk or owner, ways to write HOME, programs that open it late, no `lsof`, Stop, a kill, a full disk, ids, git |
| `minihost home-devices [--json]` | Phase 1c | `In Progress` | [CLI-DESIGN.md](design/CLI-DESIGN.md) | A router reader that the settings name gives each Wi-Fi point with its devices. | A made-up router: good, empty, broken, refused; no device in an error; not in the interface for other machines |
| `minihost apply [--dry-run] [--apply] [--json]` | Phase 2 | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md), [STATE-MACHINES.md](design/STATE-MACHINES.md) | Changes user files and jobs itself, packages with `brew bundle`, root only through `estate-root` | Fake-root transaction tests, `apply.lock`, tx journal, `A6` first-step rollback, `estate-root`-only root proof (`TC-APPLY-*`, `TC-VERB-04`) |
| `minihost device add\|remove [--dry-run] [--apply] [--json]` | Phase 2 | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md), [STATE-MACHINES.md](design/STATE-MACHINES.md) | Tailscale, `~/.ssh/config.d/`, and Runnerpool drain/join; enforces `sm-device` and exit-`5` human gates | Isolation refusal, primary-host refusal, busy-drain refusal, partial join & revoke rollback (`TC-DEV-*`, `TC-VERB-13`, `TC-VERB-14`) |
| `minihost rollback (<plan_id>\|--latest)` | Phase 2 | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md), [STATE-MACHINES.md](design/STATE-MACHINES.md) | Reads tx journal, restores user backup dir, invokes `estate-root rollback <slot>` | Killed-tx recovery (`partial_failed` -> `rolled_back`), refuses committed Caddy downgrade and sudoers (`TC-APPLY-13`, `TC-VERB-08`) |
| Signed starter packaging (`app-starter`) | Phase 2 | `Shipped` | [STATE-MACHINES.md](design/STATE-MACHINES.md) | A job starts through a signed starter, so macOS shows it under the app | Codesign verify rejects ad-hoc/wrong-team starter (`TC-JOB-02`) |
| `minihost upgrade [--layer ...]` | Phase 2 | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md), [STATE-MACHINES.md](design/STATE-MACHINES.md) | Takes a snapshot, then upgrades one layer | Pre-upgrade APFS snapshot gate (`brew`, `agents`, `ollama` only; macOS SSV stays `human_gate`) (`TC-HOST-05..07`, `TC-VERB-05`) |
| `minihost restore [--vm-target]` | Phase 3 | `In Progress` | [CLI-DESIGN.md](design/CLI-DESIGN.md#minihost-restore), [TEST-CASES.md](specs/TEST-CASES.md) | 8 ordered phases with `awaiting_human` (exit `5`) gates and `secrets` phase (1P Connect) before `daemons` | Clean `lume` macOS VM rebuild from fresh guest to `doctor` pass; hardware gates `vm-skipped`; `I9` enforced (`TC-HOST-11..14`, `TC-VERB-06`, `TC-VERB-09`). Engine, gates, resume and the backup check pass tests with a fake Mac; the rehearsal in a virtual machine is still open |
| `Mini Host.app` native menu shell | Phase 4 | `Shipped` | `app/` | One sentence about the home and the number of things that need a look | `swift test` in `app` |
| `Mini Host.app` backed by `minihost status --json` and `topology --json` | Phase 4 | `Shipped` | [SYSTEM-DESIGN.md](SYSTEM-DESIGN.md), [CLI-DESIGN.md](design/CLI-DESIGN.md) | Pages Overview, Jobs, Network and Maintenance, and the list Needs You | Swift decoder contract tests against `status --json` and `topology --json` fixtures plus Light/Dark captures |
| The wider app: Apps, the map on Network, a page for each machine, Nearby devices, Activity, logos of jobs | Phase 4 | `Shipped` | [canvas README](../app/docs/design/canvas/README.md), [BUILD-PLAN.md](../app/docs/design/wide/BUILD-PLAN.md) | Reads `things`, `home-devices` and `fleet status`. Where the app does less than its boards: [PENDING.md](../app/docs/design/canvas/PENDING.md) | Swift tests against the made-up home of Noa |
| Private networks and places on the map of Network | Phase 4 | `Shipped` | [BRAND.md](../app/docs/design/BRAND.md#the-map-of-the-home) | A fourth question, and a block for each place that the person names | Swift tests for each state, and that no line touches a word with 12 machines |
| `minihost copy make\|look\|run\|compare` and the page Set up another Mac | Phase 4 | `In Progress` | [CLI-DESIGN.md](design/CLI-DESIGN.md) | One file without passwords for a new Mac. `copy run` works only in a virtual Mac, a real Mac is not opened yet | Go tests in `internal/copyhome`, `CopyPageTests` |
| `minihost agent serve\|text\|connect` and AI Agents in Settings | Phase 4 | `Shipped` | [dev/README.md](dev/README.md#let-an-ai-agent-look) | An agent reads this home over MCP, and can prepare a change but never run one | Go tests of the agent verbs, `AgentPageTests` |
| `minihost follow <job> working\|waits\|clear [--json]` | Phase 4 | `Shipped` | [CLI-DESIGN.md](design/CLI-DESIGN.md#minihost-follow) | An agent writes who works on a failed job, for the menu of the app | Go tests in `internal/follow` and `cmd/minihost`, one example file |
| Design pack and state machine simulator | Design | `In Progress` | [dev/README.md](dev/README.md), [TEST-CASES.md](specs/TEST-CASES.md) | Pure stdlib Python simulator + `doc_check.py` under `sim/` | `python3 sim/run.py --self-test` exits `0` |
