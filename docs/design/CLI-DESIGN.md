# CLI Design

`minihost` is a single static Go binary built CLI-first: every operator workflow, automation hook, and `Mini Host.app` view reads the same commands, flags, exit codes, and `--json` contracts.

## Design principles

1. **Read-only by default:** `status`, `doctor`, `plan`, `topology`, `import`, and `device list` never write files or change launchd state. Where `doctor` invokes `sudo -n /usr/local/libexec/estate-root verify`, it performs a read-only check and skips cleanly with a warning when `--no-sudo` is set or the grant is absent.
2. **Zero raw `sudo`:** Root mutations run only through `sudo -n /usr/local/libexec/estate-root <verb>`. Steps requiring a password prompt, GUI click, or reboot stop with exit `5` (`human_gate`) and print one exact command for the owner.
3. **Never unattended apply:** The settings may lie in a git checkout that a job pulls, so a merged edit can land on disk by itself. `minihost apply`, `upgrade`, `rollback`, `device add`, and `device remove` run only by explicit human invocation, serialized by `~/.local/state/minihost/apply.lock` and a persisted transaction journal.
4. **One JSON contract for agents and UI:** `Mini Host.app` (Phase 4) and coding agents both read `minihost status --json`.
5. **Environment scrubbing before output:** Any `launchctl print` read strips every `environment = { ... }` block by indentation before parsing or printing. No raw secrets enter stdout, stderr, or JSON.
6. **Stdlib-only binary:** Zero external Go modules; signed with a Developer ID (`TeamIdentifier=ABCDE12345`) for stable TCC and Little Snitch identity.

## Global flags

| Flag | Default | Meaning |
|---|---|---|
| `--config <file or folder>` | see [The config folder](#the-config-folder) | `minihost.toml` of this host, or the folder with it |
| `--json` | `false` | Emit one deterministic JSON object on stdout; suppress ANSI color |
| `--no-color` | `false` | Disable ANSI formatting on TTY output |
| `--quiet` | `false` | Suppress informational lines; print warnings, errors, and final verdict only |
| `--timeout <dur>` | `30s` | Time limit of the command. For `doctor` and `restore` it is the limit of one probe: a probe that hangs fails alone. A whole `doctor` run, and the `verify` phase of `restore`, gets 4 times that, and its sections run side by side. Mini Host passes `11s`, so the whole run ends before the 45 seconds that the app waits |

### The config folder

One folder holds all that belongs to one host.

| File | What it says | Missing | Broken |
|---|---|---|---|
| `minihost.toml` | What this host should be | `config_error` is `missing` | Exit `2` |
| `host-tools.toml` | `format`, `min_cli`, `base`, and the names in `[run]` (scripts), `[read]` (files) and `[say]` (commands for a person, and the words of the app: `page.`, `system.`, `sign.`, `word.`, `note.`, and `never_connect`). Paths start at `base`, which is this folder or at most two above it, and stay inside. The commands that only read take their scripts and files from here | No error: each part without a name says `not set up on this host` | Exit `2`, also for a path outside `base`, and nothing is run |
| `job-names.tsv` | The second names of jobs, `old<TAB>new` | No error | An error in `status` and `plan`, a line in `doctor` |

The first place that is set wins. When its file is missing or broken that is an error, and no later place is asked:

1. `--config <file or folder>`
2. `MINIHOST_CONFIG_PATH`, a file or a folder
3. `manifest_path` in `~/.config/minihost/config.toml`, a file or a folder
4. `~/.config/minihost/minihost.toml`
5. The built-in path, which `build.sh --config-path` writes. A build without one looks in `~/.config/minihost`

The folder in which a command is called is never asked. Settings name scripts, so a strange repo could start its own.

A text in `[say]` is only shown and never run. Words in braces are filled in, `{root}` in each text and others such as `{user}` where they make sense. Each value is one word for the shell and brings its own quote marks when it needs them, so the text has none around it. A text with a control character, an unknown word in braces such as `{User}`, or one in quote marks is not shown, and `version --json` leaves it out: `doctor` has a `warn`, and the general text stands there, which is true on any Mac. An unknown name in `[say]` counts like one in `[run]`.

**No settings at all is a normal state.** When no place names a file, there is none at the last one, and no `host-tools.toml` lies alone there, the commands that read work with settings made in memory: the name of the Mac and its inside disk. No file is written. Each answer has `no_settings: true`, and `status` reads the jobs of this Mac itself, with the reader of `node status`. `apply`, `rollback`, `restore`, `upgrade`, `fleet push`, `device add` and `device remove` refuse with one sentence. A file that is named and missing, broken, or a dead link stays an error, also when the dead link is a folder above it. The app computes one state from it, `SettingsState`:

| From | What happens | To |
|---|---|---|
| never looked | Look Around is pressed | looking |
| looking | an answer has `no_settings` | no settings |
| looking | an answer does not have it | settings |
| looking | the settings cannot be used | broken settings |
| no settings | a settings file came, and the next answer read it | settings |
| settings | the file has a mistake or is gone from its named place | broken settings |
| settings | the file is gone and nothing names one | no settings |
| broken settings | the file is good again | settings |

An empty value counts as not set. `import` also runs without settings that can be used, and `rollback` does when a settings file is there but broken.

`status`, `plan` and `topology` list the names without a script or file in `not_set_up`, which is left out when there are none. Those parts are empty and not an error, and the `link` of an outer disk is `not set up`. The app shows them as "Not set up" in gray, never as 0 and never as an empty part. In `doctor` they have the status `skip`. A script that has a name but is not there, for example after a rename, stops only its own part: `errors` says `the script ... is not there`, `doctor` has a `fail`, and `version --json` lists the name in `scripts_gone`. A name in `[run]` or `[read]` that this CLI does not know, a slip or a name for a newer CLI, is a `warn` in `doctor` and stands in `unknown_names` of `version --json`. A folder in place of a script counts as gone, but for `router`, which is a folder. A path of `[run]` has no colon. A link inside `base` that leads outside is followed: the grant scripts use such links. A script counts only in `[run]`, where it is checked, and a file only in `[read]`: a known name in the other table is an unknown name.

`apply`, `upgrade`, `restore`, `device add` and `device remove` stop before their first step when a script that they need is gone or not set up, also in a dry run. The answer always has the name of the script, and nothing on the host changes. Which code comes when:

| Command | A script is gone or not set up |
|---|---|
| `restore`, `device add`, `device remove` | `script_missing`, exit `3`, before any program runs |
| `upgrade` | `script_missing`, exit `3`, after it has read which updates there are |
| `apply` | The plan comes first and needs `disk_links`, `tailnet` and `jobs` itself. When one of them is gone: `plan_error`, exit `2`. When a script is not set up, or `duplicate_jobs` is gone: `script_missing`, exit `3`. A step that is refused by itself is told first. It can leave a free `apply.lock` behind |
| `import` | Gone: exit `2`, no code. Not set up: the part is left out |

`thunderbolt_volume` in `[say]` is the volume or the id of the disk that the script `disk_links` judges, and `thunderbolt_disk` is its name for a person. Without `thunderbolt_volume` it is the only disk with `required_bus = "Thunderbolt"`. `doctor` warns when that is not one disk.

`never_connect` in `[say]` lists the names, addresses and networks that Mini Host never connects to and never takes as a device, with a space between them, or it is `"none"`. It holds without a rule in `minihost.toml`. Names, addresses and networks all count where Mini Host connects or adds a device; for the routing table only networks count, because the Tailscale app adds a route to each single machine of its tailnet. A `host-tools.toml` without this line, or with a word that is no name, address or network, is an error for every command, so a slip can not switch the guard off. Without any `host-tools.toml`, `device add` refuses with `usage_or_config`. `device add` looks at the id, both names, the address, the tags and the hub before it runs anything; the hub is a plain `https` address, a name or an address with a port. Then it checks the new `minihost.toml` as every command does, and asks `ssh -G` which machine the alias reaches and which ones it goes over (it looks for a barred name or address anywhere in `ProxyJump` and `ProxyCommand`, asks for each word that can be a host, and refuses a jump that it cannot read. What only the shell knows, as `$JUMP` or `$(...)`, and what stands in a script or in another ssh config are not seen); both come before the first write, and `ssh -G` once more before the first connection. `doctor` warns when `minihost.toml` has devices or a Hub and there is no `host-tools.toml`, and when the line is `none` although `minihost.toml` has a rule in `devices.isolation`. It stands in `[say]` because a CLI from before refuses a table that it does not know.

`protected_devices` in `[say]` lists the names that `device add` and `device remove` never change, with a space between them. Without the line each device of `minihost.toml` is protected. One protected name (id, Tailscale name or ssh alias) is enough: `--apply` stops before the first change. The dry run of both commands says when a device is protected, and `doctor` warns for a comma in the line and for a word that is no name of a device. `step_log` is the end of the path of the log in which the jobs of a runner write each step. `service_user` is the user of `minihost.toml` whose account and group `restore` checks; when `server_user` is named and this is not, `restore` stops at a step that says so. `watch_automation` is the id of the Orca automation that gets a failed job: letters, digits, `-` and `_`. Without the line the app has no button that sends a job to the agent. `old_app_id` is the id that the app had before `so.console.minihost`. `root_jobs` says how the labels start, besides `so.console.`, that `estate-root` starts and stops, each with a dot at its end, and `root_subjobs` names the jobs whose parts it does; the helper refuses by its own list all the same. `agent_python` and `agent_home` are the program and the folder of the agent whose updates `upgrade` looks for. When the whole file is not there, `doctor` warns with the names in `minihost.toml` that only it can reach. A list of `job_systems` without a group is an error of `status`.

`host_map` in `[read]` names a JSON file with what nobody can read from the Mac: the other machines and how to ask them, the links, the ports and addresses to check, the names of the tunnels. `topology` shows it. Without the name these lists are empty and `not_set_up` has `host_map`. A file that is broken, has an unknown field, or has a value that is no plain host name, address or program name is an error of `topology`, and the other parts go on. A machine of `never_connect` is not asked, whatever the file says.

`apply` also stops when `duplicate-jobs` does not start or gives no answer that it knows, for example because it could not read a job file: `duplicate_check_failed`, exit `3`. Only what the run needs counts: `upgrade --skip-snapshot` needs no `snapshot`, a machine in another tailnet needs no `tailscale_admin`, `restore --phase` needs the scripts of that part, and its last check, `doctor`, fails for every script that is gone, so with `verify` each of them stops it. `upgrade` takes the script of the snapshot from `host-tools.toml` and no longer from `backup.snapshot_helper`.

`import` is the first command on a new Mac, so there a part that is not set up is left out, with one warning that names what is missing: the DNS of the router, the outer disks, 1Password Connect. Comment lines at the top of the file say the same in words of a person. What nobody can read from the Mac, such as the other machines, the tunnels, the references to secrets, the checks and the rules of the firewall, comes from the `minihost.toml` of now, and is left out when there is none. That warning alone leaves the exit code at `0`. A script that has a name but is gone still stops it with `2`, because then the answer would be wrong.

### `minihost follow`

```
minihost follow <job> working --by <name> [--cause <text>] [--says <text>]
minihost follow <job> waits   --by <name> --todo <text> [--step <text>]... [--cause <text>] [--says <text>]
minihost follow <job> clear
minihost follow [--json]
```

An agent that looks into a failed job writes down who works on it. The menu of Mini Host shows it. The app only reads the files. The command needs no settings, no root and no network, and writes only its own file.

`<job>` is the `name` of the job in `status --json`, for a step `<parent>/<step>`. It is not checked against launchd. At most 200 bytes, no control characters, no `-` in front.

The file is `~/.local/state/minihost-app/follow/<first 16 hex of the sha256 of the label>.json`, mode 0600 in a folder of mode 0700. It is written next to it and renamed. A folder that is a symlink is refused. [An example](../../app/Tests/MiniHostCoreTests/Fixtures/follow-waits.json), which a Go test keeps equal to what the command makes.

- `since` stays when the same state is written again by the same name. `at` is the last write.
- `cause` and `says` of a file that is less than 24 hours old stay when they are not given again. An older one is about another failure. The last 5 of `says` are kept, oldest first.
- A file that cannot be read, has another `schema_version` or names another job is replaced.
- Each text becomes one line: runs of white space become one space, control and bidi characters go. `--by` is cut at 60 characters, `--cause` at 80, `--todo`, `--says` and `--step` at 120. At most 6 steps.
- A text that looks like a password or a key is refused, with the check of `agent serve`.
- `clear` removes the file, also when there is none. The app also stops showing a note when the job worked after it, or after 7 days without a new word.

`--json` gives the note after `working` and `waits`, `{"schema_version": 1, "job": ..., "cleared": true}` after `clear`, and `{"schema_version": 1, "follow": [...]}` for the list. Exit codes: `0` done, `2` usage, a refused text or folder, or a file that cannot be written.

## Exit codes

| Code | Name | Meaning |
|---|---|---|
| `0` | `ok` | Clean, healthy, converged, or dry-run completed with zero blockers |
| `1` | `drift_or_warn` | Non-fatal drift, degraded check, warning, or degraded topology edge |
| `2` | `usage_or_config` | Bad CLI flag, malformed `minihost.toml`, raw secret detected, or probe crash |
| `3` | `refused` | Guard refused mutation (missing `estate-root` verb, `apply.lock` held, unfinished tx, duplicate root slot, root-wall gap, bad codesign, active CI job, brew lock, missing snapshot, duplicate job) |
| `4` | `partial_or_rolled_back` | Mutation started and failed; rollback succeeded (`rolled_back`) or failed (`partial_failed`). For `things`: no reader worked, or a signal stopped it |
| `5` | `human_gate` | Interactive step needed (FileVault off, `estate-root/install`, 1P Connect credential staging, TCC grant, 1P unlock, Migration Assistant, macOS SSV upgrade, post-commit Caddy downgrade, sudoers, reboot) |

A script of the owner that calls Mini Host makes no loop. Each command that Mini Host starts has `MINIHOST_CHILD_OF` in its environment, with the command that started it. With it `status`, `doctor`, `plan`, `apply`, `upgrade`, `restore`, `topology`, `import` and `fleet status` stop at once: exit `2`, and stderr names both commands. They run the scripts of the owner, so they would start the same script again. `fleet status --last` and `--mini-status -` run none of them and go on, as all other commands do. A script that empties its environment (`env -i`, `sudo`) also takes the mark away.

## Privilege and `estate-root` matrix

| Verb | Mutates host? | Needs root? | Root path used |
|---|---|---|---|
| `status` | No, writes only its own `runs.json` and `kept.json` | Never | None (`noa` read-only) |
| `doctor` | No | Optional read-only | Optional `sudo -n /usr/local/libexec/estate-root verify` (skipped with warning when `--no-sudo` or unavailable; `estate-root list` also requires `sudo -n`, so `doctor` reads `payloads.manifest` from git when running without sudo). Root-only `0700` checks (such as `restic-secrets`) are skipped with a note unless a read-only `estate-root` verb covers them |
| `plan` | No | Never | None (classifies steps as `user`, `estate-root`, or `human_gate`, and checks `duplicate_root_slot`) |
| `topology` | No | Never | None (optional `--peers` uses non-interactive SSH) |
| `import` | No | Never | None (read-only live probes; emits `schema_version = 2` TOML draft to stdout, zero secret reads) |
| `device list` | No | Never | None (reads `[[devices]]`; optional `--live` runs read-only Tailscale, `ssh -G`, and Runnerpool checks) |
| `fleet status` | No, writes only its own node files and `runs.json` | Never | None (reads the Mini only; asks the local Tailscale clients and `ssh -G` for names) |
| `add` | Yes, on this Mac a key `~/.ssh/minihost_<id>` and its own files in `~/.local/state/minihost/added`; on the other machine `~/.minihost/look.sh` and one line in `~/.ssh/authorized_keys`, over a connection that the person opens in Terminal | Never | None |
| `add ask`, `add script` | No. `ask` reads the first line of the SSH server and uses no key | Never | None |
| `add check`, `added` | No, they write only their own files; a key that is not held to the script is deleted | Never | None |
| `add forget` | Yes, deletes the key and the files of one machine on this Mac. It connects to nobody | Never | None |
| `things` | No, writes only its own `found.json`; `things sample` writes only its own `use/` | Never | None (what only an administrator can see is told as a gap) |
| `apps` | No, writes no file | Never | None (what only an administrator can see is told as a gap) |
| `copy make` | No, writes only the file of `--out` (it ends with `.minihost`, mode 0600, and replaces only a file of its own) | Never | None (reads through `import`; no password, no key, no text of a job file and no reference to a vault is in the file; `needs` names the files that a job waits for and the git repo or backup they come from: only what the job starts and what is on this Mac, never another word of its command; a job that starts a file that is not here stays; a secret or an unknown part ends it with `2`) |
| `copy look` | No, reads only | Never | None. The file of another Mac as the eight steps of `restore`, with the stops for a person and the jobs that wait for their files. A step whose parts are the same as in `copy compare` has nothing to do, and one that either Mac could not read is `not_read`. Exit `0`, or `2` for a file that is refused |
| `copy run` | Yes (with `--apply`), only inside a virtual Mac: `kern.hv_vmm_present` is `1`. On a real Mac it stops with `copy_not_open`, exit `3`, also with `--vm-target`: the name opens nothing | Never | The steps of `restore` that a copy may ask for. Homebrew packages and the jobs whose files are here; the rest is typed by a person, exit `5`. It goes on where it stopped. `--undo` opens the last finished step again and says what stays. Dry run by default |
| `copy compare` | No, reads only | Never | None. This Mac against the file, for each part: `same`, `different`, `missing` or `not_read`. Exit `0` when each part is the same, `1` when one is not |
| `agent serve` | Yes, only its own files: the list of questions `agent-asked.jsonl`, and `agent-change.json` of the tool `prepare_change`, which exists only with the switch `prepare` | Never | None (runs `status`, `fleet status --last`, `things`, `home-devices` and `plan`, so each command goes through the gate; the answers go only to the program that started it) |
| `follow` | Yes, only the file of one job in `~/.local/state/minihost-app/follow` | Never | None |
| `agent text` | No | Never | None (the same facts as Markdown, 12 KB at most) |
| `agent connect` | Yes (with `--apply`), only `claude mcp add` for this user, and only when the name `mini-host` is free | Never | None. Dry run by default: it shows the command and asks `claude mcp list`, which starts each server of that list to check it |
| `home-devices` | No, writes no file | Never | None (asks the router of the settings; the answer has names and addresses of devices, so it goes only to standard output and no other machine can ask for it) |
| `device add` | Yes (with `--apply`) | Remote steps only | Writes `[[devices]]` entry, Tailscale join/tag (`op://` auth key), SSH key/alias, optional Runnerpool join; pauses with exit `5` for interactive Tailscale login, ACL tag change, initial SSH bootstrap, or remote root pf anchor |
| `device remove` | Yes (with `--apply`) | Remote steps only | Drains workloads, revokes Tailscale node (via `tailscale-admin` or exit-`5` human gate for external org tailnet) and SSH key/alias, archives entry; refuses primary host |
| `apply` | Yes (with `--apply`) | Root steps only | `sudo -n /usr/local/libexec/estate-root <verb>` (`install`, `caddy-wall`, `hb-url`, `restic-stable`, `setup`, `job`, `subjob`, `mdutil`, `tmutil-exclude`, `run-reviewed`); never touches sudoers |
| `rollback` | Yes (with `--apply`) | Root steps only | `sudo -n /usr/local/libexec/estate-root rollback <slot>` and inverse `job`/`subjob` calls per the tx journal; Caddy post-commit downgrade and sudoers return exit `5` |
| `upgrade` | Yes (with `--apply`) | Root steps only | `estate-root` verbs (`softwareupdate-auto-os`, `caddy-wall`, `restic-stable`, `job`); macOS OS install and reboot exit `5` |
| `restore` | Yes (with `--apply`) | Root steps only | `estate-root` verbs where installed; otherwise exit `5` with one staged command for the owner (the install of `estate-root`, an account, the files of 1Password Connect, FileVault) |

Never run raw `sudo` from inside `minihost`. If a root action has no matching `estate-root` verb, `minihost` exits `3` with `code = "estate_root_missing_verb"` and names the verb PR needed.

## Per-step-kind rollback table and transaction journal

Every mutating verb (`apply`, `rollback`, `upgrade`, `restore`, `device add`, `device remove`) opens or creates `~/.local/state/minihost/apply.lock`, marks the descriptor `FD_CLOEXEC`, takes `flock(LOCK_EX|LOCK_NB)` for the whole run, and never deletes the file. Text inside `apply.lock` is informational only and no decision reads it; the kernel frees the lock on process death. Unfinished work is decided solely by open journals (`state` or `status` in `preflight_ok`, `applying`, `verifying`, `rolling_back`, or `partial_failed`) after the lock is held. Each run gets its own `run_id` for `tx/<run_id>.json` and `backups/<run_id>/`, with `plan_id` as a field so retries never overwrite earlier journals or backups.

| Step kind | Backup location (owner) | Rollback mechanism | Constraint |
|---|---|---|---|
| User file, LaunchAgent, or starter | `~/.local/state/minihost/backups/<plan_id>/` (`noa:staff`, `0700`) | Copy back and run `bootout`+`bootstrap` or `kickstart -k` | Never stores root-owned files |
| Root `estate-root` slot | `<dest>.prev` (`root:wheel`, managed by `estate-root`) | `sudo -n /usr/local/libexec/estate-root rollback <slot>` | At most one write per slot per plan (`duplicate_root_slot` blocks repeats); only pinned non-revoked digests return |
| Root Caddy pair (`com.noa.host.caddy*`) | `/usr/local/libexec/mini-root/.backup-caddy-<stamp>/` (`root:wheel`) | `estate-root caddy-wall` self-rolls back on failed site probe | Ordered last in plan DAG; post-commit downgrade needs git revert, re-pin, and `estate-root/install` (exit `5`) |
| Sudoers (`/etc/sudoers.d/*`) | Installer backup (`/var/db/estate-root*`) | Never touched by `apply` or `rollback` | Always `human_gate` (exit `5`, `estate-root/install` with `visudo -cf`) |
| Root job state (`job` / `subjob`) | Prior state recorded in tx journal | Inverse `sudo -n estate-root job\|subjob` call | Files stay unchanged |
| Packages, agents, Ollama (`upgrade`) | Local APFS snapshot (`snapshot-now.sh`) | `brew pin` / revert or APFS snapshot restore | Excludes macOS SSV upgrades (always `human_gate`, exit `5`) |
| Fleet device join/remove (`device add\|remove`) | `~/.local/state/minihost/backups/<plan_id>/` (`minihost.toml`, `~/.ssh/config.d/<alias>.conf`) | Restore backed-up files; revert partial join to `planned`; Runnerpool uncordon restores `joined` | Post-commit Tailscale node deletion cannot auto-undo; re-enrollment requires `human_gate` (exit `5`) |

Note on first-step failures (`A6`): even when step 1 fails partway through a write (for example `bootout` succeeds and `bootstrap` fails), the tx transitions directly to `rolling_back`, never back to `planned`.

## Command tree

```text
minihost
  status    [--system <id>] [--include-stages] [--json]
  doctor    [--section <name>] [--no-sudo] [--login-items] [--speed-dir <path>] [--json]
  plan      [--target <scope>] [--json]
  apply     [--dry-run | --apply] [--plan-id <id>] [--target <scope>] [--json]
  rollback  (<plan_id> | --latest) [--dry-run | --apply] [--plan-id <id>] [--ack-reset] [--json]
  upgrade   [--layer brew|agents|ollama|macos|all] [--dry-run | --apply] [--skip-snapshot] [--json]
  restore   [--vm-target <name>] [--phase <name>] [--dry-run | --apply] [--json]
  topology  [--ascii | --json | --dot] [--peers] [--no-network] [--speed-test] [--system <id>]
  import    [--section <list>] [--include-unmanaged] [--lsrules <path>] [--json]
  device
    list    [--role <role>] [--state <state>] [--include-removed] [--live] [--json]
    add     <id> --role <role> --tailscale-name <name> --ssh-alias <alias> [--tailnet <name>] [--tag <tag>]... [--ssh-user <user>] [--ssh-key-ref <op://...>] [--runnerpool-join --hub <url>] [--dry-run | --apply] [--json]
    remove  <id> [--force-drain-timeout <dur>] [--dry-run | --apply] [--json]
  agent
    serve   [--config <path>]
    text    [--config <path>]
    connect [--apply] [--config <path>] [--json]
  fleet
    status  [--node <id>] [--last | --mini-status -] [--json]
  add       <user@host[:port]> [--name <name>]
    ask     <host[:port]> [--json]
    check   <id | user@host> [--json]
    forget  <id> [--json]
    script  --kind mac|linux
  added     [--last] [--json]
  things    [--only ports,found,inside,copies,use,machines] [--timeout 45s] [--json]
    sample  [--timeout 45s] [--json]
  copy <look|compare> FILE.minihost [--timeout 2m] [--json]
  copy run  FILE.minihost [--dry-run | --apply] [--vm-target <name>] [--signed-in] [--undo] [--timeout 30s] [--json]
  copy make [--parts tools,services,jobs,macos,names[,web]] [--out FILE.minihost] [--timeout 2m] [--json]
  version   [--json]
```

## Verbs

### `minihost status`

Fast read-only snapshot designed for operators and `Mini Host.app` (60s polling).

- Flags: `--system <id>`, `--include-stages` (default `true`), `--json`, `--kept` (only with `--json`).
- `--kept` takes the outer disks, the VPN check, the list of job systems and the steps from `kept.json` when they are less than 10 minutes old, and launchd is not asked again about a user job that still has the same process. A part that failed is never kept, and a disk, a run or a file that changed ends its part. The app passes it on a tick of the clock only. Without it everything is read, as for Refresh.
- `internet_up` is false when no public address was found, as for `network.wan.state` of the map. With `--kept` it is up to 5 minutes old, and `false` is never kept. `disks[].used_pct` is always as new as the answer. When the one `df` gives no line for the inside disk in 5 seconds, that disk is asked alone.
- `read_at` says when each of `disk_links`, `tailnet`, `job_systems`, `steps` and `internet` was read. Show that time with its facts, never `checked_at`.
- Exit codes: `0` green, `1` amber/red checks or failing job, `2` config/probe failure.
- Partial probe failure: records the failed probe in `errors[]` and still emits the rest of the snapshot.

Example output:

```text
Mini Host: noa-mini  status=green  load=4.2/3.8/3.5 (14c)  swap=1.2/3.0 GiB
Checks:    12 pass, 0 fail
Disks:     / 64% ok | Projects TB3 ok (Owners: Enabled) | TimeMachine mounted | Backup mounted
Tailnet:   noa-mini (198.51.100.10) ok | mac-mini (198.51.100.11) ok
Pending:   0 scripts in minihost-root
```

`minihost status --json` schema (consumed by `Mini Host.app` in Phase 4):

Each job row's `state` is `failed` (non-zero last exit and no PID, or a crash loop), `running` (has a PID), `ok` (last exit 0), `scheduled` (no run since the Mac started or the job was loaded) or `waiting` (unloaded or unreadable). `restarted_after_exit` holds the earlier non-zero exit of a running job, else `null`. Only `failed` rows turn the host amber.

One rule judges a last exit that is not 0 in `status`. An always-on job that runs now and is not in a crash loop was only started again. Its row is `running`, and its `jobs-check` line `<label>: last exit N` moves from `checks.failures` to `checks.passes` as `<label> running, restarted after exit N`. A crash loop, an always-on job that does not run and a scheduled job whose last run failed still fail. When the run counter of this read is missed, `runs.json` rules the loop out: it saw the job loaded less than 30 minutes ago in this start of the Mac, with a counter that did not loop. The job then passes, its row has no `run_count`, and `errors` still says that the counter was not read. Without the counter and without such a history the failure stays.

`errors_of` in `status` and `plan` has the same texts as `errors`, by the reader that made them: `machine`, `disks`, `network` and `jobs` in `status`, the targets in `plan`. `agent` gives an error to an AI agent only by this name, never by the words of the error.

A `launchctl list` that failed, did not answer or is empty was not read. `errors` says `launchctl list probe failed`, and every user job row is `waiting` with `last_exit_text` `unknown`. When `runs.json` saw a job run, without a loop, less than 30 minutes ago in this start of the Mac, its `jobs-check` lines `<label>: not loaded` and, for an always-on job, `<label>: last exit N` are neither a pass nor a failure: they leave `checks` and are named in the same `errors` line after `not judged:`. Failed reads do not renew the history, so after 30 minutes these lines are failures again. A list that was read and lacks a job says that this job is not loaded, and its failure stays.

A `diskutil info` that failed, timed out or said nothing did not read its volume. The disk then has `not_read: true`, its `mounted` and `ok` say nothing, `errors` says `diskutil probe failed for <volume>`, and the host is amber, not red. Only `Could not find disk` means that the volume is not connected. `topology` has the same key. The key is optional and is left out for a disk that was read.

`plan` gives `restart_job` for a bad last exit of a job that does not run. For a job that runs now, user or root, it gives the step only when the job is always on and `runs.json` proves a crash loop: read well, seen less than 30 minutes ago in this start of the Mac, with a counter that loops. So `status` can show a failure for which `plan` has no step, because `restart_job` is `launchctl kickstart -k` and would end a run that may be fine. The post-apply check of `apply` still fails on any non-zero exit of a root job it has just changed.

What a row says about its runs. All of it is new and optional, so `schema_version` stays 1 ([the rule](../SYSTEM-DESIGN.md#schema-versions)):

| Field | Meaning |
|---|---|
| `run_count` | How often launchd started the job since it was loaded. Missing when launchd gave no answer, and for a step |
| `missed_run` | The first time a job with a schedule was due since the Mac started, its plist was written, or it was loaded again, whichever is latest. Only when it has not run since. Missing for every other job, and when it ran since the start of the Mac and nobody saw when it was loaded again |
| `boot_time` | When the Mac started. With another `boot_time` the counter started again |
| `last_result` | `seen_at`, `status`, `exit_code` and `before_restart` of the last run that a read saw end. The run ended at `seen_at` or before. `before_restart` is true when it ended before the Mac started |
| `last_good` | The last time a read saw the job work: a run that ended well, or 15 minutes of an always-on job without a new start. For a step it is the start of that run. Later failures and days do not take it away. Missing when no read saw it work |
| `day_runs` | One day of runs, oldest first, for whole jobs and steps. See [RUN-HISTORY.md](RUN-HISTORY.md) |
| `later_today` | What the calendar of the plist names until midnight, by ten minutes: `[{"at": "...", "runs": 10}]`, with the first time of the ten minutes. Missing for a step, which has only `next_run`, for a plist with `Disabled`, and for a job that is not known to be loaded |
| `interval_sec` | The seconds between two runs of a job with a `StartInterval`. launchd counts them from the load, so there is no exact next time. Missing in the same cases |
| `daily_at` | The times of a job that is due at the same times on every day: `["07:34"]`. Missing when its calendar names a day, a month or no hour, and in the same cases |
| `failure` | `crash_loop` for an always-on job that starts again all the time. Its `state` is `failed`, so a reader that does not know the field counts it too |

A whole job can have `evidence`, and so can each service of this Mac in `minihost topology --json`. All its fields are optional, and it holds only names. A step has none.

| Field | Meaning |
|---|---|
| `app` | The bundle id of the app that the job belongs to: the one in its plist, else the app whose folder holds the program. `so.console.minihost` only when nothing else is known, because Mini Host starts many jobs |
| `app_name` | The name of that app in Applications |
| `programs` | At most five names of what really runs, the best one first: from the process tree, or from the plist for a job that does not run. A program that only starts another one is not named: a signed starter, `timeout`, `op`, `uv`, or `uvicorn`, which gives its app. The script of a shell comes last. Missing when only such a program is known, and for a job that runs when the process list was not read or does not have it |
| `images` | Container images. Not sent today: the CLI has no right to ask Docker |

A `last_exit_code` of a whole job that has not ended a run is `null`. Before, it was the 0 that `launchctl list` prints.

```json
{
  "schema_version": 1,
  "checked_at": "2026-12-21T08:45:00Z",
  "host": "noa-mini",
  "status": "green",
  "core_count": 14,
  "metrics": {
    "load1": 4.2,
    "load5": 3.8,
    "load15": 3.5,
    "swap_used_mb": 1228.8,
    "swap_total_mb": 3072.0
  },
  "checks": {
    "passes": [
      "com.noa.models loaded, last exit 0",
      "1Password Connect answers on the tailnet"
    ],
    "failures": []
  },
  "disks": [
    {
      "id": "fast",
      "volume": "Projects",
      "bus": "Thunderbolt",
      "link": "Thunderbolt 3, 40 Gb/s",
      "owners_enabled": true,
      "mounted": true,
      "ok": true
    }
  ],
  "tailnet": [
    {
      "name": "noa-mini",
      "ip": "198.51.100.10",
      "interface": "utun4",
      "running": true,
      "accept_routes": false
    }
  ],
  "groups": [
    {
      "id": "family",
      "title": "Workload clusters / Home backup",
      "rows": [
        {
          "id": "user:com.noa.backup",
          "name": "com.noa.backup",
          "domain": "gui/501",
          "is_stage": false,
          "is_root": false,
          "running": true,
          "last_exit_code": 0,
          "last_exit_text": "0",
          "log_path": "/Users/noa/Library/Logs/home-backup.err.log",
          "can_kickstart": true,
          "packaging": "app-starter",
          "associated_bundle_id": "so.console.minihost",
          "state": "running",
          "evidence": {"app": "so.console.minihost", "programs": ["restic", "home-backup.sh"]},
          "restarted_after_exit": null,
          "run_count": 2,
          "boot_time": "2026-12-19T03:12:08Z",
          "last_result": {"seen_at": "2026-12-21T07:10:02Z", "status": "ok", "exit_code": 0, "before_restart": false},
          "day_runs": [
            {"from": "2026-12-21T07:09:01Z", "to": "2026-12-21T07:10:02Z", "end": "2026-12-21T07:10:02Z", "runs": 1, "status": "ok", "exit_code": 0},
            {"from": "2026-12-21T07:09:01Z", "to": "2026-12-21T07:10:02Z", "runs": 1, "status": "running", "exit_code": null}
          ]
        }
      ]
    }
  ],
  "pending_scripts": [
    {
      "name": "caddy-apply.sh",
      "path": "/Users/noa/.local/state/noa/minihost-root/caddy-apply.sh",
      "reason": "estate_root_pin_update"
    }
  ],
  "errors": []
}
```

### `minihost doctor`

Deep read-only diagnostic check across every host plane.

- Flags: `--section <disks|tailnet|jobs|rootwall|codesign|packages|backups|dotfiles|littlesnitch|secrets|all>`, `--vm-target <lume-vm-name>` (physical disk and `restic-repo` checks report `vm-skipped`, never `pass`), `--no-sudo` (skip optional `sudo -n estate-root verify` and read git `payloads.manifest` instead), `--login-items` (opt-in System Settings GUI scrape), `--speed-dir <dir>` (opt-in F_NOCACHE disk throughput test), `--json`.
- Checks run:
  - Internal disk usage `<80%`, fast disk Thunderbolt 3 link + `Owners: Enabled`, backup disk encrypted volume mounts.
  - Isolation: the Tailscale service client lists no isolated host, else `fail`, `device_isolation_violation`. The app client listing one is a `pass` with `known_exception`, see [FLEET-DESIGN.md](FLEET-DESIGN.md#a-host-that-is-kept-apart). A client that gave no answer is `not read`: a `warn` for the service, a `skip` for the app.
  - Each Tailscale client that the settings name runs, with its own address, `accept-routes=false`, no default route over it, and a way back to a peer.
  - 1Password Connect, when it is set up: its jobs run and its `/heartbeat` answers.
  - Duplicate launchd jobs (wrapper and starter dereference, vendor prefixes skipped), stale plist leftovers (`.prev`, `.retired` in `/Library/LaunchDaemons`), and `[jobs.unmanaged_allowlist]` coverage for the jobs of others.
  - `systems.json` registry coverage and naming compliance.
  - Root-wall ownership/mode chain on world-traversable dirs under `/usr/local/libexec/mini-root/` and `/var/log/mini-root/`; optional `sudo -n /usr/local/libexec/estate-root verify` (skipped with a warning if `--no-sudo` or grant absent; `0700` dirs like `restic-secrets` are noted as root-only).
  - Developer ID `ABCDE12345` codesign checks on managed apps and starters, plus `AssociatedBundleIdentifiers`.
  - Read-only `chezmoi status` and Little Snitch app/extension presence (never reads `.xpl`).
- Exit codes: `0` all pass, `1` warning/fail check found, `2` probe error.

### `minihost plan`

Computes desired-vs-live drift from `minihost.toml` with zero side effects.

- Flags: `--target <disks|network|users|packages|jobs|rootwall|all>`, `--json`.
- Classifies every step with `privilege` (`user`, `estate-root`, or `human_gate`) and `rollback_kind` (`user-backup`, `estate-root-slot`, `caddy-wall-self`, `job-inverse`, or `none`).
- Orders `caddy-wall` last and rejects duplicate writes to the same root slot (`duplicate_root_slot`).
- Ignores entries matched by `[jobs.unmanaged_allowlist]`.
- `notes` has the steps that change only how macOS shows a job and that Mini Host cannot do itself (a missing `AssociatedBundleIdentifiers`). They have the fields of a step, `apply` skips them, and with notes alone `diff_empty` is true and the exit code is `0`.
- `command_hint` runs as it is: a full path, and only words that the tool takes.
- Exit codes: `0` zero drift, `1` drift present (plan non-empty), `2` invalid config or unreadable state.

### `minihost apply`

Converges the host toward `minihost.toml`. Dry-run is the default; pass `--apply` to mutate. Never runs unattended.

- Flags: `--dry-run` (default), `--apply`, `--plan-id <id>` (required with `--apply`), `--target <scope>`, `--json`.
- `--dry-run --json` has the answer of `minihost plan` in `plan`. It is absent when another run holds the lock or a change is open, because no plan is made then.
- Plan confirmation: `plan_id` is a deterministic SHA-256 prefix over host, target, and step content (including desired and live values), with no timestamp. When `--apply` runs without `--plan-id`, it prints the plan and refuses (`plan_id_required`, exit `3`) with the exact command to run. When the rebuilt plan differs from `--plan-id`, nothing runs (`plan_id_mismatch`, exit `3`).
- Transaction behavior: checks `apply.lock` and unfinished tx journals, runs `sm-apply` preflight gates (disks, tailnet, brew lock, `estate-root` verbs, duplicate root slot, active CI jobs, codesign), acquires `apply.lock`, backs up user files to `~/.local/state/minihost/backups/<run_id>/`, journals each step in `~/.local/state/minihost/tx/<run_id>.json`, executes steps (`caddy-wall` last), runs post-apply probes, and rolls back automatically on any failure (including a partial first-step write). When automatic rollback skips `rollback_kind = "none"` steps, they appear in `not_reverted` and text output prints `not reverted (nothing was undone): ...`.
- Exit codes: `0` converged or dry-run ok, `2` config error, `3` preflight/guard/lock refusal, `4` failed and rolled back (or `partial_failed`), `5` `human_gate` required.

### `minihost rollback`

Undoes a `partial_failed`, killed, or `rolling_back` transaction from its persisted journal (`~/.local/state/minihost/tx/<plan_id>.json`). Dry-run is the default; pass `--apply` to revert.

- Flags: `<plan_id> | --latest`, `--dry-run` (default), `--apply`, `--plan-id <id>` (required with `--apply`), `--ack-reset` (only to archive a `partial_failed` journal after manual recovery), `--json`.
- Plan confirmation: `--apply` requires `--plan-id` matching the target journal `plan_id`; otherwise it prints the rollback plan and refuses (`plan_id_required` or `plan_id_mismatch`, exit `3`) with the exact command to run.
- Behavior: walks applied/in-progress journal entries in reverse order. User entries restore from `~/.local/state/minihost/backups/<run_id>/`. Root slot entries invoke `sudo -n /usr/local/libexec/estate-root rollback <slot>`. Root job state entries run inverse `job`/`subjob` calls. Post-commit Caddy downgrades and sudoers changes are never run; they emit exit `5` (`human_gate`). Releases `apply.lock` only after every revert succeeds (`rolled_back`).
- Exit codes: `0` rolled back or dry-run ok, `2` missing/corrupt journal, `3` refused (lock held by live PID, the command of the killed run still lives, or committed Caddy downgrade), `4` rollback failed (journal stays `partial_failed`), `5` `human_gate` required.

`--json` shape: `{ "schema_version": 1, "plan_id": "...", "final_state": "rolled_back", "reverted": ["s2", "s1"], "not_reverted": ["s3"], "human_gate": null, "error_code": null }`. Steps with `rollback_kind = "none"` appear in `not_reverted` (omitted when empty), never in `reverted`, and text output prints `not reverted (nothing was undone): ...`.

### `minihost upgrade`

Controlled layer-by-layer upgrades with a mandatory pre-upgrade APFS snapshot.

- Flags: `--layer <brew|agents|ollama|macos|all>`, `--dry-run` (default), `--apply`, `--skip-snapshot` (refused for `brew`, `macos`, and `all` in production), `--json`.
- Behavior:
  - Calls `snapshot-now.sh` before mutating packages or OS.
  - Snapshot rollback (`H29`) covers `brew`, `agents`, and `ollama` layers only.
  - `macos`: checks `softwareupdate -l` and stops with exit `5` (`human_gate`) because macOS writes to the sealed system volume (SSV), which local APFS snapshots cannot roll back.
- Exit codes: `0` upgraded or nothing to do, `2` usage/error, `3` refused (missing snapshot, brew lock, or `apply.lock`), `4` upgrade failed and rolled back, `5` `human_gate`.

### `minihost restore`

Phased rebuild from zero, from the settings alone. By hand before it: the first start of macOS, Homebrew, the sign-in to 1Password, the settings folder and this binary. A step that needs a person stops with exit `5`, the code of its gate (`HG-01` and on) and one command. Try it on a macOS virtual machine first, with `--vm-target`.

- Flags: `--vm-target <lume-vm-name>` (appends `-rehearsal` to computer name and local hostname, reports hardware-only checks including `autorestart` and `doctor` disk probes as `vm-skipped`), `--phase <system|users|network|disks|secrets|packages|daemons|verify|all>`, `--dry-run` (default), `--apply`, `--json`.
- Ordered phases:
  1. `system`: names of the Mac, time zone, power, and FileVault and auto-login as the settings say.
  2. `users`: the accounts and groups of the settings, then `sshd` with keys only.
  3. `network`: the address, then each Tailscale client. Its install and its login are gates.
  4. `disks`: room on the start disk, then each outer disk with its cable, its encryption and its owner.
  5. `secrets`: the files of 1Password Connect are there and it answers, before any daemon starts.
  6. `packages`: with `--vm-target` first a gate for free space (`HG-16`) and a small list, then `brew bundle` with a check that names each item that is not installed, and the dotfiles.
  7. `daemons`: `estate-root` and its files, then the jobs of the settings.
  8. `verify`: `doctor`, `status`, `topology`, and one file back from the backup.
- Exit codes: `0` restore complete with `secrets_ready` and `doctor` pass (`I9`), `2` error, `3` refused, `4` phase failed, `5` paused in `awaiting_human` (`human_gate`). When the reader of stdout or stderr is gone, `--apply` goes on and ends with its real code, not with `141` (SIGPIPE): `0` can then mean a good run whose report is lost. A dry run still ends with `141`.
- Dry-run probes read-only and writes no lock, journal, or state file. It exits `0` when every check passes and `1` when any gate or failure is pending, or when an unfinished run would stop `--apply` (a `NOTE` line has the `rollback` command). It exits `3` when the command of a killed run still lives.
- While a `packages` command runs, stderr shows its progress and `pkg-<step>.log` in the state folder keeps the full output. stdout has only the report, so `--json` stays valid. `--quiet` turns the progress off.
- `--apply` keeps progress in `~/.local/state/minihost/restore-state.json`. Each phase that mutates takes `apply.lock` and writes one `tx/restore-*.json` journal with `rollback_kind = "none"` steps (restore steps are forward-only and idempotent). A finished phase is skipped, except its security steps (FileVault, power, auto-login, accounts, keys-only sshd, Connect credential files, `estate-root`, root wall), which every run checks first. `--phase daemons` exits `3` (`secrets_not_ready`) until the `secrets` phase has passed.

### `minihost topology`

Draws the map of the settings with what is true now: machines, disks, ports, systems and the links between them. The block `network` has the live part: internet, delay, speed, DNS, Wi-Fi points, Tailscale peers and tunnels, each with its `source`. The types stand in [SYSTEM-DESIGN.md](../SYSTEM-DESIGN.md#types-by-group).

- Flags: `--ascii` (default), `--json`, `--dot`, `--peers`, `--no-network` (skip live WAN/DNS/mesh/tunnel collection), `--speed-test` (run opt-in `/usr/bin/networkQuality -c` and refresh the 6h cache), `--system <id>`.
- Exit codes: `0` all edges healthy, network checks green, and every isolation rule kept; `1` degraded node/edge, degraded DNS/WAN/tunnel, or stale speed cache; `2` probe/parse error, also a router that gave nothing (blind mesh). A bad page of the router is asked for once more after 3 seconds. A router that is not set up on this host changes no exit code. `dot_not_read` and `dnssec_not_read` say that the setting came back empty, so `false` is not "off".
- `network.private_networks` lists the private networks of this Mac. Each has `id` (stays the same, names nobody), `kind` (`tailscale`, `wireguard`, `vpn`), `name`, `state` (`on`, `off`, `signed_out`, `unread`), `clients` (of Tailscale: `homebrew`, `app`), `members`, `members_readable`, `is_way_out` and `read_at`.
  - A client of Tailscale that does not run has no entry. One tailnet in both clients is one entry. `name` is the one of the organisation. A name with an e-mail address or a network address in it is never told: a tailnet is `Personal` then, a VPN is `VPN`, and a member is `Device`. Two with one name get a number, as in `Personal 2`.
  - A member has `id` (stays the same, also when two have one name), `node`, `is_this_mac`, `online`, `path` (`direct`, `relay`), `rtt_ms`, `last_seen` and `os`. `on_lan` says if it comes from this LAN, and is left out when its way does not say it. `same_spot` names the members that come from the same public address. No address of a member is told there. Rented exit nodes are no members.
  - WireGuard and VPN apps come from `scutil --nc list`, so their members cannot be read. No program of their maker is called.
- `network.way_out` is `own`, `private` (one network has `is_way_out`) or `not_known`, from the routes of this Mac only: a tunnel with more than three quarters of the public IPv4 addresses is the way out, one with less than a tenth is not. In between, without a route for most of them, with two tunnels and no sign whose route it is, or with a tunnel while a Tailscale client gives no answer, it is `not_known`.

### `minihost import`

Read-only generator (Phase 1c) that inspects the live Mac and prints a complete `schema_version = 2` `minihost.toml` draft to stdout so desired state matches reality before any `apply`.

- Flags: `--section <host|devices|storage|packages|jobs|tailscale|dns|tunnels|caddy|connect|users|littlesnitch|system|all>` (comma-separated, default `all`), `--include-unmanaged` (list allowlisted vendor/Nix plists as comments), `--lsrules <path>` (optional user-exported Little Snitch JSON rule file; never reads `.xpl`), `--json` (emit structured draft plus `warnings[]` and `todo_refs[]`).
- Secret hygiene: runs `scanSecrets` and indentation-based launchd environment scrubbing before printing any byte to stdout. Never reads a file on the protected list: secrets of the web server, tokens, credentials of 1Password, addresses with a secret in them, or `.xpl`. Any credential whose 1Password item cannot be inferred emits an explicit `op://` placeholder with the vault `TODO`, then `<section>/<field>`, and exits `1`.
- Exit codes: `0` complete draft emitted with zero warnings or `op://` TODO placeholders, apart from the one warning for what is not set up; `1` draft emitted with partial-probe warnings or `op://` TODO placeholders; `2` fatal error or secret-guard trip.

Where each section comes from. All of it only reads and needs no root. A file or script that `host-tools.toml` does not name is left out, with a warning.

| Section | Read from | Secret rule |
|---|---|---|
| `[host]` | `scutil`, the time zone, `ipconfig`, `fdesetup status`, the auto-login setting | No secrets |
| `[[devices]]` | `tailscale status --json`, the ssh aliases, `runnerpool nodes --json` | SSH keys as `op://` only |
| `[storage.*]` | `df`, `diskutil`, `system_profiler`, `tmutil destinationinfo` | The key of a disk as `op://` only |
| `[packages]` | `brew bundle dump`, `mas list`, `uv tool list`, `cargo install --list`, `npm ls -g` | No secrets |
| `[[jobs]]` | The plist files of the user and the system, `launchctl list`, `launchctl print` | Environment blocks are stripped, a protected file is a path only |
| `[network.*]` | Both Tailscale clients, `scutil --dns`, the router, the config of the tunnel and of Caddy | Tokens and logins as `op://` only. `secrets.env` is never read |
| `[secrets.onepassword_connect]` | `stat` on its files, and its `/heartbeat` | The files are never opened |
| `[[users]]` and `[[groups]]` | `dscl`, `id` | `password_ref` as `op://` only |
| `[firewall.little_snitch]` | Is the app there, and an export that you name with `--lsrules` | Never reads `.xpl` |
| `[system_settings*]` | `pmset -g`, `fdesetup status`, `sysctl`, the names of the files in `/etc/sudoers.d` | The content of a sudoers file is never read |
| `[root_wall]`, `[[checks]]`, `[monitoring]`, `[backup]`, `[app]` | The settings that are there already, `codesign` | No secrets |

### `minihost device`

Fleet lifecycle commands operating on `[[devices]]` in `minihost.toml` using state machine `sm-device` (`planned`, `joining`, `joined`, `draining`, `removed`).

#### `minihost device list` (Phase 1c, read-only)

- Flags: `--role <host|client|runnerpool-node|runnerpool-hub>`, `--state <planned|joining|joined|draining|removed>`, `--include-removed`, `--live` (correlate with `tailscale status --json`, `ssh -G`, and `runnerpool nodes --json`), `--json`.
- Exit codes: `0` all listed devices match desired state and are reachable (or `--live` omitted); `1` offline, degraded, `joining`, or `draining` device found; `2` invalid config, or a probe that gave no answer.
- `online` is left out when nobody could say it: Tailscale gave no answer, or one that is no JSON, and the error stands in `errors`. The table says `not read` then. An entry of Tailscale whose key ended never counts, so a machine that joined again is found by its live one.
- `isolation_rules[].status` is `ok`, `violated` or `not_read`, here and in `topology`. It is `ok` only when the Tailscale service, the routing table and `fleet.json` (if there is one) were all read. `reason` names what was not. Without `--live` nobody asks, so a rule is `not_read`, and the exit code stays `0`.

`minihost device list --live --json` schema:

```json
{
  "schema_version": 2,
  "checked_at": "2026-12-21T11:00:00Z",
  "devices": [
    {
      "id": "mini",
      "role": "host",
      "roles": ["host", "runnerpool-hub"],
      "state": "joined",
      "tailnet": "home-example.ts.net",
      "tailscale_name": "noa-mini",
      "tailscale_ip": "198.51.100.10",
      "ssh_alias": "mini-noa",
      "ssh_user": "noa",
      "online": true,
      "primary_host": true,
      "expected_services": ["com.noa.host.caddy", "com.noa.host.1password-connect", "so.console.runnerpool"]
    },
    {
      "id": "air",
      "role": "client",
      "roles": ["client", "workstation"],
      "state": "joined",
      "tailnet": "home-example.ts.net",
      "tailscale_name": "noa-air",
      "tailscale_ip": "198.51.100.12",
      "ssh_alias": "air",
      "ssh_user": "noa",
      "online": true,
      "primary_host": false,
      "expected_services": ["so.console.runnerpool"]
    },
    {
      "id": "build-mini",
      "role": "runnerpool-node",
      "roles": ["runnerpool-node", "runnerpool-hub"],
      "state": "joined",
      "tailnet": "work-team.ts.net",
      "tailscale_name": "build-mini",
      "tailscale_ip": "198.51.100.20",
      "ssh_alias": "build-mini",
      "ssh_user": "admin",
      "online": false,
      "primary_host": false,
      "expected_services": ["so.console.runnerpool"]
    }
  ],
  "errors": []
}
```

#### `minihost device add` (Phase 2, dry-run default)

- Flags: `<id> --role <role> --tailscale-name <name> --ssh-alias <alias> [--tailnet <name>] [--tag <tag>]... [--ssh-user <user>] [--ssh-key-ref <op://...>] [--runnerpool-join --hub <url>] [--dry-run | --apply] [--json]`.
- Preflight guards: refuses duplicate active ID (`device_already_exists`, exit `3`), a protected name with `--apply` (`device_is_protected`, exit `3`), `apply.lock` or unfinished tx (`apply_lock_held` / `unfinished_tx_exists`, exit `3`), a host or network that an isolation rule keeps apart (`device_isolation_violation`, exit `3`), or any non-`op://` auth key or SSH key reference (`2`).
- Join steps (`planned -> joining -> joined`):
  1. Write the `[[devices]]` entry with `state = "planned"` (or `replan` an archived `removed` entry) and persist transaction backup.
  2. Tailscale login and tag using `op://` auth key ref only (for your own tailnet); emit exit `5` (`human_gate`) if interactive login, device approval, the tailnet of somebody else, or ACL policy edit is needed.
  3. Provision SSH key reference and `~/.ssh/config.d/<alias>.conf`; emit exit `5` if initial remote SSH bootstrap or keys-only hardening needs the owner's hand.
  4. Optional Runnerpool join (`--runnerpool-join --hub <url>`); emit exit `5` if a remote root pf anchor or pairing token approval needs the owner's hand.
  5. Verify Tailscale reachability, SSH login, and Runnerpool admission before writing `state = "joined"`; on failure (`join_fail`), roll back partial local files and return `planned` (exit `4`).
- Exit codes: `0` joined or dry-run ok, `2` usage/config/raw secret, `3` refused (duplicate, lock, isolation), `4` join failed and rolled back (`device_join_unverified`), `5` paused at human gate.

#### `minihost device remove` (Phase 2, dry-run default)

- Flags: `<id> [--force-drain-timeout <dur>] [--dry-run | --apply] [--json]`.
- Preflight guards: refuses unknown device (`device_not_found`, exit `2`), primary Mini host (`device_is_primary_host`, exit `3`), a device with a protected name (`device_is_protected`, exit `3`), or `apply.lock` / unfinished tx (`3`).
- Remove steps (`joined -> draining -> removed`):
  1. Cordon and drain workloads (`runnerpool drain` when enrolled); refuse to revoke while jobs remain active (`device_busy`, exit `3`).
  2. Revoke Tailscale node in your own tailnet (or pause with exit `5` `human_gate` when the tailnet belongs to somebody else).
  3. Revoke SSH key and remove `~/.ssh/config.d/<alias>.conf` (backed up in `~/.local/state/minihost/backups/<plan_id>/`).
  4. Archive the `[[devices]]` entry with `state = "removed"` and `archived_at` (never delete history).
  5. On failure before commit (`revoke_fail`), uncordon Runnerpool, restore backed-up SSH/manifest state, and return to `joined` (exit `4`).
- Exit codes: `0` removed or dry-run ok, `2` device not found / bad args, `3` refused (primary host, busy, lock), `4` revoke failed and rolled back (`device_revoke_incomplete`), `5` paused at human gate.

### `minihost fleet status`

One answer for every node of the fleet, with the shape and the exit codes in [FLEET-DESIGN.md](FLEET-DESIGN.md#the-answer-of-minihost-fleet-status---json). It reads the Mini, a node with `fleet_access` (`jobs` over SSH, `runnerpool` from the Hub), and asks Watchkeeper about an isolated host. It never connects to an isolated host.

- An isolated host is `isolated` with `alive` true or false, `as_of` (when it was last heard, null for never) and `read_at`. It needs `[fleet] watchkeeper_url` and the key file `~/.config/minihost/fleet-watch-key`, see [FLEET-DESIGN.md](FLEET-DESIGN.md#the-work-gateway-and-the-key-for-watchkeeper).

- `--node <id>` reads one node. `--last` prints what the last run saved, reads no node and writes nothing.
- `--mini-status -` takes an answer of `minihost status --json` on standard input. It is used when the schema and the host fit, it is less than 5 minutes old and not from the future, and it has at most 1 MB. Else the CLI reads the Mini itself.
- `use` of a node says what its programs used, when the owner turned that on with `minihost fleet push <node> --measure on --apply`. `off` turns it off. Both change one file on the node and copy nothing, and without `--apply` they only say what they would do. See [FLEET-DESIGN.md](FLEET-DESIGN.md#measured-use-of-the-air).
- It writes one file per node in `~/.local/state/minihost/fleet/`, mode 0600, and removes the file of a node that left `minihost.toml`.
- Exit `0` when no node is `old`, `refused` or not alive, Watchkeeper did not refuse the key, and no job of a node that is `up` failed. Exit `1` otherwise. Exit `2` when the config is refused, or this Mac cannot prove that it is the `primary_host`. With `--json` the answer then has no nodes, and `errors` says why. An `unread` node changes nothing.

### `minihost add` and `minihost added`

This Mac reads another Mac or Linux machine over SSH, with a key that can run one reading script and nothing else. The design and the reasons are in [OTHER-MACHINES.md](../../app/docs/design/OTHER-MACHINES.md), the states in [STATE-MACHINES.md](STATE-MACHINES.md#13-add-a-machine-sm-add).

- `add noa@kitchen-mac` is for a person in Terminal, and may be run again to repair. ssh asks about the host key and for the password. Exit `0` it can be read, `2` wrong words, `3` refused by the settings or already in the list with another user, `4` it did not work.
- `add ask <host>` says without a key what answers: `known`, `other`, `no_name`, `no_answer`, `no_ssh` or `barred`. `kind` is `linux` when the greeting names Ubuntu, Debian or Raspbian. A Mac and many Linux systems say only OpenSSH, so then `kind` is empty and the state is `known`.
- `add check <id or user@host>` reads once and says `ready`, `no_key`, `no_name`, `no_answer`, `refused`, `host_changed`, `script_gone`, `script_changed`, `script_old`, `not_held` or `barred`. `undo` is empty but for a key that was not held. An answer that came only in part is `no_answer` here, and `bad_answer` in `added`.
- `add forget <id>` deletes our key and the machine on this Mac: `forgotten` or `unknown`. `undo` names what to delete on the other machine.
- `added` reads all machines side by side, each for 8 seconds at most, all of it for 18. `--last` gives the kept answers and connects to nobody. A machine whose script is from an older Mini Host is `up`, with a gap that says so. A number that was not read is left out. An app names its 20 largest programs, and its sums count all of them.
- Exit codes of `ask`, `check` and `added`: `0` good, `1` something needs a look, `2` wrong words or settings that cannot be used, `3` refused by the settings. The JSON is there with `0`, `1` and `3`.
- The isolation rules come first: the name, then each address that it leads to, also those that Tailscale lists for a barred name. ssh gets the address that was checked. Settings without `host-tools.toml` refuse as in `device add`. A Mac without any settings may add machines: nothing of the settings is changed by it.
- Files: `~/.local/state/minihost/added/<id>.json` has the machine and its last answer, `<id>.hosts` its host key.

### `minihost things`

Everything Mini Host can tell about a home: ports, sites, the network, virtual machines, power, backup copies, updates and use over time. It only looks.

- The readers run side by side, each in a process of its own with its own limit (`--timeout`, 45 seconds). A panic, or a reader that does not end, becomes a gap, and the others go on. A stack overflow cannot be caught in Go. It ends the process, so it costs that one reader and becomes a gap too. At the limit a reader is asked to give what it has, 3 seconds later it is killed.
- `--only` takes the names of readers with commas. `things read <reader>` is what `things` starts for each one. It prints the raw answer of that reader.
- The text has groups, one line for each thing, and what could not be read at the end. "(a guess)" and "(old)" stand behind a fact that is one.
- `--json`: `schema_version` (1), `at`, `readers` (`reader`, `ok`, `took_ms`), `things` and `gaps`, in the shape of `internal/things/things.go`.
- The text shows only programs above 1 second of processor time, the 15 busiest, and how many more there are. The JSON has all of them.
- This Mac is found by its own IP addresses and its local host name, because macOS can hide hardware addresses. A hidden or made up hardware address is never an ID: a thing that says no name then goes by its IP address, and a gap says that nobody can know if it is new.
- This machine is `machine:this` in all of them. `on` says that a port, a disk or a virtual machine stands on it, `needs` names the port of a site, and the fact `machine` names the machine of a copy. A port in `needs` that nobody of this user listens on is not in `things`, and a gap says so.
- What `minihost.toml` does not name is a gap with the key to add, and never an empty answer: no `caddyfile`, no `cloudflared`, no `[[things.restic]]`.
- `machines` shows what the last `minihost fleet status` saved about the other machines, as `--last` does: no connection, no key. The ID is `machine:<id in minihost.toml>`. `state` is as new as the last try, every other fact as the last good answer. When exactly one thing on the home network has the `tailscale_name` of a machine as the first part of its host name, both are one thing, and `same_machine` says that this is a guess.
- `[[things.cluster]]` names machines of `[[devices]]` that work as one. The reader `machines` gives one thing `cluster:<name>` with the fact `agree` (told), and `on` of each of its machines is that ID. A machine stands in one cluster. What cannot be is a gap: no name, an unknown machine, this Mac, more to agree than there are.
- `[[things.service]]` says what a service of this home is: `title`, `line` (what it is for, up to about 26 letters fit the panel) and `sign`, each may be missing. `name` is the one in `services` of `minihost topology --json`, which hands the three words on. A name that is no service there changes nothing, and a known logo stays.
- `sign` of `[[things.service]]` is one of `assistant`, `backup`, `build`, `checks`, `database`, `files`, `gear`, `home`, `key`, `model`, `notes`, `photos`, `solar`, `terminal`, `web`. Another word is the gear.
- `use` gives the network of the last seven local days too: one thing `use:<date>` for each day with a sample, with `network_in`, `network_out` and the part of the day that was measured. `use:week` has `first_sample`, the time of the oldest sample, and a program has `network_in_week` and `network_out_week`. A day without a sample is not there, and never 0.
- Exit `0` when at least one reader gave an answer, also one with only gaps. Exit `2` for wrong use or settings that are not valid, `4` when no reader worked, or when Ctrl-C or `SIGTERM` stopped it. Then the text says so and the JSON has `"stopped": true`.
- An old measurement of free space, free memory or power raises no warning. Every other warning stays until something new is known: a restore test that failed warns until a later one passes, and says how long ago it was. A disk that is not in the newest sample with disks is not listed.

`things sample` takes one sample for the use over time and stores it. The first one of a day also makes old days small. The app runs it every 5 minutes, and every 15 minutes on battery. No job is installed. Two samples that are more than 20 minutes apart leave a gap. Exit `0` when a line was written, else `4`, also when a signal stopped it. The first counters alone make no line.

State, only for this user: `~/.local/state/minihost/found.json` and `~/.local/state/minihost/use/`.

Settings in `minihost.toml`, all may be missing. An older `minihost` refuses a file with a part or a key that it does not know, `machine` too. So install first and add it then.

```toml
[things]
caddyfile = "~/.caddy/Caddyfile"
cloudflared = "~/.cloudflared/config.yml"
ups = "ups@localhost"       # name for upsc of Network UPS Tools
[[things.restic]]
name = "restic"
place = "itself"            # itself, home or far
log = "/var/log/mini-root/restic-backup/restic-backup.log"
test = "~/restore-tests.md" # a date and PASS or FAIL in each line, may be missing
[[things.restic]]
name = "laptop"
place = "home"
machine = "laptop"          # id in [[devices]] of the machine that is saved, leave it out for this Mac
log = "~/Library/Logs/laptop-backup.log"
[[things.cluster]]
name = "Lab cluster"
machines = ["node-1", "node-2", "node-3"] # ids in [[devices]]
agree = 2                   # how many have to be up so that it works, may be missing
[[things.service]]
name = "solar-api"          # as in `services` of `minihost topology --json`
title = "Roof power"
line = "What the roof gives today"
sign = "solar"
```

### `minihost apps`

What runs on this Mac, one row for each app, with its programs, ports, jobs and web addresses. It only looks: it starts `ps`, `lsof`, `launchctl`, `sysctl`, `vm_stat` and `df`, reads a few files, and connects to nothing.

- `--timeout` (10 seconds) is for the whole look. Each source has its own shorter limit, 2 to 6 seconds, and all are asked at the same time. One that fails is a gap, and the others still answer.
- `--json`: `schema_version` (1), `at`, `machine`, `apps` and `gaps`, in the shape of `internal/apps/apps.go`. A number of `machine` that was not read is not there. Lists are never null.
- A program belongs to the first of these that is there, for itself and then for each program above it that started it: the outermost `.app` it lies in, its launchd job, its dev server. The search ends at launchd, at a new terminal session, at a shell or an app of a terminal, and at a parent that is younger than its child, because its number was used again. When nothing is found, all programs with the same name are one app.
- `kind`: `app` for a `.app`, `service` for a job of launchd and for every other program, also one that a person started in a terminal, `dev` for a dev server, `system` for macOS. All of macOS is one row, `system:macos`, also Safari, Mail and other apps that lie in `/System`. A job of the person that runs a program of macOS is a service, and so is a program in `/usr/bin` or `/bin` that holds a port, such as `ssh`.
- A dev server is `node`, `bun`, `deno`, `python`, `ruby`, `php` or `go run` that listens on a port, and that neither a job nor an app runs for itself. `folder` is the nearest folder above its work folder with `.git`, `package.json`, `go.mod` or `pyproject.toml`. Only the home folder counts, without `~/Library` and hidden folders. In Desktop, Documents, Downloads, Pictures, Movies and Music macOS would ask the person, so there the work folder itself is taken. An app that lies there, or on another disk, has its name in its ID, because its `Info.plist` is not read.
- `id` is `app:<bundle ID>`, `job:<ID of the job>`, `dev:<folder>`, `program:<name>` or `system:macos`. Two rows can have the same `name`, never the same `id`.
- `jobs` has IDs as in `minihost status --json`. `sites` are the names of the Caddyfile and of the tunnel in `[things]` that lead to a port of the app. A pattern such as `*.noa.home` is left out.
- `scope` of a port is `local` when only this Mac can come in, else `home`, also for an address of Tailscale. A port with more than one address stands once, with the one that lets the most in.
- `guesses` names what was worked out: `name` when it comes from a job or a program and no `.app` and no `[[things.service]]` says it, `folder` always, `sites` when programs of two apps hold the port. A job is read from launchd and never a guess.
- `cpu_pct` is the number of `ps` as a part of all cores together, for the last seconds up to a minute. The one of `machine` is their sum, without the kernel. `memory_bytes` is the resident size of `ps`: programs of one app share some of it, so the sum can be a little high, and what macOS has compressed is not in it.
- Not listed: a program under 100 MB and 0.5% with no port, job or address, and what does not fit into 60 rows. A gap says how many.
- No argument of a program, no path but `folder`, and no name of the user is in the answer. A program can write anything over its name, so only its first word is taken.
- Exit `0` with an answer, `2` for wrong use or settings that are not valid, `4` when `ps` gave nothing, or when Ctrl-C or `SIGTERM` stopped it.

### `minihost storage`

Tells what fills the inside disk. `storage` and `storage measure` only look. `storage clean` removes folders, and only with `--apply` and the id of a list.

`minihost storage [--json]` gives the kept sizes, with the free space and the open folders of now. `minihost storage measure [--json]` reads each place that was not tried today, one after the other.

- The app starts `storage measure` once a day, after 02:00 local time, and at once on the first day. It runs at the lowest priority with 60 seconds for each place. One that ran out of time gets double at its next try, up to 8 minutes, and goes back to 60 seconds when it fits into that. Each size is kept at once, so a measurement that was stopped (Ctrl-C, `SIGTERM`, or the app ended) goes on later.
- The places are a fixed list in `internal/storage/places.go`: caches, simulators, AI models, libraries, virtual machines, logs of agents. `[[storage.places]]` adds more. A place inside another one counts only by itself, and a file with names in two places counts in the first. No link is followed and no other disk is read.
- Three kinds: `again` (a program makes it again), `costly` (a long download or work), `only` (the only copy). What nobody is sure of is `only`. So are the work folders of Codex, Cursor, Conductor and Orca, always.
- A place from the settings has the kind that stands there, for the place as a whole, and `only` when none stands there. When you call a place `again`, Mini Host believes you and does not look for unsaved work in it. A place that is `costly` or `only` in the fixed list stays so, and so does each folder in it, whatever the settings say.
- It starts one program, `lsof`. It opens no file in a place: it lists folders and reads sizes and times. It starts no git and reads no git data. In a `.git` folder only the time of the last write counts as use.
- In use: a program of this user has the folder open or works in it, or a file in it was written or read in the 24 hours before the measurement. `is_use_known` is false when `lsof` gave no answer: then everything counts as in use, `unused_bytes` is 0 and there are no `unused_paths`. Programs of other users are not seen.
- macOS keeps some folders closed or asks the person first: Documents, Photos, Mail, the data of App Store apps and others. Without Full Disk Access they are `no_access` and nothing in them is touched.
- `not_measured` has the reason (`time` with the `limit_seconds` it had, `no_access` where Full Disk Access helps, `closed` where it does not, `link`, `error`) and the last known size with its time. The next try is `next_at`. It is never 0.
- `rest` is used space minus what has a row and minus the last known sizes. A folder that could not be opened inside a place stays in it.
- `groups` has up to three of each kind, each at least 1% of the disk. `before` is empty on the first day.
- `unused_paths` are names of folders that can be made again. One is not there when another place lies in it, such as `~/.cache` with AI models, or something that could not be seen, and `unused_bytes` does not count it then. They are for the app on this Mac: the text for a person does not have them.
- `clean` is what a clean-up can take now, as far as the last measurement and the last list know: the bytes, and each thing with its folders. `is_checked` is false when no list looked into them in the last 24 hours. Then one of them can have unsaved work.
- Exit `0` with an answer, `2` for wrong use or settings, `4` when a measurement was stopped or another one runs.

State, only for this user: `~/.local/state/minihost/storage.json`, 8 days.

`minihost storage clean [--to-trash] [--json]` checks each folder that a program makes again and gives a list with an id. It changes no folder, but it puts back what a run that broke off had moved. `minihost storage clean --apply --plan-id <id> [--to-trash] [--only <thing>]...` does what that list said. The rules in full: [RULES.md](../../app/docs/design/storage/RULES.md).

- Only the kind `again`, and only a place with a sentence for what happens the next time it is needed. Session logs, photos, chats and AI models never go, whatever the settings call them, and neither does a folder that macOS guards, also with Full Disk Access.
- A folder stays when it is open, was used in the last 24 hours (7 days for a bot), was not read as a whole, has something of another user, or has work in git that is saved nowhere else. Each doubt is a no.
- git: a commit counts as saved when a branch of a remote had it at the last push or fetch. Nobody asks the network. A remote that is a folder on this Mac must be there, have the commit now, and not be on the list itself. Stashes, commits that only the reflog knows, work trees that hang on a copy, and files that only `.git/info/exclude` names keep it. So does a `.env` or `.env.*` that git ignores. It starts git without the hooks, filters and settings of the repo or the person.
- The id works once, for 15 minutes, and only with the way to remove that the list has. Without the program `/usr/bin/trash`, which is new in macOS 15, `--to-trash` is refused.
- Right before each folder goes, all checks run again. Then it moves in one step to `~/.local/state/minihost/cleaning/`, is checked once more, and is removed there, or goes back. With `--to-trash` it goes to the Trash, which Mini Host never empties.
- Stop, Ctrl-C and the end of the app that started it end it after the folder it is at. The next list puts back a folder of which nothing was removed, when its old place is free (`put_back` counts them). Else it stays there with the state `apart`, and `from` is its old place. What a kill leaves in part stands in the next list.
- `--json` with `--apply` writes one line for each folder. The states: `ready`, `open`, `used`, `git`, `env`, `unsure`, `kept`, `moving`, `removed`, `trashed`, `changed`, `refused`, `left`, `stopped`, `apart`.
- Exit `0` done, `2` wrong use, `3` refused and nothing changed, `4` partly done.

State, only for this user: `~/.local/state/minihost/clean.json` with the last list and 20 runs. `clean.aside` is 1 MB that makes room for this record on a full disk.

`[[storage.places]]` stands with all its keys in [minihost.toml of Noa](../../examples/noa/minihost.toml). An older `minihost` refuses a file with it, so install first and add it then.

### `minihost version`

The time and the commit of the source, for example `20261222.075824-9a694d1dc`, so two builds can be put in order. A build from changed files ends in `-modified`. A build outside git says `unknown`. After it stands the release from the file `VERSION`, for example `(release 1.0.0)`.

`--json` shape: `{ "config_found": false, "config_error": "not_valid", "config_path": "...", "release": "1.0.0", "schema_version": 2, "version": "..." }`. `config_path` is the `minihost.toml` that this run would read. `config_found` is true only when every verb can load it. Otherwise `config_error` is one word: `missing`, `not_readable`, `not_valid`, or `pointer` when `~/.config/minihost/config.toml` itself cannot be used. `config_error_file` is there only when the mistake is in `host-tools.toml`, and is its path. The answer never has text of a file. The app shows this on Settings. An older CLI has none of these fields.

With settings that load, the answer has what the app itself needs: `pending_dir`, the folder of waiting scripts (`~/.local/state/minihost-app/minihost-root` when `[app] pending_dir` is empty; another path must start with `/` or `~/`, or the settings are `not_valid`), `say`, the words of `host-tools.toml`, `job_names`, from the new label of a job to the old one, and `watch_automation` when the host has one. Without them the app shows titles as the CLI gives them.

`reads` says what this CLI can read, from the oldest to the newest number: `{ "schema_version": [1, 2], "format": [1, 1] }`. `config_fit` compares them with the config folder: `ok`, `cli_too_old` (`schema_version` or `format` is newer than this CLI, or `min_cli` asks for a newer one) or `config_too_old`. With `min_cli` alone the commands still run, and a build that says `unknown` is not compared with it. The field is left out without settings, when a number cannot be read, and when another `config_error` says more.

## Deterministic error codes

| Code | Meaning | Exit |
|---|---|---|
| `disk_missing` | Required volume (`Projects` or backup target) is absent | `3` |
| `disk_usb_fallback` | The fast disk `Projects` is linked over USB instead of Thunderbolt | `3` |
| `tailnet_down` | One or both Tailscale nodes are stopped, missing an IP, or hijacking default route | `3` |
| `brew_lock_held` | Homebrew lock directory is busy or owned by a non-owner account | `3` |
| `apply_lock_held` | Another live `minihost` run holds `flock` on `~/.local/state/minihost/apply.lock` | `3` |
| `tx_already_committed` | `rollback` targeted a journal in `committed` state (refused in dry-run and apply) | `3` |
| `plan_id_required` | `apply --apply` or `rollback --apply` ran without `--plan-id`; plan printed with exact command | `3` |
| `plan_id_mismatch` | Rebuilt plan or target journal `plan_id` differs from `--plan-id`; nothing ran | `3` |
| `child_still_running` | The command that a killed `restore` started is still running; the message has the one command that ends it, or the pids when its first process has ended | `3` |
| `unfinished_tx_exists` | A prior tx journal sits in `preflight_ok`, `applying`, `verifying`, `rolling_back`, or `partial_failed` | `3` |
| `duplicate_root_slot` | One plan attempts more than one write to the same `estate-root` slot | `3` |
| `estate_root_missing_verb` | Requested root step has no allowlisted verb in `estate-root` | `3` |
| `estate_root_denied` | `sudo -n /usr/local/libexec/estate-root` returned permission denied or password prompt | `3` |
| `root_wall_gap` | Root daemon executes, sources, or logs to a non-root-writable path | `3` |
| `active_ci_job` | Runner or restic job is currently running or holds a lock | `3` |
| `bad_codesign` | Starter Mach-O failed strict codesign or `TeamIdentifier=ABCDE12345` check | `3` |
| `not_installed` | `doctor`: the signed app is not at its path, so there is no signature to check | `1` |
| `duplicate_job` | Two plists launch the same resolved program and config | `3` |
| `stale_plist_leftover` | Retired `.prev` or `.retired` plist remains in `/Library/LaunchDaemons/` | `1` |
| `script_missing` | A script that the command needs is gone or has no name in `host-tools.toml` | `3` |
| `duplicate_check_failed` | `duplicate-jobs` did not start or gave no answer that `apply` knows, so nobody can say that there are no duplicates. The text says how it ended and which command to run yourself | `3` |
| `snapshot_failed` | Pre-upgrade APFS snapshot failed; upgrade blocked | `3` |
| `half_apply_rolled_back` | First-step, mid-apply, or verify failure rolled back cleanly | `4` |
| `rollback_failed` | Rollback itself failed; journal stays `partial_failed` | `4` |
| `device_already_exists` | Active `[[devices]]` entry already exists for `<id>` | `3` |
| `device_not_found` | No `[[devices]]` entry matches `<id>` | `2` |
| `device_isolation_violation` | Requested device join breaks an isolation rule of the settings | `3` |
| `device_is_primary_host` | Refused attempt to drain or remove the primary Mini host | `3` |
| `device_is_protected` | `device add` or `device remove` with `--apply` on a device whose id, Tailscale name or ssh alias is protected, see `protected_devices` | `3` |
| `device_busy` | Device still runs active CI or daemon workloads; drain must finish before revoke | `3` |
| `device_join_unverified` | Join probe failed (Tailscale, SSH, or Runnerpool); partial changes rolled back to `planned` | `4` |
| `device_revoke_incomplete` | Tailscale or SSH revocation failed; drain rolled back to `joined` | `4` |
| `usage_or_config` | Bad arguments or configuration, for example an unknown restore phase | `2` |
| `restore_state_io` | `restore` could not read or write `restore-state.json`, the lock, or a tx journal | `2` |
| `secrets_not_ready` | `restore` refused `daemons` because the `secrets` phase has not passed | `3` |
| `restore_unverified` | Every restore phase finished but `secrets_ready` or `doctor_ok` is false | `3` |
| `restore_phase_failed` | A restore phase failed; the host is `degraded` | `4` |
| `human_gate_required` | Interactive step requires the owner (password, GUI, credentials, SSV upgrade, Caddy downgrade, sudoers, Tailscale login/ACL/external revoke, reboot) | `5` |
