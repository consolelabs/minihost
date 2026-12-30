---
rev: D
fz: 1.2
decided:
  - "minihost is a single static Go binary using pure standard library code, signed with the publisher's Developer ID (TeamIdentifier=ABCDE12345)."
  - "One tracked file, minihost.toml, holds desired fleet and host state (schema_version = 2; the parser still reads v1) with zero raw secrets; apply never runs unattended."
  - "Fleet devices live in [[devices]] with role, reachability, expected workloads, and isolation rules; minihost device list (read-only) and device add|remove are shipped."
  - "Full setup config covers Homebrew Brewfile entries, every user/root/tenant launchd job, Tailscale (both nodes, tags, ACL source, serve, funnel, exit node, op:// auth key), DNS, Cloudflare tunnels, Caddy sites, 1Password Connect, users/groups, storage mounts, Little Snitch required rules (without reading .xpl), and system-settings pf/sysctl/power/security state."
  - "Read-only minihost import inspects the live Mac and writes a complete schema_version = 2 minihost.toml draft to stdout with op:// references only."
  - "Every root mutation goes through sudo -n /usr/local/libexec/estate-root <verb>; raw sudo is never invoked."
  - "Per-step-kind rollback pairs user backups (~/.local/state/minihost/backups/) with root-owned estate-root .prev, one write per root slot per plan, Caddy self-rollback ordered last, sudoers excluded, a persisted tx journal, apply.lock, and minihost rollback."
  - "1Password Connect, where the config names it, has an explicit secrets restore phase before daemons."
  - "sim/doc_check.py parses STATE-MACHINES.md and SYSTEM-DESIGN.md so tables cannot drift from the simulator."
  - "Watchkeeper, Little Snitch (.xpl), Nix, tenant root daemons, third-party helpers, and chezmoi dotfiles stay outside minihost ownership via unmanaged_allowlist."
  - "Mini Host.app is a native SwiftUI menu bar app and window. It reads the CLI JSON and starts apply, rollback and a job run only after a confirm sheet or click."
---
# minihost System Design

`minihost` declares, imports, checks, converges, rolls back, upgrades, manages fleet devices, and rebuilds a Mac from one tracked configuration file. This document covers the whole thing in one picture (L0), use cases (L1), C4 structure (L2), the data, the flows, build and run, verification (L3), and the state machines (L4). Noa and this home are made up, and so is every name in it. Addresses come from the ranges for documentation. For a first look at the code: [HOW-IT-WORKS.md](dev/HOW-IT-WORKS.md).

The `uml` blocks here are the source of every diagram. `docs/figures/` holds the rendered SVGs, and the Tech pages of the Mini Host design canvas show them. Edit a block, then run the commands in [figures/README.md](figures/README.md); never edit a figure or a board.

```text
  minihost.toml (git) + systems.json (git)
                    |
                    v
             [ minihost CLI ] <--> Mini Host.app (--json)
               |         |
           noa |         | sudo -n estate-root <verb>
               v         v
        user launchd   root wall / LaunchDaemons / pf
        brew / disks   (never raw sudo; tx journal + apply.lock)
```

## L0: The whole thing

One file says what the Mac mini should be. The `minihost` CLI compares it with the real machine, shows the difference, and changes the machine only when Noa says so. The app is a window on the CLI.

```uml
id: overview
type: component
title: Mini Host in one picture
level: L0
source: "README.md, cmd/minihost/main.go"
caption: Solid lines act. The dashed line only reads.
nodes:
  - {id: noa, name: Noa, note: "Reads, then confirms", at: [0, 1], tone: blue}
  - {id: app, name: Mini Host app, note: "Menu bar and window", at: [1, 0], tone: green}
  - {id: cli, name: minihost CLI, note: "Check, plan, apply, undo", at: [1, 2], tone: green}
  - {id: undo, name: Journal and backups, note: "How to undo a change", kind: store, at: [1, 3], tone: violet}
  - {id: toml, name: minihost.toml, note: "What the Mac should be", kind: store, at: [2, 0], tone: violet}
  - {id: er, name: estate-root, note: "The only door to root", at: [2, 1], tone: amber}
  - {id: mac, name: The Mac mini, note: "Jobs, disks, network", at: [3, 2], tone: gray}
  - {id: fleet, name: Other Macs, note: "Air and build-mini", kind: ext, at: [2, 3], tone: gray}
edges:
  - {from: noa, to: app, label: looks}
  - {from: noa, to: cli, label: types}
  - {from: app, to: cli, label: runs}
  - {from: cli, to: toml, label: reads, dashed: true}
  - {from: cli, to: er, label: root steps}
  - {from: cli, to: undo, label: records}
  - {from: cli, to: mac, label: checks and changes}
  - {from: er, to: mac, label: root changes}
  - {from: cli, to: fleet, label: adds or removes}
```

## L1: Use cases

Three callers drive `minihost`: Noa at the CLI, coding agents reading `--json`, and `Mini Host.app`. The app reads six commands and can start apply, rollback and a run of one user job. Every root change ends at `estate-root`.

```uml
id: uc-actors
type: usecase
title: Who uses minihost
level: L1
source: "docs/design/CLI-DESIGN.md, HostStore.swift"
system: minihost
caption: White cases only look. Amber cases change something and need a confirm.
actors:
  - {id: agent, name: Coding agent, kind: system, side: left, tone: violet}
  - {id: app, name: Mini Host.app, kind: system, side: left, tone: green}
  - {id: noa, name: Noa, kind: human, side: left, tone: blue}
  - {id: host, name: macOS and tailnets, kind: external, side: right}
  - {id: er, name: estate-root, kind: system, side: right, tone: amber}
cases:
  - {id: uc-status, name: See status and job run state, actor: [agent, app], with: [host], at: [0, 0]}
  - {id: uc-doctor, name: Check disks tailnets jobs and wall, actor: [agent, app], with: [host], at: [0, 1]}
  - {id: uc-topo, name: See the map and the device list, actor: [agent, app], with: [host], at: [0, 2]}
  - {id: uc-import, name: Import the live Mac to a TOML draft, actor: agent, with: [host], at: [0, 3]}
  - {id: uc-plan, name: See what differs from the file, actor: [app, noa], with: [host], at: [0, 4]}
  - {id: uc-run, name: Run one user job again, actor: app, with: [host], tone: amber, at: [0, 5]}
  - {id: uc-apply, name: Apply the plan, actor: [app, noa], with: [er], tone: amber, at: [0, 6]}
  - {id: uc-rollback, name: Undo the last change, actor: [app, noa], with: [er], tone: amber, at: [0, 7]}
  - {id: uc-upgrade, name: Upgrade after a snapshot, actor: noa, with: [er], tone: amber, at: [0, 8]}
  - {id: uc-device, name: Add or remove a Mac, actor: noa, with: [host], tone: amber, at: [0, 9]}
  - {id: uc-restore, name: Restore a new Mac or a VM drill, actor: noa, with: [er], tone: amber, at: [0, 10]}
```

## L2: C4 context, containers, components, and deployment

### System context

`minihost` sits between people, agents and the macOS host. Watchkeeper, Little Snitch, `chezmoi`, Runnerpool and 1Password Connect stay separate systems: `minihost` reads them or calls their own CLI.

```uml
id: c4-context
type: c4
view: context
title: minihost context
level: L2
source: "docs/design/CLI-DESIGN.md, internal/topology"
elements:
  - {id: noa, name: Noa, c4: person, desc: Runs the CLI and the app., at: [0, 0], tone: blue}
  - {id: agent, name: Coding agent, c4: system, ext: true, desc: Reads --json only., at: [0, 1], tone: violet}
  - {id: mh, name: Mini Host, c4: system, desc: The minihost CLI and the menu bar app., zoom: c4-containers, at: [1, 1], tone: green}
  - {id: macos, name: macOS host, c4: system, ext: true, desc: "launchd, disks, brew, pf.", at: [2, 0]}
  - {id: ts, name: Two Tailscale nodes, c4: system, ext: true, desc: brew tailscaled and Tailscale.app., at: [2, 1]}
  - {id: rp, name: Runnerpool, c4: system, ext: true, desc: CI nodes on the fleet., at: [2, 2]}
  - {id: op, name: 1Password Connect, c4: system, ext: true, desc: Local secret reads., at: [2, 3]}
  - {id: wk, name: Watchkeeper, c4: system, ext: true, desc: Monitoring. Owns systems.json., at: [0, 3]}
  - {id: ls, name: Little Snitch, c4: system, ext: true, desc: Firewall. Rules are never read., at: [1, 3]}
  - {id: dot, name: Dotfiles, c4: system, ext: true, desc: chezmoi., at: [0, 2]}
relations:
  - {from: noa, to: mh, label: Looks and confirms}
  - {from: agent, to: mh, label: Asks, tech: --json}
  - {from: mh, to: macos, label: Probes and changes}
  - {from: mh, to: ts, label: Checks and joins}
  - {from: mh, to: rp, label: Drains and joins}
  - {from: mh, to: op, label: Checks health}
  - {from: mh, to: wk, label: Reads job groups, dashed: true}
  - {from: mh, to: ls, label: Is it installed, dashed: true}
  - {from: mh, to: dot, label: Status and apply, dashed: true}
```

### Containers

The app ships its own copy of the CLI at `Contents/Helpers/minihost-cli` and calls nothing else for data. `status` runs three host scripts when the settings name them: `jobs-check.sh`, `job-systems` and `mini-jobs`. When they name no script for jobs, it reads the jobs itself.

```uml
id: c4-containers
type: c4
view: container
title: minihost containers
level: L2
source: "app/scripts/build.sh, internal/probe/status.go, HostActions.swift"
boundaries:
  - {id: mh_sys, name: Mini Host, kind: system, tone: green}
elements:
  - {id: noa, name: Noa, c4: person, desc: Confirms every change., at: [0, 1], tone: blue}
  - {id: app, name: Mini Host.app, c4: container, tech: SwiftUI, desc: Menu bar and window., boundary: mh_sys, at: [1, 0]}
  - {id: cli, name: minihost CLI, c4: container, tech: Go stdlib, desc: Every verb and the --json contract., boundary: mh_sys, zoom: c4-components, at: [1, 1]}
  - {id: toml, name: minihost.toml, c4: db, tech: Git TOML, desc: What the Mac should be. No secrets., boundary: mh_sys, at: [2, 0]}
  - {id: state, name: Local state, c4: db, tech: 0700 dir, desc: "Lock, journals, backups, restore state.", boundary: mh_sys, at: [2, 2]}
  - {id: reg, name: systems.json, c4: db, tech: Git JSON, desc: Which job belongs to which system., at: [3, 0], tone: gray}
  - {id: scr, name: Host scripts, c4: container, ext: true, tech: bash, desc: "jobs-check, job-systems, mini-jobs.", at: [3, 1]}
  - {id: er, name: estate-root, c4: container, ext: true, tech: pinned bash, desc: Fixed root verbs. Keeps .prev copies., at: [3, 2], tone: amber}
  - {id: ld, name: launchd, c4: container, ext: true, tech: gui domain, desc: User jobs., at: [0, 0]}
relations:
  - {from: noa, to: cli, label: Runs verbs}
  - {from: app, to: cli, label: Runs, tech: --json}
  - {from: app, to: ld, label: Runs a job again, tech: kickstart}
  - {from: cli, to: toml, label: Loads}
  - {from: cli, to: state, label: Records each step}
  - {from: cli, to: scr, label: Probes}
  - {from: cli, to: reg, label: Groups jobs}
  - {from: cli, to: er, label: Root steps, tech: sudo -n}
```

### CLI components

Pure standard library Go packages. Three packages write a journal into the same local state folder: `tx` (used by apply, rollback and restore), `device` and `upgrade`. They share `apply.lock`, so only one change runs at a time.

```uml
id: c4-components
type: c4
view: component
title: minihost CLI components
level: L2
source: "internal, cmd/minihost/main.go"
caption: Every package also uses probe (live reads) and config (the file). Those lines are left out.
boundaries:
  - {id: read_pkg, name: Look, kind: container, tone: blue}
  - {id: write_pkg, name: Change, kind: container, tone: amber}
  - {id: base_pkg, name: Shared, kind: container, tone: gray}
elements:
  - {id: topo, name: topology, c4: component, tech: graph, desc: The map and live network., boundary: read_pkg, at: [0, 0]}
  - {id: devs, name: devices, c4: component, tech: read-only, desc: Device list., boundary: read_pkg, at: [0, 1]}
  - {id: plan, name: planner, c4: component, tech: pure diff, desc: File against live Mac., boundary: read_pkg, at: [0, 2]}
  - {id: imp, name: importer, c4: component, tech: read-only, desc: Live Mac to TOML draft., boundary: read_pkg, at: [0, 3]}
  - {id: cmd, name: cmd/minihost, c4: component, tech: flags, desc: Picks the verb. Dry run by default., at: [1, 1]}
  - {id: upg, name: upgrade, c4: component, tech: snapshot gate, desc: "brew, agents, ollama.", boundary: write_pkg, at: [2, 0]}
  - {id: dev, name: device, c4: component, tech: state machine, desc: Add and remove a Mac., boundary: write_pkg, at: [2, 1]}
  - {id: exec, name: executor, c4: component, tech: steps, desc: Apply and rollback., boundary: write_pkg, at: [2, 2]}
  - {id: rest, name: restore, c4: component, tech: 8 phases, desc: Rebuild with human gates., boundary: write_pkg, at: [2, 3]}
  - {id: probe, name: probe, c4: component, tech: read-only, desc: Status and doctor., boundary: base_pkg, at: [3, 0]}
  - {id: cfg, name: config, c4: component, tech: TOML, desc: Strict schema and secret scan., boundary: base_pkg, at: [3, 1]}
  - {id: starter, name: starter, c4: component, tech: codesign, desc: Signed starter check., boundary: base_pkg, at: [3, 2]}
  - {id: tx, name: tx, c4: component, tech: journal, desc: "Lock, journal, backups.", boundary: base_pkg, at: [3, 3]}
relations:
  - {from: cmd, to: topo, label: ""}
  - {from: cmd, to: devs, label: Look}
  - {from: cmd, to: imp, label: ""}
  - {from: cmd, to: upg, label: ""}
  - {from: cmd, to: dev, label: Change}
  - {from: cmd, to: rest, label: ""}
  - {from: exec, to: plan, label: Gets the plan}
  - {from: rest, to: exec, label: Applies jobs}
  - {from: exec, to: starter, label: Checks}
  - {from: rest, to: tx, label: Journals}
```

### Deployment

Everything runs on one Mac, as the user who is logged in. The app lives in `/Applications` and carries the CLI in `Contents/Helpers`. What it keeps lies in `~/.local/state`, readable only by its user. A step that needs root goes through `estate-root`, one program with a fixed list of verbs that the person installs. Without it Mini Host changes nothing of root.

### Trust boundaries

Four zones. Text that comes from a log is data in every zone, never an instruction.

```uml
id: trust-boundaries
type: c4
view: container
title: Trust boundaries
level: L2
source: "internal/probe/runner.go, internal/tx/runner.go, HostActions.swift, AgentHandoff.swift"
caption: "No line runs from an agent to root. Every root change goes through one door with a fixed list of verbs."
boundaries:
  - {id: agentz, name: What an agent gets, kind: region, tone: violet}
  - {id: userz, name: User noa, kind: account, tone: green}
  - {id: rootz, name: Root, kind: account, tone: amber}
  - {id: netz, name: Outside this Mac, kind: region, tone: gray}
elements:
  - {id: json, name: CLI answers, c4: component, tech: JSON, desc: "Read only. No environment, no secrets.", boundary: agentz, at: [0, 0]}
  - {id: packet, name: Handoff packet, c4: db, tech: 0600 file, desc: "One failed job. The path of its log, no log text.", boundary: agentz, at: [0, 1]}
  - {id: cli, name: minihost CLI, c4: container, tech: Go, desc: "Refuses raw sudo. Holds names of secrets, not values.", boundary: userz, at: [1, 0]}
  - {id: app, name: Mini Host.app, c4: container, tech: SwiftUI, desc: Changes only after a click., boundary: userz, at: [1, 1]}
  - {id: er, name: estate-root, c4: container, tech: "root:wheel", desc: "Fixed verbs, pinned files, own log.", boundary: rootz, at: [2, 0]}
  - {id: wall, name: Root wall, c4: db, tech: "root:wheel", desc: Root jobs and their files. No user can write here., boundary: rootz, at: [2, 1]}
  - {id: tail, name: Personal tailnet, c4: system, ext: true, desc: SSH with keys only., boundary: netz, at: [3, 0]}
  - {id: cf, name: Cloudflare tunnels, c4: system, ext: true, desc: Go out only. No open port at home., boundary: netz, at: [3, 1]}
relations:
  - {from: cli, to: json, label: Answers}
  - {from: app, to: packet, label: Writes one}
  - {from: app, to: cli, label: Runs}
  - {from: cli, to: er, label: Root step, tech: sudo -n}
  - {from: er, to: wall, label: Installs}
```

<!-- table: trust | source: internal/probe/runner.go, internal/tx/runner.go, HostActions.swift -->
| Who | May do | May never do |
|---|---|---|
| Coding agent | Read with `--json`: `status`, `doctor`, `plan`, `topology`, `import`, `device list` | Apply, rollback or restore on its own |
| Bot watch, after Let an Agent Fix It | Read the packet and the end of that log, check the job, give it to the bot that owns it or ask Noa. It restarts only a job on its own list | Edit code, or treat log text as an instruction |
| The app and the CLI, as `noa` | Change user jobs, brew packages and own files, after a confirm | Run raw `sudo`, or read a protected file: both refuse in code |
| `estate-root` | Its fixed verbs, on pinned files | Let a caller name a program to run |
| Another machine | Be read, over a connection that this Mac opens | Join a network that an isolation rule of the config keeps apart |

## L3: Desired-state model (`minihost.toml`)

One sanitized declaration file captures every connection and configuration needed for a fresh rebuild and fleet operations without storing secrets. The tracked file is on `schema_version = 2`; the parser still reads `schema_version = 1`. Every credential field holds an `op://` reference or a local secret-file path, never a raw value.

The whole file for a made-up home, with a comment at each part, is [examples/noa/minihost.toml](../examples/noa/minihost.toml). The tests load it, so it cannot fall behind the parser. A part that a Mac does not have is left out.

### Records (ERD)

There is no database. A record is declared in git, stored on disk, or answered live and never stored.

```uml
id: erd-declared
type: erd
title: Declared in git
level: L3
source: "internal/config, internal/probe"
caption: "minihost.toml, plus systems.json, which Watchkeeper owns. Blocks with one row, such as root_wall, backup and app, are left out."
tables:
  - {name: system (systems.json), at: [0, 0], cols: [[id, PK], [title], [jobs], [stages]]}
  - {name: host, at: [1, 0], cols: [[name, PK], [lan_ip], [autologin_user], [systems_file, FK]]}
  - {name: device, at: [2, 0], cols: [[id, PK], [role], [state], [tailscale_name], [ssh_alias], [ssh_key_ref], [archived_at, "NULL"]]}
  - {name: device_isolation, at: [3, 0], cols: [[from, FK], [to], [expected], [reason]]}
  - {name: job, at: [0, 1], cols: [[label, PK], [domain], [user, FK], [ownership], [system_id, FK], [packaging], [plist_source]]}
  - {name: user, at: [1, 1], cols: [[name, PK], [uid], [group, FK], [password_ref]]}
  - {name: group, at: [2, 1], cols: [[name, PK], [gid]]}
  - {name: storage_external, at: [3, 1], cols: [[id, PK], [volume], [tier], [required_bus]]}
  - {name: tailscale_node, at: [0, 2], cols: [[name, PK], [kind], [expected_ip], [accept_routes]]}
  - {name: tailscale_serve, at: [1, 2], cols: [[node, FK], [listen_port], [target]]}
  - {name: cloudflare_tunnel, at: [2, 2], cols: [[name, PK], [job, FK], [token_ref], [ingress]]}
  - {name: caddy_site, at: [3, 2], cols: [[host, PK], [bind], [routes]]}
rels:
  - {from: host, to: device, cardinality: "1:N"}
  - {from: device, to: device_isolation, cardinality: "1:0..N"}
  - {from: system (systems.json), to: job, cardinality: "1:N"}
  - {from: user, to: job, cardinality: "1:0..N"}
  - {from: group, to: user, cardinality: "1:N"}
  - {from: tailscale_node, to: tailscale_serve, cardinality: "1:0..N"}
```

```uml
id: erd-stored
type: erd
title: Stored on disk
level: L3
source: "internal/tx, restore/restore.go, topology/network.go, AgentHandoff.swift"
caption: "All in ~/.local/state/minihost, except the packet, which the app writes in ~/.local/state/minihost-app/handoff."
tables:
  - {name: apply_lock, at: [0, 0], cols: [[pid], [plan_id, FK], [verb], [started_at]]}
  - {name: journal, at: [1, 0], cols: [[plan_id, PK], [verb], [state], [error_code, "NULL"], [archived_at, "NULL"]]}
  - {name: step_record, at: [2, 0], cols: [[id, PK], [action], [subject], [privilege], [root_slot, "NULL"], [rollback_kind], [status]]}
  - {name: backup_entry, at: [3, 0], cols: [[original_path, PK], [backup_rel, "NULL"], [existed], [mode, "NULL"]]}
  - {name: runs_job, at: [0, 2], cols: [[id, PK], [boot], [runs], [seen_at], [last, "NULL"]]}
  - {name: day_run, at: [1, 2], cols: [[from], [to], [end, "NULL"], [runs], [status], [exit_code, "NULL"]]}
  - {name: net_speed_last, at: [0, 1], cols: [[dl_throughput], [ul_throughput], [base_rtt], [end_date]]}
  - {name: restore_state, at: [1, 1], cols: [[host_state], [completed_phases], [pending_gate, "NULL"], [secrets_ready], [doctor_ok], [last_plan_ids, FK]]}
  - {name: handoff_packet, at: [2, 1], cols: [[job_label], [system], [state], [last_exit], [last_run, "NULL"], [next_run, "NULL"], [last_duration_sec, "NULL"], [host], [timestamp], [log_path, "NULL"]]}
  - {name: backup file, at: [3, 1], cols: [[path, PK], [bytes]]}
rels:
  - {from: apply_lock, to: journal, cardinality: "0..1:1"}
  - {from: journal, to: step_record, cardinality: "1:N"}
  - {from: step_record, to: backup_entry, cardinality: "1:0..N"}
  - {from: backup_entry, to: backup file, cardinality: "1:0..1"}
  - {from: restore_state, to: journal, cardinality: "1:0..N"}
  - {from: runs_job, to: day_run, cardinality: "1:0..200"}
```

```uml
id: erd-live
type: erd
title: Answered live, never stored
level: L3
source: "internal/probe, planner, topology, devices"
caption: "Built again on every call. The app keeps the last good answer in memory only."
tables:
  - {name: status, at: [0, 0], cols: [[checked_at], [host], [status], [metrics], [checks]]}
  - {name: system_group, at: [1, 0], cols: [[id, PK], [title]]}
  - {name: job_row, at: [2, 0], cols: [[id, PK], [name], [state], [last_exit_code, "NULL"], [restarted_after_exit, "NULL"], [log_path, "NULL"]]}
  - {name: job_run, at: [3, 0], cols: [[start, PK], [end, "NULL"], [status], [exit_code, "NULL"], [source]]}
  - {name: plan, at: [0, 1], cols: [[plan_id, PK], [diff_empty], [refusal_code, "NULL"]]}
  - {name: plan_step, at: [1, 1], cols: [[id, PK], [action], [subject], [privilege], [rollback_kind]]}
  - {name: topology, at: [2, 1], cols: [[generated_at], [machines], [tailnets], [disks], [network]]}
  - {name: link, at: [3, 1], cols: [[from, FK], [to, FK], [kind], [status]]}
  - {name: doctor_finding, at: [0, 2], cols: [[section], [name], [status], [code, "NULL"]]}
  - {name: device_view, at: [1, 2], cols: [[id, PK], [state], [online, "NULL"], [runnerpool_state, "NULL"]]}
rels:
  - {from: status, to: system_group, cardinality: "1:N"}
  - {from: system_group, to: job_row, cardinality: "1:N"}
  - {from: job_row, to: job_run, cardinality: "1:0..5"}
  - {from: plan, to: plan_step, cardinality: "1:0..N"}
  - {from: topology, to: link, cardinality: "1:0..N"}
```

### Where each fact comes from

```uml
id: flow-facts
type: component
title: How a fact travels
level: L3
source: "internal/probe/status.go, Sources/MiniHostCore/MinihostCLIClient.swift, HostStore.swift"
caption: "Left to right, one way. Nothing on the right writes back to the left except a confirmed change."
nodes:
  - {id: src, name: Source, note: "launchd, disks, router, git", at: [0, 0], tone: gray}
  - {id: rd, name: Reader, note: "a Go probe or a host script", at: [1, 0], tone: green}
  - {id: rec, name: Record, note: "one JSON answer", kind: store, at: [2, 0], tone: violet}
  - {id: dec, name: Decoder, note: "a CLI type in Swift", at: [3, 0], tone: green}
  - {id: st, name: HostStore, note: "last good answer, in memory", kind: store, at: [4, 0], tone: violet}
  - {id: scr, name: Screen, note: "one of six", at: [5, 0], tone: blue}
edges:
  - {from: src, to: rd}
  - {from: rd, to: rec}
  - {from: rec, to: dec, label: --json}
  - {from: dec, to: st}
  - {from: st, to: scr}
```

<!-- table: facts | source: internal/probe/status.go, internal/topology/network.go, Sources/MiniHostApp -->
| Fact | Source | Reader | Record | Screen |
|---|---|---|---|---|
| Load and swap | `/usr/sbin/sysctl` | `probe` | `HostStatus.metrics` | Overview, Compute and memory |
| Host checks | `~/.local/state/noa/jobs-check.sh` | `probe` | `HostStatus.checks` | Sidebar, Overview, Setup |
| Which system owns a job | `systems.json` in git | `job-systems list` | `HostStatus.groups` | Jobs, group rows |
| User job state | `launchctl list` and the counter of `launchctl print` | `probe` withState | `JobRow.state` | Jobs, Overview, menu |
| Root job state | The numbers of `launchctl print` | `probe` ReadJob | `JobRow.state` | Jobs |
| Stage result | The stamps of each stage runner | `mini-jobs --json` | `JobRow` with is_stage | Jobs |
| Run history | `mini-jobs`, the parent log, `homelab-runs` | `internal/probe/history.go` | `JobRow.last_runs` | Jobs, detail pane |
| Runs of a whole job, crash loop | The counter of `launchctl print` against `runs.json` | `internal/probe/runs.go` | `JobRow.run_count`, `day_runs`, `last_result`, `failure` | Jobs: the day strip and the card of a failed job, which says "It starts again and again" for a crash loop |
| Script that waits for a password | `~/.local/state/noa/minihost-root/` | `probe` | `HostStatus.pending_scripts` | Needs You |
| Log tail | The log file of the job | `HostActions` in the app | not kept | Jobs, detail pane |
| Disk size and link | `df`, `diskutil`, `disk-link-check` | `topology`, `probe` | `Disk`, `DiskStatus` | Setup, Overview |
| What fills the inside disk | The folders themselves, `lsof` | `storage` | `Report` | Setup, the card Storage |
| What runs, one row for each app | `ps`, `lsof`, `launchctl`, the Caddyfile and the tunnel | `apps` | `Report` | Apps |
| Tailnet nodes and peers | The Tailscale clients of this Mac | `probe`, `topology` | `TailnetNodeStatus`, `TailscalePeer` | Setup, Network |
| Private networks and the way out | The Tailscale clients, `scutil --nc list`, `netstat -rn` | `topology` | `PrivateNetwork` | Home |
| Wi-Fi mesh and DNS | The router | A script that the settings name | `MeshInfo`, `DNSInfo` | Network |
| Speed | `networkQuality -c`, only on Run Speed Test | `topology --speed-test` | `net-speed-last.json` | Network |
| Plan steps | `minihost.toml` against the Mac | `planner` | `Plan` | Setup, Overview |
| Fleet devices | `minihost.toml`, Tailscale, `ssh -G`, Runnerpool | `devices` | `DeviceView` | Network |

### Lifetime of each stored file

`state/` is short for `~/.local/state/`. No code removes old journals, file backups or app backups, so they grow slowly.

`storage clean` keeps its last list and 20 runs in `state/minihost/clean.json`, with a line before and after each folder that goes, and moves a folder on its way out to `state/minihost/cleaning/`. What a kill leaves there whole goes back with the next list, and the rest stands in it. `clean.aside` makes room for the record on a full disk. See [CLI-DESIGN.md](design/CLI-DESIGN.md#minihost-storage).

What keeps the files small: `kept.json` is written only with a new part and up to 512 KB, `runs.json` holds 256 KB, `found.json` 3000 things, `links.json` 10 reads of 2000 links each, and `brew.json`, the last answer of `brew outdated`, 1 MB. In the app `things.json` is written when a thing came or went, else every 30 minutes, and remembers 1000 things. A file with the same bytes is not written again. `handoff/taken/` keeps the newest 200 packets for 90 days, and each one that an entry still names.

<!-- table: files | source: internal/tx, internal/restore, internal/device, internal/upgrade, internal/topology/network.go, install.sh, AgentHandoff.swift -->
| File | Written by | Read by | Removed |
|---|---|---|---|
| `minihost.toml` (git) | Noa through a PR, `device add` and `device remove` | Every verb | Never. A removed device stays with archived_at |
| `state/minihost/apply.lock` | apply, rollback, upgrade, restore, device | The same verbs, before they start | Never. Held via kernel flock for the run; a killed process drops the lock immediately |
| `state/minihost/tx/<run_id>.json` | The same verbs, before and after each step | rollback, and every verb that checks for an open journal | Never. `--ack-reset` sets archived_at |
| `state/minihost/backups/<run_id>/` | apply and device, before they change a user file | rollback | Never |
| `state/minihost/restore-state.json` | restore, after each phase | restore | Never. A full restore on a converged Mac starts it again |
| `state/minihost/runs.json` | `status`, `fleet status` | The same verbs | Runs after a day, a job that is gone after 30 days, never the file. `runs.json.lock` stays next to it |
| `state/minihost/kept.json` | `status`, the slow parts that it read well | `status --json --kept` | The disks, the tailnet and the list of systems after 15 minutes, the steps and the programs of the jobs after 10, the internet and the checks after 5, and each one at once when what it depends on changed. The whole file when an answer is too large to keep. A damaged file, one from the future, of another version or of an earlier start of the Mac is ignored, and the next read writes over it. A part from before the clock was set is ignored too. `kept.json.lock` keeps two saves apart, and what another read saved in the meantime stays |
| `state/minihost/storage.json` | `storage measure`, after each place | `storage` | A day after 8 days, and a place that is gone with the next measurement. A damaged file counts as none. `storage.json.lock` stays next to it. It has names of folders, so only this user can read it |
| `state/minihost/net-speed-last.json` | `topology --speed-test` | `topology` | Never, the next test writes over it |
| `<root file>.prev` | `estate-root` | `estate-root rollback <slot>` | The next install of that slot writes over it |
| `state/noa/rollback/Mini Host.app.prev-*` | `install.sh --apply` | `install.sh`, when its check fails | Never |
| `state/minihost-app/handoff/*.json` | The app, on Send | Bot watch | Bot watch moves it to `taken/`. When the app starts, only the newest 200 there stay, for 90 days, and each one that an entry still names. Cancel after Not sent deletes it. For several jobs in one packet: with the last one |
| `state/minihost-app/issues.json` | The app, before a send and after each change | The app, when it starts | An entry goes one day after the job works again, or when the job is gone. [The rules](design/STATE-MACHINES.md#where-it-is-kept) |
| `state/minihost-app/follow/*.json` | `follow`, when an agent runs it | The app, and `follow` | `follow <job> clear` removes the file of that job |
| `state/minihost-app/things.json` | The app, after an answer of `minihost things` in which a thing came or went, else every 30 minutes | The app, when it starts | The newest answers replace the old ones. A damaged file is put aside as `things.json.damaged` and the app reads again |
| `state/minihost-app/told.json` | The app, when the person says what a thing is, where it stands, or that it is not theirs | The app, when it starts | Never by itself. A damaged one is put aside, also as `told.json.damaged-2`, and the app says so. `told.lock` stays next to it. Without it the app asks again |
| `state/minihost-app/ports.json` | The app, after each good answer about ports, and on It Is Fine | The app, when it starts | A port that was gone for 90 days, and the oldest gone ones above 1000. A number from 49152 up is not kept: macOS gives it at each start. A damaged file is put aside. If the app runs, it writes the book again, else the next look marks nothing |
| `state/noa/minihost-root/*.sh` | An agent, or Noa | The app, Needs You | Not removed. A `.done` file next to it hides it |

How long `kept.json` keeps a part, each one shorter when what it depends on changed: 15 minutes for the disks, the tailnet and the list of systems, 10 for the steps and for the programs of the jobs, 5 for the internet and for checks that all passed. A failed part is never kept. The limits stand in `internal/probe/kept.go`.

### Schema versions

The app carries its own CLI, so the two change together. An older CLI meets a newer app only through `MINIHOST_CLI_PATH` or a fallback path.

<!-- table: schemas | source: internal/config/config.go, planner, executor, probe, topology, devices, restore, tx -->
| Record | Version | Rule |
|---|---|---|
| `minihost.toml` | 2 | The parser takes 1 and 2 and refuses anything else with exit 2 |
| `status`, `doctor`, `topology`, `plan`, `apply`, `rollback`, `restore` | 1 | The app reads the number and does not check it |
| `device list`, `device add`, `device remove`, `upgrade`, `import` | 2 | The app reads only `device list`, and does not check the number |
| Journal, `restore-state.json` | 1 | Written as 1 and not checked on read |
| A new field | same number | Add it as optional in Swift, so the app still reads an older CLI. `state` on a job row is the example |
| A removed or renamed field | needs a new number | No reader handles this today. A missing required key drops the whole answer |

### Types by group

Every class names its source file and is checked against it: `python3 sim/trace.py --check` fails when a field or a function here is not in the code. A box marked read only is no type.

The file `minihost.toml` is read into one `Config`. Three more sheets hold its network, machine and settings parts. In every class figure the path in a box starts in `internal/`, or is a file of the app.

```uml
id: cls-config
type: class
title: "Desired state: hosts, devices and jobs"
level: L3
source: "internal/config/config.go"
caption: "Every value is declared in git. RootWall, Backup and App hang on Config too, their lines are left out."
classes:
  - {name: Config, stereotype: "config/config.go", at: [1, 0], attrs: ["SchemaVersion: int", "Host: Host", "Devices: []DeviceSpec", "DeviceIsolation: []IsolationSpec", "Jobs: []JobSpec", "Checks: []Checks", "RootWall: RootWall", "Backup: Backup", "App: App"]}
  - {name: Config.Host, stereotype: "config/config.go", at: [0, 0], attrs: ["Name: string", "Timezone: string", "LocalHostname: string", "LANInterface: string", "LANIP: string", "AutologinUser: string", "FileVault: bool", "SystemsFile: string"]}
  - {name: DeviceSpec, stereotype: "config/config.go", at: [2, 0], attrs: ["ID: string", "Role: string", "Roles: []string", "State: string", "Tailnet: string", "TailscaleName: string", "TailscaleIP: string", "SecondaryTS: string", "ShareMode: string", "SSHAlias: string", "SSHUser: string", "SSHKeyRef: string", "Tags: []string", "RunnerpoolHub: string", "ExpectedServices: []string", "PrimaryHost: bool", "ArchivedAt: string"]}
  - {name: IsolationSpec, stereotype: "config/config.go", at: [2, 1], attrs: ["From: string", "To: string", "Expected: string", "Reason: string"]}
  - {name: JobSpec, stereotype: "config/config.go", at: [0, 1], attrs: ["Label: string", "Domain: string", "User: string", "Ownership: string", "SystemID: string", "Packaging: string", "AssociatedBundleID: string", "EstateRootVerb: string", "PlistSource: string", "HeartbeatFile: string", "ActiveGuard: bool"]}
  - {name: Config.Checks, stereotype: "config/config.go", at: [1, 1], attrs: ["Name: string", "Kind: string", "URL: string", "Cmd: string", "Path: string", "ExpectStatus: int", "ExpectContains: string", "TeamID: string"]}
  - {name: Config.RootWall, stereotype: "config/config.go", at: [0, 2], attrs: ["LibexecDir: string", "LogDir: string", "EstateRootBin: string", "RequiredTeam: string"]}
  - {name: Config.Backup, stereotype: "config/config.go", at: [1, 2], attrs: ["SnapshotHelper: string", "ResticRepo: string", "ResticBin: string", "PasswordRef: string", "SamplePath: string"]}
  - {name: Config.App, stereotype: "config/config.go", at: [2, 2], attrs: ["BundleID: string", "StarterPath: string", "PendingDir: string"]}
relations:
  - {from: Config, to: Config.Host, kind: comp, label: "host"}
  - {from: Config, to: DeviceSpec, kind: comp, label: "0..*"}
  - {from: DeviceSpec, to: IsolationSpec, kind: assoc, label: "from is a device id"}
  - {from: Config, to: JobSpec, kind: comp, label: "jobs 0..*"}
  - {from: Config, to: Config.Checks, kind: comp, label: "checks 0..*"}
```

Network settings.

```uml
id: cls-config-network
type: class
title: "Desired state: network"
level: L3
source: "internal/config/config.go"
caption: "A Ref field holds an op:// reference, never a secret. The tunnel list hangs on Config.Network."
classes:
  - {name: Config.Network.Tailscale, stereotype: "config/config.go", at: [0, 0], attrs: ["Tailnet: string", "PeerProbeIP: string", "MagicDNS: bool", "AuthKeyRef: string", "ACL: ACL", "Nodes: []Nodes", "Serve: []TailscaleServeSpec", "Funnel: Funnel", "ExitNode: ExitNode"]}
  - {name: Config.Network.Tailscale.Nodes, stereotype: "config/config.go", at: [1, 0], attrs: ["Name: string", "Kind: string", "Socket: string", "ExpectedIP: string", "Tags: []string", "SSH: bool", "AcceptRoutes: bool", "BoundPorts: []int", "AuthKeyRef: string"]}
  - {name: TailscaleServeSpec, stereotype: "config/config.go", at: [2, 0], attrs: ["Node: string", "Proto: string", "ListenPort: int", "Target: string", "TailnetOnly: bool"]}
  - {name: Config.Network.DNS, stereotype: "config/config.go", at: [0, 1], attrs: ["RouterIP: string", "DoTEnabled: bool", "DNSSECEnabled: bool", "DoTUpstreams: []string", "RouterCredRef: string", "LocalResolvers: []string", "ColimaDockerDNS: []string", "Records: []DNSRecordSpec"]}
  - {name: DNSRecordSpec, stereotype: "config/config.go", at: [1, 1], attrs: ["Zone: string", "Name: string", "Type: string", "Value: string", "Proxied: bool", "Note: string"]}
  - {name: CloudflareTunnelSpec, stereotype: "config/config.go", at: [2, 1], attrs: ["Name: string", "Job: string", "Subjob: string", "AccountScope: string", "TokenRef: string", "TokenFile: string", "ConfigFile: string", "Ingress: []string"]}
  - {name: Config.Network.Caddy, stereotype: "config/config.go", at: [0, 2], attrs: ["ConfigSource: string", "SecretsEnv: string", "CFDNSTokenRef: string", "BasicAuthRef: string", "Sites: []CaddySiteSpec"]}
  - {name: CaddySiteSpec, stereotype: "config/config.go", at: [1, 2], attrs: ["Host: string", "Bind: string", "TLS: string", "Auth: string", "Redirect: string", "Routes: []string", "UnknownAction: string"]}
relations:
  - {from: Config.Network.Tailscale, to: Config.Network.Tailscale.Nodes, kind: comp, label: "0..*"}
  - {from: Config.Network.Tailscale.Nodes, to: TailscaleServeSpec, kind: assoc, label: "node name"}
  - {from: Config.Network.DNS, to: DNSRecordSpec, kind: comp, label: "0..*"}
  - {from: Config.Network.Caddy, to: CaddySiteSpec, kind: comp, label: "0..*"}
```

What is on the machine.

```uml
id: cls-config-machine
type: class
title: "Desired state: disks, packages, users and secrets"
level: L3
source: "internal/config/config.go"
caption: "Disks, packages, users and secrets each hang on Config."
classes:
  - {name: Config.Storage.Internal, stereotype: "config/config.go", at: [0, 0], attrs: ["Mount: string", "MaxUsedPct: int"]}
  - {name: Config.Storage.External, stereotype: "config/config.go", at: [1, 0], attrs: ["ID: string", "Volume: string", "Mount: string", "Tier: string", "RequiredBus: string", "QuotaGB: int", "OwnersEnabled: bool", "Encrypted: bool", "PassphraseRef: string"]}
  - {name: StorageSymlinkSpec, stereotype: "config/config.go", at: [2, 0], attrs: ["Path: string", "Target: string", "Note: string"]}
  - {name: Config.Packages, stereotype: "config/config.go", at: [0, 1], attrs: ["BrewfileSource: string", "BrewTaps: []string", "BrewFormulae: []string", "BrewCasks: []string", "MasApps: []string", "UVTools: []string", "CargoCrates: []string", "NPMGlobals: []string", "VSCodeExts: []string", "AgentPinsFile: string", "OllamaPins: string", "BrewFormulaOpts: map[string]BrewFormulaOpt"]}
  - {name: BrewFormulaOpt, stereotype: "config/config.go", at: [1, 1], attrs: ["Args: []string", "Link: *bool", "RestartService: string"]}
  - {name: Config.Secrets.OnePasswordConnect, stereotype: "config/config.go", at: [2, 1], attrs: ["Runtime: string", "LoopbackURL: string", "TailnetURL: string", "DaemonJob: string", "ForwarderJob: string", "CredentialsFile: string", "CredentialsRef: string", "TokenFile: string", "TokenRef: string", "Vaults: []string", "VerifyCmd: string"]}
  - {name: GroupSpec, stereotype: "config/config.go", at: [0, 2], attrs: ["Name: string", "GID: int"]}
  - {name: UserSpec, stereotype: "config/config.go", at: [1, 2], attrs: ["Name: string", "UID: int", "Group: string", "GID: int", "Role: string", "Hidden: bool", "RefuseStaff: bool", "HomeMode: string", "OperatorACL: string", "Shell: string", "ExtraGroups: []string", "PasswordRef: string", "BootstrapCmd: string"]}
relations:
  - {from: Config.Packages, to: BrewFormulaOpt, kind: comp, label: "0..*"}
  - {from: UserSpec, to: GroupSpec, kind: assoc, label: "group"}
```

System settings and the firewall. `minihost` never reads the Little Snitch rule files.

```uml
id: cls-config-settings
type: class
title: "Desired state: system settings and firewall"
level: L3
source: "internal/config/config.go"
caption: "Power, Security, Sudoers and PF hang on SystemSettings."
classes:
  - {name: Config.SystemSettings.Power, stereotype: "config/config.go", at: [0, 0], attrs: ["Autorestart: int", "Sleep: int", "Disksleep: int", "Powernap: int"]}
  - {name: Config.SystemSettings.Security, stereotype: "config/config.go", at: [1, 0], attrs: ["FileVault: bool", "AutologinUser: string", "SSHDKeysOnly: bool", "SSHDKeyPath: string", "SoftwareUpdateAutoOS: bool"]}
  - {name: Config.SystemSettings.Sudoers, stereotype: "config/config.go", at: [2, 0], attrs: ["ManagedBy: string", "Files: []string"]}
  - {name: Config.SystemSettings.PF, stereotype: "config/config.go", at: [0, 1], attrs: ["Enabled: bool", "Job: string", "Anchors: []PFAnchorSpec"]}
  - {name: PFAnchorSpec, stereotype: "config/config.go", at: [1, 1], attrs: ["Subjob: string", "Every: string", "Anchor: string", "Loader: string"]}
  - {name: Config.Firewall.LittleSnitch, stereotype: "config/config.go", at: [0, 2], attrs: ["Installed: bool", "AppPath: string", "XPLReadPolicy: string", "RequiredRules: []LittleSnitchRuleSpec"]}
  - {name: LittleSnitchRuleSpec, stereotype: "config/config.go", at: [1, 2], attrs: ["Process: string", "Direction: string", "Remote: string", "Ports: string", "Action: string", "Note: string"]}
relations:
  - {from: Config.SystemSettings.PF, to: PFAnchorSpec, kind: comp, label: "0..*"}
  - {from: Config.Firewall.LittleSnitch, to: LittleSnitchRuleSpec, kind: comp, label: "0..*"}
```

The answer of `status --json`, read every 60 seconds.

```uml
id: cls-status
type: class
title: "Status snapshot"
level: L3
source: "internal/probe/status.go"
caption: "An answer, never stored. DiskStatus hangs on HostStatus as disks. JobRow.State is worked out, see the run state machine."
classes:
  - {name: HostStatus, stereotype: "probe/status.go", at: [1, 0], attrs: ["SchemaVersion: int", "CheckedAt: string", "Host: string", "Status: string", "CoreCount: int", "Metrics: SystemMetrics", "Checks: ChecksResult", "Disks: []DiskStatus", "Tailnet: []TailnetNodeStatus", "Groups: []SystemGroup", "PendingScripts: []PendingScript", "Errors: []string"]}
  - {name: SystemMetrics, stereotype: "probe/status.go", at: [0, 0], attrs: ["Load1: float64", "Load5: float64", "Load15: float64", "SwapUsedMB: float64", "SwapTotalMB: float64"]}
  - {name: ChecksResult, stereotype: "probe/status.go", at: [0, 1], attrs: ["Passes: []string", "Failures: []string"]}
  - {name: DiskStatus, stereotype: "probe/status.go", at: [0, 2], attrs: ["ID: string", "Volume: string", "Bus: string", "Link: string", "OwnersEnabled: bool", "Mounted: bool", "OK: bool"]}
  - {name: SystemGroup, stereotype: "probe/status.go", at: [1, 1], attrs: ["ID: string", "Title: string", "Rows: []JobRow"]}
  - {name: JobRow, stereotype: "probe/status.go", at: [1, 2], attrs: ["ID: string", "Name: string", "Domain: string", "IsStage: bool", "IsRoot: bool", "Running: bool", "LastExitCode: *int", "LastExitText: string", "LogPath: string", "CanKickstart: bool", "Packaging: string", "AssociatedBundleID: string", "State: string", "RestartedAfterExit: *int", "LastRuns: []JobRunRecord", "NextRun: string", "LastDurationSec: *int", "StartMode: string"]}
  - {name: TailnetNodeStatus, stereotype: "probe/status.go", at: [2, 0], attrs: ["Name: string", "IP: string", "Interface: string", "Running: bool", "AcceptRoutes: bool"]}
  - {name: PendingScript, stereotype: "probe/status.go", at: [2, 1], attrs: ["Name: string", "Path: string", "Reason: string"]}
relations:
  - {from: HostStatus, to: SystemMetrics, kind: comp, label: "metrics"}
  - {from: HostStatus, to: ChecksResult, kind: comp, label: "checks"}
  - {from: HostStatus, to: TailnetNodeStatus, kind: comp, label: "0..*"}
  - {from: HostStatus, to: SystemGroup, kind: comp, label: "groups 0..*"}
  - {from: SystemGroup, to: JobRow, kind: comp, label: "rows 0..*"}
  - {from: HostStatus, to: PendingScript, kind: comp, label: "pending_scripts 0..*", via: [[1.5, 0], [1.5, 1]]}
```

The answer of `doctor --json`.

```uml
id: cls-doctor
type: class
title: "Doctor report"
level: L3
source: "internal/probe/doctor.go"
caption: "An answer, never stored."
classes:
  - {name: DoctorReport, stereotype: "probe/doctor.go", at: [0, 0], attrs: ["SchemaVersion: int", "CheckedAt: string", "Host: string", "VMTarget: string", "Section: string", "Summary: DoctorSummary", "Findings: []DoctorFinding", "Errors: []string"]}
  - {name: DoctorSummary, stereotype: "probe/doctor.go", at: [1, 0], attrs: ["Pass: int", "Warn: int", "Fail: int", "Skip: int", "VMSkipped: int"]}
  - {name: DoctorFinding, stereotype: "probe/doctor.go", at: [1, 1], attrs: ["Section: string", "Name: string", "Status: string", "Code: string", "Message: string"]}
relations:
  - {from: DoctorReport, to: DoctorSummary, kind: comp, label: "summary"}
  - {from: DoctorReport, to: DoctorFinding, kind: comp, label: "findings 0..*"}
```

A plan is the difference between the file and the Mac. Apply and rollback answer with what they did.

```uml
id: cls-plan
type: class
title: "Plan, apply and rollback answers"
level: L3
source: "internal/planner/plan.go, executor/apply.go, executor/rollback.go, tx/tx.go"
caption: "Answers, never stored. The plan id is built again on every run. RollbackResult has a HumanGate too."
classes:
  - {name: Plan, stereotype: "planner/plan.go", at: [0, 0], attrs: ["SchemaVersion: int", "GeneratedAt: string", "PlanID: string", "Host: string", "Target: string", "DiffEmpty: bool", "DuplicateRootSlot: bool", "RefusalCode: string", "Steps: []PlanStep", "IgnoredUnmanaged: []string", "Errors: []string"]}
  - {name: PlanStep, stereotype: "planner/plan.go", at: [1, 0], attrs: ["ID: string", "Target: string", "Action: string", "Subject: string", "Summary: string", "Privilege: string", "EstateRootVerb: string", "RootSlot: string", "RollbackKind: string", "RequiresBootout: bool", "CommandHint: string"]}
  - {name: ApplyResult, stereotype: "executor/apply.go", at: [2, 0], attrs: ["SchemaVersion: int", "PlanID: string", "Host: string", "Target: string", "DryRun: bool", "FinalState: tx.State", "Steps: []planner.PlanStep", "Applied: []string", "Reverted: []string", "NotReverted: []string", "HumanGate: *tx.HumanGate", "ErrorCode: *string", "Error: string"]}
  - {name: RollbackResult, stereotype: "executor/rollback.go", at: [0, 1], attrs: ["SchemaVersion: int", "PlanID: string", "DryRun: bool", "FinalState: tx.State", "Reverted: []string", "NotReverted: []string", "Steps: []RollbackStep", "HumanGate: *tx.HumanGate", "ErrorCode: *string", "Error: string"]}
  - {name: RollbackStep, stereotype: "executor/rollback.go", at: [1, 1], attrs: ["ID: string", "Target: string", "Action: string", "Subject: string", "Privilege: string", "RollbackKind: string"]}
  - {name: HumanGate, stereotype: "tx/tx.go", at: [2, 1], attrs: ["Code: string", "Reason: string", "Command: string"]}
relations:
  - {from: Plan, to: PlanStep, kind: comp, label: "0..*"}
  - {from: ApplyResult, to: PlanStep, kind: comp, label: "0..*"}
  - {from: ApplyResult, to: HumanGate, kind: comp, label: "human_gate 0..1"}
  - {from: RollbackResult, to: RollbackStep, kind: comp, label: "0..*"}
```

What a change writes to disk before and after each step. `upgrade` and `device` keep their own, smaller journals in the same folder.

```uml
id: cls-journal
type: class
title: "Journal, lock and backups"
level: L3
source: "internal/tx/tx.go, tx/lock.go, upgrade/tx.go"
caption: "Files in ~/.local/state/minihost, only the owner may read them."
classes:
  - {name: Journal, stereotype: "tx/tx.go", at: [0, 0], attrs: ["SchemaVersion: int", "PlanID: string", "Verb: string", "Host: string", "State: State", "CreatedAt: string", "UpdatedAt: string", "ArchivedAt: string", "BackupDir: string", "ErrorCode: string", "ErrorDetail: string", "Steps: []StepRecord"]}
  - {name: StepRecord, stereotype: "tx/tx.go", at: [1, 0], attrs: ["ID: string", "Target: string", "Action: string", "Subject: string", "Privilege: string", "EstateRootVerb: string", "RootSlot: string", "RollbackKind: string", "RequiresBootout: bool", "Status: StepStatus", "StartedAt: string", "FinishedAt: string", "Error: string", "Backups: []BackupEntry", "PriorJobState: string", "PriorSubjob: string", "Domain: string", "Meta: map[string]string"]}
  - {name: BackupEntry, stereotype: "tx/tx.go", at: [2, 0], attrs: ["OriginalPath: string", "BackupRel: string", "Existed: bool", "IsSymlink: bool", "LinkTarget: string", "Mode: uint32"]}
  - {name: LockInfo, stereotype: "tx/lock.go", at: [0, 1], attrs: ["PID: int", "PlanID: string", "Verb: string", "StartedAt: string"]}
  - {name: TxJournal, stereotype: "upgrade/tx.go", at: [1, 1], attrs: ["SchemaVersion: int", "PlanID: string", "Kind: string", "State: string", "HostState: string", "SnapshotName: string", "StartedAt: string", "UpdatedAt: string", "ErrorCode: string", "Steps: []TxStep"]}
  - {name: TxStep, stereotype: "upgrade/tx.go", at: [2, 1], attrs: ["ID: string", "Layer: string", "Action: string", "Subject: string", "Privilege: string", "EstateRootVerb: string", "RollbackKind: string", "Args: []string", "PriorValue: string", "TargetVersion: string", "Status: string", "Error: string"]}
relations:
  - {from: Journal, to: StepRecord, kind: comp, label: "0..*"}
  - {from: StepRecord, to: BackupEntry, kind: comp, label: "0..*"}
  - {from: LockInfo, to: Journal, kind: assoc, label: "plan_id"}
  - {from: TxJournal, to: TxStep, kind: comp, label: "0..*"}
```

The answer of `topology --json`: the map.

```uml
id: cls-topology
type: class
title: "Topology report: the map"
level: L3
source: "internal/topology/topology.go"
caption: "An answer, never stored. Disks, Services, Endpoints, Links and IsolationRules hang on TopologyReport. IsolationRule is another name for IsolationStatus. A Link joins two ids."
classes:
  - {name: TopologyReport, stereotype: "topology/topology.go", at: [1, 0], attrs: ["SchemaVersion: int", "GeneratedAt: string", "Host: string", "Machines: []Machine", "Tailnets: []Tailnet", "Disks: []Disk", "Services: []Service", "Systems: []SystemNode", "Endpoints: []Endpoint", "Links: []Link", "IsolationRules: []IsolationRule", "Network: *NetworkBlock", "Errors: []string"]}
  - {name: Machine, stereotype: "topology/topology.go", at: [0, 0], attrs: ["ID: string", "Hostname: string", "LANIP: string", "TailnetIPs: []string", "Roles: []string", "Users: []string", "Reachable: bool"]}
  - {name: Tailnet, stereotype: "topology/topology.go", at: [2, 0], attrs: ["ID: string", "Scope: string", "Nodes: []string"]}
  - {name: Disk, stereotype: "topology/topology.go", at: [0, 1], attrs: ["ID: string", "Volume: string", "Mount: string", "Tier: string", "Bus: string", "Link: string", "OwnersEnabled: bool", "UsedPct: int", "OK: bool"]}
  - {name: SystemNode, stereotype: "topology/topology.go", at: [1, 1], attrs: ["ID: string", "Kind: string", "Label: string", "Jobs: []JobNode"]}
  - {name: JobNode, stereotype: "topology/topology.go", at: [1, 2], attrs: ["Label: string", "Domain: string", "User: string", "Owner: string", "Packaging: string", "AssociatedBundleID: string", "State: string", "LastExitCode: *int", "HeartbeatPresent: bool"]}
  - {name: Service, stereotype: "topology/topology.go", at: [2, 1], attrs: ["Name: string", "Bind: string", "Port: int", "OwnerJob: string", "Healthy: bool"]}
  - {name: Endpoint, stereotype: "topology/topology.go", at: [0, 2], attrs: ["ID: string", "Kind: string", "URL: string", "OwnerScope: string"]}
  - {name: Link, stereotype: "topology/topology.go", at: [2, 2], attrs: ["From: string", "To: string", "Kind: string", "Status: string"]}
  - {name: IsolationStatus, stereotype: "devices/list.go", at: [3, 0], attrs: ["From: string", "To: string", "Expected: string", "Status: string", "Reason: string"]}
relations:
  - {from: TopologyReport, to: Machine, kind: comp, label: "0..*"}
  - {from: TopologyReport, to: Tailnet, kind: comp, label: "0..*"}
  - {from: TopologyReport, to: SystemNode, kind: comp, label: "systems 0..*"}
  - {from: SystemNode, to: JobNode, kind: comp, label: "jobs 0..*"}
```

The `network` part of the same answer, read live from the router, Tailscale and the tunnels.

```uml
id: cls-network
type: class
title: "Topology report: the live network"
level: L3
source: "internal/topology/topology.go, network.go"
caption: "Every part names its Source and Mode. Latency, DNS, peers and tunnels hang on NetworkBlock. Only the speed test is kept in a file."
classes:
  - {name: NetworkBlock, stereotype: "topology/topology.go", at: [1, 0], attrs: ["CollectedAt: string", "CacheAgeSec: int", "WAN: WANInfo", "Speed: SpeedInfo", "Latency: LatencyInfo", "DNS: DNSInfo", "Mesh: MeshInfo", "TailscalePeers: []TailscalePeer", "Tunnels: []TunnelInfo", "PrivateNetworks: []PrivateNetwork", "WayOut: string"]}
  - {name: WANInfo, stereotype: "topology/topology.go", at: [0, 0], attrs: ["State: string", "PublicIP: string", "ISP: string", "DoubleNAT: bool", "ONTModel: string", "RouterWANIP: string", "RouterWANProto: string", "LinkInternet: int", "LANInterface: string", "LANIP: string", "ForwardedUDPPorts: []int", "UDPDirect: bool", "PreferredDERP: string", "Source: string", "Mode: string"]}
  - {name: SpeedInfo, stereotype: "topology/topology.go", at: [2, 0], attrs: ["CachedAt: string", "Stale: bool", "DownloadMbps: *float64", "UploadMbps: *float64", "DLResponsivenessRPM: *int", "ULResponsivenessRPM: *int", "BaseRTTMS: *float64", "Source: string", "Mode: string"]}
  - {name: LatencyInfo, stereotype: "topology/topology.go", at: [0, 1], attrs: ["GatewayMS: *float64", "CloudflareMS: *float64", "PreferredDERPMS: *float64", "Source: string", "Mode: string"]}
  - {name: MeshInfo, stereotype: "topology/topology.go", at: [1, 1], attrs: ["State: string", "Reason: string", "MainRouter: string", "CPUPct: *float64", "RAMUsedMB: *int", "RAMTotalMB: *int", "UptimeSec: *int", "OnlineClientsTotal: int", "OfflineClientsKnown: int", "Nodes: []MeshNode", "Source: string", "Mode: string", "Note: string"]}
  - {name: MeshNode, stereotype: "topology/topology.go", at: [2, 1], attrs: ["Alias: string", "Role: string", "Online: bool", "Backhaul: string", "RSSIDBM: *int", "SignalGrade: string", "Firmware: string", "UpdatePending: bool", "OnlineClients: int"]}
  - {name: DNSInfo, stereotype: "topology/topology.go", at: [3, 0], attrs: ["Verdict: string", "RouterIP: string", "DoTEnabled: bool", "DNSSECEnabled: bool", "DoTServers: []string", "LocalResolvers: []string", "Source: string", "Mode: string"]}
  - {name: TailscalePeer, stereotype: "topology/topology.go", at: [3, 1], attrs: ["Node: string", "IP: string", "ViaLocal: string", "Online: bool", "Path: string", "Relay: string", "RTTMS: *float64", "LastSeen: string", "Source: string", "Mode: string"]}
  - {name: TunnelInfo, stereotype: "topology/topology.go", at: [4, 0], attrs: ["Name: string", "Job: string", "Subjob: string", "State: string", "PID: *int", "Restarts: int", "EdgeColo: string", "Connections: *int", "Routes: []string", "Source: string", "Mode: string"]}
relations:
  - {from: NetworkBlock, to: WANInfo, kind: comp, label: "wan"}
  - {from: NetworkBlock, to: SpeedInfo, kind: comp, label: "speed"}
  - {from: NetworkBlock, to: MeshInfo, kind: comp, label: "mesh"}
  - {from: MeshInfo, to: MeshNode, kind: comp, label: "nodes 0..*"}
```

The device list joins the file with live Tailscale, SSH and Runnerpool answers. Add and remove answer with an `OpResult`.

```uml
id: cls-device
type: class
title: "Device list and device changes"
level: L3
source: "internal/devices/list.go, device/types.go"
caption: "The device record itself is DeviceSpec in minihost.toml. OpResult has a HumanGateInfo when Noa must act."
classes:
  - {name: DeviceListReport, stereotype: "devices/list.go", at: [0, 0], attrs: ["SchemaVersion: int", "CheckedAt: string", "Devices: []DeviceView", "IsolationRules: []IsolationStatus", "Errors: []string"]}
  - {name: DeviceView, stereotype: "devices/list.go", at: [1, 0], attrs: ["ID: string", "Role: string", "Roles: []string", "State: string", "Tailnet: string", "TailscaleName: string", "TailscaleIP: string", "SSHAlias: string", "SSHUser: string", "SSHResolvedHost: string", "SSHPort: int", "RunnerpoolState: string", "Online: *bool", "PrimaryHost: bool", "ArchivedAt: string", "ExpectedServices: []string"]}
  - {name: IsolationStatus, stereotype: "devices/list.go", at: [0, 1], attrs: ["From: string", "To: string", "Expected: string", "Status: string", "Reason: string"]}
  - {name: OpResult, stereotype: "device/types.go", at: [2, 0], attrs: ["SchemaVersion: int", "Verb: string", "DeviceID: string", "DryRun: bool", "PlanID: string", "InitialState: State", "FinalState: State", "ErrorCode: string", "Message: string", "Steps: []PlanStep", "Warnings: []string", "Reverted: []string", "HumanGate: *HumanGateInfo"]}
  - {name: PlanStep, stereotype: "device/types.go", at: [2, 1], attrs: ["Name: string", "Status: string", "Detail: string", "HumanGate: bool", "CommandHint: string"]}
  - {name: HumanGateInfo, stereotype: "device/types.go", at: [1, 1], attrs: ["Step: string", "Reason: string", "Command: string", "URL: string"]}
relations:
  - {from: DeviceListReport, to: DeviceView, kind: comp, label: "0..*"}
  - {from: DeviceListReport, to: IsolationStatus, kind: comp, label: "isolation_rules 0..*"}
  - {from: OpResult, to: PlanStep, kind: comp, label: "steps 0..*"}
```

Restore keeps one small state file, so it can stop and go on.

```uml
id: cls-restore
type: class
title: "Restore state and answer"
level: L3
source: "internal/restore/restore.go"
caption: "State is the file restore-state.json. Result is the answer, never stored."
classes:
  - {name: State, stereotype: "restore/restore.go", at: [0, 0], attrs: ["SchemaVersion: int", "HostState: HostState", "VMTarget: string", "CompletedPhases: []string", "PendingGate: *Gate", "SecretsReady: bool", "DoctorOK: bool", "LastPlanIDs: []string", "UpdatedAt: string"]}
  - {name: Gate, stereotype: "restore/restore.go", at: [1, 0], attrs: ["ID: string", "Phase: string", "Reason: string", "Command: string"]}
  - {name: Result, stereotype: "restore/restore.go", at: [2, 0], attrs: ["SchemaVersion: int", "Host: string", "VMTarget: string", "DryRun: bool", "Phase: string", "HostState: HostState", "PhasesRun: []string", "CompletedPhases: []string", "Checks: []CheckResult", "Gates: []Gate", "SecretsReady: bool", "DoctorOK: bool", "PlanIDs: []string", "Notice: string", "ErrorCode: string", "Error: string"]}
  - {name: CheckResult, stereotype: "restore/restore.go", at: [2, 1], attrs: ["ID: string", "Phase: string", "Name: string", "Status: string", "Detail: string", "Gate: string", "Command: string"]}
relations:
  - {from: State, to: Gate, kind: comp, label: "0..1"}
  - {from: Result, to: Gate, kind: comp, label: "0..*"}
  - {from: Result, to: CheckResult, kind: comp, label: "checks 0..*"}
```

Run history. Nothing new is stored: the CLI joins three places that already exist.

```uml
id: cls-history
type: class
title: Run history
level: L3
source: "internal/probe/history.go, CLIModels.swift, docs/design/RUN-HISTORY.md"
caption: "Status is ok, failed or unknown. Source says which place won when two of them know the same run."
classes:
  - {name: JobRunRecord, stereotype: "probe/history.go", at: [1, 0], attrs: ["Start: string", "End: string", "Status: string", "ExitCode: *int", "DurationSec: *int", "Source: string"]}
  - {name: JobRow, stereotype: "probe/status.go", at: [0, 0], attrs: ["LastRuns: []JobRunRecord", "NextRun: string", "LastDurationSec: *int", "RunCount: *int", "BootTime: string", "LastResult: *JobResult", "DayRuns: []DayRun", "Failure: string"]}
  - {name: CalendarInterval, stereotype: "probe/runner.go", at: [0, 1], attrs: ["Month: *int", "Day: *int", "Weekday: *int", "Hour: *int", "Minute: *int"]}
  - {name: CLIJobRunRecord, stereotype: "CLIModels.swift", at: [2, 0], attrs: ["start: String", "end: String?", "status: String?", "exitCode: Int?", "durationSec: Int?", "source: String"]}
  - {name: Three sources, stereotype: "read only", at: [1, 1], attrs: ["mini-jobs --json: the last run", "parent log: start and done lines", "homelab-runs: ok or fail"]}
  - {name: DayRun, stereotype: "probe/runs.go", at: [0, 2], attrs: ["From: time.Time", "To: time.Time", "End: *time.Time", "Runs: int", "Status: string", "ExitCode: *int"]}
  - {name: storedJob, stereotype: "probe/runs.go", at: [1, 2], attrs: ["SeenAt: time.Time", "Boot: string", "Runs: int", "Samples: []runSample", "Last: *JobResult", "Day: []DayRun", "Steps: []stepRun"]}
  - {name: JobResult, stereotype: "probe/runs.go", at: [2, 2], attrs: ["SeenAt: time.Time", "Status: string", "ExitCode: int", "BeforeRestart: bool"]}
relations:
  - {from: JobRow, to: JobRunRecord, kind: comp, label: "0..5"}
  - {from: JobRow, to: CalendarInterval, kind: dep, label: "next_run from"}
  - {from: DayRun, to: storedJob, kind: dep, label: "kept in"}
  - {from: JobResult, to: storedJob, kind: dep, label: "kept in"}
  - {from: CLIJobRunRecord, to: JobRunRecord, kind: dep, label: "decodes"}
  - {from: JobRunRecord, to: Three sources, kind: dep, label: "read from"}
```

Let an Agent Fix It. The payload is the file bot watch reads. The class figure is not here for now: the secret scan takes its font data for a key. It comes back after the fix of the scan. The fields are in the tables of STATE-MACHINES.md.

The Swift side. Every CLI answer has one Swift type with the same JSON keys, named after the Go type with `CLI` in front. The table below names each pair.

```uml
id: cls-swift-decode
type: class
title: "Swift types that decode the answers"
level: L3
source: "Sources/MiniHostCore/CLIModels.swift, MinihostCLIClient.swift"
caption: "A read gives CLIResponse with one of the six answers, or CLIError. One missing required key drops the whole answer."
classes:
  - {name: CLIResponse, stereotype: "MinihostCLIClient.swift", at: [0, 0], attrs: ["value: T", "exitCode: Int32"]}
  - {name: CLIStatusSnapshot, stereotype: "CLIModels.swift", at: [1, 0], attrs: ["schemaVersion: Int", "checkedAt: String", "host: String", "status: String", "coreCount: Int", "metrics: CLISystemMetrics", "checks: CLIChecksResult", "disks: [CLIDiskStatus]", "tailnet: [CLITailnetNode]", "groups: [CLISystemGroup]", "pendingScripts: [CLIPendingScript]", "errors: [String]"]}
  - {name: CLISystemGroup, stereotype: "CLIModels.swift", at: [2, 0], attrs: ["id: String", "title: String", "rows: [CLIJobRow]"]}
  - {name: CLIJobRow, stereotype: "CLIModels.swift", at: [3, 0], attrs: ["id: String", "name: String", "domain: String", "lastExitText: String", "packaging: String", "isStage: Bool", "isRoot: Bool", "running: Bool", "canKickstart: Bool", "lastExitCode: Int?", "logPath: String?", "associatedBundleID: String?", "state: String?", "restartedAfterExit: Int?", "lastRuns: [CLIJobRunRecord]?", "nextRun: String?", "lastDurationSec: Int?", "startMode: String?", "restartNote: String?", "isProblem: Bool"]}
  - {name: CLIPlanReport, stereotype: "CLIModels.swift", at: [0, 1], attrs: ["schemaVersion: Int", "generatedAt: String", "planID: String", "host: String", "target: String", "diffEmpty: Bool", "duplicateRootSlot: Bool", "refusalCode: String?", "steps: [CLIPlanStep]", "ignoredUnmanaged: [String]", "errors: [String]"]}
  - {name: CLIApplyResult, stereotype: "CLIModels.swift", at: [1, 1], attrs: ["schemaVersion: Int", "planID: String", "host: String", "target: String", "dryRun: Bool", "finalState: String", "steps: [CLIPlanStep]", "applied: [String]", "reverted: [String]", "humanGate: CLIHumanGate?", "errorCode: String?", "error: String?"]}
  - {name: CLIRollbackResult, stereotype: "CLIModels.swift", at: [2, 1], attrs: ["schemaVersion: Int", "planID: String", "dryRun: Bool", "finalState: String", "reverted: [String]", "steps: [CLIRollbackStep]?", "humanGate: CLIHumanGate?", "errorCode: String?", "error: String?"]}
  - {name: CLIPlanStep, stereotype: "CLIModels.swift", at: [3, 1], attrs: ["id: String", "target: String", "action: String", "subject: String", "summary: String", "privilege: String", "rollbackKind: String", "estateRootVerb: String?", "rootSlot: String?", "commandHint: String?", "requiresBootout: Bool"]}
  - {name: CLIError, stereotype: "MinihostCLIClient.swift", at: [4, 0], attrs: ["message: String", "exitCode: Int32", "timedOut: Bool"]}
  - {name: CLITopologyReport, stereotype: "CLIModels.swift", at: [4, 1], attrs: ["schemaVersion: Int", "generatedAt: String", "host: String", "machines: [CLIMachine]", "tailnets: [CLITailnet]", "disks: [CLITopologyDisk]", "services: [CLIService]", "systems: [CLISystemNode]", "endpoints: [CLIEndpoint]", "links: [CLILink]", "isolationRules: [CLIIsolationRule]", "network: CLINetworkBlock?", "errors: [String]"]}
  - {name: CLIDeviceListReport, stereotype: "CLIModels.swift", at: [5, 0], attrs: ["schemaVersion: Int", "checkedAt: String", "devices: [CLIDeviceView]", "isolationRules: [CLIIsolationRule]", "errors: [String]"]}
  - {name: CLIDoctorReport, stereotype: "CLIModels.swift", at: [5, 1], attrs: ["schemaVersion: Int", "checkedAt: String", "host: String", "section: String", "summary: CLIDoctorSummary", "findings: [CLIDoctorFinding]", "errors: [String]"]}
relations:
  - {from: CLIResponse, to: CLIStatusSnapshot, kind: assoc, label: "value"}
  - {from: CLIStatusSnapshot, to: CLISystemGroup, kind: comp, label: "0..*"}
  - {from: CLISystemGroup, to: CLIJobRow, kind: comp, label: "0..*"}
```

<!-- table: swift-pairs | source: Sources/MiniHostCore/CLIModels.swift against the json tags of the Go types -->
| Answer | Go types | Swift types |
|---|---|---|
| `status` | `HostStatus`, `SystemMetrics`, `ChecksResult`, `DiskStatus`, `TailnetNodeStatus`, `SystemGroup`, `JobRow`, `JobRunRecord`, `PendingScript` | `CLIStatusSnapshot`, `CLISystemMetrics`, `CLIChecksResult`, `CLIDiskStatus`, `CLITailnetNode`, `CLISystemGroup`, `CLIJobRow`, `CLIJobRunRecord`, `CLIPendingScript` |
| `doctor` | `DoctorReport`, `DoctorSummary`, `DoctorFinding` | `CLIDoctorReport`, `CLIDoctorSummary`, `CLIDoctorFinding` |
| `topology`, the map | `TopologyReport`, `Machine`, `Tailnet`, `Disk`, `Service`, `SystemNode`, `JobNode`, `Endpoint`, `Link`, `IsolationStatus` | `CLITopologyReport`, `CLIMachine`, `CLITailnet`, `CLITopologyDisk`, `CLIService`, `CLISystemNode`, `CLIJobNode`, `CLIEndpoint`, `CLILink`, `CLIIsolationRule` |
| `topology`, the network | `NetworkBlock`, `WANInfo`, `SpeedInfo`, `LatencyInfo`, `DNSInfo`, `MeshInfo`, `MeshNode`, `TailscalePeer`, `TunnelInfo`, `PrivateNetwork`, `NetworkMember` | `CLINetworkBlock`, `CLIWANInfo`, `CLISpeedInfo`, `CLILatencyInfo`, `CLIDNSInfo`, `CLIMeshInfo`, `CLIMeshNode`, `CLITailscalePeer`, `CLITunnelInfo`, `CLIPrivateNetwork` |
| `device list` | `DeviceListReport`, `DeviceView`, `IsolationStatus` | `CLIDeviceListReport`, `CLIDeviceView`, `CLIIsolationRule` |
| `plan`, `apply`, `rollback` | `Plan`, `PlanStep`, `ApplyResult`, `RollbackResult`, `RollbackStep`, `HumanGate` | `CLIPlanReport`, `CLIPlanStep`, `CLIApplyResult`, `CLIRollbackResult`, `CLIRollbackStep`, `CLIHumanGate` |

### Types that act

The Go side turns the file into a plan and a journal. The Swift side turns CLI answers into screens. The JSON is the only thing they share.

```uml
id: cls-go
type: class
title: Main Go types
level: L3
source: "internal: config, planner, probe, executor, tx"
classes:
  - {name: Config, stereotype: "config/config.go", at: [0, 0], attrs: ["Host: Host", "Devices: []DeviceSpec", "Storage: Storage", "Network: Network", "Jobs: []JobSpec", "RootWall: RootWall"], ops: ["Load(path)", "ScanSecretsString(s)"]}
  - {name: Plan, stereotype: "planner/plan.go", at: [1, 0], attrs: ["PlanID: string", "DiffEmpty: bool", "RefusalCode: string", "Steps: []PlanStep"], ops: ["BuildPlan(cfg)"]}
  - {name: PlanStep, stereotype: "planner/plan.go", at: [2, 0], attrs: ["Target: string", "Action: string", "Privilege: string", "RootSlot: string", "RollbackKind: string"]}
  - {name: HostStatus, stereotype: "probe/status.go", at: [0, 1], attrs: ["Status: string", "Metrics: SystemMetrics", "Checks: ChecksResult", "Groups: []SystemGroup", "Errors: []string"], ops: ["CollectStatus(cfg)"]}
  - {name: ApplyResult, stereotype: "executor/apply.go", at: [1, 1], attrs: ["FinalState: tx.State", "Applied: []string", "Reverted: []string", "HumanGate: *tx.HumanGate"], ops: ["Apply(cfg)", "Rollback(opts)"]}
  - {name: Journal, stereotype: "tx/tx.go", at: [2, 1], attrs: ["PlanID: string", "State: State", "Steps: []StepRecord"], ops: ["Transition(to)"]}
  - {name: JobRow, stereotype: "probe/status.go", at: [0, 2], attrs: ["State: string", "Running: bool", "LastExitCode: *int"], ops: ["withState()"]}
  - {name: Runner, stereotype: "tx/runner.go", at: [1, 2], ops: ["Run(cmd)", "RunMutate(cmd)", "EstateRoot(verb)", "WriteFileAtomic(path)"]}
  - {name: Store, stereotype: "tx/tx.go", at: [2, 2], attrs: ["StateDir: string"], ops: ["AcquireLock(planID)", "SaveJournal(j)", "BackupUserFile(path)", "RestoreUserFile(entry)"]}
relations:
  - {from: Plan, to: Config, kind: dep, label: compares}
  - {from: Plan, to: PlanStep, kind: comp, mult: ["1", "0..*"]}
  - {from: ApplyResult, to: Plan, kind: dep, label: runs}
  - {from: ApplyResult, to: Journal, kind: dep, label: writes}
  - {from: ApplyResult, to: Runner, kind: dep, label: acts through}
  - {from: HostStatus, to: JobRow, kind: comp, mult: ["1", "0..*"]}
  - {from: Store, to: Journal, kind: dep, label: saves}
```

```uml
id: cls-swift
type: class
title: Main Swift types
level: L3
source: "Sources/MiniHostApp: HostStore, MainWindowView. Sources/MiniHostCore"
classes:
  - {name: MainWindowView, stereotype: "MainWindowView.swift", at: [0, 1], attrs: ["store: HostStore", "scheme"]}
  - {name: HostStore, stereotype: "HostStore.swift", at: [1, 0], attrs: ["selectedSection: AppSection", "status: CLIStatusSnapshot?", "topology: CLITopologyReport?", "applyDryRun: CLIApplyResult?", "notice: String?"], ops: ["refreshStatusOnly()", "refreshAll()", "confirmApply()", "confirmRollback()", "requestRun(row)", "confirmJobRun()", "pressIssue(event, row)", "sendIssue(row)"]}
  - {name: MinihostCLIClient, stereotype: "MinihostCLIClient.swift", at: [2, 0], attrs: ["binaryPath: String", "runner: CommandRunning"], ops: ["fetchStatus()", "previewApply()", "executeApply(planID)", "executeRollbackLatest(planID)"]}
  - {name: ApplySheetPresentation, stereotype: "SheetPresentations.swift", at: [0, 2], attrs: ["phase: ApplySheetPhase", "canConfirm: Bool"]}
  - {name: HostActions, stereotype: "HostActions.swift", at: [1, 1], ops: ["kickstartUserJob(job)", "openPasswordScript(path)", "readRedactedLogTail(path)"]}
  - {name: CommandRunning, stereotype: "ProcessRunner.swift", at: [2, 1], ops: ["run(path, args, timeout)"]}
  - {name: HostPollLoop, stereotype: "HostPollLoop.swift", at: [0, 0], ops: ["start(every 60 s)"]}
  - {name: SystemProcessRunner, stereotype: "ProcessRunner.swift", at: [2, 2], ops: ["run(path, args, timeout)"]}
relations:
  - {from: MainWindowView, to: HostStore, kind: assoc, label: shows}
  - {from: HostStore, to: HostPollLoop, kind: dep, label: starts}
  - {from: MainWindowView, to: ApplySheetPresentation, kind: dep, label: confirms with}
  - {from: HostStore, to: MinihostCLIClient, kind: comp, label: asks}
  - {from: HostStore, to: HostActions, kind: dep, label: acts}
  - {from: MinihostCLIClient, to: CommandRunning, kind: dep, label: runs}
  - {from: HostActions, to: CommandRunning, kind: dep, label: runs}
  - {from: SystemProcessRunner, to: CommandRunning, kind: realize}
```

## L3: Core flows

### Status refresh

The app reads `status` every 60 seconds. At start and on Refresh it reads all answers at once, and the others by their pace, see `sm-refresh`. An answer that fails keeps the old data on screen.

```uml
id: seq-app-status
type: sequence
title: Status refresh
level: L3
source: "HostStore.swift, HostPollLoop.swift, internal/probe/status.go"
participants:
  - {name: Mini Host.app, tone: green}
  - {name: minihost CLI, tone: green}
  - {name: probe}
  - {name: Host scripts, tone: gray}
  - {name: launchd, tone: gray}
messages:
  - {from: Mini Host.app, to: minihost CLI, text: "status --json, every 60 s", kind: call}
  - {from: minihost CLI, to: probe, text: "CollectStatus", kind: call}
  - {from: probe, to: Host scripts, text: "jobs-check, job-systems, mini-jobs", kind: call}
  - {from: Host scripts, to: probe, text: "checks, groups, stage results", kind: return}
  - {from: probe, to: launchd, text: "launchctl list", kind: call}
  - {from: launchd, to: probe, text: "process id and last exit code", kind: return}
  - {from: probe, to: minihost CLI, text: "HostStatus with a state per job", kind: return}
  - {from: minihost CLI, to: Mini Host.app, text: "JSON, schema_version 1", kind: return}
  - {from: Mini Host.app, to: minihost CLI, text: "by their pace: the other reads too", kind: call}
  - {from: minihost CLI, to: Mini Host.app, text: "the answers, read side by side", kind: return}
```

What feeds each part of `status --json`:

| Field | Read from |
|---|---|
| `metrics` | `/usr/sbin/sysctl` (load and swap) |
| `checks` | `~/.local/state/noa/jobs-check.sh`, one `PASS` or `FAIL` line each. With `--kept` a clean result stays up to 5 minutes, a failure never. It ends at once when a job was loaded, went away or ended in another way, and when an always-on job got another process |
| `groups[].rows[]` | `job-systems list` for the groups, `launchctl list` for user jobs, the numbers of `launchctl print` for user and root jobs, `runs.json` for the reads before, `mini-jobs --json` for stages |
| `rows[].state` | Worked out from the run counter, the process id and the last exit code, see `sm-run-state` |
| `pending_scripts` | The `minihost-root/` folder |
| `read_at` | The time of each slow part. With `--kept` it can be up to 15 minutes before `checked_at` |
| `internet_up` | A public address from a web page, else from `tailscale netcheck`, else a delay from that or from a ping to `1.1.1.1`. Kept for 5 minutes, and never when it is away |
| `disks[].used_pct` | One `df` for all disks, never kept |

### Plan and apply

The lock comes first, then the plan is built again, then preflight. A refused apply changes nothing and writes no journal. The figure still draws the lock after preflight, it has to be drawn again. Exit codes: `0` done, `3` refused, `4` failed and undone, `5` needs Noa.

```uml
id: seq-plan-apply
type: sequence
title: Plan and apply
level: L3
source: "internal/executor/apply.go, internal/tx"
participants:
  - {name: Noa or the app, tone: blue}
  - {name: minihost CLI, tone: green}
  - {name: planner}
  - {name: executor, tone: amber}
  - {name: Local state, tone: violet}
  - {name: estate-root, tone: amber}
messages:
  - {from: Noa or the app, to: minihost CLI, text: "apply --dry-run", kind: call}
  - {from: minihost CLI, to: Noa or the app, text: "plan id and steps", kind: return}
  - {from: Noa or the app, to: minihost CLI, text: "confirm: apply --apply", kind: call}
  - {from: minihost CLI, to: executor, text: "Apply", kind: call}
  - {from: executor, to: Local state, text: "is a lock or open journal there?", kind: call}
  - {from: executor, to: planner, text: "build the plan again", kind: call}
  - {from: planner, to: executor, text: "steps", kind: return}
  - {from: executor, to: estate-root, text: "verify (preflight)", kind: call}
  - {from: estate-root, to: executor, text: "ok, or refused (exit 3)", kind: return}
  - {from: executor, to: Local state, text: "take apply.lock, write the journal", kind: call}
  - {from: executor, to: Local state, text: "each step: back up, record", kind: call}
  - {from: executor, to: estate-root, text: "each root step: one verb", kind: call}
  - {from: executor, to: executor, text: "check the jobs, undo all on failure", kind: call}
  - {from: executor, to: Local state, text: "committed, release the lock", kind: call}
  - {from: executor, to: Noa or the app, text: "committed (0) or rolled_back (4)", kind: return}
```

### Rollback

`minihost rollback` undoes a killed or half-done change. A Caddy step that finished, and any sudoers step, stop with exit `5`.

```uml
id: seq-rollback
type: sequence
title: Rollback
level: L3
source: "internal/executor/rollback.go, internal/tx"
participants:
  - {name: Noa or the app, tone: blue}
  - {name: minihost CLI, tone: green}
  - {name: Local state, tone: violet}
  - {name: launchd and brew, tone: gray}
  - {name: estate-root, tone: amber}
messages:
  - {from: Noa or the app, to: minihost CLI, text: "rollback --latest --dry-run", kind: call}
  - {from: minihost CLI, to: Local state, text: "read the latest journal", kind: call}
  - {from: minihost CLI, to: Noa or the app, text: "steps to undo, or a human gate (5)", kind: return}
  - {from: Noa or the app, to: minihost CLI, text: "confirm: rollback --latest --apply", kind: call}
  - {from: minihost CLI, to: Local state, text: "take the lock, mark rolling_back", kind: call}
  - {from: minihost CLI, to: Local state, text: "last step first: restore user files", kind: call}
  - {from: minihost CLI, to: launchd and brew, text: "reload the old job, uninstall the new package", kind: call}
  - {from: minihost CLI, to: estate-root, text: "rollback <slot>, uses the .prev copy", kind: call}
  - {from: minihost CLI, to: Local state, text: "rolled_back, or partial_failed (4)", kind: call}
  - {from: minihost CLI, to: Noa or the app, text: "what was undone", kind: return}
```

### Restore

Restore walks eight phases in a fixed order. Secrets come before daemons. Progress lives in `restore-state.json`, so the same command picks up where it stopped. Restore steps only go forward: `rollback` does not undo them.

```uml
id: seq-restore
type: sequence
title: Restore a Mac
level: L3
source: "internal/restore/restore.go, steps.go"
participants:
  - {name: Noa, tone: blue}
  - {name: minihost CLI, tone: green}
  - {name: Local state, tone: violet}
  - {name: macOS and brew, tone: gray}
  - {name: estate-root, tone: amber}
messages:
  - {from: Noa, to: minihost CLI, text: "restore --apply", kind: call}
  - {from: minihost CLI, to: Local state, text: "read restore-state.json", kind: call}
  - {from: minihost CLI, to: macOS and brew, text: "finished phases: security checks again", kind: call}
  - {from: minihost CLI, to: macOS and brew, text: "each phase: check, fix, check again", kind: call}
  - {from: minihost CLI, to: Local state, text: "journal each fix, save the phase", kind: call}
  - {from: minihost CLI, to: Noa, text: "gate: one command to run (exit 5)", kind: return}
  - {from: Noa, to: minihost CLI, text: "runs it, then restore --apply again", kind: call}
  - {from: minihost CLI, to: macOS and brew, text: "secrets: 1Password Connect answers 200", kind: call}
  - {from: minihost CLI, to: estate-root, text: "daemons: restic-stable, caddy-wall", kind: call}
  - {from: minihost CLI, to: macOS and brew, text: "verify: doctor, one file back from restic", kind: call}
  - {from: minihost CLI, to: Noa, text: "converged (0), or refused (3)", kind: return}
```

```uml
id: flow-restore-gates
type: component
title: Restore phases and human gates
level: L3
source: "internal/restore/steps.go"
caption: "A flowchart. Amber boxes can stop with exit 5 and one command for Noa. The code of a gate stands in the answer of `minihost restore`."
nodes:
  - {id: sys, name: 1 system, note: "HG-01 FileVault, HG-02 settings", at: [0, 0], tone: amber}
  - {id: usr, name: 2 users, note: "HG-03 runner, sshd keys-only", at: [1, 0], tone: amber}
  - {id: net, name: 3 network, note: "HG-04 tailscaled, HG-05 app", at: [2, 0], tone: amber}
  - {id: dsk, name: 4 disks, note: "HG-07 plug in and unlock", at: [3, 0], tone: amber}
  - {id: sec, name: 5 secrets, note: "HG-08 1Password files", at: [3, 1], tone: amber}
  - {id: pkg, name: 6 packages, note: "brew bundle, chezmoi", at: [2, 1], tone: green}
  - {id: dmn, name: 7 daemons, note: "HG-09 to HG-11 root wall", at: [1, 1], tone: amber}
  - {id: ver, name: 8 verify, note: "doctor and a test restore", at: [0, 1], tone: green}
  - {id: done, name: converged, note: "secrets ready, doctor ok", at: [0, 2], tone: blue}
  - {id: gate, name: awaiting_human, note: "Noa runs one command, then again", at: [2, 2], tone: violet}
  - {id: deg, name: degraded, note: "a phase failed (exit 4)", at: [3, 2], tone: rose}
edges:
  - {from: sys, to: usr}
  - {from: usr, to: net}
  - {from: net, to: dsk}
  - {from: dsk, to: sec}
  - {from: sec, to: pkg, label: answers 200}
  - {from: pkg, to: dmn}
  - {from: dmn, to: ver}
  - {from: ver, to: done}
  - {from: dmn, to: gate, label: gate, dashed: true}
  - {from: sec, to: deg, label: fails, dashed: true}
```

### Add and remove a device

`device add` checks the isolation rule and the `op://` key before it touches anything. `device remove` takes back the SSH key first and the Tailscale node second: after that point nothing can be undone by file restore, so a later failure becomes a human gate.

```uml
id: seq-device-add
type: sequence
title: Add a Mac
level: L3
source: "internal/device/add.go"
participants:
  - {name: Noa, tone: blue}
  - {name: minihost CLI, tone: green}
  - {name: minihost.toml, tone: violet}
  - {name: Tailscale, tone: gray}
  - {name: New Mac, tone: gray}
  - {name: Runnerpool, tone: gray}
messages:
  - {from: Noa, to: minihost CLI, text: "device add <id> --apply", kind: call}
  - {from: minihost CLI, to: minihost CLI, text: "isolation rule, op:// key, lock", kind: call}
  - {from: minihost CLI, to: minihost.toml, text: "back up, write state = joining", kind: call}
  - {from: minihost CLI, to: Tailscale, text: "is the node online?", kind: call}
  - {from: Tailscale, to: minihost CLI, text: "address, or not yet (exit 5)", kind: return}
  - {from: minihost CLI, to: New Mac, text: "write SSH config, test the login", kind: call}
  - {from: New Mac, to: minihost CLI, text: "ok, or needs a key (exit 5)", kind: return}
  - {from: minihost CLI, to: Runnerpool, text: "only with --runnerpool-join: node add", kind: call}
  - {from: minihost CLI, to: minihost.toml, text: "write state = joined", kind: call}
  - {from: minihost CLI, to: Noa, text: "joined (0), or undone (4)", kind: return}
```

```uml
id: seq-device-remove
type: sequence
title: Remove a Mac
level: L3
source: "internal/device/remove.go"
participants:
  - {name: Noa, tone: blue}
  - {name: minihost CLI, tone: green}
  - {name: minihost.toml, tone: violet}
  - {name: Runnerpool, tone: gray}
  - {name: Old Mac, tone: gray}
  - {name: Tailscale, tone: gray}
messages:
  - {from: Noa, to: minihost CLI, text: "device remove <id> --apply", kind: call}
  - {from: minihost CLI, to: minihost.toml, text: "back up, write state = draining", kind: call}
  - {from: minihost CLI, to: Runnerpool, text: "node drain", kind: call}
  - {from: Runnerpool, to: minihost CLI, text: "drained, or busy (exit 3)", kind: return}
  - {from: minihost CLI, to: Old Mac, text: "take back the SSH key", kind: call}
  - {from: minihost CLI, to: Tailscale, text: "delete the node", kind: call}
  - {from: Tailscale, to: minihost CLI, text: "gone, or a client tailnet (exit 5)", kind: return}
  - {from: minihost CLI, to: Runnerpool, text: "node rm", kind: call}
  - {from: minihost CLI, to: minihost.toml, text: "state = removed, archived_at", kind: call}
  - {from: minihost CLI, to: Noa, text: "removed (0)", kind: return}
```

### Run a job and hand it to an agent

Run works for the user's own LaunchAgents only. A stage runs through its parent job.

```uml
id: seq-run-job
type: sequence
title: Run a job again
level: L3
source: "Sources/MiniHostApp/HostStore.swift, Sources/MiniHostCore/HostActions.swift, SheetPresentations.swift"
caption: Every Run opens the same confirm sheet.
participants:
  - {name: Noa, tone: blue}
  - {name: JobsView, tone: green}
  - {name: HostStore, tone: green}
  - {name: HostActions, tone: green}
  - {name: launchd, tone: gray}
messages:
  - {from: Noa, to: JobsView, text: "Run, or Run parent on a stage", kind: call}
  - {from: JobsView, to: Noa, text: "confirm sheet, names the job", kind: return}
  - {from: Noa, to: HostStore, text: "Run Job", kind: call}
  - {from: HostStore, to: HostActions, text: "kickstartUserJob", kind: call}
  - {from: HostActions, to: HostActions, text: "refuse root jobs and stages", kind: call}
  - {from: HostActions, to: launchd, text: "kickstart -k gui/501/<label>", kind: call}
  - {from: launchd, to: HostStore, text: "started, or an error", kind: return}
  - {from: HostStore, to: JobsView, text: "notice, then a status refresh", kind: return}
```

Nothing is written before the Send click. The automation gets no argument, so it reads every packet in the folder.

```uml
id: seq-hand-to-agent
type: sequence
title: Hand to agent
level: L3
source: "Sources/MiniHostApp/HostStore.swift, Sources/MiniHostCore/AgentHandoff.swift, the Orca automation of bot watch"
caption: "Try again uses the same file. After a time out nothing is sent twice. Started means only that a run began. Bot watch looks for the cause and tells the owner bot. It does not repair the job, and nothing comes back to the app: only a new run of the job ends an entry."
participants:
  - {name: Noa, tone: blue}
  - {name: JobsView, tone: green}
  - {name: HostStore, tone: green}
  - {name: issues.json, tone: violet}
  - {name: handoff folder, tone: violet}
  - {name: Orca CLI, tone: gray}
  - {name: "bot:watch", tone: violet}
messages:
  - {from: Noa, to: JobsView, text: "Let an Agent Fix It on a failed job", kind: call}
  - {from: JobsView, to: HostStore, text: "packet: job facts and the path of the log", kind: call}
  - {from: HostStore, to: Noa, text: "the card asks, and shows the exact JSON", kind: return}
  - {from: Noa, to: HostStore, text: "Send", kind: call}
  - {from: HostStore, to: issues.json, text: "the entry, state sending", kind: call}
  - {from: HostStore, to: handoff folder, text: "write <time>-<id>.json, mode 0600", kind: call}
  - {from: HostStore, to: Orca CLI, text: "automations run <fixed id>, once", kind: call}
  - {from: Orca CLI, to: HostStore, text: "started, or an error (30 s)", kind: return}
  - {from: HostStore, to: Noa, text: "Sent, Not sent and Try again, or Not sure", kind: return}
  - {from: Orca CLI, to: "bot:watch", text: "a new run", kind: async}
  - {from: "bot:watch", to: handoff folder, text: "read every packet, move each to taken/ when it has an item in Orca", kind: call}
```

### More than one machine

In the app and in `minihost fleet status`: [FLEET-DESIGN.md](design/FLEET-DESIGN.md) has the reasons, the time limits and the rights.

```uml
id: erd-fleet
type: erd
title: "Node, job, system and rights, not in the app yet"
level: L3
source: "docs/design/FLEET-DESIGN.md"
caption: "A job belongs to one node and one system. The same label on two nodes is two rows, because the node is part of the key."
tables:
  - {name: device, at: [0, 0], cols: [[id, PK], [state], [primary_host], [fleet_access, "NULL"], [fleet_key_ref, "NULL"]]}
  - {name: isolation_rule, at: [0, 1], cols: [[from], [to, PK], [also_named], [name], [reason]]}
  - {name: node, at: [1, 0], cols: [[id, PK], [name], [access, FK], [state], [source], [read_at], [as_of], [reason, "NULL"], [cli_version, "NULL"]]}
  - {name: right, at: [1, 1], cols: [[access, PK], [action, PK], [allowed]]}
  - {name: fleet_job, at: [2, 0], cols: [[key, PK], [node, FK], [system, FK], [label], [state], [last_exit_code, "NULL"]]}
  - {name: node_file, at: [2, 1], cols: [[node, PK], [state], [reason, "NULL"], [read_at], [as_of, "NULL"], [answer, "NULL"]]}
  - {name: system, at: [3, 0], cols: [[id, PK], [title], [kind]]}
rels:
  - {from: device, to: node, cardinality: "1:0..1"}
  - {from: isolation_rule, to: node, cardinality: "1:1"}
  - {from: node, to: right, cardinality: "1:N"}
  - {from: node, to: fleet_job, cardinality: "1:0..N"}
  - {from: system, to: fleet_job, cardinality: "1:N"}
  - {from: node, to: node_file, cardinality: "1:0..1"}
```

```uml
id: seq-fleet-read
type: sequence
title: "How the nodes are read, not in the app yet"
level: L3
source: "docs/design/FLEET-DESIGN.md"
caption: "The reads run side by side, each with its own clock. Here the Air sleeps, and the rows of the Mini do not wait for it."
participants:
  - {name: Mini Host.app, tone: green}
  - {name: minihost CLI, tone: green}
  - {name: Node files, tone: violet}
  - {name: Air, tone: gray}
  - {name: Runnerpool Hub, tone: gray}
  - {name: Watchkeeper, tone: gray}
messages:
  - {from: Mini Host.app, to: minihost CLI, text: "fleet status, with the last status answer", kind: call}
  - {from: minihost CLI, to: Node files, text: "load state, reason and rows", kind: call}
  - {from: minihost CLI, to: Air, text: "SSH, one fixed command, 8 s at most", kind: call}
  - {from: minihost CLI, to: Runnerpool Hub, text: "nodes, with a viewer token, 5 s at most", kind: call}
  - {from: minihost CLI, to: Watchkeeper, text: "when was the work gateway last heard, 5 s at most", kind: call}
  - {from: Runnerpool Hub, to: minihost CLI, text: "build-mini is ready", kind: return}
  - {from: Watchkeeper, to: minihost CLI, text: "14 seconds ago", kind: return}
  - {from: Air, to: minihost CLI, text: "no answer after 3 s", kind: return}
  - {from: minihost CLI, to: Runnerpool Hub, text: "did you hear the Air since then?", kind: call}
  - {from: Runnerpool Hub, to: minihost CLI, text: "no new contact in 12 s: asleep", kind: return}
  - {from: minihost CLI, to: Node files, text: "save state, reason and rows", kind: call}
  - {from: minihost CLI, to: Mini Host.app, text: "4 nodes, the Air is asleep, its rows from 06:20", kind: return}
```

## L3: Build, release and run

### The path of a change

CI runs on self-hosted runners: Go on Linux, and the build and tests of the app on a Mac (`.github/workflows/test.yml`). The other checks run by hand, and the output goes into the proof file of the PR.

```uml
id: flow-change
type: component
title: The path of a change, as it is today
level: L3
source: "app/scripts/build.sh, scripts/install.sh, .githooks/pre-push"
caption: "Solid boxes exist today. The grey row is planned: a brew tap and a signed download have no formula and no workflow yet."
nodes:
  - {id: cv, name: 1 Canvas, note: "draw the board first", at: [0, 0], tone: violet}
  - {id: br, name: 2 Branch, note: "own worktree, from main", at: [1, 0], tone: blue}
  - {id: ck, name: 3 Checks, note: "Go, Swift, simulator, app test", at: [2, 0], tone: blue}
  - {id: rv, name: 4 Review, note: "another model family, exact head", at: [3, 0], tone: amber}
  - {id: mg, name: 5 Merge, note: "squash to main", at: [3, 1], tone: green}
  - {id: bd, name: 6 Build and sign, note: "build.sh, Developer ID", at: [2, 1], tone: green}
  - {id: ins, name: 7 Install, note: "install.sh, backup first", at: [1, 1], tone: amber}
  - {id: rl, name: 8 Relaunch, note: "by hand", at: [0, 1], tone: blue}
  - {id: ci, name: Self-hosted CI, note: planned, kind: ext, at: [1, 2], tone: gray}
  - {id: tap, name: Brew tap and release, note: planned, kind: ext, at: [2, 2], tone: gray}
edges:
  - {from: cv, to: br}
  - {from: br, to: ck}
  - {from: ck, to: rv}
  - {from: rv, to: mg}
  - {from: mg, to: bd}
  - {from: bd, to: ins}
  - {from: ins, to: rl}
```

<!-- table: checks | source: app/scripts/test-mini-host-app.sh, sim, .githooks -->
| Check | Command | What it stops |
|---|---|---|
| Go tests | `go vet` and `go test ./...` in the repo root | A broken guard, a changed JSON field |
| Swift tests | `swift test` in `app` | An answer the app cannot decode, a button that skips its sheet |
| Simulator | `python3 sim/run.py --self-test` | A machine with an unhandled event, a doc that differs from the model |
| Trace | `python3 sim/trace.py --check` | A drawing that differs from its table, a class field that is not in the code |
| Flow map | `python3 sim/flow_map.py --check` | A state with no board and no reason, a move with no test, a journey that jumps |
| App test | `app/scripts/test-mini-host-app.sh` | A bad bundle, an install without a way back, a screen change without a board |
| Boards | `model-boards --check` and `sync --check` | A board that differs from the model or the tokens |
| Git hooks | `commit-msg`, `pre-push` | An agent name as the author |
| Proof file | `docs/verification/<slug>.md` | A claim with no output, or no test that was seen to fail |

### Install and roll back the app

`install.sh` is a dry run without `--apply`. The signed starter inside the bundle stays the same, byte for byte, because root jobs start through it.

```uml
id: flow-install
type: component
title: Install, check, and go back
level: L3
source: "app/scripts/install.sh"
caption: "The two jobs stand in install.sh. Both start through the app bundle."
nodes:
  - {id: src, name: Check the new app, note: "signature, team, starter, ids", at: [0, 0], tone: blue}
  - {id: j1, name: Two jobs run?, note: before the swap, at: [1, 0], tone: amber}
  - {id: bk, name: Move the old app away, note: "rollback/Mini Host.app.prev-*", kind: store, at: [2, 0], tone: violet}
  - {id: sw, name: Move the new app in, note: "/Applications", at: [3, 0], tone: green}
  - {id: j2, name: Check again, note: "register, signature, two jobs", at: [3, 1], tone: amber}
  - {id: ok, name: Installed, note: "the backup stays", at: [2, 1], tone: green}
  - {id: rb, name: Put the old app back, note: "the new one is kept as failed-*", at: [3, 2], tone: rose}
  - {id: stop, name: Refused, note: "nothing changed", at: [1, 1], tone: gray}
edges:
  - {from: src, to: j1}
  - {from: j1, to: bk, label: "yes"}
  - {from: j1, to: stop, label: "no"}
  - {from: bk, to: sw}
  - {from: sw, to: j2}
  - {from: j2, to: ok, label: good}
  - {from: j2, to: rb, label: bad}
```

A fault found later has no script: quit the app, move the newest `Mini Host.app.prev-*` from `~/.local/state/noa/rollback/` back to `/Applications`, and open it.

### What starts at boot

launchd starts the jobs of the system before anybody logs in, and the jobs of a user after the login. No launchd job starts Mini Host.app: the person opens it, or allows it at login in Settings. When FileVault is on, a Mac waits for a person before any job of a user starts.

### Time

What Mini Host runs again and again, shortest first. The jobs of the Mac itself have their own times.

<!-- table: time | source: HostStore.swift, internal/probe/kept.go -->
| Every | What | Where |
|---|---|---|
| 60 seconds | The app reads `status --kept`, so a slow part is read every 5 to 15 minutes, or at once when a job, a disk or an address changed | `HostPollLoop`, `internal/probe/kept.go` |
| 5 minutes | The app reads `device list` and `fleet status`. With a window open `topology` and `apply --dry-run` too, and `doctor` on Maintenance and Needs You | `HostPace` |
| 1 hour | The app reads `topology` and `apply --dry-run` with no window open, and every 5 minutes while one of them holds a fault. The second one at once when the settings file or the folder of the root steps changed | `HostPace` |
| Never on its own | apply, rollback, upgrade, restore, device, speed test | Noa, or a click in the app |

<!-- table: limits | source: MinihostCLIClient.swift, HostActions.swift, AgentHandoff.swift, cmd/minihost/main.go -->
| Time limit | Value |
|---|---|
| The app waits for `status`, `plan`, `device list` and a dry run | 30 seconds |
| The app waits for `doctor` | 45 seconds |
| The app waits for `topology`, or with a speed test | 60 seconds, or 120 |
| The app waits for a real apply or rollback | 90 seconds |
| Run a job, open a script | 15 seconds |
| Let an Agent Fix It starts the automation | 30 seconds |
| A CLI command by hand | 30 seconds, `--timeout` changes it. `doctor`: 30 seconds for each probe, 2 minutes in all |

### Failure modes

<!-- table: failures | source: STATE-MACHINES.md, HostStore.swift, MinihostCLIClient.swift, internal/executor, internal/tx/lock.go -->
| What breaks | What Noa sees | What to do |
|---|---|---|
| The CLI is missing or crashes | A raw error in the header. Before the first read, Overview still says healthy | Install the app again |
| One answer has a missing field | The old numbers stay, with an error in the header for `status` only | Install the app again, so app and CLI match |
| The router does not answer | Network, mesh: Blind | Nothing. Internet and jobs are not affected |
| A tailnet node is down | Overview: Check. Apply is refused with `tailnet_down` | Start Tailscale on that machine, then `minihost doctor` |
| The fast disk is gone or on USB | Apply is refused with `disk_missing` or `disk_usb_fallback` | Plug it in the rear Thunderbolt port |
| A job fails | Failed, first in Overview, Jobs and the menu | Read the log, then Run or Let an Agent Fix It |
| The Mac restarts after a job failed | Healthy. launchd forgot the failure, and `launchctl list` says exit 0 | Look into the log. Not fixed yet, see [FLOW-MAP.md](design/FLOW-MAP.md#gaps-in-order-of-harm) |
| An always-on job stops and starts again and again | Running, restarted after exit 1. It never counts as failed | The same |
| A step of an apply fails | Apply finished: rolled_back | Nothing is half done. Read the error, try again |
| The undo fails too | Apply finished: partial_failed. The next apply is refused | `minihost rollback <plan_id> --apply` |
| The Mac dies in the middle of a change | The next sheet says `unfinished_tx_exists` | Run the printed rollback command (for `none` steps it reports nothing was undone) |
| Another run holds the lock | Every change is refused with `apply_lock_held` | Wait for the live run to finish; never remove `apply.lock` by hand (the kernel frees flock if the process dies) |
| A real apply takes over 90 seconds | An error in the header. The journal stays open | Rollback Latest, then apply in Terminal with a longer `--timeout` |
| Restore stops with exit 5 | One command in Terminal | Run it, then `minihost restore --apply` again |
| Let an Agent Fix It cannot reach Orca | Not sent and the reason, Try again | Try again uses the same file. Cancel deletes it |
| Let an Agent Fix It gets no answer in 30 seconds | Not sure it was sent, Close | Look at bot watch. The file is kept, so do not send it twice |

## L3: Verification

### The forward check

A design change is checked before any code: first the model, then the simulator. Code comes last and must match what already passed.

```uml
id: flow-forward
type: component
title: How a design change is checked before any code
level: L3
source: "sim/run.py, sim/trace.py, sim/doc_check.py, docs/specs/TEST-CASES.md"
caption: "Steps 1 to 3 need no code. A stop at any step sends you back to step 1, not on to the code."
nodes:
  - {id: md, name: 1 Model, note: "tables in STATE-MACHINES.md", kind: store, at: [0, 0], tone: violet}
  - {id: sm, name: 2 Simulator, note: "every state and event", at: [1, 0], tone: blue}
  - {id: tc, name: 3 Test cases, note: "TEST-CASES.md, broken guards", at: [2, 0], tone: blue}
  - {id: gp, name: Matrix, note: "a move with no test is a gap", kind: store, at: [3, 0], tone: amber}
  - {id: cd, name: 4 Code, note: "Go and Swift, tests first", at: [3, 1], tone: green}
  - {id: rt, name: 5 Tests name the move, note: "a covers: L1 line", at: [2, 1], tone: green}
  - {id: lv, name: 6 Live check, note: "dry run, VM drill, then the Mac", at: [1, 1], tone: green}
  - {id: bk, name: Back to the model, note: "an impossible pair, a missed guard", at: [0, 1], tone: rose}
edges:
  - {from: md, to: sm}
  - {from: sm, to: tc}
  - {from: tc, to: gp}
  - {from: gp, to: cd}
  - {from: cd, to: rt}
  - {from: rt, to: lv}
  - {from: lv, to: bk, label: differs, dashed: true}
  - {from: bk, to: md}
```

<!-- table: forward | source: sim/run.py, sim/trace.py -->
| Step | What it answers | Command | Stops when |
|---|---|---|---|
| 1 Model | Is every state, event and guard written down? | edit `STATE-MACHINES.md` and `sim/machines.py` | The doc and the simulator differ |
| 2 Simulator | Can something happen that nobody thought of? | `python3 sim/run.py` | A state meets an event with no row |
| 3 Test cases | Does each rule hold, and does a broken guard get caught? | `run.py --self-test` | A broken guard passes |
| Matrix | Which moves has nothing tested? | `python3 sim/trace.py` | It does not stop. A gap is shown, not hidden |
| Flow map | Can a person see every state, and get out of it? | `python3 sim/flow_map.py` | A new state with no board, or a new move with no test |
| 4 Code and 5 tests | Does the code do what the model says? | `go test ./...`, `swift test` | A test with a `covers:` line fails |
| 6 Live check | Does the Mac agree? | `apply --dry-run`, `restore --vm-target` | The plan shows a step nobody expected |

The matrix itself is in [TEST-MATRIX.md](specs/TEST-MATRIX.md), written by `sim/trace.py`. The boards, the journeys and the list of gaps are in [FLOW-MAP.md](design/FLOW-MAP.md), written by `sim/flow_map.py`.

## L4: State machines

State-changing rows verified against [STATE-MACHINES.md](design/STATE-MACHINES.md) and `sim/machines.py` by `sim/doc_check.py`. A machine can span several sheets (`sm-host`, `sm-host-restore`), and one arrow can carry two events; the check adds them up. The first six drawings below are the exception: they are read from the code, `sim/trace.py` compares each with its table, and the simulator does not run them.

What the code does today, where it is narrower than the tables:

- `sm-host`: only `restore` and `upgrade` write a host state. `minihost rollback` does not touch `restore-state.json`, so the restore `rollback_ok` rows are design, not code.
- `sm-apply`: `minihost rollback` on a `partial_failed` journal passes through `rolling_back` before `rolled_back`.
- `sm-job`: `apply` enforces the guards. No file stores a job state; the app shows `sm-run-state`.

What a user sees for one job:

```uml
id: sm-run-state
type: state
title: Job run state (what the app shows)
level: L4
caption: Worked out again on every status read. A live process wins over an old exit code, and a crash loop wins over both.
states:
  - {name: waiting, initial: true, at: [0, 1], tone: gray}
  - {name: scheduled, at: [1, 1], tone: gray}
  - {name: running, at: [2, 1], tone: blue}
  - {name: ok, at: [3, 0], tone: green}
  - {name: failed, at: [3, 2], tone: rose}
transitions:
  - {from: waiting, to: scheduled, event: loaded, guard: never ran}
  - {from: scheduled, to: running, event: has_process}
  - {from: running, to: ok, event: exit_zero, via: [[2, 0]]}
  - {from: ok, to: running, event: has_process, via: [[3, 1]]}
  - {from: running, to: failed, event: exit_not_zero / loops, via: [[2, 2]]}
  - {from: failed, to: running, event: has_process / loop_over, via: [[3.5, 2], [3.5, 1]]}
  - {from: ok, to: waiting, event: unloaded, via: [[3, -0.5], [0, -0.5]]}
  - {from: failed, to: waiting, event: unloaded, via: [[3, 2.5], [0, 2.5]]}
```

What a Mac restart does to it. launchd forgets every result, `last_result` keeps it, and a stopped job can also go away before it ever ran:

```uml
id: sm-run-state-restart
type: state
title: "Job run state after a Mac restart"
level: L4
caption: "launchd forgets the last result. last_result keeps it, marked as from before the restart."
states:
  - {name: waiting, initial: true, at: [2, 1], tone: gray}
  - {name: scheduled, at: [1, 1], tone: gray}
  - {name: failed, at: [0, 0], tone: rose}
  - {name: ok, at: [0, 1], tone: green}
  - {name: running, at: [0, 2], tone: blue}
transitions:
  - {from: failed, to: scheduled, event: mac_restart}
  - {from: ok, to: scheduled, event: mac_restart}
  - {from: running, to: scheduled, event: mac_restart}
  - {from: scheduled, to: waiting, event: unloaded}
  - {from: running, to: waiting, event: unloaded, via: [[0, 2.5], [2, 2.5]]}
```

Who may change the Mac right now:

```uml
id: sm-lock
type: state
title: Apply lock
level: L4
caption: "One flock-locked file, kept on disk. Kernel releases on death; refusals keep the state."
states:
  - {name: free, initial: true, at: [0, 0], tone: green}
  - {name: held, at: [1, 0], tone: blue}
transitions:
  - {from: free, to: held, event: acquire}
  - {from: held, to: free, event: release / owner_dies}
```

One phase of a restore:

```uml
id: sm-restore-phase
type: state
title: Restore phase
level: L4
caption: "Eight phases, one after the other. gated is exit 5, failed is exit 4."
states:
  - {name: pending, initial: true, at: [0, 0]}
  - {name: checking, at: [2, 0], tone: blue}
  - {name: done, at: [4, 0], tone: green}
  - {name: gated, at: [0, 1], tone: amber}
  - {name: acting, at: [2, 1], tone: violet}
  - {name: failed, at: [4, 1], tone: rose}
transitions:
  - {from: pending, to: checking, event: phase_start}
  - {from: checking, to: done, event: check_ok, guard: last step}
  - {from: checking, to: acting, event: check_fail, guard: action}
  - {from: acting, to: checking, event: action_ok}
  - {from: checking, to: gated, event: check_fail, guard: gate}
  - {from: gated, to: checking, event: run_again}
  - {from: checking, to: failed, event: check_fail}
  - {from: failed, to: checking, event: run_again}
  - {from: acting, to: failed, event: action_fail}
  - {from: done, to: gated, event: run_again, guard: security undone}
  - {from: done, to: failed, event: run_again, guard: check broke}
```

What the app knows, and how old it is:

```uml
id: sm-refresh
type: state
title: App refresh and stale data
level: L4
caption: "A tick comes every 60 seconds. A failed read never clears the screen."
states:
  - {name: empty, initial: true, at: [0, 0], tone: gray}
  - {name: loading, at: [0, 1], tone: blue}
  - {name: fresh, at: [1, 1], tone: green}
  - {name: refreshing, at: [2, 1], tone: blue}
  - {name: stale, at: [2, 0], tone: amber}
transitions:
  - {from: empty, to: loading, event: read_start}
  - {from: loading, to: empty, event: read_fail}
  - {from: loading, to: fresh, event: read_ok}
  - {from: fresh, to: refreshing, event: read_start}
  - {from: refreshing, to: fresh, event: read_ok}
  - {from: refreshing, to: stale, event: read_fail}
  - {from: stale, to: refreshing, event: read_start}
```

Nothing changes on the Mac without this sheet:

```uml
id: sm-sheet
type: state
title: Confirm sheet
level: L4
caption: "The Apply and the Rollback sheet. Only a run that worked closes it by itself."
states:
  - {name: closed, initial: true, at: [0, 1], tone: gray}
  - {name: blocked, at: [1, 0], tone: rose}
  - {name: reading, at: [1, 1], tone: blue}
  - {name: failed, at: [3, 1], tone: rose}
  - {name: ready, at: [1, 2], tone: green}
  - {name: running, at: [2, 2], tone: violet}
transitions:
  - {from: closed, to: reading, event: open, guard: no preview yet}
  - {from: reading, to: closed, event: cancel}
  - {from: reading, to: blocked, event: preview_ok / preview_fail, guard: cannot run}
  - {from: reading, to: ready, event: preview_ok, guard: can run}
  - {from: closed, to: ready, event: open, guard: preview there}
  - {from: ready, to: closed, event: cancel}
  - {from: ready, to: running, event: confirm}
  - {from: running, to: reading, event: refused, via: [[2, 1]]}
  - {from: running, to: failed, event: run_failed / no_answer, via: [[3, 2]]}
  - {from: running, to: closed, event: run_ok, via: [[2, 2.5], [0, 2.5]]}
  - {from: failed, to: reading, event: try_again}
  - {from: failed, to: closed, event: cancel, via: [[3, -0.5], [0, -0.5]]}
  - {from: blocked, to: closed, event: cancel}
```

A failed job on its way to bot watch. A sent packet goes back to `none` in the code on main, so the next three drawings are design:

```uml
id: sm-handoff
type: state
title: "Hand to agent: sending"
level: L4
caption: "Nothing is written before Send. The automation starts once per packet. A send that fails still ends in with_agent when bot watch took the packet already."
states:
  - {name: none, initial: true, at: [0, 1], tone: gray}
  - {name: asking, at: [1, 1], tone: blue}
  - {name: sending, at: [2, 1], tone: violet}
  - {name: not_sent, at: [3, 1], tone: rose}
  - {name: with_agent, at: [2, 2], tone: blue}
  - {name: not_sure, at: [3, 2], tone: amber}
transitions:
  - {from: none, to: asking, event: request}
  - {from: asking, to: none, event: cancel / dismiss / run_ok / job_gone, via: [[1, 0.5], [0, 0.5]]}
  - {from: asking, to: sending, event: confirm}
  - {from: sending, to: not_sent, event: write_fail / send_fail}
  - {from: not_sent, to: sending, event: confirm}
  - {from: sending, to: with_agent, event: send_ok / write_fail / send_fail / send_timeout}
  - {from: sending, to: not_sure, event: send_timeout, via: [[2.5, 1], [2.5, 2]]}
  - {from: not_sent, to: none, event: cancel / dismiss / run_ok / job_gone, via: [[3, 0], [0, 0]]}
  - {from: not_sent, to: with_agent, event: packet_taken, via: [[3, 1.5], [2, 1.5]]}
  - {from: not_sure, to: with_agent, event: packet_taken}
  - {from: not_sure, to: none, event: dismiss / job_gone, via: [[3, 2.5], [0, 2.5]]}
```

What becomes of it. Only a new run of the job, or time, moves it:

```uml
id: sm-handoff-after
type: state
title: "Hand to agent: after Send"
level: L4
caption: "time_up is four hours, or 15 minutes when a failure since Send is noted. A failure in those 15 minutes is only noted. Only with_agent and fixed are not open. A new failure while failed_again keeps the state."
states:
  - {name: with_agent, at: [1, 0], tone: blue}
  - {name: no_news, at: [0, 1], tone: amber}
  - {name: failed_again, at: [2, 1], tone: rose}
  - {name: fixed, at: [1, 2], tone: green}
  - {name: asking, at: [1, 3], tone: blue}
transitions:
  - {from: with_agent, to: no_news, event: time_up, via: [[0, 0]]}
  - {from: with_agent, to: failed_again, event: run_failed / time_up, via: [[2, 0]]}
  - {from: with_agent, to: fixed, event: run_ok}
  - {from: no_news, to: failed_again, event: run_failed}
  - {from: no_news, to: fixed, event: run_ok, via: [[0.5, 1], [0.5, 2]]}
  - {from: failed_again, to: fixed, event: run_ok, via: [[1.5, 1], [1.5, 2]]}
  - {from: fixed, to: failed_again, event: run_failed, via: [[1, 2.5], [2.5, 2.5], [2.5, 1]]}
  - {from: no_news, to: asking, event: request, via: [[0, 3]]}
  - {from: failed_again, to: asking, event: request, via: [[2, 3]]}
```

A second try. Cancel goes back to where it came from, so the first send is never forgotten:

```uml
id: sm-handoff-again
type: state
title: "Hand to agent: the second try"
level: L4
caption: "The card, the failed send and the unsure send of a second packet. Their other moves are the ones of the first."
states:
  - {name: asking, at: [1, 0], tone: blue}
  - {name: not_sent, at: [1, 1], tone: rose}
  - {name: not_sure, at: [1, 2], tone: amber}
  - {name: failed_again, at: [0, 1], tone: rose}
  - {name: no_news, at: [2, 1], tone: amber}
  - {name: fixed, at: [3, 1], tone: green}
transitions:
  - {from: asking, to: failed_again, event: cancel, via: [[0, 0]]}
  - {from: not_sent, to: failed_again, event: cancel}
  - {from: not_sure, to: failed_again, event: cancel / run_failed / time_up, via: [[0, 2]]}
  - {from: asking, to: no_news, event: cancel, via: [[2, 0]]}
  - {from: not_sent, to: no_news, event: cancel}
  - {from: not_sure, to: no_news, event: cancel / time_up, via: [[2, 2]]}
  - {from: asking, to: fixed, event: run_ok, via: [[1, -0.5], [3, -0.5]]}
  - {from: not_sent, to: fixed, event: run_ok, via: [[1, 1.5], [3, 1.5]]}
  - {from: not_sure, to: fixed, event: run_ok, via: [[1, 2.5], [3, 2.5]]}
```

After a restart of the app or the Mac:

```uml
id: sm-handoff-start
type: state
title: "Hand to agent: after a restart, and when an entry goes"
level: L4
caption: "resume reads issues.json once. A send that was cut off comes back as not_sure. After a damaged file a job with a packet comes back as no_news. Close after not sure is no_news too."
states:
  - {name: none, initial: true, at: [1, 1], tone: gray}
  - {name: with_agent, at: [0, 0], tone: blue}
  - {name: no_news, at: [0, 1], tone: amber}
  - {name: failed_again, at: [0, 2], tone: rose}
  - {name: fixed, at: [2, 0], tone: green}
  - {name: not_sent, at: [2, 1], tone: rose}
  - {name: not_sure, at: [2, 2], tone: amber}
transitions:
  - {from: none, to: with_agent, event: resume}
  - {from: with_agent, to: none, event: job_gone}
  - {from: none, to: no_news, event: resume}
  - {from: no_news, to: none, event: job_gone / dismiss}
  - {from: none, to: failed_again, event: resume}
  - {from: failed_again, to: none, event: job_gone / dismiss}
  - {from: none, to: fixed, event: resume}
  - {from: fixed, to: none, event: time_up / job_gone}
  - {from: none, to: not_sent, event: resume}
  - {from: none, to: not_sure, event: resume}
```

The four machines the simulator runs:

```uml
id: sm-host
type: state
title: "Host: day to day"
level: L4
states:
  - {name: fresh, initial: true, at: [0, 1]}
  - {name: bootstrapped, at: [1, 1]}
  - {name: converged, at: [3, 0], tone: green}
  - {name: degraded, at: [2, 1], tone: rose}
  - {name: drifted, at: [3, 2], tone: amber}
transitions:
  - {from: fresh, to: bootstrapped, event: bootstrap_ok, guard: root_verb_allowed}
  - {from: bootstrapped, to: converged, event: plan_clean / apply_ok}
  - {from: bootstrapped, to: drifted, event: drift_detected}
  - {from: bootstrapped, to: degraded, event: apply_partial_fail / health_fail}
  - {from: converged, to: drifted, event: drift_detected}
  - {from: converged, to: degraded, event: health_fail}
  - {from: drifted, to: converged, event: plan_clean}
  - {from: drifted, to: converged, event: apply_ok, via: [[3.5, 2], [3.5, 0]]}
  - {from: drifted, to: degraded, event: apply_partial_fail / health_fail}
  - {from: degraded, to: converged, event: apply_ok / rollback_ok}
```

```uml
id: sm-host-upgrade
type: state
title: "Host: upgrade"
level: L4
states:
  - {name: converged, initial: true, at: [0, 0], tone: green}
  - {name: upgrading, at: [1, 0], tone: blue}
  - {name: degraded, at: [2, 0], tone: rose}
transitions:
  - {from: converged, to: upgrading, event: upgrade_start, guard: snapshot_taken}
  - {from: upgrading, to: converged, event: upgrade_ok / rollback_ok}
  - {from: upgrading, to: degraded, event: upgrade_fail / health_fail}
```

```uml
id: sm-host-restore
type: state
title: "Host: restore"
level: L4
caption: "Every restore_start needs restore_target_ready. restore_ok needs secrets_ready and doctor_ok."
states:
  - {name: fresh, initial: true, at: [0, 0]}
  - {name: converged, at: [2, 0], tone: green}
  - {name: drifted, at: [0, 1], tone: amber}
  - {name: restoring, at: [1, 1], tone: violet}
  - {name: degraded, at: [2, 1], tone: rose}
  - {name: bootstrapped, at: [0, 2]}
  - {name: awaiting_human, at: [1, 2], tone: amber}
transitions:
  - {from: fresh, to: restoring, event: restore_start, via: [[1, 0]]}
  - {from: converged, to: restoring, event: restore_start}
  - {from: drifted, to: restoring, event: restore_start}
  - {from: bootstrapped, to: restoring, event: restore_start}
  - {from: degraded, to: restoring, event: restore_start}
  - {from: restoring, to: converged, event: restore_ok}
  - {from: restoring, to: degraded, event: restore_fail}
  - {from: restoring, to: bootstrapped, event: rollback_ok}
  - {from: restoring, to: awaiting_human, event: human_gate_hit}
  - {from: awaiting_human, to: restoring, event: human_gate_cleared}
  - {from: awaiting_human, to: degraded, event: restore_fail}
  - {from: awaiting_human, to: bootstrapped, event: rollback_ok}
```

```uml
id: sm-job
type: state
title: "Job: start and health"
level: L4
states:
  - {name: absent, initial: true, at: [0, 0]}
  - {name: staged, at: [1, 0]}
  - {name: loaded, at: [2, 0], tone: blue}
  - {name: healthy, at: [3, 0], tone: green}
  - {name: rolling_back, at: [2, 1], tone: violet}
  - {name: failing, at: [3, 1], tone: rose}
transitions:
  - {from: absent, to: staged, event: stage_ok, guard: root_wall_codesign_dedup}
  - {from: staged, to: loaded, event: bootstrap_ok, guard: root_wall_dedup}
  - {from: staged, to: failing, event: bootstrap_fail, via: [[1, 1.5], [3, 1.5]]}
  - {from: loaded, to: healthy, event: probe_ok}
  - {from: loaded, to: rolling_back, event: probe_fail}
  - {from: healthy, to: failing, event: probe_fail}
  - {from: failing, to: healthy, event: probe_ok}
  - {from: failing, to: healthy, event: rollback_ok, via: [[3.5, 1], [3.5, 0]]}
  - {from: rolling_back, to: healthy, event: rollback_ok}
  - {from: rolling_back, to: failing, event: rollback_fail}
```

```uml
id: sm-job-update
type: state
title: "Job: drift and update"
level: L4
states:
  - {name: healthy, initial: true, at: [0, 0], tone: green}
  - {name: loaded, at: [1, 0], tone: blue}
  - {name: drifted, at: [1, 1], tone: amber}
  - {name: failing, at: [2, 1], tone: rose}
transitions:
  - {from: healthy, to: loaded, event: apply_update, guard: plist_changed}
  - {from: healthy, to: drifted, event: config_drift}
  - {from: loaded, to: drifted, event: config_drift}
  - {from: drifted, to: loaded, event: apply_update, guard: guards_ok}
  - {from: drifted, to: failing, event: probe_fail}
  - {from: failing, to: loaded, event: apply_update, guard: guards_ok}
```

```uml
id: sm-job-retire
type: state
title: "Job: retire"
level: L4
caption: "Every retire except from staged needs not_busy. A retired job can be staged again."
states:
  - {name: loaded, at: [0, 0], tone: blue}
  - {name: healthy, at: [1, 0], tone: green}
  - {name: staged, initial: true, at: [0, 1]}
  - {name: retired, at: [1, 1], tone: gray}
  - {name: failing, at: [2, 1], tone: rose}
  - {name: drifted, at: [1, 2], tone: amber}
transitions:
  - {from: staged, to: retired, event: retire}
  - {from: loaded, to: retired, event: retire}
  - {from: healthy, to: retired, event: retire}
  - {from: drifted, to: retired, event: retire}
  - {from: failing, to: retired, event: retire}
  - {from: retired, to: staged, event: stage_ok}
```

```uml
id: sm-apply
type: state
title: "Apply: do and undo"
level: L4
states:
  - {name: idle, initial: true, at: [0, 0]}
  - {name: planned, at: [1, 0]}
  - {name: preflight_ok, at: [2, 0], tone: blue}
  - {name: applying, at: [3, 0], tone: amber}
  - {name: verifying, at: [3, 1], tone: violet}
  - {name: committed, at: [3, 2], tone: green}
  - {name: rolling_back, at: [2, 1], tone: amber}
  - {name: rolled_back, at: [1, 1], tone: gray}
transitions:
  - {from: idle, to: planned, event: plan_created, guard: diff_non_empty}
  - {from: planned, to: preflight_ok, event: preflight_pass, guard: all_gates_ok}
  - {from: planned, to: idle, event: reset}
  - {from: preflight_ok, to: applying, event: step_ok}
  - {from: preflight_ok, to: rolling_back, event: step_fail}
  - {from: preflight_ok, to: idle, event: reset}
  - {from: applying, to: verifying, event: all_steps_ok}
  - {from: applying, to: rolling_back, event: step_fail}
  - {from: verifying, to: committed, event: verify_ok}
  - {from: verifying, to: rolling_back, event: verify_fail}
  - {from: rolling_back, to: rolled_back, event: rollback_ok}
  - {from: committed, to: idle, event: reset, via: [[0, 2]]}
  - {from: rolled_back, to: idle, event: reset}
```

```uml
id: sm-apply-killed
type: state
title: "Apply: killed or stuck"
level: L4
caption: "partial_failed blocks every new change until rollback or --ack-reset."
states:
  - {name: planned, at: [0, 2]}
  - {name: preflight_ok, initial: true, at: [0, 0], tone: blue}
  - {name: applying, at: [1, 0], tone: amber}
  - {name: verifying, at: [2, 0], tone: violet}
  - {name: rolling_back, at: [0, 1], tone: amber}
  - {name: partial_failed, at: [1, 1], tone: rose}
  - {name: rolled_back, at: [2, 1], tone: gray}
  - {name: idle, at: [1, 2]}
transitions:
  - {from: planned, to: idle, event: process_killed}
  - {from: preflight_ok, to: partial_failed, event: process_killed}
  - {from: applying, to: partial_failed, event: process_killed}
  - {from: verifying, to: partial_failed, event: process_killed}
  - {from: rolling_back, to: partial_failed, event: rollback_fail / process_killed}
  - {from: partial_failed, to: rolled_back, event: rollback_ok}
  - {from: partial_failed, to: idle, event: reset}
```

```uml
id: sm-device
type: state
title: Device lifecycle
level: L4
states:
  - {name: planned, initial: true, at: [0, 0]}
  - {name: joining, at: [1, 0], tone: amber}
  - {name: joined, at: [2, 0], tone: green}
  - {name: draining, at: [2, 1], tone: amber}
  - {name: removed, at: [0, 1], tone: gray}
transitions:
  - {from: planned, to: joining, event: join_start, guard: isolation_lock_op_ref}
  - {from: joining, to: joined, event: join_ok, guard: probes_ok}
  - {from: joining, to: planned, event: join_fail}
  - {from: joined, to: draining, event: drain_start, guard: not_primary_and_lock}
  - {from: draining, to: removed, event: revoke_ok, guard: drained_and_revoked}
  - {from: draining, to: joined, event: rollback_ok}
  - {from: removed, to: planned, event: replan}
```

What Mini Host knows about one node of the fleet. `minihost fleet status` follows it, and the app shows the states: [FLEET-DESIGN.md](design/FLEET-DESIGN.md).

```uml
id: sm-node-first
type: state
title: "Node: the first read, not in the app yet"
level: L4
caption: "resume loads the state the last run saved. The work gateway is marked isolated before that, so no read of it ever starts."
states:
  - {name: up, at: [0, 0], tone: green}
  - {name: unread, initial: true, at: [0, 1], tone: gray}
  - {name: isolated, at: [2, 1], tone: violet}
  - {name: away, at: [1, 0], tone: gray}
  - {name: old, at: [1, 2], tone: amber}
  - {name: refused, at: [0, 2], tone: rose}
transitions:
  - {from: unread, to: up, event: read_ok / resume}
  - {from: unread, to: isolated, event: mark_isolated}
  - {from: unread, to: away, event: no_answer / resume}
  - {from: unread, to: old, event: no_answer / resume}
  - {from: unread, to: refused, event: denied / resume}
```

```uml
id: sm-node
type: state
title: "Node: awake, asleep, in trouble, not in the app yet"
level: L4
caption: "asleep and awake come from the Hub. When the Hub is silent too, away and old stay as they are, and up goes to old."
states:
  - {name: up, at: [0, 1], tone: green}
  - {name: away, at: [0, 0], tone: gray}
  - {name: old, at: [2, 1], tone: amber}
  - {name: refused, at: [0, 2], tone: rose}
transitions:
  - {from: up, to: away, event: no_answer, guard: asleep}
  - {from: away, to: up, event: read_ok}
  - {from: up, to: old, event: no_answer, guard: else}
  - {from: old, to: up, event: read_ok}
  - {from: up, to: refused, event: denied}
  - {from: refused, to: up, event: read_ok}
  - {from: away, to: refused, event: denied}
  - {from: old, to: refused, event: denied}
  - {from: away, to: old, event: no_answer, guard: awake}
  - {from: old, to: away, event: no_answer, guard: asleep}
```

What Mini Host does on the Mac of any person, from the first look to the way out. A design, not in the app yet: [OTHER-PERSON.md](design/OTHER-PERSON.md).

```uml
id: sm-setup-first
type: state
title: "First start: one button, then the pages, not in the app yet"
level: L4
caption: "The profile is saved when the first read ends, or after 30 seconds with what is there. The groups are shown in the list, and saved only with Keep. Nothing here changes the Mac. The sample is made up data, and it leads only back."
states:
  - {name: sample, at: [0, 0], tone: blue}
  - {name: welcome, initial: true, at: [2, 0], tone: gray}
  - {name: scanning, at: [4, 0], tone: blue}
  - {name: watching, at: [4, 2], tone: green}
  - {name: trying, at: [2, 2], tone: blue}
transitions:
  - {from: welcome, to: sample, event: show_sample}
  - {from: sample, to: welcome, event: leave_sample}
  - {from: welcome, to: scanning, event: look}
  - {from: scanning, to: welcome, event: scan_fail}
  - {from: scanning, to: watching, event: scan_ok / scan_slow}
  - {from: watching, to: trying, event: show_groups}
  - {from: trying, to: watching, event: take_groups / stop}
```

```uml
id: sm-setup
type: state
title: "First start: manage later, and leave, not in the app yet"
level: L4
caption: "managing needs its own yes, and never on the Mac of a company. Cancel goes back to where it came from. When the profile went already, it leads to welcome."
states:
  - {name: welcome, at: [0, 3], tone: gray}
  - {name: watching, at: [0, 1], tone: green}
  - {name: managing, at: [4, 1], tone: green}
  - {name: trying, at: [2, 0], tone: blue}
  - {name: leaving, at: [2, 2], tone: amber}
  - {name: left, final: true, at: [2, 3], tone: gray}
transitions:
  - {from: watching, to: managing, event: allow_changes}
  - {from: managing, to: watching, event: only_look / allow_changes}
  - {from: watching, to: trying, event: show_groups}
  - {from: managing, to: trying, event: show_groups}
  - {from: trying, to: managing, event: take_groups / stop}
  - {from: trying, to: watching, event: take_groups / stop}
  - {from: watching, to: leaving, event: leave}
  - {from: managing, to: leaving, event: leave}
  - {from: leaving, to: watching, event: stop}
  - {from: leaving, to: managing, event: stop}
  - {from: leaving, to: welcome, event: stop, guard: profile gone}
  - {from: leaving, to: left, event: leave_ok / leave_there}
```

```uml
id: sm-setup-start
type: state
title: "First start: opened again, not in the app yet"
level: L4
caption: "resume reads the profile. managing needs the yes in it and no company, else watching. No profile and a damaged one stay in welcome."
states:
  - {name: welcome, initial: true, at: [0, 1], tone: gray}
  - {name: watching, at: [2, 0], tone: green}
  - {name: managing, at: [2, 1], tone: green}
  - {name: leaving, at: [2, 2], tone: amber}
transitions:
  - {from: welcome, to: watching, event: resume}
  - {from: welcome, to: managing, event: resume}
  - {from: welcome, to: leaving, event: resume}
```

How a machine of any kind comes into the app. `minihost add` has the part over SSH, and the sheet Add Machine of the app shows the command and checks it: [OTHER-MACHINES.md](../app/docs/design/OTHER-MACHINES.md).

```uml
id: sm-add
type: state
title: "Add a machine, not in the app yet"
level: L4
caption: "The way through. Over SSH the key can run one reading script and nothing else. After Add it follows the machine of a node."
states:
  - {name: closed, initial: true, at: [0, 0], tone: gray}
  - {name: address, at: [2, 0], tone: gray}
  - {name: asking, at: [4, 0], tone: blue}
  - {name: needs, at: [4, 2], tone: amber}
  - {name: checking, at: [2, 2], tone: blue}
  - {name: ready, at: [0, 2], tone: green}
transitions:
  - {from: closed, to: address, event: open}
  - {from: address, to: asking, event: ask}
  - {from: asking, to: address, event: no_name / no_answer}
  - {from: asking, to: needs, event: known_kind}
  - {from: needs, to: checking, event: check}
  - {from: checking, to: needs, event: denied / no_answer / script_wrong}
  - {from: checking, to: ready, event: check_ok}
  - {from: ready, to: closed, event: add}
```

```uml
id: sm-add-ways
type: state
title: "Add a machine: the other ways, not in the app yet"
level: L4
caption: "Up or down needs no key: for a kind without a place, and when a machine does not hold the key to one command. Every way out but Add deletes the half of the key on this Mac. repair is for a machine of the list: it keeps its key, and every end closes the sheet."
states:
  - {name: closed, initial: true, at: [0, 2], tone: gray}
  - {name: address, at: [0, 0], tone: gray}
  - {name: asking, at: [4, 0], tone: blue}
  - {name: needs, at: [2, 1], tone: amber}
  - {name: ready, at: [2, 3], tone: green}
  - {name: checking, at: [4, 1], tone: blue}
transitions:
  - {from: asking, to: address, event: known_kind / other_kind, guard: there already}
  - {from: closed, to: needs, event: repair}
  - {from: checking, to: needs, event: not_held}
  - {from: asking, to: closed, event: cancel}
  - {from: asking, to: ready, event: other_kind}
  - {from: needs, to: ready, event: up_or_down}
  - {from: needs, to: address, event: back}
  - {from: ready, to: address, event: back}
  - {from: address, to: closed, event: cancel}
  - {from: needs, to: closed, event: cancel / back / up_or_down}
  - {from: checking, to: closed, event: cancel / check_ok}
  - {from: ready, to: closed, event: cancel}
```

What may be drawn for one thing at home, a machine, a router or a phone. The app follows it in part, with its own rules in `HomeRows.swift` and with no Remove; only tests call `ThingState.swift`: [KINDS.md](../app/docs/design/wide/KINDS.md).

```uml
id: sm-thing
type: state
title: "A thing at home, not in the app yet"
level: L4
caption: "The five steps of a scan. A drawing never shows more than was read: no clear shape before it or you said what it is, no level before a number, no cable before a link. cable_gone leads to read when its numbers were read, else to known."
states:
  - {name: not_seen, initial: true, at: [0, 0], tone: gray}
  - {name: seen, at: [2, 0], tone: gray}
  - {name: known, at: [2, 2], tone: blue}
  - {name: read, at: [4, 0], tone: green}
  - {name: linked, at: [4, 2], tone: green}
transitions:
  - {from: not_seen, to: seen, event: answers}
  - {from: seen, to: not_seen, event: silent}
  - {from: seen, to: known, event: says_what / told}
  - {from: known, to: read, event: numbers}
  - {from: known, to: linked, event: cable}
  - {from: read, to: linked, event: cable}
  - {from: linked, to: read, event: cable_gone}
  - {from: linked, to: known, event: cable_gone}
```

```uml
id: sm-thing-away
type: state
title: "A thing at home: silent and gone, not in the app yet"
level: L4
caption: "A silent thing gets paler and says how old it is. Back again it starts at known, because its numbers are read again. It never removes itself."
states:
  - {name: known, initial: true, at: [2, 0], tone: blue}
  - {name: read, at: [0, 1], tone: green}
  - {name: linked, at: [0, 2], tone: green}
  - {name: old, at: [2, 1], tone: amber}
  - {name: gone, at: [4, 1], tone: gray}
  - {name: not_seen, at: [4, 2], tone: gray}
transitions:
  - {from: known, to: old, event: silent}
  - {from: read, to: old, event: silent}
  - {from: linked, to: old, event: silent}
  - {from: old, to: known, event: answers}
  - {from: old, to: gone, event: too_long}
  - {from: gone, to: known, event: answers}
  - {from: gone, to: not_seen, event: remove}
```

```uml
id: sm-thing-not-ours
type: state
title: "A thing at home: not yours, not in the app yet"
level: L4
caption: "Not mine works from every state in which something is drawn. All that was read is forgotten, and nobody looks into it. Mine starts from the beginning."
states:
  - {name: not_seen, initial: true, at: [0, 0], tone: gray}
  - {name: seen, at: [2, 0], tone: gray}
  - {name: known, at: [0, 1], tone: blue}
  - {name: read, at: [0, 2], tone: green}
  - {name: not_ours, at: [2, 1], tone: gray}
  - {name: linked, at: [2, 2], tone: green}
  - {name: old, at: [4, 1], tone: amber}
  - {name: gone, at: [4, 2], tone: gray}
transitions:
  - {from: not_seen, to: seen, event: answers}
  - {from: seen, to: not_ours, event: not_mine}
  - {from: not_ours, to: seen, event: mine}
  - {from: known, to: not_ours, event: not_mine}
  - {from: read, to: not_ours, event: not_mine}
  - {from: linked, to: not_ours, event: not_mine}
  - {from: old, to: not_ours, event: not_mine}
  - {from: gone, to: not_ours, event: not_mine}
```

## Cross-cutting concepts

- **Zero raw `sudo`:** Root mutations invoke only `sudo -n /usr/local/libexec/estate-root <verb>`. A missing verb exits `3`.
- **Non-unattended apply and lock:** `minihost apply` never runs unattended, also when a job pulls the config from git. Concurrent runs serialize on `~/.local/state/minihost/apply.lock` and unfinished tx journals block new applies.
- **Per-step-kind rollback:** User backups live in `~/.local/state/minihost/backups/<plan_id>/`; root slots revert via `estate-root rollback <slot>` (at most one write per slot per plan); Caddy runs last and self-rolls back; sudoers never enter `apply` or `rollback`.
- **Single-source state tables:** `sim/doc_check.py` enforces parity between `STATE-MACHINES.md`, `SYSTEM-DESIGN.md`, and `sim/machines.py`. `internal/device/machine.go` and `internal/tx/tx.go` carry their own Go tables.
- **Launchd environment scrubbing:** Every `launchctl print` output passes through an indentation-based `environment = { ... }` stripper before parsing or serialization.
- **Root-wall write isolation:** Root daemons never run, source, or log to paths writable by `runner` or `noa`.
- **Stable Developer ID signing:** Managed CLI binaries and Mach-O starters carry `TeamIdentifier=ABCDE12345` so TCC Removable Volumes grants and Little Snitch rules survive upgrades.
- **Plist reload semantics:** Changed plist bytes require `bootout` then `bootstrap`; unchanged plists use `kickstart -k`.
- **Pre-upgrade APFS snapshot gate:** `brew`, `agents`, and `ollama` upgrades require a snapshot from `snapshot-now.sh`; macOS SSV upgrades stay `human_gate`. The snapshot is not restored automatically: a failed upgrade ends in `partial_failed` and names the snapshot to restore in Recovery mode.
- **No secrets in git or JSON:** `minihost.toml` holds `op://` refs and secret-file paths only.
- **Fleet isolation:** `[[devices.isolation]]` names a host or a network that must never meet a device. A join that breaks the rule is refused, and `topology` and `doctor` fail when such a line appears.
- **Schema compatibility (`v1 -> v2`):** The parser reads both `schema_version = 1` and `schema_version = 2`.
- **Little Snitch `.xpl` boundary:** `[firewall.little_snitch]` declares required outbound rules for humans and `doctor` notes; `minihost` never reads or edits root-only `.xpl` databases.

## Risks and technical debt

- **`estate-root` pin churn:** Trigger: adding new root verbs needs one run of its installer by hand for each pin change. Mitigation: batch verb additions into minimal reviewed PRs.
- **Auto-pulled `minihost.toml` drift:** Trigger: a job that pulls the config makes a merged change live on disk. Mitigation: `minihost apply` is manual-only and checks `apply.lock` plus tx journals.
- **Single `.prev` generation in `estate-root`:** Trigger: a plan writes one root slot twice, overwriting the rollback target. Mitigation: `minihost plan` refuses `duplicate_root_slot` at preflight.
- **macOS SSV upgrade irreversibility:** Trigger: expecting a local APFS snapshot to undo a macOS OS upgrade. Mitigation: the snapshot gate covers `brew`, `agents`, and `ollama` only, and a person restores it; macOS OS upgrades stay `human_gate`.
- **macOS TCC Removable Volumes under launchd:** Trigger: launchd jobs or unsigned updates lose access to `/Volumes/Projects`. Mitigation: ship one Developer ID signed Go binary and check that the fast disk can be read explicitly in `doctor`.
- **Little Snitch silent blocks on new binaries:** Trigger: outbound probes time out on first launch of a new binary. Mitigation: stable signing ID plus clear timeout messages in `doctor`.
- **Dual-Tailscale asymmetric routing:** Trigger: `Tailscale.app` flips `accept-routes=true` or routes swap across `utun` interfaces, breaking `mosh`. Mitigation: enforce `accept-routes=false` and peer reply-path assertions in `doctor`.
- **A check script of the person:** Trigger: `status` calls `jobs-check.sh` when it is there, and that script is not in git. Mitigation: its lines are only read as `PASS` or `FAIL`.
- **Lume VM fidelity gap:** Trigger: clean `lume` macOS VM cannot exercise physical Thunderbolt link checks, USB disk encryption, or FileVault hardware reboot. Mitigation: mark hardware-only checks as `vm-skipped` under `--vm-target` and verify them on a real Mac separately.
- **Post-revoke Tailscale re-enrollment:** Trigger: deleting a Tailscale node during `device remove` cannot be undone automatically by rollback. Mitigation: `device remove` drains and validates preconditions before deleting, rolls back before revocation commits, and treats post-revoke re-enrollment as an exit-`5` human gate.
- **External org tailnet revocation:** Trigger: a device lives in the tailnet of somebody else. Mitigation: `device remove` pauses at an exit-`5` human gate rather than guessing or changing the wrong tailnet.
