# minihost State Machines

Every state, event, transition ID, action, and impossible pair below is verified against `sim/machines.py` by `sim/doc_check.py` whenever `python3 sim/run.py` runs. That holds for the first four machines, `sm-lock`, `sm-handoff`, `sm-node` and `sm-setup`.

Machines 5 and 7 to 9 are read from the code and are not in the simulator. `python3 sim/trace.py --check` compares each one with its drawing, and [TEST-MATRIX.md](../specs/TEST-MATRIX.md) shows which test covers each transition of every machine. `sm-setup` and `sm-add` are a design: no Go or Swift code follows them. The app follows `sm-node` and `sm-handoff`, and `sm-thing` in part. [FLOW-MAP.md](FLOW-MAP.md) shows for every state and move the board, the test and the way a person gets there, and lists what is missing. The last column of every States table says what the app shows.

## 1. Host lifecycle (`sm-host`)

Source: `sim/machines.py`, `internal/restore/restore.go`, `internal/upgrade/upgrade.go`

One instance per managed Mac. Tracks whether the host matches `minihost.toml`.

```text
  [fresh] --bootstrap_ok--> [bootstrapped] --plan_clean/apply_ok--> [converged]
     |                            |   |                                |  ^  |
     | restore_start              |   | apply_partial_fail/            |  |  | upgrade_start
     v                            |   | health_fail                    |  |  | (snapshot_guard)
  [restoring] <--human_gate_      |   v                                |  |  v
     |  |  ^     cleared--+       +--[degraded]<--health_fail--[drifted]  | [upgrading]
     |  |  +---[awaiting_human]      ^   |                      ^  |     |  |  |
     |  | human_gate_hit  |   |      |   +--apply_ok/rollback_ok+--+     |  |  | upgrade_fail/
     |  +-----------------+   |      |                                   |  |  | health_fail
     | restore_fail           +------+ (H36 restore_fail -> degraded)    |  |  v
     | rollback_ok (H33/H37) -> [bootstrapped]                           |  [degraded] <-+
     | restore_ok (secrets_ready && doctor_ok) --------------------------+--+
                                      (upgrading --upgrade_ok/rollback_ok--> converged)
```

### States

| State | Invariant | What the app shows |
|---|---|---|
| `fresh` (initial) | Bare macOS host before `runner` user, `estate-root`, and substrate setup | Nothing, the CLI only |
| `bootstrapped` | Base users and `estate-root` exist; desired packages/jobs not yet converged | Nothing, the CLI only |
| `converged` | Live host matches `minihost.toml` and health checks pass | Setup: Host matches desired state |
| `drifted` | Host healthy enough to run, yet `minihost plan` reports non-empty drift | Setup: the plan steps, and Apply Plan |
| `degraded` | Critical health check failed (disk, tailnet, root job) or apply/upgrade/restore left partial failure | Overview: Attention needed, or the failed jobs |
| `upgrading` | Upgrade running after APFS snapshot check; rollback covers `brew`, `agents`, and `ollama` only | Nothing, the CLI only |
| `restoring` | Phased `minihost restore` running on bare hardware or clean Lume macOS VM | Nothing, the CLI only |
| `awaiting_human` | Restore paused at an interactive human gate (exit `5`), waiting for Noa to run one staged command and re-run `minihost restore --apply` | Nothing, the CLI only |

### Events

| Event | Meaning |
|---|---|
| `bootstrap_ok` | Initial bootstrap completed with allowed `estate-root` boundary |
| `bootstrap_fail` | Initial bootstrap stopped on error |
| `plan_clean` | `minihost plan` found zero drift |
| `drift_detected` | `minihost plan` found non-empty drift |
| `apply_ok` | `minihost apply` converged all steps |
| `apply_partial_fail` | `minihost apply` failed and left degraded state |
| `health_fail` | Critical probe failed (disk missing/USB, tailnet down, daemon dead) |
| `upgrade_start` | `minihost upgrade --apply` requested |
| `upgrade_ok` | Upgrade completed and post-upgrade probes passed |
| `upgrade_fail` | Upgrade failed after starting |
| `restore_start` | `minihost restore --apply` requested |
| `restore_ok` | Restore completed and `doctor` passed |
| `restore_fail` | Restore failed mid-phase |
| `rollback_ok` | Rollback restored previous working state |
| `human_gate_hit` | Restore phase hit a step that Noa has to do by hand (exit `5`) |
| `human_gate_cleared` | Prerequisite check confirms the pending human gate completed; restore resumes |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `H1` | `fresh` | `bootstrap_ok` | `root_verb_allowed` | `record_bootstrap` | `bootstrapped` |
| `H1r` | `fresh` | `bootstrap_ok` | else | `refused_no_estate_root_verb` | `fresh` |
| `H2` | `fresh` | `bootstrap_fail` | always | `record_bootstrap_error` | `fresh` |
| `H3` | `fresh` | `restore_start` | `restore_target_ready` | `begin_restore_phases` | `restoring` |
| `H3r` | `fresh` | `restore_start` | else | `human_gate_restore_prereq` | `fresh` |
| `H4` | `bootstrapped` | `plan_clean` | always | `mark_converged` | `converged` |
| `H5` | `bootstrapped` | `drift_detected` | always | `record_drift` | `drifted` |
| `H6` | `bootstrapped` | `apply_ok` | `root_verb_allowed && disks_ok && tailnet_ok` | `mark_converged` | `converged` |
| `H6r` | `bootstrapped` | `apply_ok` | else | `refused_preflight_or_root` | `bootstrapped` |
| `H7` | `bootstrapped` | `apply_partial_fail` | always | `record_partial_failure` | `degraded` |
| `H8` | `bootstrapped` | `health_fail` | always | `record_degraded` | `degraded` |
| `H9` | `bootstrapped` | `restore_start` | `restore_target_ready` | `begin_restore_phases` | `restoring` |
| `H9r` | `bootstrapped` | `restore_start` | else | `human_gate_restore_prereq` | `bootstrapped` |
| `H10` | `converged` | `plan_clean` | always | `noop_clean` | `converged` |
| `H11` | `converged` | `drift_detected` | always | `record_drift` | `drifted` |
| `H12` | `converged` | `health_fail` | always | `record_degraded` | `degraded` |
| `H13` | `converged` | `upgrade_start` | `snapshot_guard` | `begin_upgrade` | `upgrading` |
| `H13r` | `converged` | `upgrade_start` | else | `refused_no_snapshot` | `converged` |
| `H14` | `converged` | `restore_start` | `restore_target_ready` | `begin_restore_phases` | `restoring` |
| `H14r` | `converged` | `restore_start` | else | `human_gate_restore_prereq` | `converged` |
| `H15` | `drifted` | `apply_ok` | `root_verb_allowed && disks_ok && tailnet_ok` | `mark_converged` | `converged` |
| `H15r` | `drifted` | `apply_ok` | else | `refused_preflight_or_root` | `drifted` |
| `H16` | `drifted` | `apply_partial_fail` | always | `record_partial_failure` | `degraded` |
| `H17` | `drifted` | `plan_clean` | always | `mark_converged` | `converged` |
| `H18` | `drifted` | `drift_detected` | always | `refresh_drift` | `drifted` |
| `H19` | `drifted` | `health_fail` | always | `record_degraded` | `degraded` |
| `H20` | `drifted` | `restore_start` | `restore_target_ready` | `begin_restore_phases` | `restoring` |
| `H20r` | `drifted` | `restore_start` | else | `human_gate_restore_prereq` | `drifted` |
| `H21` | `degraded` | `apply_ok` | `root_verb_allowed && disks_ok && tailnet_ok` | `mark_converged` | `converged` |
| `H21r` | `degraded` | `apply_ok` | else | `refused_preflight_or_root` | `degraded` |
| `H22` | `degraded` | `apply_partial_fail` | always | `keep_degraded` | `degraded` |
| `H23` | `degraded` | `health_fail` | always | `keep_degraded` | `degraded` |
| `H24` | `degraded` | `drift_detected` | always | `record_drift_while_degraded` | `degraded` |
| `H25` | `degraded` | `rollback_ok` | always | `restored_previous_state` | `converged` |
| `H26` | `degraded` | `restore_start` | `restore_target_ready` | `begin_restore_phases` | `restoring` |
| `H26r` | `degraded` | `restore_start` | else | `human_gate_restore_prereq` | `degraded` |
| `H27` | `upgrading` | `upgrade_ok` | always | `mark_upgraded` | `converged` |
| `H28` | `upgrading` | `upgrade_fail` | always | `trigger_upgrade_rollback` | `degraded` |
| `H29` | `upgrading` | `rollback_ok` | always | `rollback_to_snapshot` | `converged` |
| `H30` | `upgrading` | `health_fail` | always | `trigger_upgrade_rollback` | `degraded` |
| `H31` | `restoring` | `restore_ok` | `secrets_ready && doctor_ok` | `mark_restored` | `converged` |
| `H31r` | `restoring` | `restore_ok` | else | `refused_restore_unverified` | `restoring` |
| `H32` | `restoring` | `restore_fail` | always | `record_restore_failure` | `degraded` |
| `H33` | `restoring` | `rollback_ok` | always | `revert_restore_partial` | `bootstrapped` |
| `H34` | `restoring` | `human_gate_hit` | always | `pause_at_human_gate` | `awaiting_human` |
| `H35` | `awaiting_human` | `human_gate_cleared` | always | `resume_restore_phases` | `restoring` |
| `H36` | `awaiting_human` | `restore_fail` | always | `record_restore_aborted` | `degraded` |
| `H37` | `awaiting_human` | `rollback_ok` | always | `revert_restore_partial` | `bootstrapped` |
| `H38` | `awaiting_human` | `human_gate_hit` | always | `keep_waiting_human_gate` | `awaiting_human` |

Fault-injection note: when `--break-guard snapshot_guard` is active in the simulator, `H13` allows `upgrade_start` with `snapshot_taken=false` (action `begin_upgrade_no_snapshot`), tripping `I6`. When `--break-guard restore_secrets_guard` is active, `H31` allows `restore_ok` with `secrets_ready=false` or `doctor_ok=false` (action `fault_converged_without_secrets_or_doctor`), tripping `I9`.

`H29` scope note: `rollback_to_snapshot` covers the `brew`, `agents`, and `ollama` layers only, and a person does the restore. `minihost upgrade` takes the snapshot, but on failure it leaves the journal in `partial_failed`, names the snapshot to restore in Recovery mode, and waits for `minihost rollback <plan_id> --ack-reset --apply --plan-id <plan_id>`. A macOS OS upgrade writes to the sealed system volume (SSV), cannot be undone by a local APFS snapshot, and stays `human_gate` (exit `5`).

`H33` and `H37` scope note: the restore engine writes only `restoring`, `awaiting_human`, `converged` and `degraded`. Its steps are forward-only and `minihost rollback` does not change `restore-state.json`, so these two rows are design, not code.

### Impossible pairs

| State | Impossible events | Reason |
|---|---|---|
| `fresh` | `plan_clean`, `drift_detected`, `apply_ok`, `apply_partial_fail`, `health_fail`, `upgrade_start`, `upgrade_ok`, `upgrade_fail`, `restore_ok`, `restore_fail`, `rollback_ok`, `human_gate_hit`, `human_gate_cleared` | host has not bootstrapped or started restore |
| `bootstrapped` | `bootstrap_ok`, `bootstrap_fail`, `upgrade_start`, `upgrade_ok`, `upgrade_fail`, `restore_ok`, `restore_fail`, `rollback_ok`, `human_gate_hit`, `human_gate_cleared` | already bootstrapped; upgrades require converged |
| `converged` | `bootstrap_ok`, `bootstrap_fail`, `apply_ok`, `apply_partial_fail`, `upgrade_ok`, `upgrade_fail`, `restore_ok`, `restore_fail`, `rollback_ok`, `human_gate_hit`, `human_gate_cleared` | already converged; no active apply, upgrade, or restore |
| `drifted` | `bootstrap_ok`, `bootstrap_fail`, `upgrade_start`, `upgrade_ok`, `upgrade_fail`, `restore_ok`, `restore_fail`, `rollback_ok`, `human_gate_hit`, `human_gate_cleared` | must converge before upgrading |
| `degraded` | `bootstrap_ok`, `bootstrap_fail`, `plan_clean`, `upgrade_start`, `upgrade_ok`, `upgrade_fail`, `restore_ok`, `restore_fail`, `human_gate_hit`, `human_gate_cleared` | degraded host cannot upgrade or claim clean plan |
| `upgrading` | `bootstrap_ok`, `bootstrap_fail`, `plan_clean`, `drift_detected`, `apply_ok`, `apply_partial_fail`, `upgrade_start`, `restore_start`, `restore_ok`, `restore_fail`, `human_gate_hit`, `human_gate_cleared` | upgrade transaction already owns the host |
| `restoring` | `bootstrap_ok`, `bootstrap_fail`, `plan_clean`, `drift_detected`, `apply_ok`, `apply_partial_fail`, `health_fail`, `upgrade_start`, `upgrade_ok`, `upgrade_fail`, `restore_start`, `human_gate_cleared` | restore transaction already owns the host |
| `awaiting_human` | `bootstrap_ok`, `bootstrap_fail`, `plan_clean`, `drift_detected`, `apply_ok`, `apply_partial_fail`, `health_fail`, `upgrade_start`, `upgrade_ok`, `upgrade_fail`, `restore_start`, `restore_ok` | restore paused at human gate; clear gate, fail, or roll back first |

---

## 2. Job lifecycle (`sm-job`)

Source: `sim/machines.py`, `internal/executor/apply.go`

One instance per declared launchd job in `minihost.toml` (both user `gui/<uid>` LaunchAgents and root `system` LaunchDaemons).

```text
  [absent] --stage_ok--> [staged] --bootstrap_ok--> [loaded] --probe_ok--> [healthy]
     ^                      |                          |                     |   ^  |
     |                      | bootstrap_fail           | probe_fail          |   |  | config_drift
     |                      v                          v                     |   |  v
     |                   [failing] <--rollback_fail--[rolling_back]          |   | [drifted]
     |                      ^    |                     | rollback_ok         |   |    |
     |                      |    +----rollback_ok----->+--->[healthy]--------+   |    | apply_update
     |                      +-------probe_fail---------+                         |    | (guards)
     |                                                                           |    v
     +--stage_ok(re-declare)-- [retired] <---retire(!active_job_busy)------------+ [loaded]
```

### States

| State | Invariant | What the app shows |
|---|---|---|
| `absent` (initial) | No plist or staged artifact on disk | No row in Jobs |
| `staged` | Validated plist and binary/starter staged; guards passed; not loaded in launchd | No row in Jobs |
| `loaded` | Bootstrapped in launchd; awaiting health probe | The run state, machine 5 |
| `healthy` | Loaded and healthy per latest probe, also between two runs. A process of its own is `running` in machine 5 | The run state, machine 5 |
| `drifted` | Live plist, binary, or starter differs from `minihost.toml` | Setup: a plan step for the job |
| `failing` | Bootstrap, probe, or rollback failed; operator alert or retry needed | Jobs and Overview: Failed |
| `rolling_back` | Restoring previous plist and starter/binary after a failed load | The rollback sheet: Rolling back... |
| `retired` | Unloaded cleanly and removed from active launchd; can be re-declared via `stage_ok` | No row in Jobs |

### Events

| Event | Meaning |
|---|---|
| `stage_ok` | Staging requested with current guard context |
| `stage_refused` | Explicit pre-stage rejection |
| `bootstrap_ok` | `launchctl bootstrap` (or `estate-root` job verb) requested |
| `bootstrap_fail` | Launchd rejected plist or exited before probe |
| `probe_ok` | Health probe passed |
| `probe_fail` | Health probe failed |
| `config_drift` | Plist bytes, binary digest, or starter signature drifted |
| `apply_update` | Update requested (`bootout`+`bootstrap` on plist change, `kickstart -k` otherwise) |
| `update_refused` | Update blocked before touching launchd |
| `rollback_ok` | Previous plist/starter restored and probed healthy |
| `rollback_fail` | Rollback failed to restore healthy state |
| `retire` | Unload and retire the job |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `J1a` | `absent` | `stage_ok` | `is_root && !root_verb_allowed` | `refused_missing_estate_root_verb` | `absent` |
| `J1b` | `absent` | `stage_ok` | `is_root && root_wall_gap` | `refused_root_wall_gap` | `absent` |
| `J1c` | `absent` | `stage_ok` | `is_app_starter && !codesign_valid` | `refused_bad_codesign` | `absent` |
| `J1d` | `absent` | `stage_ok` | `duplicate_detected` | `refused_duplicate_job` | `absent` |
| `J1e` | `absent` | `stage_ok` | else | `stage_artifacts` | `staged` |
| `J2` | `absent` | `stage_refused` | always | `record_stage_refusal` | `absent` |
| `J3a` | `staged` | `bootstrap_ok` | `is_root && !root_verb_allowed` | `refused_missing_estate_root_verb` | `staged` |
| `J3b` | `staged` | `bootstrap_ok` | `duplicate_detected` | `refused_duplicate_job` | `staged` |
| `J3c` | `staged` | `bootstrap_ok` | `is_root && root_wall_gap` | `refused_root_wall_gap` | `staged` |
| `J3d` | `staged` | `bootstrap_ok` | else | `bootstrap_job` | `loaded` |
| `J4` | `staged` | `bootstrap_fail` | always | `record_bootstrap_failure` | `failing` |
| `J5` | `staged` | `retire` | always | `remove_staged_artifacts` | `retired` |
| `J6` | `loaded` | `probe_ok` | always | `mark_healthy` | `healthy` |
| `J7` | `loaded` | `probe_fail` | always | `begin_job_rollback` | `rolling_back` |
| `J8` | `loaded` | `config_drift` | always | `record_job_drift` | `drifted` |
| `J9a` | `loaded` | `retire` | `!active_job_busy` | `bootout_and_retire` | `retired` |
| `J9b` | `loaded` | `retire` | else | `refused_active_job_busy` | `loaded` |
| `J10` | `healthy` | `probe_ok` | always | `keep_healthy` | `healthy` |
| `J11` | `healthy` | `probe_fail` | always | `record_probe_failure` | `failing` |
| `J12` | `healthy` | `config_drift` | always | `record_job_drift` | `drifted` |
| `J13a` | `healthy` | `apply_update` | `is_root && !root_verb_allowed` | `refused_missing_estate_root_verb` | `healthy` |
| `J13b` | `healthy` | `apply_update` | `active_job_busy` | `refused_active_job_busy` | `healthy` |
| `J13c` | `healthy` | `apply_update` | `is_app_starter && !codesign_valid` | `refused_bad_codesign` | `healthy` |
| `J13d` | `healthy` | `apply_update` | `is_root && root_wall_gap` | `refused_root_wall_gap` | `healthy` |
| `J13e` | `healthy` | `apply_update` | `plist_changed` | `bootout_and_bootstrap` | `loaded` |
| `J13f` | `healthy` | `apply_update` | else | `kickstart_k` | `healthy` |
| `J14` | `healthy` | `update_refused` | always | `record_update_refusal` | `healthy` |
| `J15a` | `healthy` | `retire` | `!active_job_busy` | `bootout_and_retire` | `retired` |
| `J15b` | `healthy` | `retire` | else | `refused_active_job_busy` | `healthy` |
| `J16a` | `drifted` | `apply_update` | `is_root && !root_verb_allowed` | `refused_missing_estate_root_verb` | `drifted` |
| `J16b` | `drifted` | `apply_update` | `active_job_busy` | `refused_active_job_busy` | `drifted` |
| `J16c` | `drifted` | `apply_update` | `is_app_starter && !codesign_valid` | `refused_bad_codesign` | `drifted` |
| `J16d` | `drifted` | `apply_update` | `is_root && root_wall_gap` | `refused_root_wall_gap` | `drifted` |
| `J16e` | `drifted` | `apply_update` | `plist_changed` | `bootout_and_bootstrap` | `loaded` |
| `J16f` | `drifted` | `apply_update` | else | `kickstart_k_and_reprobe` | `loaded` |
| `J17` | `drifted` | `update_refused` | always | `record_update_refusal` | `drifted` |
| `J18` | `drifted` | `config_drift` | always | `refresh_job_drift` | `drifted` |
| `J19` | `drifted` | `probe_fail` | always | `record_probe_failure` | `failing` |
| `J20a` | `drifted` | `retire` | `!active_job_busy` | `bootout_and_retire` | `retired` |
| `J20b` | `drifted` | `retire` | else | `refused_active_job_busy` | `drifted` |
| `J21a` | `failing` | `apply_update` | `is_root && !root_verb_allowed` | `refused_missing_estate_root_verb` | `failing` |
| `J21b` | `failing` | `apply_update` | `active_job_busy` | `refused_active_job_busy` | `failing` |
| `J21c` | `failing` | `apply_update` | `is_app_starter && !codesign_valid` | `refused_bad_codesign` | `failing` |
| `J21d` | `failing` | `apply_update` | `is_root && root_wall_gap` | `refused_root_wall_gap` | `failing` |
| `J21e` | `failing` | `apply_update` | `plist_changed` | `bootout_and_bootstrap` | `loaded` |
| `J21f` | `failing` | `apply_update` | else | `kickstart_k_and_reprobe` | `loaded` |
| `J22` | `failing` | `update_refused` | always | `record_update_refusal` | `failing` |
| `J23` | `failing` | `probe_ok` | always | `recovered_healthy` | `healthy` |
| `J24` | `failing` | `probe_fail` | always | `stay_failing` | `failing` |
| `J25` | `failing` | `rollback_ok` | always | `restored_previous_job` | `healthy` |
| `J26a` | `failing` | `retire` | `!active_job_busy` | `bootout_and_retire` | `retired` |
| `J26b` | `failing` | `retire` | else | `refused_active_job_busy` | `failing` |
| `J27` | `rolling_back` | `rollback_ok` | always | `restored_previous_job` | `healthy` |
| `J28` | `rolling_back` | `rollback_fail` | always | `record_rollback_failure` | `failing` |
| `J29a` | `retired` | `stage_ok` | `is_root && !root_verb_allowed` | `refused_missing_estate_root_verb` | `retired` |
| `J29b` | `retired` | `stage_ok` | `is_root && root_wall_gap` | `refused_root_wall_gap` | `retired` |
| `J29c` | `retired` | `stage_ok` | `is_app_starter && !codesign_valid` | `refused_bad_codesign` | `retired` |
| `J29d` | `retired` | `stage_ok` | `duplicate_detected` | `refused_duplicate_job` | `retired` |
| `J29e` | `retired` | `stage_ok` | else | `stage_artifacts` | `staged` |
| `J30` | `retired` | `retire` | always | `noop_already_retired` | `retired` |

Fault-injection note: when `--break-guard root_verb_guard` is active, `J1a`, `J3a`, `J13a`, `J16a`, `J21a`, and `J29a` bypass the missing-verb refusal and advance (`fault_staged_without_estate_root`, `fault_loaded_without_estate_root`, or `fault_updated_without_estate_root`), tripping `I1`.

### Impossible pairs

| State | Impossible events | Reason |
|---|---|---|
| `absent` | `bootstrap_ok`, `bootstrap_fail`, `probe_ok`, `probe_fail`, `config_drift`, `apply_update`, `update_refused`, `rollback_ok`, `rollback_fail`, `retire` | nothing exists to load, probe, update, roll back, or retire |
| `staged` | `stage_ok`, `stage_refused`, `probe_ok`, `probe_fail`, `config_drift`, `apply_update`, `update_refused`, `rollback_ok`, `rollback_fail` | not yet loaded in launchd |
| `loaded` | `stage_ok`, `stage_refused`, `bootstrap_ok`, `bootstrap_fail`, `apply_update`, `update_refused`, `rollback_ok`, `rollback_fail` | awaiting initial probe |
| `healthy` | `stage_ok`, `stage_refused`, `bootstrap_ok`, `bootstrap_fail`, `rollback_ok`, `rollback_fail` | already healthy; rollback starts after failure |
| `drifted` | `stage_ok`, `stage_refused`, `bootstrap_ok`, `bootstrap_fail`, `probe_ok`, `rollback_ok`, `rollback_fail` | must update or retire before healthy probe |
| `failing` | `stage_ok`, `stage_refused`, `bootstrap_ok`, `bootstrap_fail`, `config_drift`, `rollback_fail` | already failing; recover via update, probe, rollback, or retire |
| `rolling_back` | `stage_ok`, `stage_refused`, `bootstrap_ok`, `bootstrap_fail`, `probe_ok`, `probe_fail`, `config_drift`, `apply_update`, `update_refused`, `retire` | rollback must finish first |
| `retired` | `stage_refused`, `bootstrap_ok`, `bootstrap_fail`, `probe_ok`, `probe_fail`, `config_drift`, `apply_update`, `update_refused`, `rollback_ok`, `rollback_fail` | retired job must be re-staged first |

---

## 3. Plan apply transaction (`sm-apply`)

Source: `sim/machines.py`, `internal/tx/tx.go`, `internal/executor/apply.go`

One instance per `minihost apply`, `minihost upgrade`, or `minihost rollback` run. Persisted atomically in `~/.local/state/minihost/tx/<plan_id>.json` and serialized by `~/.local/state/minihost/apply.lock`. `minihost apply` never runs unattended because the settings may lie in a git checkout that a job pulls.

```text
  [idle] --plan_created(!empty)--> [planned] --preflight_pass(lock)--> [preflight_ok]
    ^                                 |                                  |    |    |
    | reset                           | preflight_fail/guard             |    |    | process_killed
    +---------------------------------+                              step_ok  |    +--------+
    |                                                                    v    |step_fail    |
    |                                                               [applying]|             |
    |                                                                 |  |  | |             |
    |                                                         step_ok-+  |  +-+step_fail    |
    |                                                         all_steps_ok  | |             |
    |                                                                    v  v |             |
    |                                                              [verifying]|             |
    |                                                                |  |  |  |             |
    |                                                       verify_ok|  |  |process_killed  |
    |                                                                v  |  |  v             v
    +--reset-- [committed]                              [rolling_back] <+  [partial_failed]
    +--reset-- [rolled_back]   <----rollback_ok--------------+  |  |           ^      |
    +--reset-- [partial_failed] <----rollback_fail/killed----+--+--+-----------+      |
                  (minihost rollback <plan_id> --apply --plan-id <plan_id> -> rollback_ok -> rolled_back) +-> [rolled_back]
```

Per-step-kind rollback boundaries (detailed in [CLI-DESIGN.md](CLI-DESIGN.md)):

- User files and LaunchAgents restore from `~/.local/state/minihost/backups/<plan_id>/` (`noa`-owned, `0700`).
- Root `estate-root` slots revert through `sudo -n /usr/local/libexec/estate-root rollback <slot>` using root-owned `<dest>.prev`, so a plan may write each root slot at most once (`duplicate_root_slot` blocks repeats at preflight).
- Root Caddy changes (`estate-root caddy-wall`) self-roll back from root-owned `/usr/local/libexec/mini-root/.backup-caddy-<stamp>/` and are ordered last in the plan DAG.
- Sudoers files never enter `minihost apply` or `rollback`; they stay `human_gate` (`estate-root/install`).
- A killed process or reboot during `preflight_ok`, `applying`, `verifying`, or `rolling_back` leaves the tx journal in `partial_failed`, which blocks any new apply until `minihost rollback <plan_id> --apply --plan-id <plan_id>` or an operator-acknowledged reset completes.

### States

| State | Invariant | What the app shows |
|---|---|---|
| `idle` (initial) | No active plan, lock, or unfinished transaction | Setup: Host matches desired state |
| `planned` | Non-empty plan stored; zero host mutations made | Setup: the plan steps. Sheet: Run Apply |
| `preflight_ok` | `apply.lock` held and all preflight guards passed; ready for step 1 | Sheet: Applying... |
| `applying` | At least one mutating step started and journaled | Sheet: Applying... |
| `verifying` | All mutating steps completed; running post-apply health probes | Sheet: Applying... |
| `committed` | Post-apply probes passed; journal archived and `apply.lock` released | Header: Apply finished: committed |
| `rolling_back` | Undoing applied steps in reverse journal order | Sheet: Applying... or Rolling back... |
| `rolled_back` | Rollback succeeded, prior state restored, and `apply.lock` released | Header: Apply finished: rolled_back |
| `partial_failed` | Rollback failed or process died mid-tx; journal persists and blocks new applies until `minihost rollback` completes | Header: Apply finished: partial_failed. The next sheet shows the error code |

### Events

| Event | Meaning |
|---|---|
| `plan_created` | `minihost plan` produced a plan |
| `preflight_pass` | Preflight gate check and lock acquisition requested |
| `preflight_fail` | Explicit preflight check failed |
| `step_ok` | One step executed successfully and journaled |
| `all_steps_ok` | Last mutating step succeeded |
| `step_fail` | A step failed before completing (including partial first-step write) |
| `verify_ok` | Post-apply probes passed |
| `verify_fail` | Post-apply probes failed |
| `rollback_ok` | Rollback restored previous user backups and root slots |
| `rollback_fail` | Rollback step failed |
| `process_killed` | Process killed (`SIGKILL`) or host rebooted mid-transaction |
| `reset` | Archive transaction and return to `idle` |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `A1a` | `idle` | `plan_created` | `diff_empty` | `noop_empty_diff` | `idle` |
| `A1b` | `idle` | `plan_created` | else | `store_plan` | `planned` |
| `A2a` | `planned` | `preflight_pass` | `minihost_lock_held or unfinished_tx` | `refused_apply_lock_or_unfinished_tx` | `planned` |
| `A2b` | `planned` | `preflight_pass` | `needs_root && !root_verb_allowed` | `refused_missing_estate_root_verb` | `planned` |
| `A2c` | `planned` | `preflight_pass` | `duplicate_root_slot` | `refused_duplicate_root_slot` | `planned` |
| `A2d` | `planned` | `preflight_pass` | `!disks_ok` | `refused_disk_preflight` | `planned` |
| `A2e` | `planned` | `preflight_pass` | `!tailnet_ok` | `refused_tailnet_preflight` | `planned` |
| `A2f` | `planned` | `preflight_pass` | `brew_lock_held` | `refused_brew_lock` | `planned` |
| `A2g` | `planned` | `preflight_pass` | `is_upgrade && !snapshot_taken` | `refused_no_snapshot` | `planned` |
| `A2i` | `planned` | `preflight_pass` | the plan built now has another id than the one that was shown | `refused_plan_changed` | `planned` |
| `A2h` | `planned` | `preflight_pass` | else | `acquire_lock_and_preflight_passed` | `preflight_ok` |
| `A3` | `planned` | `preflight_fail` | always | `record_preflight_failure` | `planned` |
| `A4` | `planned` | `reset` | always | `discard_plan` | `idle` |
| `A4k` | `planned` | `process_killed` | always | `kernel_releases_flock_no_journal` | `idle` |
| `A5` | `preflight_ok` | `step_ok` | always | `journal_step_started` | `applying` |
| `A6` | `preflight_ok` | `step_fail` | `half_apply_rollback_guard` | `begin_rollback_first_step` | `rolling_back` |
| `A7` | `preflight_ok` | `reset` | always | `release_lock_and_discard_plan` | `idle` |
| `A8` | `preflight_ok` | `process_killed` | always | `record_killed_tx_needs_rollback` | `partial_failed` |
| `A9` | `applying` | `step_ok` | always | `journal_next_step` | `applying` |
| `A10` | `applying` | `all_steps_ok` | always | `run_post_verify` | `verifying` |
| `A11` | `applying` | `step_fail` | `half_apply_rollback_guard` | `begin_rollback_applied_steps` | `rolling_back` |
| `A12` | `applying` | `process_killed` | always | `record_killed_tx_needs_rollback` | `partial_failed` |
| `A13` | `verifying` | `verify_ok` | always | `commit_and_release_lock` | `committed` |
| `A14` | `verifying` | `verify_fail` | `half_apply_rollback_guard` | `begin_rollback_after_verify_fail` | `rolling_back` |
| `A15` | `verifying` | `process_killed` | always | `record_killed_tx_needs_rollback` | `partial_failed` |
| `A16` | `rolling_back` | `rollback_ok` | always | `mark_rolled_back_and_release_lock` | `rolled_back` |
| `A17` | `rolling_back` | `rollback_fail` | always | `mark_partial_failed_alert` | `partial_failed` |
| `A18` | `rolling_back` | `process_killed` | always | `record_killed_rollback_needs_retry` | `partial_failed` |
| `A19` | `committed` | `reset` | always | `archive_tx` | `idle` |
| `A20` | `rolled_back` | `reset` | always | `archive_tx` | `idle` |
| `A21r` | `partial_failed` | `rollback_ok` | the command of the killed run still lives | `refused_child_still_running` | `partial_failed` |
| `A21` | `partial_failed` | `rollback_ok` | else | `minihost_rollback_completed` | `rolled_back` |
| `A22r` | `partial_failed` | `reset` | the command of the killed run still lives | `refused_child_still_running` | `partial_failed` |
| `A22` | `partial_failed` | `reset` | else | `archive_tx_after_operator_ack` | `idle` |

`committed` has no way back: `minihost rollback` answers `tx_already_committed` and changes nothing. The app says something else after a good apply, see Undo after a good apply in [FLOW-MAP.md](FLOW-MAP.md#gaps-in-order-of-harm).

The command of a killed run: a killed `restore` does not end the command it started, for example `brew bundle`. Before that command starts, its process group and its start time are in the journal step (`child_pgid`, `child_start`). The command waits until they are saved, and never starts when `minihost` dies first. After a kill, `restore`, its dry run and `rollback` (with `--ack-reset` too) look for a process with that group and that start time. When one lives they stop with `child_still_running`, exit `3`, and print the one command that ends it. They never end it on their own. When the first process of the group has ended and others of the group live, they stop too, but print the pids and no command that ends the group: nothing proves whose group it is then. A first process with another start time is another program and does not count. While `apply.lock` is held the run is not cut off, so nothing offers to end its command.

A run that ends in the normal way waits for its command. Ctrl-C, `SIGTERM` or a closed terminal ends the command with the run, and the journal closes as `rolled_back`. The group of the command gets `SIGTERM`, and `SIGKILL` after 5 seconds if something is left. A process of root can outlive both. When something of the group still lives, after a time limit too, the step stays `in_progress` and the journal stays open, so the next run stops with `child_still_running`. Two steps finish first: `dmn-jobs`, which has a rollback of its own, and a step of `estate-root`, which runs as root.

`A21` path note: `minihost rollback` moves a `partial_failed` journal to `rolling_back` first, then to `rolled_back`. A failure on the way puts it back in `partial_failed`.

Fault-injection note: breakable guards in `sim/machines.py` cover `apply_lock_guard` (`A2a` -> `preflight_ok`), `child_running_guard` (`A21r` -> `rolled_back`, `A22r` -> `idle`), `root_verb_guard` (`A2b` -> `preflight_ok`), `preflight_disk_guard` (`A2d` -> `preflight_ok`), `snapshot_guard` (`A2g` -> `preflight_ok`), and `half_apply_rollback_guard` (`A6` -> `planned`, `A11` -> `committed`, `A14` -> `committed`).

### Impossible pairs

| State | Impossible events | Reason |
|---|---|---|
| `idle` | `preflight_pass`, `preflight_fail`, `step_ok`, `all_steps_ok`, `step_fail`, `verify_ok`, `verify_fail`, `rollback_ok`, `rollback_fail`, `process_killed`, `reset` | no plan exists yet |
| `planned` | `plan_created`, `step_ok`, `all_steps_ok`, `step_fail`, `verify_ok`, `verify_fail`, `rollback_ok`, `rollback_fail` | must pass preflight before applying |
| `preflight_ok` | `plan_created`, `preflight_pass`, `preflight_fail`, `all_steps_ok`, `verify_ok`, `verify_fail`, `rollback_ok`, `rollback_fail` | must execute step one before verify or rollback |
| `applying` | `plan_created`, `preflight_pass`, `preflight_fail`, `verify_ok`, `verify_fail`, `rollback_ok`, `rollback_fail`, `reset` | cannot reset or verify before steps finish or fail |
| `verifying` | `plan_created`, `preflight_pass`, `preflight_fail`, `step_ok`, `all_steps_ok`, `step_fail`, `rollback_ok`, `rollback_fail`, `reset` | verification must complete first |
| `committed` | `plan_created`, `preflight_pass`, `preflight_fail`, `step_ok`, `all_steps_ok`, `step_fail`, `verify_ok`, `verify_fail`, `rollback_ok`, `rollback_fail`, `process_killed` | committed transaction only archives via reset |
| `rolling_back` | `plan_created`, `preflight_pass`, `preflight_fail`, `step_ok`, `all_steps_ok`, `step_fail`, `verify_ok`, `verify_fail`, `reset` | rollback must finish first |
| `rolled_back` | `plan_created`, `preflight_pass`, `preflight_fail`, `step_ok`, `all_steps_ok`, `step_fail`, `verify_ok`, `verify_fail`, `rollback_ok`, `rollback_fail`, `process_killed` | rolled-back transaction only archives via reset |
| `partial_failed` | `plan_created`, `preflight_pass`, `preflight_fail`, `step_ok`, `all_steps_ok`, `step_fail`, `verify_ok`, `verify_fail`, `rollback_fail`, `process_killed` | only rollback_ok via minihost rollback or operator-acknowledged reset |

---

## 4. Device lifecycle (`sm-device`)

Source: `sim/machines.py`, `internal/device/machine.go`

One instance per `[[devices]]` entry in `minihost.toml` (`mini`, `air`, `build-mini`, or any new Mac added with `minihost device add`). Tracks fleet enrollment, human gates (exit `5`), workload draining, revocation, and archival.

```text
  [planned] --join_start(iso,lock,op://)--> [joining] --join_ok(probes)--> [joined]
     ^  ^                                    |  |  ^                          |  ^
     |  +---join_fail------------------------+  |  |                          |  | rollback_ok
     |                                          +--+ human_gate_hit (exit 5)  |  | (uncordon)
     |                                                                        v  |
     +----replan---- [removed] <---revoke_ok(!busy,ts+ssh revoked)------ [draining]
                                                                          |  ^  |
                                                  human_gate_hit /        +--+  +-- revoke_fail /
                                                  drain_ready                   |   refused
```

### States

| State | Invariant | What the app shows |
|---|---|---|
| `planned` (initial) | Entry exists in `[[devices]]` (or replanned after archive); no Tailscale node, SSH key, or Runnerpool enrollment active yet | Network, Fleet Devices: Planned |
| `joining` | `minihost device add --apply` is walking Tailscale login/tag, SSH key setup, and optional Runnerpool join; may pause at human gates (exit `5`) | Network, Fleet Devices: Joining, or Online |
| `joined` | Device reached over Tailscale and SSH, optional Runnerpool node healthy, and no isolation rule broken | Network, Fleet Devices: Online, or Joined when offline |
| `draining` | `minihost device remove --apply` is cordoning workloads, draining jobs, and revoking Tailscale and SSH access; may roll back to `joined` | Network, Fleet Devices: Draining, or Online |
| `removed` | Device drained, Tailscale node and SSH key revoked, and `[[devices]]` entry archived with `archived_at` | No row |

### Events

| Event | Meaning |
|---|---|
| `join_start` | `minihost device add --apply` requested with current lock, isolation, and `op://` checks |
| `human_gate_hit` | Join or revocation step needs Noa's hand (interactive Tailscale login, ACL tag, SSH bootstrap, remote root pf anchor, or org-tailnet deletion) and exits `5` |
| `join_ok` | Post-join verification probes passed (Tailscale, SSH, and optional Runnerpool) |
| `join_fail` | Join step failed before completion; partial changes roll back to `planned` |
| `drain_start` | `minihost device remove --apply` requested on a joined device |
| `drain_ready` | Runnerpool / workload drain probe checked |
| `revoke_ok` | Tailscale node and SSH key revocation verified; archive entry |
| `revoke_fail` | Revocation failed before commit; begin drain rollback |
| `rollback_ok` | Partial join reverted to `planned` or drain uncordoned back to `joined` |
| `replan` | Operator re-adds a previously archived (`removed`) device entry |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `D1a` | `planned` | `join_start` | `device_isolation_guard` | `refused_device_isolation` | `planned` |
| `D1b` | `planned` | `join_start` | `minihost_lock_held or unfinished_tx` | `refused_apply_lock_or_unfinished_tx` | `planned` |
| `D1c` | `planned` | `join_start` | `!device_auth_op_ref` | `refused_raw_secret_or_missing_op_ref` | `planned` |
| `D1d` | `planned` | `join_start` | else | `begin_device_join` | `joining` |
| `D2` | `joining` | `human_gate_hit` | always | `pause_device_human_gate` | `joining` |
| `D3a` | `joining` | `join_ok` | `device_tailscale_ready && device_ssh_ready && (!runnerpool_req or runnerpool_ready)` | `mark_device_joined` | `joined` |
| `D3r` | `joining` | `join_ok` | else | `refused_device_join_unverified` | `joining` |
| `D4` | `joining` | `join_fail` | always | `rollback_partial_join` | `planned` |
| `D6a` | `joined` | `drain_start` | `device_is_primary_host` | `refused_remove_primary_host` | `joined` |
| `D6b` | `joined` | `drain_start` | `minihost_lock_held or unfinished_tx` | `refused_apply_lock_or_unfinished_tx` | `joined` |
| `D6c` | `joined` | `drain_start` | else | `begin_device_drain` | `draining` |
| `D7` | `draining` | `human_gate_hit` | always | `pause_revoke_human_gate` | `draining` |
| `D8a` | `draining` | `drain_ready` | `device_busy` | `refused_device_busy` | `draining` |
| `D8b` | `draining` | `drain_ready` | else | `mark_device_drained` | `draining` |
| `D9a` | `draining` | `revoke_ok` | `!device_busy && device_tailscale_revoked && device_ssh_revoked` | `archive_device_removed` | `removed` |
| `D9r` | `draining` | `revoke_ok` | else | `refused_device_revoke_incomplete` | `draining` |
| `D10` | `draining` | `revoke_fail` | always | `trigger_drain_rollback` | `draining` |
| `D11` | `draining` | `rollback_ok` | always | `uncordon_and_restore_joined` | `joined` |
| `D12` | `removed` | `replan` | always | `replan_archived_device` | `planned` |

Fault-injection note: when `--break-guard device_isolation_guard` is active in the simulator, `D1a` allows `join_start` with `device_isolation_violation=true` (action `fault_joined_isolation_violation`), tripping `I10`. When `--break-guard device_revoke_guard` is active, `D9a` allows `revoke_ok` while `device_busy=true` or Tailscale/SSH revocation is incomplete (action `fault_removed_without_drain_or_revoke`), tripping `I11`.

### Impossible pairs

| State | Impossible events | Reason |
|---|---|---|
| `planned` | `human_gate_hit`, `join_ok`, `join_fail`, `drain_start`, `drain_ready`, `revoke_ok`, `revoke_fail`, `rollback_ok`, `replan` | device has not started joining |
| `joining` | `join_start`, `drain_start`, `drain_ready`, `revoke_ok`, `revoke_fail`, `rollback_ok`, `replan` | join transaction already owns the device; partial joins roll back via `join_fail` |
| `joined` | `join_start`, `human_gate_hit`, `join_ok`, `join_fail`, `drain_ready`, `revoke_ok`, `revoke_fail`, `rollback_ok`, `replan` | already joined; must drain before revoking or replanning |
| `draining` | `join_start`, `join_ok`, `join_fail`, `drain_start`, `replan` | drain and revocation must finish or roll back first |
| `removed` | `join_start`, `human_gate_hit`, `join_ok`, `join_fail`, `drain_start`, `drain_ready`, `revoke_ok`, `revoke_fail`, `rollback_ok` | removed device must be replanned first |

`D5` (`joining --rollback_ok--> planned`) was removed because `device add` reverts partial joins via `D4` (`join_fail`), `device remove` refuses `joining`, and `minihost rollback` does not revert `device`'s separate journal schema.

---

## 5. Job run state (`sm-run-state`)

Source: `internal/probe/status.go` withState, `Sources/MiniHostCore/JobState.swift`

No state is stored, every status read works it out again from what `launchd` says about the job: the run counter, the process and the last exit. First match wins: an always-on job that starts again all the time is `failed`, with the word `crash_loop` in the field `failure`. Then a live process is `running`, a last exit that is not 0 is `failed`, a counter of 0 is `scheduled`, exit 0 is `ok`, and anything else is `waiting`.

### States

| State | Invariant | What the app shows |
|---|---|---|
| `waiting` (initial) | Not loaded, or launchd gives no readable answer | Not loaded, or Unknown when launchd gives no readable answer. Waiting when a password script of the job is open |
| `scheduled` | Loaded, and no run since the Mac started or the job was loaded. `last_result` keeps the result from before | Never run |
| `running` | Has a process. An old exit code does not count | Running, with a note: restarted after exit 1 |
| `ok` | No process, last exit 0 | Healthy |
| `failed` | No process and last exit not 0, or a crash loop, with or without a process | Failed, first on Overview, in the menu and in the sidebar count. When an agent has it, machine 10 says what shows and what counts |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `R1` | `waiting` | `loaded` | never ran | none | `scheduled` |
| `R2` | `scheduled` | `has_process` | always | none | `running` |
| `R3` | `running` | `exit_zero` | always | none | `ok` |
| `R4` | `running` | `exit_not_zero` | always | none | `failed` |
| `R5` | `ok` | `has_process` | always | none | `running` |
| `R6` | `failed` | `has_process` | always | keep the old exit as restarted_after_exit | `running` |
| `R7` | `ok` | `unloaded` | always | none | `waiting` |
| `R8` | `failed` | `unloaded` | always | none | `waiting` |
| `R9` | `failed` | `mac_restart` | launchd did not start it yet | launchd forgets the failure, `last_result` keeps it with `before_restart` | `scheduled` |
| `R10` | `ok` | `mac_restart` | launchd did not start it yet | the same for the good result | `scheduled` |
| `R11` | `running` | `mac_restart` | launchd did not start it yet | none | `scheduled` |
| `R12` | `scheduled` | `unloaded` | always | none | `waiting` |
| `R13` | `running` | `unloaded` | always | none | `waiting` |
| `R14` | `running` | `loops` | always on, and 5 new runs in 30 minutes, the first start counts | `failure` is `crash_loop` | `failed` |
| `R15` | `failed` | `loop_over` | no new run for 15 minutes, or fewer than 5 in the last 30, and a process | `failure` goes | `running` |

`launchctl list` prints 0 for a job that never ran, so 0 alone proves nothing. When the counter of a job was not read, the job is `ok` or `scheduled` only if an earlier read since the Mac started knows it. Else it is `waiting`, and `errors` says how many counters are missing.

The limits of `R14`, and why: `launchd` waits 10 seconds between two starts, so a job that dies at once has 5 new runs in about a minute. A planned restart is 1 new run, and an update is a new load, which starts the counter again. A second try, or up to 4 starts without network after a restart of the Mac, stays under 5. 15 minutes without a new run end the crash loop, and the runs before that do not count any more. All distances are taken from the time since the Mac started, so a clock that is set cannot make a loop or hide one. When the last read is longer ago than 30 minutes the limit grows with the time: 5 for each half hour. A job that dies less than 5 times in 30 minutes is not called a crash loop, but every one of its runs is in `day_runs`.

---

## 6. Apply lock (`sm-lock`)

Source: `sim/machines.py`, `internal/tx/lock.go`, `internal/executor/rollback.go`

One file, `~/.local/state/minihost/apply.lock`, is locked with `flock(LOCK_EX|LOCK_NB)` and kept on disk forever. Apply, rollback, upgrade, restore, and the device verbs share it. The descriptor is marked `FD_CLOEXEC` so child processes do not inherit it, and the kernel releases the lock automatically when the owning process exits or dies. Text inside the file is informational only; no decision reads it. Unfinished work is decided solely by open journals after the lock is held.

### States

| State | Invariant | What the app shows |
|---|---|---|
| `free` (initial) | No process holds `flock` on `apply.lock` (the file may exist with old text) | Apply works |
| `held` | One live process holds `flock(LOCK_EX)` for the duration of its run | The sheet shows `apply_lock_held`, Run Apply is off |

### Events

| Event | Meaning |
|---|---|
| `acquire` | Open or create `apply.lock` and call `flock(LOCK_EX\|LOCK_NB)` |
| `release` | Close the lock file descriptor without deleting `apply.lock` |
| `owner_dies` | Owning process exits or receives `SIGKILL`; the kernel frees `flock` |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `L1` | `free` | `acquire` | always | `flock_ex_nb_and_write_info` | `held` |
| `L2` | `held` | `acquire` | `apply_lock_guard` | `refused_apply_lock_held` | `held` |
| `L3` | `held` | `release` | always | `close_fd_keep_file` | `free` |
| `L4` | `held` | `owner_dies` | always | `kernel_releases_flock` | `free` |

Fault-injection note: when `--break-guard apply_lock_guard` is active, `L2` permits a concurrent acquire (`fault_concurrent_lock_bypass`), tripping `I2`.

### Impossible pairs

| State | Impossible events | Reason |
|---|---|---|
| `free` | `release`, `owner_dies` | no process holds apply.lock |

---

## 7. Restore phase (`sm-restore-phase`)

Source: `internal/restore/restore.go`, `internal/restore/steps.go`

One instance per phase: system, users, network, disks, secrets, packages, daemons, verify, always in this order. Keys-only sshd runs in users after runner exists, using the manifest key path. Tailscale.app cask install and tailscaled service start are human gates in network. Restore stops at the first gate or failure, and the same command goes on from there. After a kill in `acting`, the command that was running can live on: see the command of a killed run in [section 3](#3-plan-apply-transaction-sm-apply). Progress is in `restore-state.json`. A finished phase is skipped on the next run, except for its security steps (FileVault, power, auto-login, the server account and group, keys-only sshd, the Connect credential files, estate-root and the root wall): every run checks those first.

### States

| State | Invariant | What the app shows |
|---|---|---|
| `pending` (initial) | Not started | Nothing, the CLI only |
| `checking` | A read-only check of one step is running | Nothing, the CLI only |
| `acting` | A user command or one estate-root verb is running, with a journal | Nothing, the CLI only |
| `gated` | Exit 5. One command is printed for Noa | Nothing, the CLI only |
| `failed` | Exit 4, the host is degraded | Nothing, the CLI only |
| `done` | Every step passed. The phase is in completed_phases. A later run checks only its security steps again | Nothing, the CLI only |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `P1` | `pending` | `phase_start` | the phases before it are done | check the first step | `checking` |
| `P2` | `pending` | `phase_start` | daemons, and secrets did not pass | refused, `secrets_not_ready`, exit 3 | `pending` |
| `P3` | `checking` | `check_ok` | more steps | check the next step | `checking` |
| `P4` | `checking` | `check_ok` | last step | save the phase | `done` |
| `P5` | `checking` | `check_fail` | the step has an action | take the lock, journal, run it | `acting` |
| `P6` | `checking` | `check_fail` | the step has a human gate | save the gate, exit 5 | `gated` |
| `P7` | `checking` | `check_fail` | no action and no gate | exit 4 | `failed` |
| `P8` | `acting` | `action_ok` | the check passes now | go on with the next step | `checking` |
| `P9` | `acting` | `action_fail` | the command failed, or the check still fails | close the journal as rolled_back, exit 4 | `failed` |
| `P10` | `gated` | `run_again` | always | check the phase from its first step | `checking` |
| `P11` | `failed` | `run_again` | always | check the phase from its first step | `checking` |
| `P12` | `done` | `run_again` | its security steps still hold | keep the phase, skip its other steps | `done` |
| `P13` | `done` | `run_again` | a security step was undone | drop the phase from completed_phases, save the gate, exit 5 | `gated` |
| `P14` | `done` | `run_again` | a security check broke, or failed with no gate | drop the phase from completed_phases, exit 4 | `failed` |

---

## 8. App refresh and stale data (`sm-refresh`)

Source: `Sources/MiniHostCore/ReadTrack.swift`, `Sources/MiniHostApp/HostStore.swift`, `Sources/MiniHostCore/HostPollLoop.swift`

What the app knows about the Mac. A tick comes every 60 seconds and reads each answer that is older than its pace. Refresh reads all six. Opening the window, opening the menu and picking a page read at once what is late there, and the page keeps the old time until the new answer is there. After a sleep the first tick reads each late answer once.

| Answer | Window open | No window | Who needs it |
|---|---|---|---|
| `status` | 1 min | 1 min, and in it how full each disk is. The internet: 5 min, or 1 min while it is away | the menu, the number, every page |
| `device list`, `fleet status` | 5 min | 5 min | the menu, the number, every page |
| `topology` | 5 min | 60 min, or 5 min after a failed read and while the map holds a fault: a probe error, no internet, a silent router, a tunnel that is down. At the next tick when the internet went away or came back | the menu and the number, Overview, Home, Network, Setup, Needs You |
| `apply --dry-run`, which brings the plan | 5 min | 60 min, or 5 min after a failed read and while a step waits, a probe failed, a lock is held or a change is open. At the next tick when the settings file or the folder of the waiting root steps changed | the menu and the number, Overview, Setup, Needs You |
| `doctor` | 5 min on Setup and Needs You | never | Setup, Needs You |

A later `status` puts the internet and the disks into the map that the app has, so the menu tells a lost internet after 5 minutes at most and a full disk after one. The router, the tunnels, the name server and the speed test wait for the map.

The pace is in `HostPace`, and the time between two reads from Settings is always the lowest one. With no window open, `topology` and the plan count as old after 75 minutes. With a window open it is 15 minutes, so facts from the hour before are old at once when it opens. An answer that fails keeps the old one. Each answer has its own track, so one page can be old while the others are new.

### States

| State | Invariant | What the app shows |
|---|---|---|
| `empty` (initial) | No answer yet | Checking this Mac... After a failed read: Mini Host could not read this Mac, and Try again. With no CLI: Mini Host cannot find its helper, and where it looked |
| `loading` | The first read is running | The same, and the button says Refreshing |
| `fresh` | The last read worked | The numbers, and the time of the read in the sidebar |
| `refreshing` | A read is running, the old numbers stay | The numbers, and the button says Refreshing |
| `stale` | The last read failed, the old numbers stay. Numbers that are too old count as old with no error too | The old numbers under one amber line: the time, how long ago, why, what is still new, and Try again. The menu says Old numbers |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `F1` | `empty` | `read_start` | start, a tick or Refresh | run the CLI | `loading` |
| `F2` | `loading` | `read_ok` | always | keep the answer | `fresh` |
| `F3` | `loading` | `read_fail` | always | keep the reason, show it in the amber line | `empty` |
| `F4` | `fresh` | `read_start` | a tick or Refresh | run the CLI | `refreshing` |
| `F5` | `refreshing` | `read_start` | a read is running | ignored | `refreshing` |
| `F6` | `refreshing` | `read_ok` | always | keep the answer | `fresh` |
| `F7` | `refreshing` | `read_fail` | always | keep the old answer and the reason, show the amber line | `stale` |
| `F8` | `stale` | `read_start` | a tick, Refresh or Try again | run the CLI. The amber line stays until a read works | `refreshing` |

Overview shows grey bars while it loads. The grey rows of the Jobs table are drawn on the canvas and not in the code yet. The plan and its apply preview share one track, because they are one card on Setup. The scan of login items has no track: it runs on a click and shows its own time.

---

## 9. Confirm sheet (`sm-sheet`)

Source: `Sources/MiniHostCore/SheetFlow.swift`, `Sources/MiniHostCore/SheetPresentations.swift`, `Sources/MiniHostApp/HostStore.swift`

The Apply sheet and the Rollback sheet. Both show a dry run first, and the button works only on a plan that can run. The Run sheet is simpler: it asks, then runs or closes.

### States

| State | Invariant | What the app shows |
|---|---|---|
| `closed` (initial) | No sheet | The Setup screen |
| `reading` | The dry run is running | Loading Preview..., the button is off |
| `ready` | The plan has steps, no human gate and no error code | The steps, and Run Apply or Run Rollback |
| `blocked` | No steps, a human gate, an error code, or the dry run failed | The reason, the button is off |
| `running` | The CLI runs with --apply, up to 90 seconds | A blue line, Applying... or Rolling back..., Cancel is off |
| `failed` | A step failed, or the CLI gave no answer | A red line: which step, what is left, Open Log, Close and Try again |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `C1` | `closed` | `open` | no apply preview yet, or a rollback | start the dry run | `reading` |
| `C2` | `closed` | `open` | the apply preview is there and can run | none | `ready` |
| `C3` | `reading` | `preview_ok` | steps, no gate, no error code | show the steps | `ready` |
| `C4` | `reading` | `preview_ok` | no steps, a gate, or an error code | show the reason | `blocked` |
| `C5` | `reading` | `preview_fail` | always | show the error | `blocked` |
| `C6` | `ready` | `confirm` | the plan id is the one in the preview | run the CLI with --apply | `running` |
| `C7` | `ready` | `cancel` | always | none | `closed` |
| `C8` | `reading` | `cancel` | always | none | `closed` |
| `C9` | `blocked` | `cancel` | always | none | `closed` |
| `C10` | `running` | `run_ok` | exit 0 and no error code | a green line on Setup, read everything again | `closed` |
| `C11` | `running` | `no_answer` | time out or no JSON | say that nobody knows what ran | `failed` |
| `C12` | `running` | `refused` | exit 2, 3 or 5: nothing ran | say why, read the plan again | `reading` |
| `C13` | `running` | `run_failed` | exit 4 or an error code | name the step and what is left | `failed` |
| `C14` | `failed` | `try_again` | always | read the plan again, never run the old one | `reading` |
| `C15` | `failed` | `cancel` | always | none | `closed` |

The CLI builds the plan again when it runs and compares its id with the one of the preview. When they differ, it answers `plan_id_mismatch` and runs nothing. After `C12` the reason stays above the new plan, and the ring is on Cancel. A background read does not change the plan of an open sheet.

---

## 10. Hand to agent (`sm-handoff`)

Source: `sim/machines.py`, `Sources/MiniHostCore/IssueMachine.swift` (the table), `IssueBook.swift` (entries, reads and time), `IssueFile.swift` (the file), `AgentHandoff.swift` (the packet)

One entry per failed job, and what became of it. The app writes one packet and runs one fixed Orca automation, once. After that only a new run of the job, or time, changes the entry. Decided on 2026-12-22. The table, the entries and the file are in the code, and a Swift test compares every move with the table below. The first 15 minutes after Send were decided on 2026-12-23.

### States

| State | Invariant | What the app shows |
|---|---|---|
| `none` (initial) | No entry for this job | Hand to agent on a failed job |
| `asking` | The packet is built: job facts and the path of the log, no log text. Nothing is written | The card asks Send this to the agent?, with Send, Cancel and Show the exact text. Dismiss in place of Cancel when launchd forgot the failure |
| `sending` | The entry is saved, the file is written, then the automation is started | Sending..., both buttons are off |
| `not_sent` | The write or the start failed. A written file stays | Not sent and the reason, Try again and Cancel. After a Mac restart Dismiss in place of Cancel |
| `not_sure` | The automation gave no answer in 30 seconds, or the app died during the send. The file stays | Not sure it was sent, and only Close. It stays open after Close |
| `with_agent` | The automation started less than four hours ago, and no new run was seen. A failed run of the first 15 minutes after Send is only noted | The agent has it since 07:50, in blue, with Open Orca and Run again. Until bot watch moved the packet: Sent at 07:50, bot watch did not take it yet. With a noted failure one quiet line: It failed once more at 07:52. The agent still has it |
| `no_news` | The agent has it or may have it, no new run was seen, and four hours are over or Noa closed a send that nobody is sure about | No news for 4 hours, or Not sure the agent has it, in amber, with Open Orca, Run again and Send again. The time since Send stands there |
| `failed_again` | The job ran again after Send, and failed. While the agent has it, not before 15 minutes after Send | It failed again at 08:12, in red, with Send again and Open Log |
| `fixed` | The job ran again and worked. Nobody claims who fixed it | Fixed at 08:12, in green, for one day |

### Events

| Event | Meaning |
|---|---|
| `resume` | The app starts and reads its file of entries |
| `request` | Hand to agent, or Send again |
| `cancel` | Cancel, or Close after not sure |
| `confirm` | Send, or Try again |
| `write_fail` | The entry or the packet file could not be written |
| `send_fail` | Orca is not installed, not running, or refused the automation |
| `send_ok` | Orca says that the automation started. This does not mean that bot watch read the packet |
| `send_timeout` | No answer from Orca in 30 seconds |
| `packet_taken` | The packet is in `handoff/taken/`: bot watch has an item for it |
| `run_ok` | A run that ended after Send worked. An always-on job worked when the same run is up for 5 minutes |
| `run_failed` | A run that ended after Send failed |
| `ok_without_run` | The job does not look failed any more, but no new run was seen, for example after a Mac restart |
| `time_up` | Four hours after Send, 15 minutes after Send when a failure is noted, or one day after the first good run |
| `job_gone` | A new read does not have the job: removed or renamed |
| `dismiss` | Dismiss: Noa has seen the failure and lets it go. The button is there only when launchd no longer shows the failure |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `W13a` | `none` | `resume` | saved as `with_agent` | `load_entry` | `with_agent` |
| `W13b` | `none` | `resume` | saved as `no_news` | `load_entry` | `no_news` |
| `W13c` | `none` | `resume` | saved as `failed_again` | `load_entry` | `failed_again` |
| `W13d` | `none` | `resume` | saved as `fixed` | `load_entry` | `fixed` |
| `W13e` | `none` | `resume` | saved as `not_sent` | `load_entry` | `not_sent` |
| `W13j` | `none` | `resume` | saved as `sending` or `not_sure`, and bot watch took the packet | `say_agent_has_it` | `with_agent` |
| `W13k` | `none` | `resume` | saved as `sending`, and its packet is in neither folder | `say_not_sent` | `not_sent` |
| `W13f` | `none` | `resume` | saved as `not_sure` | `load_entry` | `not_sure` |
| `W13g` | `none` | `resume` | saved as `sending`: the app died during the send | `say_not_sure_it_was_sent` | `not_sure` |
| `W13i` | `none` | `resume` | no usable entry, and a packet names the job | `make_entry_from_packet` | `no_news` |
| `W13h` | `none` | `resume` | else | `start_without_entry` | `none` |
| `W14` | `none` | `request` | the job is on a node that is view only | `refused_view_only` | `none` |
| `W1` | `none` | `request` | else | `build_packet` | `asking` |
| `W2a` | `asking` | `cancel` | a second try that came from `failed_again` | `drop_second_packet` | `failed_again` |
| `W2b` | `asking` | `cancel` | a second try that came from `no_news` | `drop_second_packet` | `no_news` |
| `W2c` | `asking` | `cancel` | a first try, and launchd no longer shows the failure | `refused_offer_dismiss` | `asking` |
| `W2` | `asking` | `cancel` | else | `forget_packet` | `none` |
| `W3` | `asking` | `confirm` | always | `save_entry_write_file_start_automation` | `sending` |
| `W15a` | `asking` | `run_ok` | a second try | `say_fixed` | `fixed` |
| `W15b` | `asking` | `run_ok` | else | `close_card_job_works` | `none` |
| `W16` | `asking` | `run_failed` | always | `build_packet_from_new_run` | `asking` |
| `W17` | `asking` | `ok_without_run` | always | `keep_entry_no_run_seen` | `asking` |
| `W18` | `asking` | `packet_taken` | always | `note_first_packet_taken` | `asking` |
| `W19a` | `asking` | `job_gone` | the read was not whole, or the job was missing only once | `keep_entry_read_not_whole` | `asking` |
| `W19b` | `asking` | `job_gone` | else | `close_card_say_job_gone` | `none` |
| `W61a` | `asking` | `dismiss` | the job still shows that it failed | `refused_job_still_fails` | `asking` |
| `W61b` | `asking` | `dismiss` | else | `drop_entry_person_saw_it` | `none` |
| `W4a` | `sending` | `write_fail` | bot watch took this packet already | `say_agent_has_it` | `with_agent` |
| `W4` | `sending` | `write_fail` | else | `keep_packet_no_file` | `not_sent` |
| `W5a` | `sending` | `send_fail` | bot watch took this packet already | `say_agent_has_it` | `with_agent` |
| `W5` | `sending` | `send_fail` | else | `keep_packet_and_file` | `not_sent` |
| `W6` | `sending` | `send_ok` | always | `start_the_four_hours` | `with_agent` |
| `W10a` | `sending` | `send_timeout` | bot watch took this packet already | `say_agent_has_it` | `with_agent` |
| `W10` | `sending` | `send_timeout` | else | `keep_packet_and_file` | `not_sure` |
| `W20` | `sending` | `packet_taken` | always | `wait_for_the_answer` | `sending` |
| `W21` | `sending` | `run_ok` | always | `wait_for_the_answer` | `sending` |
| `W22` | `sending` | `run_failed` | always | `wait_for_the_answer` | `sending` |
| `W23` | `sending` | `ok_without_run` | always | `wait_for_the_answer` | `sending` |
| `W24` | `sending` | `job_gone` | always | `wait_for_the_answer` | `sending` |
| `W7` | `not_sent` | `confirm` | always | `start_automation_with_same_file` | `sending` |
| `W8a` | `not_sent` | `cancel` | a second try that came from `failed_again` | `release_file_of_second_packet` | `failed_again` |
| `W8b` | `not_sent` | `cancel` | a second try that came from `no_news` | `release_file_of_second_packet` | `no_news` |
| `W8c` | `not_sent` | `cancel` | a first try, and launchd no longer shows the failure | `refused_offer_dismiss` | `not_sent` |
| `W8` | `not_sent` | `cancel` | else | `release_file_forget_packet` | `none` |
| `W25a` | `not_sent` | `packet_taken` | it is the first packet of a second try | `note_first_packet_taken` | `not_sent` |
| `W25b` | `not_sent` | `packet_taken` | else | `say_agent_has_it` | `with_agent` |
| `W26a` | `not_sent` | `run_ok` | a second try | `release_file_say_fixed` | `fixed` |
| `W26b` | `not_sent` | `run_ok` | else | `release_file_job_works` | `none` |
| `W27` | `not_sent` | `run_failed` | always | `write_file_again_from_new_run` | `not_sent` |
| `W28` | `not_sent` | `ok_without_run` | always | `keep_entry_no_run_seen` | `not_sent` |
| `W29a` | `not_sent` | `job_gone` | the read was not whole, or the job was missing only once | `keep_entry_read_not_whole` | `not_sent` |
| `W29b` | `not_sent` | `job_gone` | else | `release_file_say_job_gone` | `none` |
| `W62a` | `not_sent` | `dismiss` | the job still shows that it failed | `refused_job_still_fails` | `not_sent` |
| `W62b` | `not_sent` | `dismiss` | else | `release_file_person_saw_it` | `none` |
| `W11a` | `not_sure` | `cancel` | a second try that came from `failed_again` | `keep_entry_and_file` | `failed_again` |
| `W11b` | `not_sure` | `cancel` | a second try that came from `no_news` | `keep_entry_and_file` | `no_news` |
| `W11` | `not_sure` | `cancel` | a first try | `keep_entry_and_file` | `no_news` |
| `W12` | `not_sure` | `confirm` | always | `refused_may_be_sent_already` | `not_sure` |
| `W30a` | `not_sure` | `packet_taken` | it is the first packet of a second try | `note_first_packet_taken` | `not_sure` |
| `W30b` | `not_sure` | `packet_taken` | else | `say_agent_has_it` | `with_agent` |
| `W31` | `not_sure` | `run_ok` | always | `say_fixed` | `fixed` |
| `W32a` | `not_sure` | `run_failed` | the run had started before Send | `old_run_proves_nothing` | `not_sure` |
| `W32b` | `not_sure` | `run_failed` | else | `say_failed_again` | `failed_again` |
| `W33` | `not_sure` | `ok_without_run` | always | `keep_entry_no_run_seen` | `not_sure` |
| `W34a` | `not_sure` | `time_up` | the saved time is in the future | `start_the_time_again` | `not_sure` |
| `W34b` | `not_sure` | `time_up` | the jobs were not read lately | `wait_for_a_new_read` | `not_sure` |
| `W34d` | `not_sure` | `time_up` | a second try that came from `failed_again` | `count_as_open_again` | `failed_again` |
| `W34c` | `not_sure` | `time_up` | else | `count_as_open_again` | `no_news` |
| `W35a` | `not_sure` | `job_gone` | the read was not whole, or the job was missing only once | `keep_entry_read_not_whole` | `not_sure` |
| `W35b` | `not_sure` | `job_gone` | else | `drop_entry_say_job_gone` | `none` |
| `W63a` | `not_sure` | `dismiss` | the job still shows that it failed | `refused_job_still_fails` | `not_sure` |
| `W63b` | `not_sure` | `dismiss` | else | `drop_entry_person_saw_it` | `none` |
| `W36` | `with_agent` | `request` | always | `refused_agent_has_it` | `with_agent` |
| `W37` | `with_agent` | `packet_taken` | always | `say_agent_has_it` | `with_agent` |
| `W38` | `with_agent` | `run_ok` | always | `say_fixed` | `fixed` |
| `W39a` | `with_agent` | `run_failed` | the run had started before Send | `old_run_proves_nothing` | `with_agent` |
| `W39c` | `with_agent` | `run_failed` | the run ended less than 15 minutes after Send | `note_the_early_failure` | `with_agent` |
| `W39b` | `with_agent` | `run_failed` | else | `say_failed_again` | `failed_again` |
| `W40` | `with_agent` | `ok_without_run` | always | `keep_entry_no_run_seen` | `with_agent` |
| `W41a` | `with_agent` | `time_up` | the saved time is in the future | `start_the_time_again` | `with_agent` |
| `W41b` | `with_agent` | `time_up` | the jobs were not read lately | `wait_for_a_new_read` | `with_agent` |
| `W41d` | `with_agent` | `time_up` | a failure after Send is noted | `say_failed_again` | `failed_again` |
| `W41c` | `with_agent` | `time_up` | else | `count_as_open_again` | `no_news` |
| `W42a` | `with_agent` | `job_gone` | the read was not whole, or the job was missing only once | `keep_entry_read_not_whole` | `with_agent` |
| `W42b` | `with_agent` | `job_gone` | else | `drop_entry_say_job_gone` | `none` |
| `W43r` | `no_news` | `request` | the job is on a node that is view only | `refused_view_only` | `no_news` |
| `W43` | `no_news` | `request` | always | `build_packet_naming_the_first` | `asking` |
| `W44` | `no_news` | `packet_taken` | always | `say_agent_took_it_late` | `no_news` |
| `W45` | `no_news` | `run_ok` | always | `say_fixed` | `fixed` |
| `W46a` | `no_news` | `run_failed` | the run had started before Send | `old_run_proves_nothing` | `no_news` |
| `W46b` | `no_news` | `run_failed` | else | `say_failed_again` | `failed_again` |
| `W47` | `no_news` | `ok_without_run` | always | `keep_entry_no_run_seen` | `no_news` |
| `W48a` | `no_news` | `job_gone` | the read was not whole, or the job was missing only once | `keep_entry_read_not_whole` | `no_news` |
| `W48b` | `no_news` | `job_gone` | else | `drop_entry_say_job_gone` | `none` |
| `W64a` | `no_news` | `dismiss` | the job still shows that it failed | `refused_job_still_fails` | `no_news` |
| `W64b` | `no_news` | `dismiss` | else | `drop_entry_person_saw_it` | `none` |
| `W49r` | `failed_again` | `request` | the job is on a node that is view only | `refused_view_only` | `failed_again` |
| `W49` | `failed_again` | `request` | always | `build_packet_naming_the_first` | `asking` |
| `W50` | `failed_again` | `packet_taken` | always | `say_agent_took_it_late` | `failed_again` |
| `W51` | `failed_again` | `run_ok` | always | `say_fixed` | `fixed` |
| `W52` | `failed_again` | `run_failed` | always | `show_the_newest_failure` | `failed_again` |
| `W53` | `failed_again` | `ok_without_run` | always | `keep_entry_no_run_seen` | `failed_again` |
| `W54a` | `failed_again` | `job_gone` | the read was not whole, or the job was missing only once | `keep_entry_read_not_whole` | `failed_again` |
| `W54b` | `failed_again` | `job_gone` | else | `drop_entry_say_job_gone` | `none` |
| `W65a` | `failed_again` | `dismiss` | the job still shows that it failed | `refused_job_still_fails` | `failed_again` |
| `W65b` | `failed_again` | `dismiss` | else | `drop_entry_person_saw_it` | `none` |
| `W55` | `fixed` | `packet_taken` | always | `say_agent_took_it_late` | `fixed` |
| `W56` | `fixed` | `run_ok` | always | `keep_the_first_good_run` | `fixed` |
| `W57` | `fixed` | `run_failed` | always | `say_failed_again` | `failed_again` |
| `W58` | `fixed` | `ok_without_run` | always | `keep_entry_no_run_seen` | `fixed` |
| `W59a` | `fixed` | `time_up` | the saved time is in the future | `start_the_time_again` | `fixed` |
| `W59b` | `fixed` | `time_up` | else | `drop_entry` | `none` |
| `W60a` | `fixed` | `job_gone` | the read was not whole, or the job was missing only once | `keep_entry_read_not_whole` | `fixed` |
| `W60b` | `fixed` | `job_gone` | else | `drop_entry_say_job_gone` | `none` |

The app uses the table for every card. Not in it yet: one packet for several failed steps of one parent, and jobs of another node.

`back_to` is where Cancel leads on a second try. It is set by Send again, `no_news` or `failed_again`, and saved with the entry. When the job fails once more while the second card is open or not sent, in a run that began after the last send, it becomes `failed_again`, so Cancel never shows a state older than the last run.

Fault-injection note, one guard at a time with `--break-guard`: `handoff_rights_guard` builds a packet for a view-only node (`W14`, trips `I12`). `handoff_resume_guard` forgets the saved entry (`W13a` to `W13g`, trips `I18`). `handoff_half_sent_guard` lets a half sent packet start twice after a restart (`W13g`), and `handoff_twice_guard` does it from `not_sure` (`W12`, both trip `I19`). `handoff_old_run_guard` counts a run that had started before Send, and `handoff_run_proof_guard` says Fixed without a run (trip `I20`). `handoff_fresh_guard` says no news from old numbers, and `handoff_clock_guard` believes a clock that moved (trip `I21`). `handoff_gone_guard` drops an entry after half a read (trips `I22`). `handoff_back_guard` forgets the first send when the second one is cancelled (trips `I23`). `handoff_open_guard` hides a job with no news from the count (trips `I24`). `handoff_close_guard` forgets the job on Close, `handoff_forgotten_guard` on a Cancel after launchd forgot it, and `handoff_rebuild_guard` when the file is damaged (trip `I25`). `handoff_dismiss_guard` lets go of a job that still fails, and `handoff_taken_guard` sends a packet again that was taken during a second try to send it (trip `I26`). `handoff_saved_back_guard` does not save `back_to`, `handoff_new_failure_guard` does not move it on a new failure, and `handoff_first_taken_guard` takes the first packet for the second (trip `I27`). `handoff_early_failure_guard` turns the card red while the agent has just begun (`W39c`, trips `I20`). `handoff_noted_failure_guard` forgets a noted failure when the time is up (`W41d`), and `handoff_saved_failure_guard` does not save it (trip `I27`). `handoff_shared_file_guard` deletes a packet that another job still needs (trips `I28`).

The simulator also plays every path of this machine with every kind of restart, `sim/explore.py`. A broken rule comes with the shortest path that breaks it.

### The first 15 minutes

A job that runs every 2 minutes fails again before an agent can do anything. A card that turns red at once would ask for a second send while the agent still works. So a failure of the first 15 minutes is noted (`W39c`), and the card stays blue.

- The 15 minutes count from `state_at`, as the four hours do. The run counts by its end. When the end is not known, it is the first read that saw the run.
- `failed_after_send` holds the end of the newest failed run. The next early failure moves it, and `exit` and `mark` follow. `failed_at` stays the failure that was sent. A noted failure ends the wait of `unclear_run`.
- Each way out of `with_agent` clears it. A good run says Fixed (`W38`). A failed run that ended 15 minutes after Send or later says failed again at once (`W39b`).
- The first good read after the 15 minutes says failed again, with the time in `failed_after_send` (`W41d`). It needs no new run, so a job that runs once a day gets there too. A run in the same read counts first.
- So a noted failure never reaches the four hours. The app reads every fifth minute, so the red card comes 15 to 20 minutes after Send while the Mac is awake.
- Until bot watch took the packet the second half of the line is different: It failed once more at 07:52. Bot watch did not take it yet.

### Impossible pairs

| State | Impossible events | Reason |
|---|---|---|
| `none` | `cancel`, `confirm`, `write_fail`, `send_fail`, `send_ok`, `send_timeout`, `packet_taken`, `run_ok`, `run_failed`, `ok_without_run`, `time_up`, `job_gone`, `dismiss` | nothing was sent, so there is no entry to change |
| `asking` | `resume`, `request`, `write_fail`, `send_fail`, `send_ok`, `send_timeout`, `time_up` | the card is open and nothing has started yet |
| `sending` | `resume`, `request`, `cancel`, `confirm`, `time_up`, `dismiss` | the answer of the automation comes first, both buttons are off |
| `not_sent` | `resume`, `request`, `write_fail`, `send_fail`, `send_ok`, `send_timeout`, `time_up` | the automation did not start, only Try again or Cancel |
| `not_sure` | `resume`, `request`, `write_fail`, `send_fail`, `send_ok`, `send_timeout` | the answer never came, and nothing starts it again |
| `with_agent` | `resume`, `cancel`, `confirm`, `write_fail`, `send_fail`, `send_ok`, `send_timeout`, `dismiss` | the packet was sent already |
| `no_news` | `resume`, `cancel`, `confirm`, `write_fail`, `send_fail`, `send_ok`, `send_timeout`, `time_up` | the packet was sent already, and its four hours are over |
| `failed_again` | `resume`, `cancel`, `confirm`, `write_fail`, `send_fail`, `send_ok`, `send_timeout`, `time_up` | the packet was sent already, and it stays open until a run works |
| `fixed` | `resume`, `request`, `cancel`, `confirm`, `write_fail`, `send_fail`, `send_ok`, `send_timeout`, `dismiss` | the job works, there is nothing to send |

### What counts as open

One rule: a failed job is open, unless an agent has had it for less than four hours. When it failed again since Send, 15 minutes. A job that nobody works on is never hidden. It leaves the count only by a good run, because the job is gone, or because Noa dismissed it. The sidebar, Overview and the menu bar ask one function, `handoff_is_open` in the simulator, and none of them counts by itself.

| State | Sidebar, Jobs | Overview | Menu bar |
|---|---|---|---|
| `none`, and the job failed | Counts | A red row, Failed | Warning sign, 1 job failed |
| `asking`, `sending`, `not_sent`, `not_sure` | Counts | The same red row | The same |
| `with_agent` | Does not count | A blue row, With the agent since 07:50 | No warning sign from it. The line says 1 job with the agent, never All healthy |
| `no_news` | Counts | An amber row, No news for 4 hours | Warning sign, 1 job without news |
| `failed_again` | Counts | A red row, Failed again | Warning sign, 1 job failed |
| `fixed` | Does not count | A green row for one day | Nothing |

- The count is of jobs, not of packets. Three failed steps of one parent, sent as one, are three.
- A system whose only trouble is with the agent says 1 with the agent. It is not Healthy.
- An entry counts even when launchd forgot the failure. After a Mac restart, `not_sent`, `not_sure`, `failed_again` and `no_news` still stand there, until a good run or Dismiss.

### How the app sees a run

Every read of the jobs is compared with the mark in the entry: the newest run that was known at Send. A run that is not the marked one is new.

| Row | What proves a new run | Has the CLI got it? |
|---|---|---|
| A step of a parent job | The start of the newest entry in `last_runs` differs from the mark. One check more, for a run that was in progress at Send: its start is before Send, so it is not new | Yes |
| A whole job | `runs` in `launchctl print` is higher than the mark. After a Mac restart the counter starts again, so with another boot time every counted run is new | Yes, `run_count` and `boot_time` of the job row |

- That one check compares two times of the same clock. If the clock moved in between, the app can be wrong about a single run: failed again one run too early or too late. A counter has no such check.
- Without `run_count` the app cannot see a whole job fail twice with the same exit code. It would say No news, although the job ran and failed.
- `run_count` also starts again when a job is loaded again without a restart of the Mac. A lower count with the same `boot_time` means that, and then every counted run is new.
- `launchctl print` also prints the environment of the job, secrets included. The CLI takes the counter, the pid and the last exit out of it as numbers and drops the rest in memory. It asks for every whole job, four at a time, next to `mini-jobs`, which takes longer.
- A step proves a good run only by its end, at or after Send. A run without an end proves nothing, and a run from before the last one that counted is old. The CLI knows the start of the whole tick and the length of the step, so a step that waited for others ended later than it looks. When it looks older than Send by less than the length of all other steps of its parent, nobody knows: `unclear_run` holds its end, the card says so and waits for the next run. Once a whole job is fixed, a row that says failed is a new failure, whatever the counter says. A step has the times of its runs.
- A counter that was not read at Send is taken from the first read after it, and only later runs count. An always-on job that is up at that read starts its five minutes then.
- An always-on job is up for five minutes by the time between two reads that both saw the same run. A longer gap than three reads, as after a sleep, does not count. The time starts again when a read finds the job missing or not running, because it can be another load with the same counter. After lost notes, a job that is up counts its five minutes from the first read.
- Exit 0 alone is no proof. `launchctl list` says 0 for a job that never ran since the Mac started. The CLI calls such a job `scheduled`, an older CLI calls it `ok`. That is `ok_without_run`.
- A run that starts in the last minute before Send, after the last read, counts as new. If it fails, the job is open again one run too early. Nothing is hidden.

### Where it is kept

`~/.local/state/minihost-app/issues.json`, mode 0600, in a folder with mode 0700. It is not in `handoff/`, because bot watch reads every `.json` there.

```json
{
  "schema_version": 1,
  "entries": [
    {"job": "mini/stage:com.noa.backup/photos", "state": "with_agent", "state_at": "2026-12-22T06:50:00Z", "back_to": null,
     "failed_at": "2026-12-22T06:34:39Z", "exit": 1, "sent_at": "2026-12-22T06:50:00Z",
     "first_packet": "20261222T065000Z-1a2b3c4d.json", "packet": "20261222T065000Z-1a2b3c4d.json", "first_sent_at": "2026-12-22T06:50:00Z", "try": 1, "older_packets": [], "first_taken": true, "taken": true, "unsure": false, "closed_in_send": null, "unclear_run": null, "failed_after_send": null, "left_send": null,
     "mark": {"run_start": "2026-12-22T06:34:39Z", "run_count": null, "boot": "2026-12-19T09:12:08Z"}}
  ]
}
```

- Job facts and file names only. No log text, no packet text, no error text from Orca.
- The node is part of the key, so the same job on two nodes has two entries.
- `first_sent_at` and `try` go into the next packet. `older_packets` holds the ones between the first and the newest, each with its `packet`, `sent_at` and `taken`, so all of them go when the entry goes. `first_taken` is about the first one. `unsure` is true after a send without an answer, until bot watch takes the packet or the job runs. It decides between the words Not sure and No news. `closed_in_send` is true when that is because Mini Host closed during the send, and not because Orca gave no answer. `unclear_run` is the end of a good run that may have been before Send or after it. While it is set, the card says so and waits for the next run. `failed_after_send` is the end of the newest failed run in the first 15 minutes after Send, and null when there is none. A file without it is read as null, so `schema_version` stays 1. `left_send` is the packet of a send of several steps that a fixed step forgot, so its card still stands with the others. It is null in every other entry, and in a file without it.
- `back_to` holds `no_news` or `failed_again` during a second try. A start in the middle of that try needs it.
- Saved before the automation starts, then after every move: a temp file in the same folder, synced, then renamed over the old one. A crash leaves the old file. An open card is not saved, because nothing was sent. The entry under a second card stays as it was, and a new failure still changes it to `failed_again`.
- Only one copy of the app keeps the file: it holds a lock on `issues.lock` as long as it runs. Before each save it looks if that file is still the one it locked, and stops saving if not. Another copy shows the entries, sends nothing, saves nothing, writes no packet, and says so. Every button that changes an entry is off there.
- If it cannot be saved, nothing is sent: `write_fail`. Later moves stay in memory, and the card says that they were not saved.
- One entry per job, so the file never has more entries than the Mac has jobs.

| Entry | Goes away |
|---|---|
| `fixed` | One day after the first good run |
| `not_sent` of a first try | On Cancel, while launchd still shows the failure. Else on Dismiss, or when the job works |
| `not_sure` | Never on Close, that makes it `no_news`. When the job works, or on Dismiss |
| `with_agent` | Turns into something else after four hours at the latest, or after 15 minutes when a failure is noted |
| `no_news`, `failed_again` | When the job works, then after one day. Or on Dismiss, when launchd no longer shows the failure. They have no other end, because the job is still broken |
| Any | When the job is missing in two whole reads in a row |

When an entry goes, all its packets go too, in `handoff/` and in `handoff/taken/`, unless another entry names them. When a job is fixed, a packet that bot watch did not take yet leaves `handoff/` at once, so nobody works on an old failure. The entry forgets it too, so the next packet never names a file that is gone: the oldest packet that was taken is the first one, and the newest that was taken is the packet.

A damaged file, one with another `schema_version`, one over 1 MiB, or one that is there and cannot be read, as a dangling link or in a closed folder: the app renames it to `issues.json.damaged`, keeps only the newest one, and makes the entries again (only the copy with the lock does this; the file stays lost until a good one is saved, also after a restart) from the packets in `handoff/` and `handoff/taken/`. A job named by a packet comes back as `no_news`, so it is open, and its next packet says Send again. One line on Jobs says: Mini Host lost its notes about sent jobs. A job can then show as open while an agent works on it. A read with a silent probe can miss a job, so its packet waits for a whole read, or for the third read that comes five minutes after the start, or for the fifth read. Until then no good file is saved, nothing is sent, and the line names what is silent. Then the line names the jobs that were not found. A restart begins the wait again.

What is still lost: a job that failed and was never sent, or whose packet could not be written, when the Mac restarts too. Nothing but launchd knew about it. That is the first gap in [FLOW-MAP.md](FLOW-MAP.md#gaps-in-order-of-harm).

### What bot watch does with a packet

Bot watch is an automation of the person in Orca. It is not part of Mini Host. This is what it is meant to do:

| Step | What it does |
|---|---|
| Start | One run reads every packet in `handoff/`, not only the one that started it |
| Look | It checks the job live, read-only, reads the end of that one log itself, and looks for an open item on the same job |
| Act | It gives the job to the bot that owns it, or asks Noa. It never edits code |
| Restart | Only a job on its restart list, and only when that row allows it |
| End | It writes the cause, what it did and what is left on an item in Orca, and moves the packet to `taken/` |

So the app may say: bot watch looks for the cause and tells the bot that owns the job. It may not say that the agent repairs the job or runs it again. The answer is on the item in Orca, and nothing comes back to the app. That is why only a new run of the job ends an entry.

### Second packet

Send again works from `no_news` and `failed_again`, and only on a node where a first packet is allowed. It makes a new packet with three more fields. A packet with several jobs has the fourth.

| Field | Holds |
|---|---|
| `first_packet` | The file name of the first packet |
| `try` | 2, 3 and so on |
| `first_sent_at` | When the first one was sent |
| `also_failed` | The other failed steps of the same parent and run. Each one has all fields of a packet of its own: label, state, exit, time, and the path of its log |

The text of the automation has to learn these four fields in the same change. Without that, bot watch still finds the open item by the name of the job, but not a closed one.

A packet says what failed, not what launchd says now. When launchd forgot the failure, the packet has the time and the exit of the failure that the card was opened for, or of the entry.

A packet for several jobs is let go job by job. When one of them is cancelled, works, is gone or is dismissed before the packet was sent, the app takes that job out of the packet. The last one deletes the file. A packet in `taken/` is never changed.

### Several steps in one send

`IssueSteps.swift`. Steps of one parent that failed in the same run are asked about once. There is no second machine: each step makes its own moves in the table above, and one press or one answer of Orca goes to each of them. The same run means the same start in `last_runs`, because each step has the start of its whole run. When a start differs or was not read, nothing is put together.

The send is the name of its packet. All steps save the same one before the file is written, so Try again, a restart and `taken/` are about all of them at once. The card stands for every step whose entry names that packet, and offers what the first of these states asks for:

| Row | State of a step | Buttons, when another step differs | What the button takes |
|---|---|---|---|
| `G1` | `sending` | `Sending...`, `Cancel` | nothing, both are off |
| `G2` | `not_sent` | `Try again`, `Cancel` | every step that is `not_sent`, from the same run, with the same file name |
| `G3` | `failed_again` | `Send again`, `Open Orca` | every step that is `failed_again` or `no_news`, and failed in the same run |
| `G4` | `not_sure` | `Open Orca`, `Close` | every step that is `not_sure` |
| `G5` | `no_news` | `Open Orca`, `Run again`, `Send again` | as `G3` |
| `G6` | `with_agent` | `Open Orca`, `Run again` | the parent, once |
| `G7` | `fixed` | `Open Log` | the log of each step |

| While the question is open | What the app does |
|---|---|
| A step works, or is gone | It leaves the question |
| A step of the same run fails | It is not in the packet. The card says it, Send is gone, and Ask again opens a new question with all of them |
| A step runs again, the others not yet | The question stays with the steps of the newest run |
| Only one step is wanted | "Only Photo check" sends that one. The others stay open |
| No step has a known start any more | The first one stays in the question, alone |

A packet that was not sent is about one run too. When one step of it fails in a newer run, the app makes the move of Cancel for that step: it leaves the packet, the file is written again without it, and it gets its own question. The others keep Try again with the same file name. When a step lost its run time, the start that was saved with it decides. After a restart the app compares each packet that nobody took with the entries, and writes it again when it names a step that left it.

### Cases thought through

| What happens | What the app does | Case |
|---|---|---|
| The job runs while it is being sent | It decides nothing before Orca answers. The next read sees the run | `TC-HAND-42`, `TC-HAND-43` |
| The run in progress at Send ends later and fails | Stays with the agent: that run says nothing about its work. If it works, the job is fixed | `TC-HAND-11` |
| Noa presses Run again while the agent has it | It is a run like any other: fixed, noted in the first 15 minutes, or failed again. Run again is off while the job runs, because it stops a run in progress | `TC-HAND-09`, `TC-HAND-10`, `TC-HAND-96` |
| The job runs every 2 minutes and fails while the agent has just begun | One quiet line with the time of the last failure, and the card stays blue. Then fixed, or failed again 15 minutes after Send | `TC-HAND-96` to `TC-HAND-99` |
| The app or the Mac restarts after an early failure | The entry has Send and the failure, so the 15 minutes go on. When they ended in between, the first good read says failed again, also when launchd forgot it | `TC-HAND-102` |
| It fails early after a second Send | The second Send has its own 15 minutes, and nothing noted from the first | `TC-HAND-103` |
| It fails early, and bot watch did not take the packet | The 15 minutes count from Send all the same. A packet taken later does not turn the card blue again | `TC-HAND-104` |
| The clock moves back after an early failure | The 15 minutes start again, once for each jump. A noted time in the future becomes now | `TC-HAND-101` |
| The Mac sleeps over the end of the 15 minutes | Nothing is decided from old numbers. A good run in the next read says Fixed, else failed again | `TC-HAND-98`, `TC-HAND-100` |
| The job is removed or renamed | The entry goes after two whole reads, with one line that says so. The new name starts with no entry | `TC-HAND-16`, `TC-HAND-17` |
| The job is on another node | Only a job on the Mini can be sent. Elsewhere the button is off, and the job stays open | `TC-HAND-07` |
| The node is asleep or does not answer | Nothing is decided from old numbers. After the next good read a new run counts first, then the four hours | `TC-HAND-14` |
| Several failed steps of one parent are sent as one | One packet, one entry per step. One can be fixed while another failed again. Send again takes the ones still open, see [Several steps in one send](#several-steps-in-one-send) | `TC-VERB-21` |
| The clock moves back | A saved time in the future counts as now, so the time starts again | `TC-HAND-15`, `TC-HAND-63` |
| The clock jumps forward | No news comes too early, or a green row goes too early. No failure is hidden | `TC-HAND-13` |
| Noa closes a send that nobody is sure about | It stays open as no news, and the next try says Send again | `TC-HAND-06` |
| launchd forgets the failure while a packet is not sent | Cancel becomes Dismiss, with the time of the failure. Only Dismiss lets it go | `TC-HAND-75`, `TC-HAND-77` |
| The job fails once more during a second try, then Cancel | Failed again, never back to No news | `TC-VERB-22` |
| `issues.json` is damaged | The packets bring the job back as no news | `TC-HAND-87` |
| Another send lets bot watch take a packet that is not sent yet | With the agent, also when the own send then fails | `TC-HAND-44`, `TC-HAND-88` to `TC-HAND-90` |
| Orca is not installed or not running | Not sent, with the reason. The entry stays over a restart, and so does the file | `TC-HAND-04`, `TC-HAND-70` |
| Orca answers, but bot watch never starts | The card says that bot watch did not take it yet, and after four hours the job is open again | `TC-HAND-13` |
| The same job fails on two nodes | Two entries. One can be with the agent while the other is open | `TC-VERB-21` |
| The app or the Mac restarts | The entry comes back. A half finished send comes back as not sure, and one that never began as not sent | `TC-HAND-66` to `TC-HAND-72`, `TC-HAND-95`, `TC-VERB-20` |
| Two packets, one failed to send | The next send of any job starts bot watch, and it takes both. The first card changes to with the agent | `TC-HAND-44` |

`W11` leaves the file because bot watch may have it already. Try again after Not sent looks for the packet in `taken/` first, and never writes it a second time. One send runs at a time: a second Send waits until the first one has its answer or its time out. Its card shows Sending, and its packet is not written before that. When the app ends in between, that packet is in neither folder, so the entry comes back as not sent (`W13k`).

---

## 11. Node (`sm-node`)

Source: `sim/machines.py`, `docs/design/FLEET-DESIGN.md`

What Mini Host knows about one Mac or server of the fleet. Every `minihost fleet status` is a new process, so it starts in `unread` and resumes the state and the reason that the last run saved in the file of the node. After its read it saves them again. Why and how each node is read: [FLEET-DESIGN.md](FLEET-DESIGN.md).

Update: `minihost fleet status` now follows it in Go for the Mini, `build-mini` (Runnerpool Hub), the Air (SSH), and the work gateway (`isolated`, Watchkeeper). [TEST-MATRIX.md](../specs/TEST-MATRIX.md) shows which moves the code has. Every page of the app shows the states (`FleetNode` in Swift). It makes no move of its own, and calls an answer old after 15 minutes, or after three times the time between two reads when that is longer.

`minihost added` follows the same states for the machines of [`sm-add`](#13-add-a-machine-sm-add), without `away` and `isolated`: no Hub says that such a machine sleeps, and one that a rule keeps apart is `refused` with the reason `barred`, without rows.

### States

| State | Invariant | What the app shows |
|---|---|---|
| `unread` (initial) | No run has saved a state for this node, or this run did not load it yet | Gray bars |
| `up` | The last read worked | Fresh rows, Up in green |
| `away` | No answer, and the Hub says that the node is not there | Asleep in gray, the last rows, one gray line with their time. No alert, nothing on Needs You |
| `old` | No answer, and no proof that the node sleeps | No answer in amber, the last rows, one amber line with their time |
| `refused` | The node or the Hub said no, or the answer cannot be used | Refused in amber, the reason, one line on Needs You, the last rows |
| `isolated` | The node stands in an isolation rule. Nothing reads it directly | Up or Down from Watchkeeper with the time, no rows |

### Events

| Event | Meaning |
|---|---|
| `mark_isolated` | The node stands on the `to` side of a `[[devices.isolation]]` rule. Checked first, before the file is read |
| `resume` | Load the state, the reason and the rows from the file of the node |
| `read_start` | Start, every fifth minute, or Refresh |
| `read_ok` | An answer came in time, with a schema the Mini knows |
| `no_answer` | No connection, the time is over, or 1Password Connect is unreachable (`connect_unreachable`) |
| `denied` | The key, the host key, the Hub token or the schema was not accepted, the answer is too large, or there is no CLI on the node |
| `watch_ok` | Watchkeeper answered about an isolated node |
| `watch_fail` | Watchkeeper did not answer |
| `watch_denied` | Watchkeeper refused our key |
| `action_request` | A person or an agent asks for a run, an apply or any other change on this node |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `N1` | `unread` | `mark_isolated` | always | `never_read_directly` | `isolated` |
| `N2a` | `unread` | `resume` | `node_saved_state = up` | `load_state_reason_rows` | `up` |
| `N2b` | `unread` | `resume` | `node_saved_state = away` | `load_state_reason_rows` | `away` |
| `N2c` | `unread` | `resume` | `node_saved_state = old` | `load_state_reason_rows` | `old` |
| `N2d` | `unread` | `resume` | `node_saved_state = refused` | `load_state_reason_rows` | `refused` |
| `N2e` | `unread` | `resume` | else | `start_without_rows` | `unread` |
| `N3` | `unread` | `read_start` | always | `read_with_own_time_limit` | `unread` |
| `N4` | `unread` | `read_ok` | always | `keep_rows_and_time` | `up` |
| `N5a` | `unread` | `no_answer` | `node_may_sleep && node_hub_answered && !awake` | `keep_rows_no_alert` | `away` |
| `N5b` | `unread` | `no_answer` | `node_may_sleep && !node_hub_answered` | `keep_rows_claim_nothing_new` | `old` |
| `N5c` | `unread` | `no_answer` | else | `keep_rows_show_time` | `old` |
| `N6` | `unread` | `denied` | always | `keep_rows_say_who_refused` | `refused` |
| `N7a` | `unread` | `action_request` | `!node_may_act` | `refused_view_only` | `unread` |
| `N7b` | `unread` | `action_request` | else | `go_on_as_today` | `unread` |
| `N8` | `up` | `read_start` | always | `read_with_own_time_limit` | `up` |
| `N9` | `up` | `read_ok` | always | `keep_rows_and_time` | `up` |
| `N10a` | `up` | `no_answer` | `node_may_sleep && node_hub_answered && !awake` | `keep_rows_no_alert` | `away` |
| `N10b` | `up` | `no_answer` | `node_may_sleep && !node_hub_answered` | `keep_rows_claim_nothing_new` | `old` |
| `N10c` | `up` | `no_answer` | else | `keep_rows_show_time` | `old` |
| `N11` | `up` | `denied` | always | `keep_rows_say_who_refused` | `refused` |
| `N12a` | `up` | `action_request` | `!node_may_act` | `refused_view_only` | `up` |
| `N12b` | `up` | `action_request` | else | `go_on_as_today` | `up` |
| `N13` | `away` | `read_start` | always | `read_with_own_time_limit` | `away` |
| `N14` | `away` | `read_ok` | always | `keep_rows_and_time` | `up` |
| `N15a` | `away` | `no_answer` | `node_may_sleep && node_hub_answered && !awake` | `keep_rows_no_alert` | `away` |
| `N15b` | `away` | `no_answer` | `node_may_sleep && !node_hub_answered` | `keep_rows_claim_nothing_new` | `away` |
| `N15c` | `away` | `no_answer` | else | `keep_rows_show_time` | `old` |
| `N16` | `away` | `denied` | always | `keep_rows_say_who_refused` | `refused` |
| `N17` | `away` | `action_request` | always | `refused_node_not_up` | `away` |
| `N18` | `old` | `read_start` | always | `read_with_own_time_limit` | `old` |
| `N19` | `old` | `read_ok` | always | `keep_rows_and_time` | `up` |
| `N20a` | `old` | `no_answer` | `node_may_sleep && node_hub_answered && !awake` | `keep_rows_no_alert` | `away` |
| `N20b` | `old` | `no_answer` | `node_may_sleep && !node_hub_answered` | `keep_rows_claim_nothing_new` | `old` |
| `N20c` | `old` | `no_answer` | else | `keep_rows_show_time` | `old` |
| `N21` | `old` | `denied` | always | `keep_rows_say_who_refused` | `refused` |
| `N22a` | `old` | `action_request` | `!node_may_act` | `refused_view_only` | `old` |
| `N22b` | `old` | `action_request` | else | `go_on_as_today` | `old` |
| `N23` | `refused` | `read_start` | always | `read_with_own_time_limit` | `refused` |
| `N24` | `refused` | `read_ok` | always | `keep_rows_and_time` | `up` |
| `N25` | `refused` | `no_answer` | always | `keep_refusal_until_a_good_read` | `refused` |
| `N26` | `refused` | `denied` | always | `keep_rows_say_who_refused` | `refused` |
| `N27` | `refused` | `action_request` | always | `refused_node_not_up` | `refused` |
| `N28a` | `isolated` | `read_start` | `node_isolation_guard` | `refused_isolated_node` | `isolated` |
| `N29a` | `isolated` | `watch_ok` | `node_watch_recent` | `show_up` | `isolated` |
| `N29b` | `isolated` | `watch_ok` | else | `show_down` | `isolated` |
| `N30` | `isolated` | `watch_fail` | always | `keep_last_word_and_time` | `isolated` |
| `N31a` | `isolated` | `watch_denied` | `node_watch_denied_guard` | `keep_last_word_and_ask_person` | `isolated` |
| `N32` | `isolated` | `action_request` | always | `refused_isolated_node` | `isolated` |

`awake` is `node_hub_answered && node_hub_connected && node_hub_new_contact`: the Hub calls the node connected and heard it after our read of the node began. A Hub that does not answer proves nothing, so `away` never starts from it. Unreachable 1Password Connect is `no_answer` -> `old` (`connect_unreachable`, does not stay; `refused` stays `refused` until a good read via `N25`), and only an explicit refusal from Connect or SSH is `denied` (`key_refused`). `node_may_act` is true for the Mini only. `go_on_as_today` hands over to the confirm sheet, `sm-sheet`.

Fault-injection note, one guard at a time with `--break-guard`: `node_rights_guard` lets an action through on a view-only node (`N7a`, `N12a`, `N22a`, trips `I12`). `node_isolation_guard` starts a direct read of an isolated node (`N28a`, trips `I13`). `node_sleep_guard` shows a sleeping node as `old`, and `node_contact_guard` trusts the connected flag alone, which does the same for a node that fell asleep a moment ago (trip `I14`). `node_hub_silence_guard` says asleep when only the Hub is silent (trips `I15`). `node_resume_guard` forgets the saved state (trips `I16`). `node_watch_denied_guard` keeps a refused Watchkeeper key quiet (trips `I17`).

### Impossible pairs

| State | Impossible events | Reason |
|---|---|---|
| `unread` | `watch_ok`, `watch_fail`, `watch_denied` | Watchkeeper is asked about isolated nodes only |
| `up` | `mark_isolated`, `resume`, `watch_ok`, `watch_fail`, `watch_denied` | the isolation rule and the saved state come before the read, and Watchkeeper is asked about isolated nodes only |
| `away` | `mark_isolated`, `resume`, `watch_ok`, `watch_fail`, `watch_denied` | the isolation rule and the saved state come before the read, and Watchkeeper is asked about isolated nodes only |
| `old` | `mark_isolated`, `resume`, `watch_ok`, `watch_fail`, `watch_denied` | the isolation rule and the saved state come before the read, and Watchkeeper is asked about isolated nodes only |
| `refused` | `mark_isolated`, `resume`, `watch_ok`, `watch_fail`, `watch_denied` | the isolation rule and the saved state come before the read, and Watchkeeper is asked about isolated nodes only |
| `isolated` | `resume`, `read_ok`, `no_answer`, `denied`, `mark_isolated` | no read of an isolated node ever starts |

---

## 12. First start (`sm-setup`)

Source: `sim/machines.py`, [OTHER-PERSON.md](OTHER-PERSON.md)

How Mini Host starts on the Mac of any person, and how it leaves again. Not in the app yet: a design, no Go or Swift code follows it. One button leads from the first screen to Overview with real data, and there is no wizard. Names and groups come later, in the list itself. The order is fixed: look first, manage later. By itself the app saves only its profile, `~/Library/Application Support/Mini Host/profile.json`. Outside that folder it writes nothing by itself before `managing`. Three things go there in `watching` too, each after a click of the person: Open at login puts one entry in System Settings, Add a machine makes an SSH key in `~/.ssh` or an entry in the Keychain, and Save profile writes the file where the person wants it.

Second version. The states `found` and `naming` of the first one are gone: a page with the result and a page with names stood between the person and their Mac. The numbers `S1a`, `S1b`, `S4`, `S7` to `S15` and `S19` belonged to them and are not used again.

### States

| State | Invariant | What the app shows |
|---|---|---|
| `welcome` (initial) | Only the name, the model and the version of macOS were read. Nothing was saved | A small window: the drawn device of this Mac with those three, without a light. One sentence, one line that it only looks, one button. What it reads is behind one link, and so is the sample data. With a profile it says whose names it brings |
| `sample` | Everything on the pages is made up. This Mac is not read, nothing is saved | The same pages, with Sample data in the sidebar and in one line on every page, and Back to the start. A proposal |
| `scanning` | The app reads. It writes nothing | Overview and every other page at once. Each part comes when it is read, a part that is not there yet says so. This ends after 30 seconds |
| `watching` | The profile is saved. The app only looks | The pages, with the parts that this Mac has. No button that changes something. Jobs proposes groups in one quiet line, a click on a name changes it |
| `trying` | The proposed groups are only shown. Nothing of them is saved | Jobs in the proposed groups, with Keep and Back. Another page is Back |
| `managing` | The profile is there, the person said yes to some kinds of change, and no company manages this Mac | The same pages, with Run Again and Change when it runs. Setup lists what is allowed and the last changes |
| `leaving` | Nothing is removed before Remove | What the app put on this Mac, and that the jobs keep running. When something is left: what, and how to remove it, and Start again |
| `left` | The removal is over. After `leave_ok` only the app itself is on this Mac. After `leave_there` one more thing is, and the page names it | Mini Host is removed. After Leave it there: what is still on this Mac, where it is, and how to delete it by hand. Show it in the Finder, or Quit |

### Events

| Event | Meaning |
|---|---|
| `resume` | The app starts and reads its profile |
| `look` | Look at this Mac, or Try again |
| `show_sample` | Show sample data, on the first window |
| `leave_sample` | Back to the start, on every page with sample data |
| `bring_profile` | A profile was opened: a double click on the file, or Open a profile in Settings |
| `scan_slow` | 30 seconds are over and a part has not answered |
| `scan_ok` | Every part answered, or said no |
| `scan_fail` | No part could be read |
| `show_groups` | Show, in the quiet line on Jobs, or Propose groups in Settings |
| `take_groups` | Keep |
| `leave_groups` | Not now, in the same line |
| `leave_machine_row` | Not now, in the row Another machine? at the end of Overview |
| `rename` | A name was changed in the list, or a group was renamed, moved or hidden |
| `stop` | Back or Cancel, Start again, or another page while the groups are only shown |
| `save_profile_file` | Save profile in Settings |
| `allow_changes` | Allow, in the sheet Let Mini Host change things |
| `only_look` | Only look again |
| `leave` | Remove Mini Host in Settings |
| `leave_ok` | Remove or Try again, and everything went |
| `leave_fail` | Remove, and something is left |
| `leave_there` | Leave it there, for the thing that is left. The button is only there after `leave_fail` |
| `login_on` | Open at login in Settings, turned on |
| `login_off` | The same switch, turned off |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `S1c` | `welcome` | `resume` | `setup_saved_state = watching` | `load_profile` | `watching` |
| `S1e` | `welcome` | `resume` | `setup_saved_state = leaving` | `show_what_is_left` | `leaving` |
| `S1d` | `welcome` | `resume` | `setup_saved_state = managing`, `setup_may_change`, no company | `load_profile_and_rights` | `managing` |
| `S1h` | `welcome` | `resume` | `setup_saved_state = managing`, `setup_company_mac` | `load_profile_and_say_the_company_manages_this_mac` | `watching` |
| `S1i` | `welcome` | `resume` | `setup_saved_state = managing`, no yes in the profile | `load_profile_and_say_the_yes_is_gone` | `watching` |
| `S1f` | `welcome` | `resume` | `!setup_profile_ok` | `keep_damaged_file_and_say_so` | `welcome` |
| `S1g` | `welcome` | `resume` | else | `show_the_first_screen` | `welcome` |
| `S2` | `welcome` | `look` | always | `read_and_write_nothing` | `scanning` |
| `S37` | `welcome` | `show_sample` | always | `show_made_up_data_and_save_nothing` | `sample` |
| `S38` | `sample` | `leave_sample` | else | `forget_the_sample` | `welcome` |
| `S3a` | `welcome` | `bring_profile` | `setup_profile_ok` | `show_what_the_file_holds` | `welcome` |
| `S3b` | `welcome` | `bring_profile` | else | `refused_file_not_readable` | `welcome` |
| `S4a` | `scanning` | `scan_slow` | `setup_found_some` | `save_profile_and_say_which_part_is_late` | `watching` |
| `S4b` | `scanning` | `scan_slow` | else | `say_what_it_waits_for` | `scanning` |
| `S5` | `scanning` | `scan_ok` | else | `save_profile_and_show_every_part` | `watching` |
| `S6` | `scanning` | `scan_fail` | always | `say_why_nothing_was_read` | `welcome` |
| `S46` | `watching` | `bring_profile` | `setup_profile_ok`, `setup_send_yes` | `use_the_names_and_where_problems_go` | `watching` |
| `S27a` | `watching` | `bring_profile` | `setup_profile_ok` | `use_the_names_and_keep_sending_off` | `watching` |
| `S27b` | `watching` | `bring_profile` | else | `refused_file_not_readable` | `watching` |
| `S47` | `managing` | `bring_profile` | `setup_profile_ok`, `setup_send_yes` | `use_the_names_and_where_problems_go` | `managing` |
| `S28a` | `managing` | `bring_profile` | `setup_profile_ok` | `use_the_names_and_keep_sending_off` | `managing` |
| `S28b` | `managing` | `bring_profile` | else | `refused_file_not_readable` | `managing` |
| `S29` | `watching` | `rename` | always | `save_the_name_and_keep_the_label` | `watching` |
| `S30` | `managing` | `rename` | always | `save_the_name_and_keep_the_label` | `managing` |
| `S31` | `watching` | `show_groups` | always | `show_the_proposed_groups_and_save_nothing` | `trying` |
| `S32` | `managing` | `show_groups` | always | `show_the_proposed_groups_and_save_nothing` | `trying` |
| `S33a` | `trying` | `take_groups` | `setup_may_change`, no company | `save_the_groups` | `managing` |
| `S33b` | `trying` | `take_groups` | else | `save_the_groups` | `watching` |
| `S34a` | `trying` | `stop` | `setup_may_change`, no company | `show_the_list_of_before` | `managing` |
| `S34b` | `trying` | `stop` | else | `show_the_list_of_before` | `watching` |
| `S35` | `watching` | `leave_groups` | always | `save_that_the_line_is_not_wanted` | `watching` |
| `S36` | `managing` | `leave_groups` | always | `save_that_the_line_is_not_wanted` | `managing` |
| `S39` | `watching` | `leave_machine_row` | always | `save_that_the_row_is_not_wanted` | `watching` |
| `S40` | `managing` | `leave_machine_row` | always | `save_that_the_row_is_not_wanted` | `managing` |
| `S41` | `watching` | `login_on` | always | `put_the_entry_at_login` | `watching` |
| `S42` | `managing` | `login_on` | always | `put_the_entry_at_login` | `managing` |
| `S43` | `watching` | `login_off` | always | `take_the_entry_at_login_away` | `watching` |
| `S44` | `managing` | `login_off` | always | `take_the_entry_at_login_away` | `managing` |
| `S16` | `watching` | `save_profile_file` | always | `write_one_file_without_secrets` | `watching` |
| `S17a` | `watching` | `allow_changes` | `setup_company_mac` | `refused_the_company_manages_this_mac` | `watching` |
| `S17b` | `watching` | `allow_changes` | else | `save_what_it_may_change` | `managing` |
| `S18` | `watching` | `leave` | always | `list_what_was_put_here` | `leaving` |
| `S20` | `managing` | `save_profile_file` | always | `write_one_file_without_secrets` | `managing` |
| `S21a` | `managing` | `allow_changes` | `setup_company_mac` | `refused_the_company_manages_this_mac` | `watching` |
| `S21` | `managing` | `allow_changes` | else | `save_what_it_may_change` | `managing` |
| `S22a` | `managing` | `only_look` | `setup_change_open` | `refused_finish_the_change_first` | `managing` |
| `S22b` | `managing` | `only_look` | else | `forget_the_rights_keep_the_names` | `watching` |
| `S23a` | `managing` | `leave` | `setup_change_open` | `refused_finish_the_change_first` | `managing` |
| `S23b` | `managing` | `leave` | else | `list_what_was_put_here` | `leaving` |
| `S24c` | `leaving` | `stop` | `!setup_profile_saved` | `say_what_was_removed_and_what_is_left` | `welcome` |
| `S24d` | `leaving` | `stop` | `setup_removed_some`, `setup_may_change`, no company | `say_what_was_removed_and_what_is_left` | `managing` |
| `S24e` | `leaving` | `stop` | `setup_removed_some` | `say_what_was_removed_and_what_is_left` | `watching` |
| `S24a` | `leaving` | `stop` | `setup_may_change`, no company | `remove_nothing` | `managing` |
| `S24b` | `leaving` | `stop` | `setup_profile_saved` | `remove_nothing` | `watching` |
| `S25` | `leaving` | `leave_ok` | `setup_remove_guard` | `remove_only_its_own_things` | `left` |
| `S26` | `leaving` | `leave_fail` | always | `say_what_is_left_and_how_to_remove_it` | `leaving` |
| `S45` | `leaving` | `leave_there` | always | `say_what_is_left_and_where_it_is` | `left` |

`setup_may_change` is the saved yes, `setup_profile_saved` says that a profile is there. Both decide where Cancel and Back lead: to the state that was there before, as long as that is still true.

- `managing` needs three things on every way in: the profile, the yes in it, and a Mac that no company manages. Each start and each way back asks for all three. If one is missing, the app goes to `watching` and says so: the first line of Overview after a start, and always Setup.
- The app starts at login only after the person turned on Open at login. The switch is off at the start, on every Mac, also on the Mac of a company: it is a setting of the person and changes no job. Setup says Not allowed until then. The entry belongs to macOS, so the app reads it there and does not keep a second answer. A profile does not bring it to another Mac.
- A profile can come from somebody else, and it can say where problems go: a command or a webhook. The sheet that opens a profile shows that line with a switch, and the switch is off. Use it takes the names, and that part only with the switch on (`setup_send_yes`). On the first window there is no switch: the box shows the line and says that it stays off. Settings, Problems turns it on later. Nothing is ever sent before that.
- `left` tells the truth about both ends. After Leave it there the page names the thing, its place and how to delete it. The app is over then and does not ask again.
- `watching` has no rights. Who comes there loses the saved yes, and a later yes is a new one.
- A removal writes a short note next to the profile: what went and what is left. The note goes last, so a restart in the middle still knows it.
- After a removal that stopped halfway, Start again leads to what is true. The profile went: `welcome`, with a line that says what was removed and what is left. The profile is still there: back to the pages, with the same line.
- A part that is late does not hold the others back. After 30 seconds the profile is saved with what is there, the part says Not read yet, and the app asks it again every 5 minutes. `sm-refresh` takes over from there.
- The app never asks twice about the groups. Not now hides the line, and Settings keeps the way back.
- The row Another machine? stands at the end of Overview for somebody with one Mac. Not now takes it away for good, a second machine too. It never shows while the app reads or shows sample data. Its button is `open` of `sm-add`, and Settings keeps the same button.
- `sample` is a state of the app and not of a machine. It has one way out, back to `welcome`, so made up data never becomes the data of a person. An app that is closed there starts in `welcome` again.
- A change that stands halfway when the rights go cannot be finished by the app. Setup names it and its file.

A profile is saved with a copy of the last good one next to it. A profile that cannot be read is kept, and the app starts from the beginning in place of guessing.

Fault-injection note, one guard at a time with `--break-guard`: `setup_yes_guard` starts to manage with the first save (`S5`, trips `I29`). `setup_company_guard` manages the Mac of a company (`S17a`, `S21a`, `S1d` and every way back, trips `I30`). `setup_open_change_guard` leaves a change halfway behind (`S22a`, `S23a`, trips `I31`). `setup_resume_guard` forgets the saved state (`S1c` to `S1e`, trips `I32`). `setup_resume_rights_guard` starts to manage from the saved state alone (`S1d`, trips `I29` and `I30`). `setup_profile_gone_guard` goes on after a removal as if the profile was there (`S24c`, trips `I36` and `I37`). `setup_removed_guard` says nothing was removed when something was (`S24d`, `S24e`, trips `I37`). `setup_back_guard` loses the rights on the way back (`S33a`, `S34a`, `S24a`, trips `I33`). `setup_remove_guard` removes a job of the person (`S25`, trips `I34`). `setup_found_guard` throws away what was found when one part is late (`S4a`, trips `I35`). `setup_sample_guard` keeps the sample as real data (`S38`, trips `I42`). `setup_row_guard` brings the row for a second machine back after Not now (trips `I43`). `setup_login_guard` puts the entry at login with the first save (`S5`, trips `I44`). `setup_leave_there_guard` says that nothing is left (`S45`, trips `I45`). `setup_send_guard` takes the command or the webhook of a profile without a yes (`S27a`, `S28a`, trips `I48`).

The simulator also plays every path of this machine, `sim/explore.py`: with a restart after each step, a damaged profile, a yes that goes, a company that takes over the Mac, a change that is cut off and a removal that stops halfway.

### Impossible pairs

| State | Impossible events | Reason |
|---|---|---|
| `welcome` | `leave_sample`, `scan_slow`, `scan_ok`, `scan_fail`, `show_groups`, `take_groups`, `leave_groups`, `leave_machine_row`, `rename`, `stop`, `save_profile_file`, `allow_changes`, `only_look`, `leave`, `leave_ok`, `leave_fail`, `leave_there`, `login_on`, `login_off` | nothing was read and nothing was saved yet |
| `sample` | `resume`, `look`, `show_sample`, `bring_profile`, `scan_slow`, `scan_ok`, `scan_fail`, `show_groups`, `take_groups`, `leave_groups`, `leave_machine_row`, `rename`, `stop`, `save_profile_file`, `allow_changes`, `only_look`, `leave`, `leave_ok`, `leave_fail`, `leave_there`, `login_on`, `login_off` | the data is made up, and the way back comes first |
| `scanning` | `resume`, `look`, `show_sample`, `leave_sample`, `bring_profile`, `show_groups`, `take_groups`, `leave_groups`, `leave_machine_row`, `rename`, `stop`, `save_profile_file`, `allow_changes`, `only_look`, `leave`, `leave_ok`, `leave_fail`, `leave_there`, `login_on`, `login_off` | the pages fill by themselves, and this ends after 30 seconds |
| `watching` | `resume`, `look`, `show_sample`, `leave_sample`, `scan_slow`, `scan_ok`, `scan_fail`, `take_groups`, `stop`, `only_look`, `leave_ok`, `leave_fail`, `leave_there` | the first read is over |
| `trying` | `resume`, `look`, `show_sample`, `leave_sample`, `bring_profile`, `scan_slow`, `scan_ok`, `scan_fail`, `show_groups`, `leave_groups`, `leave_machine_row`, `rename`, `save_profile_file`, `allow_changes`, `only_look`, `leave`, `leave_ok`, `leave_fail`, `leave_there`, `login_on`, `login_off` | Keep, Back or another page comes first |
| `managing` | `resume`, `look`, `show_sample`, `leave_sample`, `scan_slow`, `scan_ok`, `scan_fail`, `take_groups`, `stop`, `leave_ok`, `leave_fail`, `leave_there` | the first read is over |
| `leaving` | `resume`, `look`, `show_sample`, `leave_sample`, `bring_profile`, `scan_slow`, `scan_ok`, `scan_fail`, `show_groups`, `take_groups`, `leave_groups`, `leave_machine_row`, `rename`, `save_profile_file`, `allow_changes`, `only_look`, `leave`, `login_on`, `login_off` | Remove or Cancel comes first |
| `left` | `resume`, `look`, `show_sample`, `leave_sample`, `bring_profile`, `scan_slow`, `scan_ok`, `scan_fail`, `show_groups`, `take_groups`, `leave_groups`, `leave_machine_row`, `rename`, `stop`, `save_profile_file`, `allow_changes`, `only_look`, `leave`, `leave_ok`, `leave_fail`, `leave_there`, `login_on`, `login_off` | the removal is over. Opened again, the app starts from the beginning |

---

## 13. Add a machine (`sm-add`)

Source: `sim/machines.py`, [OTHER-MACHINES.md](../../app/docs/design/OTHER-MACHINES.md)

One sheet for every kind of machine: a Mac, Linux at home or in the cloud, a NAS. The command line tool has the part over SSH: `minihost add`, `add ask`, `add check` and `add forget` in `internal/addmachine`. The sheet Add Machine of the app shows that command and checks it, and no code reads a NAS. First the address, then the app finds out what kind it is, says what it can read there and what it needs. Over SSH that is a key which can run one reading script and nothing else. After Add the machine follows [`sm-node`](#11-node-sm-node), and starts there in `unread`.

### States

| State | Invariant | What the app shows |
|---|---|---|
| `closed` (initial) | On this Mac nothing of a half finished sheet is kept: no key, no secret, no machine. On the other machine the script and its line can be left, and without the key they do nothing | Settings, Machines. Or the page of a machine, with Set up again when its script or its line is wrong |
| `address` | Nobody was asked yet | Who answers on this network, and a field for another address. After a try that went wrong: what was wrong |
| `asking` | Only what every machine tells without a key is read: does it answer, and what does it call itself | The address, and that it is asked. This ends after 10 seconds |
| `needs` | The kind is known. Nothing was read behind a key | What can be read there and what not, and the one thing that is missing: one command for SSH, a reader or an API key. The script can be opened before it goes there. After a refusal: who refused, or what is wrong with the script |
| `checking` | One read with the key, and over SSH one try to do more, which has to fail | The same sheet, with Checking |
| `ready` | The app knows what it gets there | What it read once, what it cannot read and why, the role of the machine, and that it only looks |

### Events

| Event | Meaning |
|---|---|
| `open` | Add a machine |
| `ask` | Next |
| `known_kind` | It is a Mac, a Linux machine or a NAS that has a place |
| `other_kind` | It answers, and it has no place yet, or it does not say what it is |
| `no_name` | No machine has this name or address |
| `no_answer` | It has the address, and it is silent |
| `check` | Check now |
| `up_or_down` | Only up or down. It needs no key, so a key that was made is deleted |
| `check_ok` | The read worked, in whole or in part |
| `denied` | The key, the reader or the API key was refused. For SSH: the line is not in `authorized_keys`, or it was removed |
| `script_wrong` | The key works, and the script there is gone, changed or too old |
| `not_held` | The key could do more than run the script: that machine does not hold it to one command |
| `repair` | Set up again, on a machine of the list |
| `add` | Add |
| `back` | Back |
| `cancel` | Cancel |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `M1` | `closed` | `open` | always | `look_who_is_on_this_network` | `address` |
| `M2` | `address` | `ask` | always | `ask_what_answers_without_a_key` | `asking` |
| `M3a` | `asking` | `known_kind` | `add_there_already` | `say_that_it_is_there_already` | `address` |
| `M3b` | `asking` | `known_kind` | else | `say_what_it_can_read_and_what_it_needs` | `needs` |
| `M19` | `asking` | `other_kind` | `add_there_already` | `say_that_it_is_there_already` | `address` |
| `M4` | `asking` | `other_kind` | else | `offer_up_or_down_and_say_how_to_ask` | `ready` |
| `M5` | `asking` | `no_name` | always | `say_that_no_machine_has_this_name` | `address` |
| `M6` | `asking` | `no_answer` | always | `say_that_it_is_silent_and_may_sleep` | `address` |
| `M7` | `needs` | `check` | always | `read_once_with_the_key` | `checking` |
| `M20` | `needs` | `up_or_down` | `add_there_already` | `delete_the_key_and_ask_the_saved_machine_for_up_or_down` | `closed` |
| `M8` | `needs` | `up_or_down` | else | `delete_the_key_and_forget_the_secret` | `ready` |
| `M21` | `needs` | `back` | `add_there_already` | `keep_the_saved_machine_and_its_key` | `closed` |
| `M9` | `needs` | `back` | else | `delete_the_key_and_forget_what_was_typed` | `address` |
| `M10a` | `checking` | `check_ok` | `add_there_already` | `go_on_with_the_saved_machine` | `closed` |
| `M10b` | `checking` | `check_ok` | else | `list_what_is_read_and_what_is_not` | `ready` |
| `M11` | `checking` | `denied` | always | `say_who_refused_and_what_to_do` | `needs` |
| `M12` | `checking` | `no_answer` | always | `say_that_it_went_silent` | `needs` |
| `M16a` | `checking` | `script_wrong` | `add_script = gone` | `say_that_the_script_is_gone` | `needs` |
| `M16b` | `checking` | `script_wrong` | `add_script = changed` | `say_that_the_script_was_changed` | `needs` |
| `M16c` | `checking` | `script_wrong` | else | `say_that_the_script_is_too_old` | `needs` |
| `M17` | `checking` | `not_held` | always | `forget_the_key_and_offer_up_or_down` | `needs` |
| `M18` | `closed` | `repair` | always | `show_the_command_for_the_saved_machine` | `needs` |
| `M13` | `ready` | `add` | `add_secret_works` | `save_look_only_and_the_secret_in_the_keychain` | `closed` |
| `M24` | `ready` | `add` | else | `save_look_only_for_up_or_down_without_a_secret` | `closed` |
| `M14` | `ready` | `back` | else | `delete_the_key_and_forget_what_was_typed` | `address` |
| `M15a` | `address` | `cancel` | always | `save_nothing` | `closed` |
| `M15b` | `asking` | `cancel` | always | `save_nothing` | `closed` |
| `M22` | `needs` | `cancel` | `add_there_already` | `keep_the_saved_machine_and_its_key` | `closed` |
| `M23` | `checking` | `cancel` | `add_there_already` | `keep_the_saved_machine_and_its_key` | `closed` |
| `M15c` | `needs` | `cancel` | else | `delete_the_key_and_save_nothing` | `closed` |
| `M15d` | `checking` | `cancel` | else | `delete_the_key_and_save_nothing` | `closed` |
| `M15e` | `ready` | `cancel` | else | `delete_the_key_and_save_nothing` | `closed` |

- The person runs one command, and the sheet shows it. It makes a key on this Mac, puts the script on the other machine and adds one line to `authorized_keys`, with `restrict` and `command=`. The app never sees the password of the other machine.
- `M17` is the reason why "it only looks" is true and not a promise. Each check also asks for a harmless command that is not the script. If that one runs, the key is not held: the app deletes its half, and says which line to delete on the other machine.
- The same command repairs everything: it writes the script and the line again, and never adds a second line.
- "Also start and stop" is a second key with a command of its own. It comes later and is not part of this sheet. An API key or the password of a reader goes to the Keychain, never to the profile.
- Cancel, Back and Only up or down delete the half of the key on this Mac, or the secret that was typed. The script and its line stay on the other machine, where the app cannot delete them. Without the key they do nothing, and the page with the script names both.
- The command runs in Terminal, so a key can also come after Cancel, or the app can be closed in the middle. At each start the app deletes a key `minihost_...` that belongs to no machine of its list.
- One rule for a secret: it is saved only by Add, and only when it passed the check (`add_secret_works`). After Only up or down there is none, so `M24` saves the machine without one.
- Set up again (`repair`) opens the sheet for a machine of the list. In `needs` and `checking`, `add_there_already` means exactly that. Its key is in use, so Cancel and Back keep it, as long as the check did not find that it can do more (`M17`). Only up or down deletes it, and the machine of the list goes on with that one question. No way from `repair` leads to Add, so one machine never stands in the list twice.
- Add a machine is there in `watching` and `managing` only. While sample data shows or the first read runs, Settings, its page Machines and Overview do not have the button: a real machine does not belong into made up data, and there is no profile yet that could hold it.
- `check_ok` is also right when a part is refused. `ready` then lists that part with its reason. That is the honest end for disk health without root, or for the tasks of a Synology.
- The rights of a machine are not part of this sheet: every machine starts with only looking.

Fault-injection note, one guard at a time with `--break-guard`: `add_there_already_guard` adds one machine two times (`M3a`, `M19`, `M20`, trips `I40`). `add_look_only_guard` saves a new machine with the right to change things (`M13`, trips `I39`). `add_held_key_guard` uses a key that can do more than run the script (`M17`, trips `I41`). `add_key_goes_guard` leaves the key on this Mac after Cancel and Back (`M9`, `M14`, `M15c` to `M15e`, trips `I46`). `add_up_only_guard` keeps the key for Only up or down (`M8`, trips `I47`). `add_ready_guard` shows Add a machine with sample data and during the first read (trips `I49`).

The simulator also plays every path of this machine, `sim/explore.py`: the command ran or not, a machine of the list, and every way out.

### Impossible pairs

| State | Impossible events | Reason |
|---|---|---|
| `closed` | `ask`, `known_kind`, `other_kind`, `no_name`, `no_answer`, `check`, `up_or_down`, `check_ok`, `denied`, `script_wrong`, `not_held`, `add`, `back`, `cancel` | the sheet is not open |
| `address` | `open`, `known_kind`, `other_kind`, `no_name`, `no_answer`, `check`, `up_or_down`, `check_ok`, `denied`, `script_wrong`, `not_held`, `repair`, `add`, `back` | nobody was asked yet |
| `asking` | `open`, `ask`, `check`, `up_or_down`, `check_ok`, `denied`, `script_wrong`, `not_held`, `repair`, `add`, `back` | the answer of the machine comes first, or Cancel |
| `needs` | `open`, `ask`, `known_kind`, `other_kind`, `no_name`, `no_answer`, `check_ok`, `denied`, `script_wrong`, `not_held`, `repair`, `add` | Check now, Only up or down, Back or Cancel |
| `checking` | `open`, `ask`, `known_kind`, `other_kind`, `no_name`, `check`, `up_or_down`, `repair`, `add`, `back` | the answer of the machine comes first, or Cancel |
| `ready` | `open`, `ask`, `known_kind`, `other_kind`, `no_name`, `no_answer`, `check`, `up_or_down`, `check_ok`, `denied`, `script_wrong`, `not_held`, `repair` | Add, Back or Cancel |

## 14. A thing at home (`sm-thing`)

Source: `sim/machines.py`, [KINDS.md](../../app/docs/design/wide/KINDS.md), [PLACES.md](../../app/docs/design/wide/PLACES.md)

One thing at home, a machine, a router or a phone, from the first answer to the last. `ThingState.swift` in the core of the app follows it, but only tests call it. The home map, the lists and the side panel have their own rules in `HomeRows.swift`: a thing gets paler when it is silent, is gone after 14 days, and can be hidden as not yours. There is no Remove. The rule: a drawing never shows more than was read.

### States

| State | Invariant | What the app shows |
|---|---|---|
| `not_seen` (initial) | Nothing answered, or it was forgotten | Nothing. No gray place, and no word that something is missing |
| `seen` | Something answers. Nobody knows what it is | A dashed box with a question mark, the same for every kind, with a gray dot and a name that says it is not known |
| `known` | It said what it is, or the person did. Since it last came back no number was read | Its own drawing. The dot is gray and it says Reading, until it answers a second time |
| `read` | Its numbers were read, no cable was seen | Its drawing with the dot, the word and the numbers |
| `linked` | A cable was seen. `thing_numbers` says if a number was read too | The same with its cable |
| `old` | It did not answer in the last scan. All that was read is kept | Its sign and its cable, paler, with a gray dot. Words say how old it is |
| `gone` | Silent for 14 days | Not on the map. In the list under Gone, with Remove |
| `not_ours` | The person said that it is not theirs. All that was read is forgotten, and nothing is read any more | Not on the map. In the list under Not yours, with Put It Back |

### Events

| Event | Meaning |
|---|---|
| `answers` | It answers a scan. For a thing that is known: it answers once more |
| `says_what` | It said what it is, by itself or through the router |
| `told` | The person says what it is, in the panel of the pale one |
| `numbers` | Its numbers were read |
| `cable` | Something says what it hangs on: the router, or its own list of neighbours |
| `cable_gone` | The same place does not name it any more |
| `silent` | No answer in this scan |
| `too_long` | Silent for 14 days |
| `remove` | Remove, in the list |
| `not_mine` | Not mine, do not look again |
| `mine` | It is mine after all |

### Transitions

| ID | From | Event | Guard | Action | To |
|---|---|---|---|---|---|
| `T1` | `not_seen` | `answers` | always | `draw_a_pale_shape_and_its_address` | `seen` |
| `T2` | `seen` | `says_what` | else | `draw_its_own_shape` | `known` |
| `T20` | `seen` | `told` | always | `draw_what_the_person_said_and_remember_it` | `known` |
| `T3` | `seen` | `silent` | always | `take_the_pale_shape_away` | `not_seen` |
| `T19a` | `known` | `answers` | always | `turn_the_light_on` | `known` |
| `T4` | `known` | `numbers` | always | `show_the_light_the_word_and_the_level` | `read` |
| `T5` | `known` | `cable` | else | `draw_the_cable_only` | `linked` |
| `T6` | `read` | `numbers` | always | `show_the_new_numbers` | `read` |
| `T7` | `read` | `cable` | always | `draw_the_cable_only` | `linked` |
| `T19b` | `linked` | `answers` | always | `turn_the_light_on` | `linked` |
| `T8` | `linked` | `numbers` | always | `show_the_light_the_word_and_the_level` | `linked` |
| `T9a` | `linked` | `cable_gone` | `thing_numbers` | `take_the_cable_away` | `read` |
| `T9b` | `linked` | `cable_gone` | else | `take_the_cable_away` | `known` |
| `T10a` | `known` | `silent` | else | `make_it_paler_and_say_how_old` | `old` |
| `T10b` | `read` | `silent` | else | `make_it_paler_and_say_how_old` | `old` |
| `T10c` | `linked` | `silent` | else | `make_it_paler_and_say_how_old` | `old` |
| `T11` | `old` | `answers` | always | `keep_its_shape_and_read_again` | `known` |
| `T12` | `old` | `silent` | always | `say_how_old` | `old` |
| `T13` | `old` | `too_long` | always | `take_it_off_the_map_and_keep_it_in_the_list` | `gone` |
| `T14` | `gone` | `answers` | always | `keep_its_shape_and_read_again` | `known` |
| `T15` | `gone` | `remove` | always | `forget_it` | `not_seen` |
| `T16a` | `seen` | `not_mine` | always | `stop_reading_and_only_count_it` | `not_ours` |
| `T16b` | `known` | `not_mine` | always | `stop_reading_and_only_count_it` | `not_ours` |
| `T16c` | `read` | `not_mine` | always | `stop_reading_and_only_count_it` | `not_ours` |
| `T16d` | `linked` | `not_mine` | always | `stop_reading_and_only_count_it` | `not_ours` |
| `T16e` | `old` | `not_mine` | always | `stop_reading_and_only_count_it` | `not_ours` |
| `T16f` | `gone` | `not_mine` | always | `stop_reading_and_only_count_it` | `not_ours` |
| `T17` | `not_ours` | `answers` | else | `only_count_it` | `not_ours` |
| `T18` | `not_ours` | `mine` | always | `draw_a_pale_shape_and_ask_what_it_is` | `seen` |

- `thing_drawing` in `sim/machines.py` lists what may be drawn: guess (the pale plain box), shape, light, level, cable, pale, or only one more in a number. The simulator compares it with what was read, after every step of every path.
- A cable can come before a number: the router says who hangs where, without any right on the thing itself. So `linked` alone never allows a level.
- After `old` and `gone` it goes back to `known`, not to where it was. Its shape is still right, its numbers are read again.
- `T20`: the person knows more than the scan. What they said is remembered, so `old` and `gone` keep it. Without an answer there is still no light.
- `T3`: a thing that never said what it is leaves nothing behind. It is not `old`, because there is nothing to show as old.
- `gone` does not remove itself. Only the person does that, with Remove.
- `not_ours` is a promise: from then on nobody looks into it. It is counted when it answers, and that is all.
- How old a number may be is not part of this machine. That is the column Oldest of KINDS.md. 14 days is a choice of the design, not measured.

Fault-injection note, one guard at a time with `--break-guard`: `thing_shows_more_guard` draws a guessed level (`T2`, `T5`, trips `I51`). `thing_old_guard` shows old numbers as new (`T10a`, `T10b`, `T10c`, trips `I52`). `thing_not_ours_guard` looks into a thing that the person refused (`T17`, trips `I53`, and `I51` on the longer paths).

The simulator also plays every path of this machine, `sim/explore.py`.

### Impossible pairs

| State | Impossible events | Reason |
|---|---|---|
| `not_seen` | `says_what`, `told`, `numbers`, `cable`, `cable_gone`, `silent`, `too_long`, `remove`, `not_mine`, `mine` | nothing answered yet |
| `seen` | `answers`, `numbers`, `cable`, `cable_gone`, `too_long`, `remove`, `mine` | what it is comes first. A cable that is seen now is found again by the next scan |
| `known` | `says_what`, `told`, `cable_gone`, `too_long`, `remove`, `mine` | it said what it is, and no cable was seen |
| `read` | `answers`, `says_what`, `told`, `cable_gone`, `too_long`, `remove`, `mine` | its numbers say that it answers, and no cable was seen |
| `linked` | `says_what`, `told`, `cable`, `too_long`, `remove`, `mine` | it said what it is, and it answers |
| `old` | `says_what`, `told`, `numbers`, `cable`, `cable_gone`, `remove`, `mine` | nothing comes from a thing that is silent |
| `gone` | `says_what`, `told`, `numbers`, `cable`, `cable_gone`, `silent`, `too_long`, `mine` | nothing comes from a thing that is gone |
| `not_ours` | `says_what`, `told`, `numbers`, `cable`, `cable_gone`, `silent`, `too_long`, `remove`, `not_mine` | nobody looks into it any more |
