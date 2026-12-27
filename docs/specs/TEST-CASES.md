# minihost Test Cases

Which Go or Swift test proves each move: [TEST-MATRIX.md](TEST-MATRIX.md), written by `sim/trace.py`.

Every row below maps 1:1 to `sim/cases.py`. The simulator checks expected end states, expected CLI exit codes (for verb cases), independent invariants `I1` through `I54` across every state machine in [STATE-MACHINES.md](../design/STATE-MACHINES.md), and doc-drift parity against `STATE-MACHINES.md` and `SYSTEM-DESIGN.md`.

## Invariants

| ID | Invariant | Checked how |
|---|---|---|
| `I1` | Root boundary: every root mutation uses an allowlisted `estate-root` verb; zero raw `sudo` | Independent oracle rejects any `fault_*_without_estate_root` or `fault_preflight_no_estate_root` action |
| `I2` | Preflight gate: no apply enters `preflight_ok` when required disk is missing/USB, tailnet is down, brew lock is held, `apply.lock` is held, an unfinished tx exists, or a root slot is written twice | Independent oracle rejects entering `preflight_ok` while `!disks_ok`, `!tailnet_ok`, `brew_lock_held`, `minihost_lock_held`, `unfinished_tx`, or `duplicate_root_slot` |
| `I3` | Half-apply safety: any `step_fail` in `preflight_ok` or `applying`, or `verify_fail` in `verifying`, enters `rolling_back`, never `planned` or `committed` | Independent oracle rejects non-`rolling_back` destinations on those three transitions |
| `I4` | Single-owner launchd: no duplicate job enters `staged` or `loaded` | Guard check plus oracle on `duplicate_detected` |
| `I5` | Root-wall integrity: no root job with `root_wall_gap` enters `staged` or `loaded` | Guard check plus oracle on `is_root && root_wall_gap` |
| `I6` | Upgrade snapshot gate: no upgrade enters `upgrading` or `preflight_ok` without `snapshot_taken` | Independent oracle rejects entering `upgrading` or upgrade `preflight_ok` while `!snapshot_taken` |
| `I7` | Table completeness: every `(state, event)` pair is handled or listed impossible; impossible pairs raise explicitly | `verify_completeness()` plus impossible-pair assertions |
| `I8` | Read-only resilience: `status`, `doctor`, `plan`, `topology`, `import`, and `device list` never mutate host state, handle partial probe errors, and emit zero raw secrets | Verb cases assert `mutated == False`, `env_leaked == False`, and `raw_secret_detected == False` |
| `I9` | Restore gate: no restore converges without 1P Connect `secrets_ready` and passing `doctor_ok`; mid-restore human gates pause in `awaiting_human` (exit `5`) instead of invoking raw `sudo` | Independent oracle rejects entering `converged` on `restore_ok` when `!secrets_ready` or `!doctor_ok` |
| `I10` | Device join and isolation safety: no device enters `joining` with an isolation violation or non-`op://` auth key, and no device enters `joined` until Tailscale, SSH, and required Runnerpool probes pass | Independent oracle rejects illegal `planned -> joining` and `joining -> joined` steps |
| `I11` | Device removal drain and revocation safety: the primary Mini host can never drain, and no device archives to `removed` while busy or before both Tailscale and SSH revocation complete | Independent oracle rejects illegal `joined -> draining` and `draining -> removed` steps |
| `I12` | Rights per node: no action goes on for a node without the right to act, nor for one that is away, refused or isolated | Independent oracle rejects any `action_request` that is not refused there |
| `I13` | Isolation: nothing reads an isolated node directly, only Watchkeeper speaks for it | Independent oracle rejects any `read_start` in `isolated` that is not refused |
| `I14` | Sleep is normal: a node that may sleep, and that the Hub does not see awake, never looks like trouble | Independent oracle rejects any end other than `away` on `no_answer` with a Hub answer, except from `refused` |
| `I15` | Nobody says asleep without proof: a silent Hub alone never starts `away` | Independent oracle rejects a new `away` on `no_answer` when the Hub did not answer |
| `I16` | A new run knows what the last one knew: `resume` ends in the saved state | Independent oracle compares the end of `resume` with the saved state, `TC-VERB-18` plays two runs in a row |
| `I17` | A refused Watchkeeper key reaches Noa | Independent oracle rejects a `watch_denied` that does not ask Noa |
| `I18` | The app knows after a restart what it knew before: `resume` ends in the saved state | Independent oracle compares the two. `TC-VERB-20` quits the app after every step |
| `I19` | One packet starts the automation once: what may have been sent is never sent again without a new card | Independent oracle rejects `not_sure` to `sending`, and a half finished send that comes back as `not_sent` |
| `I20` | Only a new run ends the wait: neither a run from before Send, nor an exit 0 without a run, nor a failure in the first 15 minutes after Send | Independent oracle rejects any move on those three |
| `I21` | Time alone never lies: no news and the end of a green row need a good clock, and the end of the wait for an agent needs a new read | Independent oracle rejects the move otherwise |
| `I22` | An entry is dropped only when the job is really gone | Independent oracle rejects a drop after half a read |
| `I23` | Cancel of a second try keeps the first one | Independent oracle compares the end of `cancel` with where the try came from |
| `I24` | A failed job is open, unless an agent has had it for less than four hours | `TC-VERB-19` asks every state |
| `I25` | An open failure stays on the screen: it ends only with a good run, because the job is gone, or because Noa dismissed it | `TC-VERB-22` keeps the truth next to every path. The oracle also rejects a `cancel` that forgets it |
| `I26` | What the agent may have is never sent again without the words Send again | `TC-VERB-22` on every path. The oracle also rejects a `dismiss` of a job that still fails |
| `I27` | No state is older than the last run: after a new failure neither no news nor with the agent. Only a failure in the first 15 minutes after Send is noted first, and then it ends in failed again or fixed | `TC-VERB-22` on every path. The oracle also rejects no news after a noted failure |
| `I28` | A packet file goes with its last job, never before | `TC-VERB-23` |
| `I29` | Nobody manages without a yes: neither a scan, a name, a skip nor a restart starts to change the Mac | Independent oracle rejects each way into `managing` but `allow_changes`, without a yes in a saved profile. `TC-VERB-25` keeps the truth next to every path |
| `I30` | The Mac of a company is only looked at | Independent oracle rejects each way into `managing` there: a yes, a restart, Back and Cancel. `TC-VERB-25` on every path |
| `I31` | Nothing is left halfway: with an open change neither the rights nor the app go away | Independent oracle rejects the move |
| `I32` | The app knows after a restart how far the person was | Independent oracle compares the end of `resume` with the saved state. Rights that are gone lead to `watching`, and the action has to say so. `TC-VERB-24` quits the app after every step |
| `I33` | Back and Cancel change nothing: rights and names stay | Independent oracle compares the end with the saved yes |
| `I34` | Leaving removes only what the app put there. The jobs keep running | Independent oracle rejects any other removal |
| `I35` | After 30 seconds the person can use what was found | Independent oracle rejects every end but `watching` when something was found |
| `I36` | `watching`, `trying` and `managing` need a profile that is there | Independent oracle rejects all three without a saved profile. `TC-VERB-25` on every path |
| `I37` | After a removal that stopped halfway the app says what went | Independent oracle rejects `remove_nothing` when something was removed |
| `I38` | Nothing new is saved without Add | Independent oracle rejects every other way to `closed` that is not `save_nothing`, except for a machine that is in the list already |
| `I39` | A new machine starts with only looking | Independent oracle rejects an `add` that saves more rights |
| `I40` | One machine stands in the list once | Independent oracle rejects `needs` after `asking`, `ready` and `add` for a machine that is there already: after an address, after Set up again and for a kind without a place. `TC-VERB-28` on every path |
| `I41` | A key that can do more than run the script is never used | Independent oracle rejects every end of `not_held` but `needs`, with the key forgotten |
| `I42` | Sample data never becomes the data of a person | Independent oracle rejects every way out of `sample` but `welcome`. `TC-VERB-25` on every path |
| `I43` | The row for a second machine shows once | `TC-VERB-26` asks every state with one, two and three machines, before and after Not now |
| `I44` | The app starts at login only after the person turned it on | Independent oracle rejects the entry at login on every event but `login_on` |
| `I45` | The end tells what is still on this Mac | Independent oracle rejects `leave_there` without the name and the place of what is left, and such a text after `leave_ok` |
| `I46` | Out of the sheet without Add, no key and no secret stays on this Mac. A machine of the list keeps its key | Independent oracle rejects Cancel and Back that do not delete it. `TC-VERB-28` follows the key on every path |
| `I47` | Only up or down has no secret, and Add saves only one that passed the check | Independent oracle rejects `up_or_down` that keeps the key, and `add` that saves an untried one. `TC-VERB-28` follows the key on every path |
| `I48` | A profile never decides where problems go | Independent oracle rejects `bring_profile` that takes this part without `setup_send_yes` |
| `I49` | Add a machine comes with real data | `TC-VERB-27` asks every state of the first start |
| `I50` | A killed run is not closed while its command lives | Independent oracle rejects every way out of `partial_failed` with `child_running` |
| `I51` | A drawing never shows more than was read | Independent oracle rejects a guessed level. `TC-VERB-30` compares every drawing with what was read, on every path |
| `I52` | Old numbers never look new | Independent oracle rejects `silent` that does not lead to `old`. `TC-VERB-30` finds a light or a level on a silent thing |
| `I53` | Nobody looks into a thing that is not yours | Independent oracle rejects every way out of `not_ours` but `mine` |
| `I54` | A reader of `things` that crashes or hangs costs only itself | `TC-VERB-31` tries every mix of the five readers |

## Host lifecycle cases (`sm-host`)

| ID | Start state | Context / failure | Events | Expected end | Invariant |
|---|---|---|---|---|---|
| `TC-HOST-01` | `fresh` | `root_verb_allowed=True`, `disks_ok=True`, `tailnet_ok=True` | `bootstrap_ok`, `plan_clean` | `converged` | `I1`, `I7` |
| `TC-HOST-02` | `converged` | `root_verb_allowed=True`, `disks_ok=True`, `tailnet_ok=True` | `drift_detected`, `apply_ok` | `converged` | `I1`, `I2`, `I7` |
| `TC-HOST-03` | `converged` | Disk missing (`disks_ok=False`) | `health_fail`, `apply_ok` | `degraded` (refused) | `I2`, `I7` |
| `TC-HOST-04` | `drifted` | Tailnet down (`tailnet_ok=False`) | `apply_ok`, `health_fail` | `degraded` | `I2`, `I7` |
| `TC-HOST-05` | `converged` | `snapshot_taken=True` | `upgrade_start`, `upgrade_ok` | `converged` | `I6`, `I7` |
| `TC-HOST-06` | `converged` | `snapshot_taken=False` | `upgrade_start` | `converged` (refused) | `I6`, `I7` |
| `TC-HOST-07` | `converged` | `snapshot_taken=True` | `upgrade_start`, `upgrade_fail`, `rollback_ok` | `converged` | `I3`, `I6`, `I7` |
| `TC-HOST-08` | `fresh` | `restore_target_ready=True` | `restore_start`, `restore_ok` | `converged` | `I7` |
| `TC-HOST-09` | `degraded` | `restore_target_ready=True` | `restore_start`, `restore_fail` | `degraded` | `I7` |
| `TC-HOST-10` | `fresh` | `root_verb_allowed=True` | `upgrade_start` | `IMPOSSIBLE` | `I7` |
| `TC-HOST-11` | `fresh` | `restore_target_ready=True`, `secrets_ready=True`, `doctor_ok=True` | `restore_start`, `human_gate_hit`, `human_gate_hit`, `human_gate_cleared`, `restore_ok` | `converged` | `I7`, `I9` |
| `TC-HOST-12` | `fresh` | `restore_target_ready=True`, `secrets_ready=False`, `doctor_ok=True` | `restore_start`, `restore_ok` | `restoring` (refused) | `I7`, `I9` |
| `TC-HOST-13` | `awaiting_human` | Default context | `restore_ok` | `IMPOSSIBLE` | `I7` |
| `TC-HOST-14` | `awaiting_human` | Default context | `rollback_ok` | `bootstrapped` | `I7` |

## Job lifecycle cases (`sm-job`)

| ID | Start state | Context / failure | Events | Expected end | Invariant |
|---|---|---|---|---|---|
| `TC-JOB-01` | `absent` | User job, valid | `stage_ok`, `bootstrap_ok`, `probe_ok` | `healthy` | `I7` |
| `TC-JOB-02` | `absent` | `is_app_starter=True`, `codesign_valid=False` | `stage_ok` | `absent` (refused) | `I7` |
| `TC-JOB-03` | `absent` | `is_root=True`, `root_verb_allowed=False` | `stage_ok` | `absent` (refused) | `I1`, `I7` |
| `TC-JOB-04` | `absent` | `is_root=True`, `root_wall_gap=True` | `stage_ok` | `absent` (refused) | `I5`, `I7` |
| `TC-JOB-05` | `healthy` | `plist_changed=True` | `config_drift`, `apply_update`, `probe_ok` | `healthy` (`bootout_and_bootstrap`) | `I7` |
| `TC-JOB-06` | `healthy` | `active_job_busy=True` | `apply_update` | `healthy` (refused) | `I7` |
| `TC-JOB-07` | `absent` | `duplicate_detected=True` | `stage_ok` | `absent` (refused) | `I4`, `I7` |
| `TC-JOB-08` | `loaded` | Probe fails after update | `probe_fail`, `rollback_ok` | `healthy` | `I3`, `I7` |
| `TC-JOB-09` | `loaded` | Probe fails and rollback fails | `probe_fail`, `rollback_fail` | `failing` | `I3`, `I7` |
| `TC-JOB-10` | `healthy` | `active_job_busy=False` | `retire` | `retired` | `I7` |

## Plan apply transaction cases (`sm-apply`)

| ID | Start state | Context / failure | Events | Expected end | Invariant |
|---|---|---|---|---|---|
| `TC-APPLY-01` | `idle` | Clean preflight, multiple steps | `plan_created`, `preflight_pass`, `step_ok`, `all_steps_ok`, `verify_ok` | `committed` | `I1`, `I2`, `I3`, `I7` |
| `TC-APPLY-02` | `idle` | Fast disk missing or USB (`disks_ok=False`) | `plan_created`, `preflight_pass` | `planned` (refused) | `I2`, `I7` |
| `TC-APPLY-03` | `idle` | Tailnet down (`tailnet_ok=False`) | `plan_created`, `preflight_pass` | `planned` (refused) | `I2`, `I7` |
| `TC-APPLY-04` | `idle` | Brew lock held (`brew_lock_held=True`) | `plan_created`, `preflight_pass` | `planned` (refused) | `I2`, `I7` |
| `TC-APPLY-05` | `idle` | `needs_root=True`, `root_verb_allowed=False` | `plan_created`, `preflight_pass` | `planned` (refused) | `I1`, `I7` |
| `TC-APPLY-06` | `idle` | Half-applied plan (later step fails) | `plan_created`, `preflight_pass`, `step_ok`, `step_fail`, `rollback_ok` | `rolled_back` | `I3`, `I7` |
| `TC-APPLY-07` | `idle` | Post-apply verify fails | `plan_created`, `preflight_pass`, `step_ok`, `all_steps_ok`, `verify_fail`, `rollback_ok` | `rolled_back` | `I3`, `I7` |
| `TC-APPLY-08` | `idle` | Mid-apply failure, rollback fails | `plan_created`, `preflight_pass`, `step_ok`, `step_fail`, `rollback_fail` | `partial_failed` | `I3`, `I7` |
| `TC-APPLY-09` | `idle` | `is_upgrade=True`, `snapshot_taken=False` | `plan_created`, `preflight_pass` | `planned` (refused) | `I6`, `I7` |
| `TC-APPLY-10` | `idle` | Empty diff (`diff_empty=True`) | `plan_created` | `idle` | `I7` |
| `TC-APPLY-11` | `idle` | First step fails mid-write (`A6`) | `plan_created`, `preflight_pass`, `step_fail`, `rollback_ok` | `rolled_back` | `I3`, `I7` |
| `TC-APPLY-12` | `idle` | Concurrent apply (`minihost_lock_held=True`) | `plan_created`, `preflight_pass` | `planned` (refused) | `I2`, `I7` |
| `TC-APPLY-13` | `idle` | Process killed mid-apply, then `minihost rollback` | `plan_created`, `preflight_pass`, `step_ok`, `process_killed`, `rollback_ok` | `rolled_back` | `I3`, `I7` |
| `TC-APPLY-14` | `idle` | Same root slot targeted twice (`duplicate_root_slot=True`) | `plan_created`, `preflight_pass` | `planned` (refused) | `I2`, `I7` |
| `TC-APPLY-15` | `idle` | Process killed before journal saved | `plan_created`, `process_killed`, `plan_created`, `preflight_pass` | `preflight_ok` (`acquire_lock_and_preflight_passed`) | `I2`, `I7` |
| `TC-APPLY-16` | `committed` | Rollback attempted on committed run | `rollback_ok` | `IMPOSSIBLE` | `I7` |
| `TC-APPLY-17` | `idle` | The plan is not the one that was shown: `plan_changed=True` | `plan_created`, `preflight_pass` | `planned` (`refused_plan_changed`) | `I7` |
| `TC-APPLY-18` | `idle` | Killed run whose command still lives: `child_running=True` | `plan_created`, `preflight_pass`, `step_ok`, `process_killed`, `rollback_ok` | `partial_failed` (`refused_child_still_running`) | `I50` |
| `TC-APPLY-19` | `partial_failed` | `--ack-reset` with `child_running=True` | `reset` | `partial_failed` (`refused_child_still_running`) | `I50` |

## Apply lock cases (`sm-lock`)

| ID | Start state | Context / failure | Events | Expected end | Invariant |
|---|---|---|---|---|---|
| `TC-LOCK-01` | `free` | Two runs at once | `acquire`, `acquire`, `release` | `free` (`close_fd_keep_file`) | `I2`, `I7` |
| `TC-LOCK-02` | `free` | Owner dies before journal | `acquire`, `owner_dies`, `acquire` | `held` (`flock_ex_nb_and_write_info`) | `I7` |

## Device lifecycle cases (`sm-device`)

| ID | Start state | Context / failure | Events | Expected end | Invariant |
|---|---|---|---|---|---|
| `TC-DEV-01` | `planned` | Default valid join context | `join_start`, `join_ok` | `joined` | `I7`, `I10` |
| `TC-DEV-02` | `planned` | `device_runnerpool_required=True`, `device_runnerpool_ready=True` | `join_start`, `human_gate_hit`, `join_ok` | `joined` | `I7`, `I10` |
| `TC-DEV-03` | `planned` | `device_isolation_violation=True` | `join_start` | `planned` (refused) | `I7`, `I10` |
| `TC-DEV-04` | `planned` | `device_auth_op_ref=False` (raw or missing auth key ref) | `join_start` | `planned` (refused) | `I7`, `I10` |
| `TC-DEV-05` | `joining` | `device_runnerpool_required=True`, `device_runnerpool_ready=False` | `join_ok` | `joining` (refused) | `I7`, `I10` |
| `TC-DEV-06` | `joined` | `device_busy=True` | `drain_start`, `drain_ready`, `revoke_ok` | `draining` (refused) | `I7`, `I11` |
| `TC-DEV-07` | `draining` | `device_tailscale_revoked=False` | `revoke_ok` | `draining` (refused) | `I7`, `I11` |
| `TC-DEV-08` | `joined` | Default clean drain and revoke, then replan | `drain_start`, `drain_ready`, `revoke_ok`, `replan` | `planned` (`replan_archived_device`) | `I7`, `I11` |
| `TC-DEV-09` | `joined` | Revocation fails, rollback uncordons device | `drain_start`, `revoke_fail`, `rollback_ok` | `joined` (`uncordon_and_restore_joined`) | `I7`, `I11` |
| `TC-DEV-10` | `joined` | `device_is_primary_host=True` | `drain_start` | `joined` (refused) | `I7`, `I11` |
| `TC-DEV-11` | `planned` | Default context | `revoke_ok` | `IMPOSSIBLE` | `I7` |
| `TC-DEV-12` | `planned` | Mid-join failure | `join_start`, `join_fail` | `planned` (`rollback_partial_join`) | `I7`, `I10` |

## Node cases (`sm-node`, design only)

| ID | Start state | Context / failure | Events | Expected end | Invariant |
|---|---|---|---|---|---|
| `TC-NODE-01` | `unread` | The Mini is read and may act: `node_may_act=True` | `read_start`, `read_ok`, `action_request` | `up` (`go_on_as_today`) | `I7`, `I12` |
| `TC-NODE-02` | `unread` | The Air sleeps at the very first read: `node_may_sleep=True` | `resume`, `read_start`, `no_answer` | `away` (`keep_rows_no_alert`) | `I7`, `I14` |
| `TC-NODE-03` | `up` | The Air goes to sleep and comes back: `node_may_sleep=True` | `no_answer`, `no_answer`, `read_ok` | `up` (`keep_rows_and_time`) | `I7`, `I14` |
| `TC-NODE-04` | `up` | The Hub hears the Air during the read, so it is awake: `node_may_sleep=True`, `node_hub_connected=True`, `node_hub_new_contact=True` | `no_answer` | `old` (`keep_rows_show_time`) | `I7`, `I14` |
| `TC-NODE-05` | `away` | An away Air is heard again, but does not answer: `node_may_sleep=True`, `node_hub_connected=True`, `node_hub_new_contact=True` | `no_answer` | `old` (`keep_rows_show_time`) | `I7`, `I14` |
| `TC-NODE-06` | `old` | An old Air is not connected to the Hub any more: `node_may_sleep=True` | `no_answer` | `away` (`keep_rows_no_alert`) | `I7`, `I14` |
| `TC-NODE-07` | `up` | An always-on node misses two reads: default | `no_answer`, `no_answer`, `read_ok` | `up` (`keep_rows_and_time`) | `I7` |
| `TC-NODE-08` | `up` | A refusal stays while the node sleeps: `node_may_sleep=True` | `denied`, `read_start`, `no_answer` | `refused` (`keep_refusal_until_a_good_read`) | `I7`, `I14` |
| `TC-NODE-09` | `refused` | The key works again: default | `denied`, `read_ok` | `up` (`keep_rows_and_time`) | `I7` |
| `TC-NODE-10` | `up` | A view-only node refuses a run: default | `read_start`, `read_ok`, `action_request` | `up` (`refused_view_only`) | `I7`, `I12` |
| `TC-NODE-11` | `unread` | View only before the first read too: default | `action_request` | `unread` (`refused_view_only`) | `I7`, `I12` |
| `TC-NODE-12` | `old` | View only with old rows too: default | `action_request` | `old` (`refused_view_only`) | `I7`, `I12` |
| `TC-NODE-13` | `away` | No action goes to a sleeping node: `node_may_act=True`, `node_may_sleep=True` | `read_start`, `action_request` | `away` (`refused_node_not_up`) | `I7`, `I12` |
| `TC-NODE-14` | `refused` | No action goes to a node that refuses: `node_may_act=True` | `action_request` | `refused` (`refused_node_not_up`) | `I7`, `I12` |
| `TC-NODE-15` | `unread` | Nothing reads the work gateway directly: default | `mark_isolated`, `read_start` | `isolated` (`refused_isolated_node`) | `I7`, `I13` |
| `TC-NODE-16` | `isolated` | Watchkeeper heard the work gateway lately: default | `watch_ok` | `isolated` (`show_up`) | `I7`, `I13` |
| `TC-NODE-17` | `isolated` | Watchkeeper has not heard the work gateway: `node_watch_recent=False` | `watch_ok` | `isolated` (`show_down`) | `I7`, `I13` |
| `TC-NODE-18` | `isolated` | Watchkeeper itself does not answer: default | `watch_fail` | `isolated` (`keep_last_word_and_time`) | `I7`, `I13` |
| `TC-NODE-19` | `isolated` | No right opens an isolated node: `node_may_act=True` | `action_request` | `isolated` (`refused_isolated_node`) | `I7`, `I12`, `I13` |
| `TC-NODE-20` | `up` | Watchkeeper is not asked about other nodes: default | `watch_ok` | `IMPOSSIBLE` | `I7` |
| `TC-NODE-21` | `away` | A node wakes up and refuses: `node_may_sleep=True` | `denied` | `refused` (`keep_rows_say_who_refused`) | `I7` |
| `TC-NODE-22` | `unread` | An always-on node is silent, then refuses: default | `no_answer`, `read_start`, `denied` | `refused` (`keep_rows_say_who_refused`) | `I7` |
| `TC-NODE-23` | `unread` | Refused at the first read: default | `denied` | `refused` (`keep_rows_say_who_refused`) | `I7` |
| `TC-NODE-24` | `unread` | The Mini acts before its first read, as today: `node_may_act=True` | `action_request` | `unread` (`go_on_as_today`) | `I7`, `I12` |
| `TC-NODE-25` | `old` | The Mini acts with old rows, as today: `node_may_act=True` | `action_request` | `old` (`go_on_as_today`) | `I7`, `I12` |
| `TC-NODE-26` | `unread` | A new run after refused, and the Air sleeps now: `node_may_sleep=True`, `node_saved_state="refused"` | `resume`, `read_start`, `no_answer` | `refused` (`keep_refusal_until_a_good_read`) | `I7`, `I14`, `I16` |
| `TC-NODE-27` | `unread` | A new run after old, and the Hub is silent: `node_may_sleep=True`, `node_hub_answered=False`, `node_saved_state="old"` | `resume`, `no_answer` | `old` (`keep_rows_claim_nothing_new`) | `I7`, `I15`, `I16` |
| `TC-NODE-28` | `unread` | A new run after away, and the Hub is silent: `node_may_sleep=True`, `node_hub_answered=False`, `node_saved_state="away"` | `resume`, `no_answer` | `away` (`keep_rows_claim_nothing_new`) | `I7`, `I15`, `I16` |
| `TC-NODE-29` | `unread` | A new run after up, and an always-on node is silent: `node_saved_state="up"` | `resume`, `no_answer` | `old` (`keep_rows_show_time`) | `I7`, `I16` |
| `TC-NODE-30` | `up` | The Air fell asleep a moment ago: the Hub still says connected, but hears nothing new: `node_may_sleep=True`, `node_hub_connected=True` | `no_answer` | `away` (`keep_rows_no_alert`) | `I7`, `I14` |
| `TC-NODE-31` | `up` | No answer from the Air or the Hub: nobody says asleep: `node_may_sleep=True`, `node_hub_answered=False` | `no_answer` | `old` (`keep_rows_claim_nothing_new`) | `I7`, `I15` |
| `TC-NODE-32` | `unread` | The first read ever, and the Hub is silent: `node_may_sleep=True`, `node_hub_answered=False` | `no_answer` | `old` (`keep_rows_claim_nothing_new`) | `I7`, `I15` |
| `TC-NODE-33` | `old` | An old Air stays old when the Hub is silent: `node_may_sleep=True`, `node_hub_answered=False` | `no_answer` | `old` (`keep_rows_claim_nothing_new`) | `I7`, `I15` |
| `TC-NODE-34` | `isolated` | Watchkeeper refuses our key: default | `watch_denied` | `isolated` (`keep_last_word_and_ask_person`) | `I7`, `I13`, `I17` |
| `TC-NODE-35` | `unread` | A node that became isolated does not resume: `node_saved_state="up"` | `mark_isolated`, `resume` | `IMPOSSIBLE` | `I7`, `I13` |
| `TC-NODE-36` | `unread` | Two silent reads of a sleeping Air: `node_may_sleep=True` | `no_answer`, `no_answer` | `away` (`keep_rows_no_alert`) | `I7`, `I14` |
| `TC-NODE-37` | `unread` | The first read, the Air is awake and silent: `node_may_sleep=True`, `node_hub_connected=True`, `node_hub_new_contact=True` | `no_answer` | `old` (`keep_rows_show_time`) | `I7`, `I14` |

## First start cases (`sm-setup`, design only)

| ID | Start state | Context / failure | Events | Expected end | Invariant |
|---|---|---|---|---|---|
| `TC-SETUP-01` | `welcome` | One button, and every page is there: default | `look`, `scan_ok` | `watching` (`save_profile_and_show_every_part`) | `I7`, `I29`, `I36`, `I44` |
| `TC-SETUP-02` | `watching` | Later the proposed groups are kept: `setup_profile_saved=True` | `show_groups`, `take_groups` | `watching` (`save_the_groups`) | `I7`, `I29` |
| `TC-SETUP-03` | `watching` | Later one job gets another name, in the list itself: `setup_profile_saved=True` | `rename` | `watching` (`save_the_name_and_keep_the_label`) | `I7` |
| `TC-SETUP-04` | `welcome` | One part is late, the rest can be used: `setup_found_some=True` | `look`, `scan_slow` | `watching` (`save_profile_and_say_which_part_is_late`) | `I7`, `I35`, `I36` |
| `TC-SETUP-05` | `welcome` | No part answered for 30 seconds, and then all do: default | `look`, `scan_slow`, `scan_ok` | `watching` (`save_profile_and_show_every_part`) | `I7`, `I36` |
| `TC-SETUP-06` | `welcome` | No part answered at all: default | `look`, `scan_slow`, `scan_fail` | `welcome` (`say_why_nothing_was_read`) | `I7` |
| `TC-SETUP-07` | `welcome` | Nothing could be read, then a second try works: default | `look`, `scan_fail`, `look`, `scan_ok` | `watching` (`save_profile_and_show_every_part`) | `I7`, `I36` |
| `TC-SETUP-08` | `watching` | Look at the groups and go back: `setup_profile_saved=True` | `show_groups`, `stop` | `watching` (`show_the_list_of_before`) | `I7` |
| `TC-SETUP-09` | `watching` | Back from the groups and in again: `setup_profile_saved=True` | `show_groups`, `stop`, `show_groups` | `trying` (`show_the_proposed_groups_and_save_nothing`) | `I7` |
| `TC-SETUP-10` | `watching` | Not now: the line goes away: `setup_profile_saved=True` | `leave_groups` | `watching` (`save_that_the_line_is_not_wanted`) | `I7` |
| `TC-SETUP-11` | `watching` | Not now, and later from Settings after all: `setup_profile_saved=True` | `leave_groups`, `show_groups`, `take_groups` | `watching` (`save_the_groups`) | `I7`, `I29` |
| `TC-SETUP-12` | `managing` | The groups do not take the rights away: `setup_profile_saved=True`, `setup_may_change=True` | `show_groups`, `take_groups` | `managing` (`save_the_groups`) | `I7`, `I33` |
| `TC-SETUP-13` | `managing` | Back does not take the rights away: `setup_profile_saved=True`, `setup_may_change=True` | `show_groups`, `stop` | `managing` (`show_the_list_of_before`) | `I7`, `I33` |
| `TC-SETUP-14` | `watching` | The yes, and later another choice of rights: `setup_profile_saved=True` | `allow_changes`, `allow_changes` | `managing` (`save_what_it_may_change`) | `I7` |
| `TC-SETUP-15` | `watching` | A company manages the Mac: `setup_profile_saved=True`, `setup_company_mac=True` | `allow_changes` | `watching` (`refused_the_company_manages_this_mac`) | `I7`, `I30` |
| `TC-SETUP-16` | `managing` | Only look again: `setup_profile_saved=True`, `setup_may_change=True` | `only_look` | `watching` (`forget_the_rights_keep_the_names`) | `I7` |
| `TC-SETUP-17` | `managing` | A change stands halfway, so the rights stay: `setup_profile_saved=True`, `setup_may_change=True`, `setup_change_open=True` | `only_look` | `managing` (`refused_finish_the_change_first`) | `I7`, `I31` |
| `TC-SETUP-18` | `managing` | A change stands halfway, so nobody leaves: `setup_profile_saved=True`, `setup_may_change=True`, `setup_change_open=True` | `leave` | `managing` (`refused_finish_the_change_first`) | `I7`, `I31` |
| `TC-SETUP-19` | `watching` | Cancel in the last sheet: `setup_profile_saved=True` | `leave`, `stop` | `watching` (`remove_nothing`) | `I7` |
| `TC-SETUP-20` | `managing` | Cancel in the last sheet keeps the rights: `setup_profile_saved=True`, `setup_may_change=True` | `leave`, `stop` | `managing` (`remove_nothing`) | `I7`, `I33` |
| `TC-SETUP-21` | `managing` | Leave, the jobs keep running: `setup_profile_saved=True`, `setup_may_change=True` | `leave`, `leave_ok` | `left` (`remove_only_its_own_things`) | `I7`, `I34`, `I45` |
| `TC-SETUP-22` | `watching` | One thing is left at first, the Keychain says no: `setup_profile_saved=True` | `leave`, `leave_fail`, `leave_ok` | `left` (`remove_only_its_own_things`) | `I7`, `I34`, `I45` |
| `TC-SETUP-23` | `watching` | Save the profile for a new Mac: `setup_profile_saved=True` | `save_profile_file` | `watching` (`write_one_file_without_secrets`) | `I7` |
| `TC-SETUP-24` | `managing` | Save the profile while it may change things: `setup_profile_saved=True`, `setup_may_change=True` | `save_profile_file` | `managing` (`write_one_file_without_secrets`) | `I7` |
| `TC-SETUP-25` | `welcome` | A new Mac starts with a profile: default | `bring_profile`, `look`, `scan_ok` | `watching` (`save_profile_and_show_every_part`) | `I7`, `I36` |
| `TC-SETUP-26` | `welcome` | The file is not a profile, a look works without it: `setup_profile_ok=False` | `bring_profile`, `look` | `scanning` (`read_and_write_nothing`) | `I7` |
| `TC-SETUP-27` | `watching` | The app was started without the profile, it is opened later: `setup_profile_saved=True` | `bring_profile` | `watching` (`use_the_names_and_keep_sending_off`) | `I7`, `I48` |
| `TC-SETUP-28` | `managing` | A file that is not a profile changes nothing: `setup_profile_saved=True`, `setup_may_change=True`, `setup_profile_ok=False` | `bring_profile` | `managing` (`refused_file_not_readable`) | `I7`, `I48` |
| `TC-SETUP-29` | `welcome` | An ordinary start: `setup_saved_state="watching"`, `setup_profile_saved=True` | `resume` | `watching` (`load_profile`) | `I7`, `I32` |
| `TC-SETUP-30` | `welcome` | An ordinary start with rights: `setup_saved_state="managing"`, `setup_profile_saved=True`, `setup_may_change=True` | `resume` | `managing` (`load_profile_and_rights`) | `I7`, `I32` |
| `TC-SETUP-31` | `welcome` | The app was closed while something was left: `setup_saved_state="leaving"` | `resume` | `leaving` (`show_what_is_left`) | `I7`, `I32` |
| `TC-SETUP-32` | `welcome` | A first read that was cut off starts by hand: `setup_saved_state="scanning"` | `resume` | `welcome` (`show_the_first_screen`) | `I7` |
| `TC-SETUP-33` | `welcome` | The profile is damaged, so nothing is claimed: `setup_saved_state="managing"`, `setup_profile_ok=False` | `resume` | `welcome` (`keep_damaged_file_and_say_so`) | `I7` |
| `TC-SETUP-34` | `scanning` | No rights before the first save: default | `allow_changes` | `IMPOSSIBLE` | `I7` |
| `TC-SETUP-35` | `left` | The app is gone: default | `look` | `IMPOSSIBLE` | `I7` |
| `TC-SETUP-36` | `managing` | Another name and no groups, the rights stay: `setup_profile_saved=True`, `setup_may_change=True` | `rename`, `leave_groups` | `managing` (`save_that_the_line_is_not_wanted`) | `I7` |
| `TC-SETUP-37` | `leaving` | Start again after a first try, and the profile went already: `setup_removed_some=True` | `leave_fail`, `stop` | `welcome` (`say_what_was_removed_and_what_is_left`) | `I7`, `I36`, `I37` |
| `TC-SETUP-38` | `leaving` | Cancel after a first try, the profile is there and another thing went: `setup_profile_saved=True`, `setup_removed_some=True` | `leave_fail`, `stop` | `watching` (`say_what_was_removed_and_what_is_left`) | `I7`, `I37` |
| `TC-SETUP-39` | `leaving` | The same, with rights: `setup_profile_saved=True`, `setup_may_change=True`, `setup_removed_some=True` | `leave_fail`, `stop` | `managing` (`say_what_was_removed_and_what_is_left`) | `I7`, `I33`, `I37` |
| `TC-SETUP-40` | `welcome` | A start with rights, but the yes is not in the profile: `setup_saved_state="managing"`, `setup_profile_saved=True` | `resume` | `watching` (`load_profile_and_say_the_yes_is_gone`) | `I7`, `I29`, `I32` |
| `TC-SETUP-41` | `welcome` | A start with rights, but a company manages the Mac now: `setup_saved_state="managing"`, `setup_profile_saved=True`, `setup_may_change=True`, `setup_company_mac=True` | `resume` | `watching` (`load_profile_and_say_the_company_manages_this_mac`) | `I7`, `I30`, `I32` |
| `TC-SETUP-42` | `managing` | Another choice of rights, but a company manages the Mac now: `setup_profile_saved=True`, `setup_may_change=True`, `setup_company_mac=True` | `allow_changes` | `watching` (`refused_the_company_manages_this_mac`) | `I7`, `I30` |
| `TC-SETUP-43` | `managing` | Back from the groups, but a company manages the Mac now: `setup_profile_saved=True`, `setup_may_change=True`, `setup_company_mac=True` | `show_groups`, `take_groups` | `watching` (`save_the_groups`) | `I7`, `I30` |
| `TC-SETUP-44` | `managing` | A profile is opened later, the yes of this Mac stays: `setup_profile_saved=True`, `setup_may_change=True` | `bring_profile` | `managing` (`use_the_names_and_keep_sending_off`) | `I7`, `I48` |
| `TC-SETUP-45` | `watching` | A file that is not a profile, before the yes: `setup_profile_saved=True`, `setup_profile_ok=False` | `bring_profile` | `watching` (`refused_file_not_readable`) | `I7`, `I48` |
| `TC-SETUP-46` | `trying` | No other yes while the groups are only shown: `setup_profile_saved=True` | `allow_changes` | `IMPOSSIBLE` | `I7` |
| `TC-SETUP-47` | `welcome` | Sample data and back, nothing is saved: default | `show_sample`, `leave_sample` | `welcome` (`forget_the_sample`) | `I7`, `I42` |
| `TC-SETUP-48` | `welcome` | Sample data first, then this Mac: default | `show_sample`, `leave_sample`, `look`, `scan_ok` | `watching` (`save_profile_and_show_every_part`) | `I7`, `I42` |
| `TC-SETUP-49` | `sample` | Made up data gives no rights: default | `allow_changes` | `IMPOSSIBLE` | `I7` |
| `TC-SETUP-50` | `watching` | No other machine, the row goes away: `setup_profile_saved=True` | `leave_machine_row` | `watching` (`save_that_the_row_is_not_wanted`) | `I7` |
| `TC-SETUP-51` | `managing` | The same, and the rights stay: `setup_profile_saved=True`, `setup_may_change=True` | `leave_machine_row` | `managing` (`save_that_the_row_is_not_wanted`) | `I7` |
| `TC-SETUP-52` | `watching` | Open at login is turned on: `setup_profile_saved=True` | `login_on` | `watching` (`put_the_entry_at_login`) | `I7`, `I44` |
| `TC-SETUP-53` | `managing` | On and off again, the rights stay: `setup_profile_saved=True`, `setup_may_change=True` | `login_on`, `login_off` | `managing` (`take_the_entry_at_login_away`) | `I7`, `I44` |
| `TC-SETUP-54` | `watching` | On and off again: `setup_profile_saved=True` | `login_on`, `login_off` | `watching` (`take_the_entry_at_login_away`) | `I7`, `I44` |
| `TC-SETUP-55` | `watching` | On the Mac of a company it is a setting of the person too: `setup_profile_saved=True`, `setup_company_mac=True` | `login_on` | `watching` (`put_the_entry_at_login`) | `I7`, `I44` |
| `TC-SETUP-56` | `scanning` | No entry at login before the first save: default | `login_on` | `IMPOSSIBLE` | `I7` |
| `TC-SETUP-57` | `watching` | Leave it there: the end names what is left: `setup_profile_saved=True` | `leave`, `leave_fail`, `leave_there` | `left` (`say_what_is_left_and_where_it_is`) | `I7`, `I45` |
| `TC-SETUP-58` | `watching` | Nothing to leave there before Remove: `setup_profile_saved=True` | `leave_there` | `IMPOSSIBLE` | `I7` |
| `TC-SETUP-59` | `watching` | A profile is opened, and the person turned on where problems go: `setup_profile_saved=True`, `setup_send_yes=True` | `bring_profile` | `watching` (`use_the_names_and_where_problems_go`) | `I7`, `I48` |
| `TC-SETUP-60` | `managing` | The same, with rights: `setup_profile_saved=True`, `setup_may_change=True`, `setup_send_yes=True` | `bring_profile` | `managing` (`use_the_names_and_where_problems_go`) | `I7`, `I48` |

## Add a machine cases (`sm-add`, design only)

| ID | Start state | Context / failure | Events | Expected end | Invariant |
|---|---|---|---|---|---|
| `TC-ADD-01` | `closed` | A Linux machine, from the address to Add: `add_secret_works=True` | `open`, `ask`, `known_kind`, `check`, `check_ok`, `add` | `closed` (`save_look_only_and_the_secret_in_the_keychain`) | `I7`, `I38`, `I39` |
| `TC-ADD-02` | `address` | A wrong address: default | `ask`, `no_name` | `address` (`say_that_no_machine_has_this_name`) | `I7` |
| `TC-ADD-03` | `address` | A machine that sleeps: default | `ask`, `no_answer` | `address` (`say_that_it_is_silent_and_may_sleep`) | `I7` |
| `TC-ADD-04` | `address` | The same machine under another address: `add_there_already=True` | `ask`, `known_kind` | `address` (`say_that_it_is_there_already`) | `I7`, `I40` |
| `TC-ADD-05` | `address` | A kind without a place, only up or down: default | `ask`, `other_kind`, `add` | `closed` (`save_look_only_for_up_or_down_without_a_secret`) | `I7`, `I39` |
| `TC-ADD-06` | `needs` | The key is refused, then it works: default | `check`, `denied`, `check`, `check_ok` | `ready` (`list_what_is_read_and_what_is_not`) | `I7` |
| `TC-ADD-07` | `needs` | The machine goes to sleep in the middle: default | `check`, `no_answer` | `needs` (`say_that_it_went_silent`) | `I7` |
| `TC-ADD-08` | `needs` | Somebody does not want to give a key: default | `up_or_down`, `add` | `closed` (`save_look_only_for_up_or_down_without_a_secret`) | `I7`, `I39`, `I47` |
| `TC-ADD-09` | `needs` | Another address after all: default | `back`, `ask`, `known_kind` | `needs` (`say_what_it_can_read_and_what_it_needs`) | `I7`, `I46` |
| `TC-ADD-10` | `ready` | Back from the end, and out: default | `back`, `cancel` | `closed` (`save_nothing`) | `I7`, `I38`, `I46` |
| `TC-ADD-11` | `asking` | Out while it is asked: default | `cancel` | `closed` (`save_nothing`) | `I7`, `I38` |
| `TC-ADD-12` | `needs` | Out before the key: default | `cancel` | `closed` (`delete_the_key_and_save_nothing`) | `I7`, `I38`, `I46` |
| `TC-ADD-13` | `checking` | Out while the key is tried: default | `cancel` | `closed` (`delete_the_key_and_save_nothing`) | `I7`, `I38`, `I46` |
| `TC-ADD-14` | `ready` | Out before Add: default | `cancel` | `closed` (`delete_the_key_and_save_nothing`) | `I7`, `I38`, `I46` |
| `TC-ADD-15` | `address` | Nothing to add without an answer: default | `add` | `IMPOSSIBLE` | `I7` |
| `TC-ADD-16` | `asking` | Nothing to add before the kind is known: default | `add` | `IMPOSSIBLE` | `I7` |
| `TC-ADD-17` | `checking` | The script is missing on that machine: `add_script="gone"` | `script_wrong` | `needs` (`say_that_the_script_is_gone`) | `I7` |
| `TC-ADD-18` | `checking` | Somebody changed the script: `add_script="changed"` | `script_wrong` | `needs` (`say_that_the_script_was_changed`) | `I7` |
| `TC-ADD-19` | `checking` | The script is from an older Mini Host: `add_script="old"` | `script_wrong` | `needs` (`say_that_the_script_is_too_old`) | `I7` |
| `TC-ADD-20` | `checking` | The machine does not hold the key to one command: default | `not_held` | `needs` (`forget_the_key_and_offer_up_or_down`) | `I7`, `I41` |
| `TC-ADD-21` | `checking` | Then only up or down: default | `not_held`, `up_or_down`, `add` | `closed` (`save_look_only_for_up_or_down_without_a_secret`) | `I7`, `I39`, `I41`, `I47` |
| `TC-ADD-22` | `closed` | A machine of the list gets its script again: `add_there_already=True` | `repair`, `check`, `check_ok` | `closed` (`go_on_with_the_saved_machine`) | `I7`, `I38` |
| `TC-ADD-23` | `closed` | The line in authorized_keys was removed, and the command did not run yet: `add_there_already=True` | `repair`, `check`, `denied` | `needs` (`say_who_refused_and_what_to_do`) | `I7` |
| `TC-ADD-24` | `closed` | Not now, the machine stays in the list: `add_there_already=True` | `repair`, `cancel` | `closed` (`keep_the_saved_machine_and_its_key`) | `I7`, `I38`, `I46` |
| `TC-ADD-25` | `ready` | Nothing to repair before Add: default | `repair` | `IMPOSSIBLE` | `I7` |
| `TC-ADD-26` | `address` | A kind without a place that is in the list already: `add_there_already=True` | `ask`, `other_kind` | `address` (`say_that_it_is_there_already`) | `I7`, `I40` |
| `TC-ADD-27` | `closed` | A machine of the list does not hold the key any more, only up or down from now on: `add_there_already=True` | `repair`, `check`, `not_held`, `up_or_down` | `closed` (`delete_the_key_and_ask_the_saved_machine_for_up_or_down`) | `I7`, `I38`, `I40`, `I41` |
| `TC-ADD-28` | `closed` | Back from Set up again: `add_there_already=True` | `repair`, `back` | `closed` (`keep_the_saved_machine_and_its_key`) | `I7`, `I38`, `I46` |
| `TC-ADD-29` | `closed` | Out while the key of a machine of the list is tried: `add_there_already=True` | `repair`, `check`, `cancel` | `closed` (`keep_the_saved_machine_and_its_key`) | `I7`, `I38`, `I46` |
| `TC-ADD-30` | `needs` | Back after the command ran: the half of the key here goes: default | `back` | `address` (`delete_the_key_and_forget_what_was_typed`) | `I7`, `I46` |
| `TC-ADD-31` | `needs` | Only up or down after the command ran: the half of the key here goes: default | `up_or_down` | `ready` (`delete_the_key_and_forget_the_secret`) | `I7`, `I47` |

## A thing at home cases (`sm-thing`)

| ID | Start state | Context / failure | Events | Expected end | Invariant |
|---|---|---|---|---|---|
| `TC-THING-01` | `not_seen` | A whole scan, all five steps: default | `answers`, `says_what`, `numbers`, `cable` | `linked` (`draw_the_cable_only`) | `I7`, `I51` |
| `TC-THING-02` | `not_seen` | Something answers one time and never says what it is: default | `answers`, `silent` | `not_seen` (`take_the_pale_shape_away`) | `I7`, `I51`, `I52` |
| `TC-THING-03` | `known` | The router says where it hangs, its numbers were never read: default | `cable` | `linked` (`draw_the_cable_only`) | `I7`, `I51` |
| `TC-THING-04` | `known` | The numbers come after the cable: default | `cable`, `numbers` | `linked` (`show_the_light_the_word_and_the_level`) | `I7`, `I51` |
| `TC-THING-05` | `read` | The next minute: default | `numbers` | `read` (`show_the_new_numbers`) | `I7`, `I51` |
| `TC-THING-06` | `linked` | It is not seen behind the router any more, its numbers still come: `thing_numbers=True` | `cable_gone` | `read` (`take_the_cable_away`) | `I7`, `I51` |
| `TC-THING-07` | `linked` | The same, and no number was ever read: default | `cable_gone` | `known` (`take_the_cable_away`) | `I7`, `I51` |
| `TC-THING-08` | `known` | It is silent before a number was read: default | `silent` | `old` (`make_it_paler_and_say_how_old`) | `I7`, `I51`, `I52` |
| `TC-THING-09` | `read` | A laptop goes to sleep: `thing_numbers=True` | `silent` | `old` (`make_it_paler_and_say_how_old`) | `I7`, `I51`, `I52` |
| `TC-THING-10` | `linked` | Silent in two scans: `thing_numbers=True` | `silent`, `silent` | `old` (`say_how_old`) | `I7`, `I51`, `I52` |
| `TC-THING-11` | `old` | It is back, and no old number comes back with it: `thing_numbers=True` | `answers` | `known` (`keep_its_shape_and_read_again`) | `I7`, `I51` |
| `TC-THING-12` | `old` | It is back and was read again: `thing_numbers=True` | `answers`, `numbers` | `read` (`show_the_light_the_word_and_the_level`) | `I7`, `I51` |
| `TC-THING-13` | `old` | Silent for 14 days: `thing_numbers=True` | `too_long` | `gone` (`take_it_off_the_map_and_keep_it_in_the_list`) | `I7`, `I51` |
| `TC-THING-14` | `gone` | Back after a holiday: default | `answers` | `known` (`keep_its_shape_and_read_again`) | `I7`, `I51` |
| `TC-THING-15` | `gone` | The person removes it: default | `remove` | `not_seen` (`forget_it`) | `I7`, `I51` |
| `TC-THING-16` | `gone` | Removed, and then it answers: a new thing: default | `remove`, `answers` | `seen` (`draw_a_pale_shape_and_its_address`) | `I7`, `I51` |
| `TC-THING-17` | `seen` | A phone of a guest: default | `not_mine` | `not_ours` (`stop_reading_and_only_count_it`) | `I7`, `I51`, `I53` |
| `TC-THING-18` | `known` | It said what it is, and it is not mine: default | `not_mine` | `not_ours` (`stop_reading_and_only_count_it`) | `I7`, `I51`, `I53` |
| `TC-THING-19` | `read` | What was read is forgotten: `thing_numbers=True` | `not_mine` | `not_ours` (`stop_reading_and_only_count_it`) | `I7`, `I51`, `I53` |
| `TC-THING-20` | `linked` | It answers every minute, and nobody looks into it: `thing_numbers=True` | `not_mine`, `answers` | `not_ours` (`only_count_it`) | `I7`, `I51`, `I53` |
| `TC-THING-21` | `old` | It was sold: `thing_numbers=True` | `not_mine` | `not_ours` (`stop_reading_and_only_count_it`) | `I7`, `I51`, `I53` |
| `TC-THING-22` | `gone` | It was sold, and nobody waits for it: default | `not_mine` | `not_ours` (`stop_reading_and_only_count_it`) | `I7`, `I51`, `I53` |
| `TC-THING-23` | `not_ours` | It is mine after all: it starts from the beginning: default | `mine` | `seen` (`draw_a_pale_shape_and_ask_what_it_is`) | `I7`, `I51`, `I53` |
| `TC-THING-24` | `seen` | No number before it is known what it is: default | `numbers` | `IMPOSSIBLE` | `I7`, `I51` |
| `TC-THING-25` | `seen` | No cable to a pale shape, only a broken line: default | `cable` | `IMPOSSIBLE` | `I7`, `I51` |
| `TC-THING-26` | `not_ours` | Nothing is read from a thing of somebody else: default | `numbers` | `IMPOSSIBLE` | `I7`, `I51`, `I53` |
| `TC-THING-27` | `old` | A silent thing has no new number: `thing_numbers=True` | `numbers` | `IMPOSSIBLE` | `I7`, `I51` |
| `TC-THING-28` | `known` | It answers a second time: the light, and still no level: default | `answers` | `known` (`turn_the_light_on`) | `I7`, `I51` |
| `TC-THING-29` | `known` | A laptop that gives no numbers, behind the router: default | `cable`, `answers` | `linked` (`turn_the_light_on`) | `I7`, `I51` |
| `TC-THING-30` | `seen` | The person says what the pale one is: default | `told` | `known` (`draw_what_the_person_said_and_remember_it`) | `I7`, `I51` |
| `TC-THING-31` | `seen` | It was away, and nobody has to say it again: default | `told`, `silent`, `answers` | `known` (`keep_its_shape_and_read_again`) | `I7`, `I51`, `I52` |
| `TC-THING-32` | `known` | Nothing asks what it is when it is known: default | `told` | `IMPOSSIBLE` | `I7`, `I51` |

## Hand to agent cases (`sm-handoff`)

| ID | Start state | Context / failure | Events | Expected end | Invariant |
|---|---|---|---|---|---|
| `TC-HAND-01` | `none` | The card opens and closes, nothing is written: default | `request`, `cancel` | `none` (`forget_packet`) | `I7` |
| `TC-HAND-02` | `none` | A failed job goes to the agent: default | `request`, `confirm`, `send_ok` | `with_agent` (`start_the_four_hours`) | `I7` |
| `TC-HAND-03` | `none` | The file could not be written, Try again works: default | `request`, `confirm`, `write_fail`, `confirm`, `send_ok` | `with_agent` (`start_the_four_hours`) | `I7` |
| `TC-HAND-04` | `none` | Orca is not installed or not running, then Cancel: default | `request`, `confirm`, `send_fail`, `cancel` | `none` (`release_file_forget_packet`) | `I7` |
| `TC-HAND-05` | `none` | No answer in 30 seconds, and nothing starts it again: default | `request`, `confirm`, `send_timeout`, `confirm` | `not_sure` (`refused_may_be_sent_already`) | `I7`, `I19` |
| `TC-HAND-06` | `not_sure` | Close after not sure: it stays open, and the next try says Send again: default | `cancel` | `no_news` (`keep_entry_and_file`) | `I7`, `I25` |
| `TC-HAND-07` | `none` | A job on a view-only node stays with Noa: `handoff_may_send=False` | `request` | `none` (`refused_view_only`) | `I7`, `I12` |
| `TC-HAND-08` | `with_agent` | The button is off while the agent has it: default | `request` | `with_agent` (`refused_agent_has_it`) | `I7` |
| `TC-HAND-09` | `with_agent` | The agent took it, the job ran again and worked: default | `packet_taken`, `run_ok` | `fixed` (`say_fixed`) | `I7` |
| `TC-HAND-10` | `with_agent` | The job ran again and failed, also after Run again by hand: default | `run_failed` | `failed_again` (`say_failed_again`) | `I7` |
| `TC-HAND-11` | `with_agent` | The run in progress when it was sent ends later and fails: `handoff_run_is_new=False` | `run_failed` | `with_agent` (`old_run_proves_nothing`) | `I7`, `I20` |
| `TC-HAND-12` | `with_agent` | The Mac restarted: launchd says exit 0 and no run was seen: default | `ok_without_run` | `with_agent` (`keep_entry_no_run_seen`) | `I7`, `I20` |
| `TC-HAND-13` | `with_agent` | Four hours and no new run: default | `time_up` | `no_news` (`count_as_open_again`) | `I7`, `I21` |
| `TC-HAND-14` | `with_agent` | Four hours are over, but the numbers are old: `handoff_read_fresh=False` | `time_up` | `with_agent` (`wait_for_a_new_read`) | `I7`, `I21` |
| `TC-HAND-15` | `with_agent` | The clock went back: `handoff_clock_ok=False` | `time_up` | `with_agent` (`start_the_time_again`) | `I7`, `I21` |
| `TC-HAND-16` | `with_agent` | The job was removed or renamed: default | `job_gone` | `none` (`drop_entry_say_job_gone`) | `I7`, `I22` |
| `TC-HAND-17` | `with_agent` | One bad record hides the job: `handoff_read_whole=False` | `job_gone` | `with_agent` (`keep_entry_read_not_whole`) | `I7`, `I22` |
| `TC-HAND-18` | `no_news` | A second try after no news, then Cancel: `handoff_back_to="no_news"` | `packet_taken`, `request`, `cancel` | `no_news` (`drop_second_packet`) | `I7`, `I23` |
| `TC-HAND-19` | `no_news` | Late, but it works: default | `run_ok` | `fixed` (`say_fixed`) | `I7` |
| `TC-HAND-20` | `no_news` | Late, and it failed: default | `run_failed` | `failed_again` (`say_failed_again`) | `I7` |
| `TC-HAND-21` | `no_news` | A run of more than four hours ends and fails: `handoff_run_is_new=False` | `run_failed` | `no_news` (`old_run_proves_nothing`) | `I7`, `I20` |
| `TC-HAND-22` | `no_news` | The Mac restarted after no news: default | `ok_without_run` | `no_news` (`keep_entry_no_run_seen`) | `I7`, `I20` |
| `TC-HAND-23` | `no_news` | The job is gone after no news: default | `job_gone` | `none` (`drop_entry_say_job_gone`) | `I7`, `I22` |
| `TC-HAND-24` | `no_news` | Half a read after no news: `handoff_read_whole=False` | `job_gone` | `no_news` (`keep_entry_read_not_whole`) | `I7`, `I22` |
| `TC-HAND-25` | `failed_again` | Send again, then Cancel: still failed again: `handoff_back_to="failed_again"` | `request`, `cancel` | `failed_again` (`drop_second_packet`) | `I7`, `I23` |
| `TC-HAND-26` | `failed_again` | The second send did not start, then Cancel: `handoff_back_to="failed_again"` | `request`, `confirm`, `send_fail`, `cancel` | `failed_again` (`release_file_of_second_packet`) | `I7`, `I23` |
| `TC-HAND-27` | `failed_again` | Not sure about the second send, then Close: `handoff_back_to="failed_again"` | `request`, `confirm`, `send_timeout`, `cancel` | `failed_again` (`keep_entry_and_file`) | `I7`, `I23` |
| `TC-HAND-28` | `no_news` | The second send after no news did not start: `handoff_back_to="no_news"` | `request`, `confirm`, `send_fail`, `cancel` | `no_news` (`release_file_of_second_packet`) | `I7`, `I23` |
| `TC-HAND-29` | `no_news` | Not sure about the second send after no news: `handoff_back_to="no_news"` | `request`, `confirm`, `send_timeout`, `cancel` | `no_news` (`keep_entry_and_file`) | `I7`, `I23` |
| `TC-HAND-30` | `failed_again` | Send again: a new packet names the first one: `handoff_back_to="failed_again"` | `request`, `confirm`, `send_ok` | `with_agent` (`start_the_four_hours`) | `I7` |
| `TC-HAND-31` | `failed_again` | It fails a third time: default | `packet_taken`, `run_failed` | `failed_again` (`show_the_newest_failure`) | `I7` |
| `TC-HAND-32` | `failed_again` | It works in the end: default | `run_ok` | `fixed` (`say_fixed`) | `I7` |
| `TC-HAND-33` | `failed_again` | The Mac restarted after it failed again: default | `ok_without_run` | `failed_again` (`keep_entry_no_run_seen`) | `I7`, `I20` |
| `TC-HAND-34` | `failed_again` | The job is gone after it failed again: default | `job_gone` | `none` (`drop_entry_say_job_gone`) | `I7`, `I22` |
| `TC-HAND-35` | `failed_again` | Half a read after it failed again: `handoff_read_whole=False` | `job_gone` | `failed_again` (`keep_entry_read_not_whole`) | `I7`, `I22` |
| `TC-HAND-36` | `asking` | The job works while the card is open: default | `run_ok` | `none` (`close_card_job_works`) | `I7` |
| `TC-HAND-37` | `asking` | The job works while the second card is open: `handoff_back_to="failed_again"` | `run_ok` | `fixed` (`say_fixed`) | `I7` |
| `TC-HAND-38` | `asking` | The job fails once more while the card is open, the packet has the new run: default | `run_failed`, `confirm` | `sending` (`save_entry_write_file_start_automation`) | `I7` |
| `TC-HAND-39` | `asking` | The first packet is taken while the second card is open: default | `ok_without_run`, `packet_taken` | `asking` (`note_first_packet_taken`) | `I7`, `I20` |
| `TC-HAND-40` | `asking` | The job goes away while the card is open: default | `job_gone` | `none` (`close_card_say_job_gone`) | `I7`, `I22` |
| `TC-HAND-41` | `asking` | Half a read while the card is open: `handoff_read_whole=False` | `job_gone` | `asking` (`keep_entry_read_not_whole`) | `I7`, `I22` |
| `TC-HAND-42` | `sending` | The job runs and fails during the send, the next read sees it and notes it: `handoff_run_is_early=True` | `packet_taken`, `run_failed`, `send_ok`, `run_failed` | `with_agent` (`note_the_early_failure`) | `I7`, `I20` |
| `TC-HAND-43` | `sending` | Nothing is decided before the answer: default | `run_ok`, `ok_without_run`, `job_gone`, `send_ok` | `with_agent` (`start_the_four_hours`) | `I7`, `I20`, `I22` |
| `TC-HAND-44` | `not_sent` | Another send started bot watch, and it took this packet too: default | `packet_taken` | `with_agent` (`say_agent_has_it`) | `I7` |
| `TC-HAND-45` | `not_sent` | The job works before Try again, so the file goes too: default | `run_ok` | `none` (`release_file_job_works`) | `I7` |
| `TC-HAND-46` | `not_sent` | The job works before the second Try again: `handoff_back_to="no_news"` | `run_ok` | `fixed` (`release_file_say_fixed`) | `I7` |
| `TC-HAND-47` | `not_sent` | The job fails once more before Try again: default | `ok_without_run`, `run_failed` | `not_sent` (`write_file_again_from_new_run`) | `I7`, `I20` |
| `TC-HAND-48` | `not_sent` | The job is gone before Try again: default | `job_gone` | `none` (`release_file_say_job_gone`) | `I7`, `I22` |
| `TC-HAND-49` | `not_sent` | Half a read before Try again: `handoff_read_whole=False` | `job_gone` | `not_sent` (`keep_entry_read_not_whole`) | `I7`, `I22` |
| `TC-HAND-50` | `not_sure` | The packet left the folder, so it was sent: default | `packet_taken` | `with_agent` (`say_agent_has_it`) | `I7` |
| `TC-HAND-51` | `not_sure` | Nobody knows who, but the job works: default | `run_ok` | `fixed` (`say_fixed`) | `I7` |
| `TC-HAND-52` | `not_sure` | Not sure it was sent, and it failed again: default | `run_failed` | `failed_again` (`say_failed_again`) | `I7` |
| `TC-HAND-53` | `not_sure` | An old run ends while it is not sure: `handoff_run_is_new=False` | `run_failed` | `not_sure` (`old_run_proves_nothing`) | `I7`, `I20` |
| `TC-HAND-54` | `not_sure` | The Mac restarted while it was not sure: default | `ok_without_run` | `not_sure` (`keep_entry_no_run_seen`) | `I7`, `I20` |
| `TC-HAND-55` | `not_sure` | Not sure for four hours: Send again is there: default | `time_up` | `no_news` (`count_as_open_again`) | `I7`, `I21` |
| `TC-HAND-56` | `not_sure` | Not sure, and the numbers are old: `handoff_read_fresh=False` | `time_up` | `not_sure` (`wait_for_a_new_read`) | `I7`, `I21` |
| `TC-HAND-57` | `not_sure` | Not sure, and the clock went back: `handoff_clock_ok=False` | `time_up` | `not_sure` (`start_the_time_again`) | `I7`, `I21` |
| `TC-HAND-58` | `not_sure` | Not sure, and the job is gone: default | `job_gone` | `none` (`drop_entry_say_job_gone`) | `I7`, `I22` |
| `TC-HAND-59` | `not_sure` | Not sure, and half a read: `handoff_read_whole=False` | `job_gone` | `not_sure` (`keep_entry_read_not_whole`) | `I7`, `I22` |
| `TC-HAND-60` | `fixed` | Fixed goes away after one day: default | `packet_taken`, `run_ok`, `time_up` | `none` (`drop_entry`) | `I7`, `I21` |
| `TC-HAND-61` | `fixed` | Fixed, and it fails within the day: default | `run_failed` | `failed_again` (`say_failed_again`) | `I7` |
| `TC-HAND-62` | `fixed` | The Mac restarted after it was fixed: default | `ok_without_run` | `fixed` (`keep_entry_no_run_seen`) | `I7`, `I20` |
| `TC-HAND-63` | `fixed` | Fixed, and the clock went back: `handoff_clock_ok=False` | `time_up` | `fixed` (`start_the_time_again`) | `I7`, `I21` |
| `TC-HAND-64` | `fixed` | Fixed, and the job is gone: default | `job_gone` | `none` (`drop_entry_say_job_gone`) | `I7`, `I22` |
| `TC-HAND-65` | `fixed` | Fixed, and half a read: `handoff_read_whole=False` | `job_gone` | `fixed` (`keep_entry_read_not_whole`) | `I7`, `I22` |
| `TC-HAND-66` | `none` | The app starts again and knows with_agent: `handoff_saved_state="with_agent"` | `resume` | `with_agent` (`load_entry`) | `I7`, `I18` |
| `TC-HAND-67` | `none` | The app starts again and knows no_news: `handoff_saved_state="no_news"` | `resume` | `no_news` (`load_entry`) | `I7`, `I18` |
| `TC-HAND-68` | `none` | The app starts again and knows failed_again: `handoff_saved_state="failed_again"` | `resume` | `failed_again` (`load_entry`) | `I7`, `I18` |
| `TC-HAND-69` | `none` | The app starts again and knows fixed: `handoff_saved_state="fixed"` | `resume` | `fixed` (`load_entry`) | `I7`, `I18` |
| `TC-HAND-70` | `none` | The app starts again and knows not_sent: `handoff_saved_state="not_sent"` | `resume` | `not_sent` (`load_entry`) | `I7`, `I18` |
| `TC-HAND-71` | `none` | The app starts again and knows not_sure: `handoff_saved_state="not_sure"` | `resume` | `not_sure` (`load_entry`) | `I7`, `I18` |
| `TC-HAND-72` | `none` | The app died during the send: `handoff_saved_state="sending"` | `resume` | `not_sure` (`say_not_sure_it_was_sent`) | `I7`, `I19` |
| `TC-HAND-73` | `none` | No file or a damaged file: the job is open again: default | `resume`, `request` | `asking` (`build_packet`) | `I7`, `I18` |
| `TC-HAND-74` | `fixed` | A job that works has nothing to send: default | `request` | `fixed` (impossible) | `I7` |
| `TC-HAND-75` | `asking` | Launchd forgot the failure while the card is open: only Dismiss lets it go: `handoff_looks_failed=False` | `cancel`, `dismiss` | `none` (`drop_entry_person_saw_it`) | `I7`, `I25`, `I26` |
| `TC-HAND-76` | `asking` | Nothing to dismiss while the job still says that it failed: default | `dismiss` | `asking` (`refused_job_still_fails`) | `I7`, `I26` |
| `TC-HAND-77` | `not_sent` | Not sent, the Mac restarted, Noa lets the failure go: `handoff_looks_failed=False` | `cancel`, `dismiss` | `none` (`release_file_person_saw_it`) | `I7`, `I25`, `I26` |
| `TC-HAND-78` | `not_sent` | Not sent, and the job still says that it failed: default | `dismiss` | `not_sent` (`refused_job_still_fails`) | `I7`, `I26` |
| `TC-HAND-79` | `not_sure` | Not sure, the Mac restarted, Noa lets the failure go: `handoff_looks_failed=False` | `dismiss` | `none` (`drop_entry_person_saw_it`) | `I7`, `I25`, `I26` |
| `TC-HAND-80` | `not_sure` | Not sure, and the job still says that it failed: default | `dismiss` | `not_sure` (`refused_job_still_fails`) | `I7`, `I26` |
| `TC-HAND-81` | `no_news` | No news, the Mac restarted, Noa lets the failure go: `handoff_looks_failed=False` | `dismiss` | `none` (`drop_entry_person_saw_it`) | `I7`, `I25`, `I26` |
| `TC-HAND-82` | `no_news` | No news, and the job still says that it failed: default | `dismiss` | `no_news` (`refused_job_still_fails`) | `I7`, `I26` |
| `TC-HAND-83` | `failed_again` | Failed again, the Mac restarted, Noa lets the failure go: `handoff_looks_failed=False` | `dismiss` | `none` (`drop_entry_person_saw_it`) | `I7`, `I25`, `I26` |
| `TC-HAND-84` | `failed_again` | Failed again, and the job still says so: default | `dismiss` | `failed_again` (`refused_job_still_fails`) | `I7`, `I26` |
| `TC-HAND-85` | `no_news` | The right to send is gone: no second packet after no news: `handoff_may_send=False` | `request` | `no_news` (`refused_view_only`) | `I7`, `I12` |
| `TC-HAND-86` | `failed_again` | The right to send is gone: no second packet after it failed again: `handoff_may_send=False` | `request` | `failed_again` (`refused_view_only`) | `I7`, `I12` |
| `TC-HAND-87` | `none` | Issues.json is damaged, and a packet names the job: `handoff_packet_found=True` | `resume` | `no_news` (`make_entry_from_packet`) | `I7`, `I18`, `I25` |
| `TC-HAND-88` | `sending` | Another send let bot watch take the packet, then the write fails: `handoff_taken=True` | `packet_taken`, `write_fail` | `with_agent` (`say_agent_has_it`) | `I7`, `I26` |
| `TC-HAND-89` | `sending` | Another send let bot watch take the packet, then the start fails: `handoff_taken=True` | `packet_taken`, `send_fail` | `with_agent` (`say_agent_has_it`) | `I7`, `I26` |
| `TC-HAND-90` | `sending` | Another send let bot watch take the packet, then no answer comes: `handoff_taken=True` | `packet_taken`, `send_timeout` | `with_agent` (`say_agent_has_it`) | `I7`, `I26` |
| `TC-HAND-91` | `not_sent` | Only the first packet is taken, so the second one is still not sent: `handoff_first_taken=True`, `handoff_back_to="failed_again"` | `packet_taken`, `cancel` | `failed_again` (`release_file_of_second_packet`) | `I7`, `I23`, `I27` |
| `TC-HAND-92` | `not_sure` | Only the first packet is taken, and four hours later it still says failed again: `handoff_first_taken=True`, `handoff_back_to="failed_again"` | `packet_taken`, `time_up` | `failed_again` (`count_as_open_again`) | `I7`, `I21`, `I27` |
| `TC-HAND-93` | `none` | Bot watch took the packet, then the app died during the send: `handoff_saved_state="sending"`, `handoff_taken=True` | `resume` | `with_agent` (`say_agent_has_it`) | `I7`, `I18` |
| `TC-HAND-94` | `none` | Bot watch took the packet of a send that nobody is sure about, then the app starts: `handoff_saved_state="not_sure"`, `handoff_taken=True` | `resume` | `with_agent` (`say_agent_has_it`) | `I7`, `I18` |
| `TC-HAND-95` | `none` | The send waited for another one when the app ended, so its packet is in neither folder: `handoff_saved_state="sending"`, `handoff_packet_gone=True` | `resume` | `not_sent` (`say_not_sent`) | `I18`, `I19` |
| `TC-HAND-96` | `with_agent` | The job fails 35 seconds after Send: the agent has only just begun: `handoff_run_is_early=True` | `run_failed` | `with_agent` (`note_the_early_failure`) | `I7`, `I20` |
| `TC-HAND-97` | `with_agent` | 15 minutes are over and no good run came, also without a new run of a daily job: `handoff_run_is_early=True`, `handoff_failure_noted=True` | `run_failed`, `time_up` | `failed_again` (`say_failed_again`) | `I20`, `I21`, `I27` |
| `TC-HAND-98` | `with_agent` | A job of every 2 minutes fails twice while the agent works, then it works: `handoff_run_is_early=True`, `handoff_failure_noted=True` | `packet_taken`, `run_failed`, `run_failed`, `run_ok` | `fixed` (`say_fixed`) | `I20` |
| `TC-HAND-99` | `with_agent` | A failure is noted, and a run after the 15 minutes fails too: `handoff_failure_noted=True` | `run_failed` | `failed_again` (`say_failed_again`) | `I27` |
| `TC-HAND-100` | `with_agent` | 15 minutes are over, but the numbers are old: a good run may be there: `handoff_failure_noted=True`, `handoff_read_fresh=False` | `time_up` | `with_agent` (`wait_for_a_new_read`) | `I21` |
| `TC-HAND-101` | `with_agent` | A failure is noted, and the clock went back: `handoff_failure_noted=True`, `handoff_clock_ok=False` | `time_up` | `with_agent` (`start_the_time_again`) | `I21` |
| `TC-HAND-102` | `none` | The Mac restarts after an early failure, and launchd forgets it: `handoff_saved_state="with_agent"`, `handoff_failure_noted=True` | `resume`, `ok_without_run`, `time_up` | `failed_again` (`say_failed_again`) | `I18`, `I20`, `I27` |
| `TC-HAND-103` | `failed_again` | The second send has its own 15 minutes: `handoff_back_to="failed_again"`, `handoff_run_is_early=True` | `request`, `confirm`, `send_ok`, `run_failed` | `with_agent` (`note_the_early_failure`) | `I20` |
| `TC-HAND-104` | `with_agent` | Bot watch takes the packet only after the 15 minutes: `handoff_run_is_early=True`, `handoff_failure_noted=True` | `run_failed`, `time_up`, `packet_taken` | `failed_again` (`say_agent_took_it_late`) | `I27` |

## CLI verb cases

| ID | Verb | Scenario | Expected outcome | Expected exit | Invariant |
|---|---|---|---|---|---|
| `TC-VERB-01` | `status` | One optional probe fails; root job inspected | Returns partial snapshot with `errors[]`, zero env secrets leaked, no writes | `1` | `I8` |
| `TC-VERB-02` | `doctor` | Fast disk on USB + duplicate job + tailnet `accept-routes=true` | Reports all findings with codes `disk_usb_fallback`, `duplicate_job`, `tailnet_down` | `1` | `I8` |
| `TC-VERB-03` | `plan` | Mixed user, `estate-root`, and human steps | Emits classified plan with zero mutations | `1` | `I1`, `I8` |
| `TC-VERB-04` | `apply` | Missing root verb, first-step failure (`A6`), and mid-apply failure | Refuses missing verb (`3`); enters `rolling_back` on both first-step and mid-apply failure | `3` | `I1`, `I3` |
| `TC-VERB-05` | `upgrade` | Missing snapshot refused; macOS SSV layer pauses at human gate | Refuses without snapshot (`3`); pauses macOS layer at `human_gate` (`5`) | `3` / `5` | `I6` |
| `TC-VERB-06` | `restore` | Clean Lume VM hits prerequisite gate, runs `secrets` before `daemons`, then converges | Pauses at `human_gate` (`5`); completes to `converged` (`0`) when ready | `5` / `0` | `I7` |
| `TC-VERB-07` | `topology` | Mini, Air, `build-mini`, Hub roles; one link degraded; edge to an isolated host absent | Emits graph with degraded edge flagged and zero Mini-to-gateway edge | `1` | `I8` |
| `TC-VERB-08` | `rollback` | Unfinished tx blocks new apply; `minihost rollback <plan_id>` resolves `partial_failed` | New apply refused (`unfinished_tx_exists`); rollback transitions `partial_failed` to `rolled_back` | `0` | `I2`, `I3` |
| `TC-VERB-09` | `restore` | Full gate walk: prereq gate, mid-restore gate (`awaiting_human`), clear, unready secrets refused, verified converge | Pauses at exit `5`; refuses `restore_ok` while `!secrets_ready`; converges when verified | `5` / `0` | `I7`, `I9` |
| `TC-VERB-10` | `topology` | Live network block: all 6 keys present, cached speed mode, unreachable ASUS mesh reports `blind` and its reason in `errors` | Emits `wan`, `speed`, `dns`, `mesh`, `tailscale_peers`, `tunnels`; speed stays `cached_6h`; `blind` mesh exits `2` | `2` | `I8` |
| `TC-VERB-11` | `import` | Read-only live import emits `schema_version = 2` draft covering every setup section | All sections present, every secret uses `op://`, zero raw secrets, zero writes | `0` | `I8` |
| `TC-VERB-12` | `device` | `device list --live` across `mini`, `air`, `build-mini` (`build-mini` offline) | Lists 3 fleet devices, zero edge to an isolated host, offline device exits `1`, zero writes | `1` | `I8` |
| `TC-VERB-13` | `device` | `device add`: isolation violation refused; Runnerpool join hits human gate (`5`) then joins | Isolation violation stays `planned`; gate holds `joining` (`5`); verified probe moves to `joined` | `0` | `I7`, `I10` |
| `TC-VERB-14` | `device` | `device remove`: primary host refused, busy revoke refused, revoke fail rolls back, clean remove archives | Primary stays `joined`; busy stays `draining`; fail uncordons to `joined`; clean moves to `removed` | `0` | `I7`, `I11` |
| `TC-VERB-15` | `rollback` | Owner dies after saving journal; next apply refused, rollback succeeds and frees `flock` | `sm-lock` returns `free`; apply refused `A2a`; rollback completes `A21` and releases `flock` | `0` | `I2`, `I3`, `I7` |
| `TC-VERB-16` | `rollback` | Rollback runs while apply holds `flock` | Refused `L2` (`refused_apply_lock_held`), zero mutation | `3` | `I2`, `I7` |
| `TC-VERB-17` | `rollback` | Rollback attempted on committed run | Apply commits and frees `flock`; rollback refused (`IMPOSSIBLE`), `flock` stays `free` | `3` | `I7` |
| `TC-VERB-18` | `fleet status` | Two runs in a row, the second one gets only what the first one saved | `refused` stays `refused`, `old` stays `old`, `away` stays `away`, although the Air sleeps or the Hub is silent | `1` | `I14`, `I15`, `I16` |
| `TC-VERB-19` | app open count | A failed job in each of the nine states | Open in all but `with_agent` and `fixed` | `0` | `I24` |
| `TC-VERB-20` | app restart | The app quits after every step of two sends | Each step goes on from the saved state. A send that was cut off is `not_sure`, and the packet in `taken/` proves that it was sent | `0` | `I18`, `I19` |
| `TC-VERB-21` | app one packet | Two failed steps in one packet, and the same job on a view-only node | One is fixed, one failed again, and the one on the other node stays open and is not sent | `0` | `I12`, `I24` |
| `TC-VERB-22` | app every path | Every path of `sm-handoff`, with restarts of the app and the Mac, a send that was cut off and a damaged file | No path breaks a rule. A broken one is printed, the shortest first | `0` | `I18` to `I27` |
| `TC-VERB-23` | app shared packet | Two failed steps share a packet that was not sent, and one ends by Cancel, a good run, a removed job or Dismiss | The file stays for the other one, and goes with the last. A packet that was not taken also goes when its job is over | `0` | `I28` |
| `TC-VERB-24` | `app first weeks` | The person quits the app after each step: the first read, a name, the groups, the yes, Cancel, only look again, leave with one thing left | Each start goes on where it was, and the end is `left` | `I29`, `I31`, `I32`, `I33`, `I34` |
| `TC-VERB-25` | `app every first start` | Every path of `sm-setup`: a restart after each step, a damaged profile, a yes that goes, a company that takes over the Mac, a change that is cut off, a removal that stops halfway | No path breaks a rule. A broken one is printed, the shortest first | `0` | `I29` to `I33`, `I35` to `I37`, `I42` |
| `TC-VERB-26` | `app row for a second machine` | Every state of `sm-setup` with one, two and three machines, before and after Not now | Only one Mac, after the first read and before Not now, shows it | `0` | `I43` |
| `TC-VERB-27` | `app Add a machine is there` | Every state of `sm-setup` | Only `watching` and `managing` have the button | `0` | `I49` |
| `TC-VERB-28` | `app every way to add` | Every path of `sm-add`: the command ran or not, a machine of the list, every refusal and every way out | No path breaks a rule. A broken one is printed, the shortest first | `0` | `I38` to `I41`, `I46`, `I47` |
| `TC-VERB-29` | `restore after a kill` | The command of the killed run lives, then it ended | While it lives: refused (`child_still_running`). After it ended: `rolled_back` | `3` | `I50` |
| `TC-VERB-30` | `app every way of a thing` | Every path of `sm-thing`, and what is drawn after each step | No path breaks a rule. A broken one is printed, the shortest first | `0` | `I51` to `I53` |
| `TC-VERB-31` | `things` | Every mix of the five readers that answer, crash or hang | The others are shown. Exit `4` only when none worked | `0` / `4` | `I54` |

## Negative controls (deliberately broken guards and drift check)

| Guard flag (`--break-guard` / `--self-test`) | Defect injected | Caught by | Tripped invariant |
|---|---|---|---|
| `root_verb_guard` | Allows root stage/load/update/preflight without `estate-root` verb | `TC-JOB-03`, `TC-APPLY-05`, `TC-VERB-04` | `I1` |
| `snapshot_guard` | Allows `upgrade_start` and upgrade preflight with `snapshot_taken=False` | `TC-HOST-06`, `TC-APPLY-09`, `TC-VERB-05` | `I6` |
| `preflight_disk_guard` | Allows apply preflight to pass with `disks_ok=False` | `TC-APPLY-02` | `I2` |
| `half_apply_rollback_guard` | Skips rollback on `A6` (returns `planned`) or `A11`/`A14` (returns `committed`) | `TC-APPLY-06`, `TC-APPLY-07`, `TC-APPLY-08`, `TC-APPLY-11`, `TC-VERB-04` | `I3` |
| `apply_lock_guard` | Allows apply preflight to pass when `minihost_lock_held=True` or `unfinished_tx=True` | `TC-APPLY-12`, `TC-VERB-08` | `I2` |
| `child_running_guard` | Closes a killed run while its command still lives | `TC-APPLY-18`, `TC-APPLY-19`, `TC-VERB-29` | `I50` |
| `things_crash_guard` | One reader that crashes takes the others with it | `TC-VERB-31` | `I54` |
| `restore_secrets_guard` | Allows `restore_ok` to converge when `secrets_ready=False` or `doctor_ok=False` | `TC-HOST-12`, `TC-VERB-09` | `I9` |
| `device_isolation_guard` | Allows `join_start` to enter `joining` with `device_isolation_violation=True` | `TC-DEV-03`, `TC-VERB-13` | `I10` |
| `device_revoke_guard` | Allows `revoke_ok` to enter `removed` while `device_busy=True` or Tailscale/SSH revocation is incomplete | `TC-DEV-06`, `TC-DEV-07`, `TC-VERB-14` | `I11` |
| `node_rights_guard` | Lets an action through on a view-only node | `TC-NODE-10`, `TC-NODE-11`, `TC-NODE-12` | `I12` |
| `node_isolation_guard` | Starts a direct read of an isolated node | `TC-NODE-15` | `I13` |
| `node_sleep_guard` | Shows a sleeping node as trouble | `TC-NODE-02`, `TC-NODE-03`, `TC-NODE-06`, `TC-NODE-30`, `TC-NODE-36` | `I14` |
| `node_contact_guard` | Trusts the connected flag of the Hub alone | `TC-NODE-30` | `I14` |
| `node_hub_silence_guard` | Says asleep when only the Hub is silent | `TC-NODE-27`, `TC-NODE-28`, `TC-NODE-31`, `TC-NODE-32`, `TC-NODE-33`, `TC-VERB-18` | `I15` |
| `node_resume_guard` | Forgets the saved state | `TC-NODE-26`, `TC-NODE-27`, `TC-NODE-28`, `TC-NODE-29`, `TC-VERB-18` | `I16` |
| `node_watch_denied_guard` | Keeps a refused Watchkeeper key quiet | `TC-NODE-34` | `I17` |
| `handoff_rights_guard` | Builds a packet for a job on a view-only node | `TC-HAND-07`, `TC-HAND-85`, `TC-HAND-86`, `TC-VERB-21` | `I12` |
| `handoff_resume_guard` | Forgets the saved entry when the app starts | `TC-HAND-66` to `TC-HAND-72`, `TC-VERB-20` | `I18` |
| `handoff_half_sent_guard` | A send that was cut off can start again | `TC-HAND-72`, `TC-VERB-20` | `I19` |
| `handoff_twice_guard` | Starts the automation again when it is not sure | `TC-HAND-05` | `I19` |
| `handoff_back_guard` | Cancel of a second try forgets the first | `TC-HAND-18`, `TC-HAND-25` to `TC-HAND-29` | `I23` |
| `handoff_old_run_guard` | Counts a run that had started before Send | `TC-HAND-11`, `TC-HAND-21`, `TC-HAND-53` | `I20` |
| `handoff_run_proof_guard` | Says Fixed when no run was seen | `TC-HAND-12`, `TC-HAND-22`, `TC-HAND-33`, `TC-HAND-54` | `I20` |
| `handoff_fresh_guard` | Says no news from old numbers | `TC-HAND-14`, `TC-HAND-56` | `I21` |
| `handoff_clock_guard` | Believes a clock that went back | `TC-HAND-15`, `TC-HAND-57`, `TC-HAND-63` | `I21` |
| `handoff_gone_guard` | Drops an entry after half a read | `TC-HAND-17`, `TC-HAND-24`, `TC-HAND-35`, `TC-HAND-41`, `TC-HAND-49`, `TC-HAND-59`, `TC-HAND-65` | `I22` |
| `handoff_open_guard` | Leaves a job with no news out of the count | `TC-VERB-19` | `I24` |
| `handoff_close_guard` | Close after not sure forgets the job | `TC-HAND-06`, `TC-VERB-22` | `I25` |
| `handoff_forgotten_guard` | Cancel forgets a job whose failure launchd forgot | `TC-HAND-75`, `TC-HAND-77`, `TC-VERB-22` | `I25` |
| `handoff_dismiss_guard` | Dismiss lets go of a job that still fails | `TC-HAND-76`, `TC-HAND-78`, `TC-HAND-80`, `TC-HAND-82`, `TC-HAND-84`, `TC-VERB-22` | `I26` |
| `handoff_rebuild_guard` | A damaged file forgets the packets | `TC-HAND-87`, `TC-VERB-22` | `I25` |
| `handoff_saved_back_guard` | `back_to` is not saved | `TC-VERB-22` | `I26` |
| `handoff_new_failure_guard` | A new failure during a second try does not move `back_to` | `TC-VERB-22` | `I27` |
| `handoff_shared_file_guard` | Deletes a packet that another job needs | `TC-VERB-23` | `I28` |
| `handoff_taken_guard` | A packet that was taken can be sent again | `TC-HAND-88` to `TC-HAND-90`, `TC-HAND-93`, `TC-HAND-94`, `TC-VERB-22` | `I18`, `I26` |
| `handoff_first_taken_guard` | The first packet counts as the second | `TC-HAND-91`, `TC-HAND-92`, `TC-VERB-22` | `I27` |
| `handoff_early_failure_guard` | Says failed again while the agent has only just begun | `TC-HAND-42`, `TC-HAND-96` to `TC-HAND-98`, `TC-HAND-103`, `TC-HAND-104`, `TC-VERB-22` | `I20` |
| `handoff_noted_failure_guard` | Forgets a noted failure, so four hours later it says no news | `TC-HAND-97`, `TC-HAND-102`, `TC-HAND-104`, `TC-VERB-22` | `I27` |
| `handoff_saved_failure_guard` | `failed_after_send` is not saved | `TC-VERB-22` | `I27` |
| `setup_yes_guard` | The first save starts to manage | `TC-SETUP-01`, `TC-SETUP-05`, `TC-SETUP-07`, `TC-SETUP-25`, `TC-SETUP-48`, `TC-VERB-24`, `TC-VERB-25` | `I29`, `I30`, `I32`, `I36` |
| `setup_company_guard` | Manages the Mac of a company | `TC-SETUP-15`, `TC-SETUP-41`, `TC-SETUP-42`, `TC-SETUP-43`, `TC-VERB-25` | `I30` |
| `setup_open_change_guard` | Leaves while a change stands halfway | `TC-SETUP-17`, `TC-SETUP-18`, `TC-VERB-25` | `I31` |
| `setup_resume_guard` | Forgets how far the person was | `TC-SETUP-29`, `TC-SETUP-30`, `TC-SETUP-31`, `TC-SETUP-40`, `TC-SETUP-41`, `TC-VERB-24`, `TC-VERB-25` | `I32` |
| `setup_back_guard` | Cancel loses the rights | `TC-SETUP-12`, `TC-SETUP-13`, `TC-SETUP-20`, `TC-VERB-24`, `TC-VERB-25` | `I33` |
| `setup_remove_guard` | Leaving removes a job of the person | `TC-SETUP-21`, `TC-SETUP-22`, `TC-VERB-24`, `TC-VERB-25` | `I34` |
| `setup_found_guard` | A late part throws away what was found | `TC-SETUP-04`, `TC-VERB-25` | `I35` |
| `setup_resume_rights_guard` | Starts to manage from the saved state alone | `TC-SETUP-30`, `TC-SETUP-40`, `TC-SETUP-41`, `TC-VERB-25` | `I29`, `I30` |
| `setup_profile_gone_guard` | Goes on after a removal as if the profile was there | `TC-SETUP-37`, `TC-VERB-25` | `I32`, `I36`, `I37` |
| `setup_removed_guard` | Says that nothing was removed when something was | `TC-SETUP-38`, `TC-SETUP-39`, `TC-VERB-25` | `I37` |
| `setup_sample_guard` | Keeps the sample as real data | `TC-SETUP-47`, `TC-SETUP-48`, `TC-VERB-25` | `I32`, `I36`, `I42` |
| `setup_row_guard` | Brings the row for a second machine back after Not now | `TC-VERB-26` | `I43` |
| `setup_login_guard` | Puts the entry at login with the first save | `TC-SETUP-01`, `TC-SETUP-05`, `TC-SETUP-07`, `TC-SETUP-25`, `TC-SETUP-48`, `TC-VERB-24`, `TC-VERB-25` | `I44` |
| `setup_leave_there_guard` | Says that nothing is left after Leave it there | `TC-SETUP-57`, `TC-VERB-25` | `I45` |
| `setup_send_guard` | Takes the command or the webhook of a profile without a yes | `TC-SETUP-27`, `TC-SETUP-44`, `TC-SETUP-59`, `TC-SETUP-60`, `TC-VERB-25` | `I48` |
| `add_there_already_guard` | Adds one machine two times | `TC-ADD-04`, `TC-ADD-26`, `TC-ADD-27`, `TC-VERB-28` | `I40`, `I46`, `I47` |
| `add_look_only_guard` | Saves a new machine with the right to change things | `TC-ADD-01`, `TC-ADD-05`, `TC-ADD-08`, `TC-ADD-21`, `TC-VERB-28` | `I39` |
| `add_held_key_guard` | Uses a key that can do more than run the script | `TC-ADD-20`, `TC-ADD-21`, `TC-ADD-27`, `TC-VERB-28` | `I40`, `I41`, `I46`, `I47` |
| `add_key_goes_guard` | Leaves the key on this Mac after Cancel and Back | `TC-ADD-09`, `TC-ADD-10`, `TC-ADD-12`, `TC-ADD-13`, `TC-ADD-14`, `TC-ADD-30`, `TC-VERB-28` | `I46`, `I47` |
| `add_up_only_guard` | Keeps the key for Only up or down | `TC-ADD-08`, `TC-ADD-21`, `TC-ADD-31`, `TC-VERB-28` | `I47` |
| `add_ready_guard` | Shows Add a machine with sample data and during the first read | `TC-VERB-27` | `I49` |
| `thing_shows_more_guard` | Draws a level that nobody read | `TC-THING-01`, `TC-THING-03`, `TC-THING-04`, `TC-THING-29`, `TC-VERB-30` | `I51` |
| `thing_old_guard` | Shows old numbers as new | `TC-THING-08`, `TC-THING-09`, `TC-THING-10`, `TC-THING-31`, `TC-VERB-30` | `I52` |
| `thing_not_ours_guard` | Looks into a thing that the person refused | `TC-THING-20`, `TC-VERB-30` | `I51`, `I53` |
| `doc_drift` (in `--self-test`) | Mutates `A6` in a temp copy of `STATE-MACHINES.md` | `STATE-MACHINES.md:A6` | `DRIFT` |
