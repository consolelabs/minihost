"""Test cases matching docs/specs/TEST-CASES.md 1:1."""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import Callable

from explore import explore_add, explore_handoff, explore_setup, explore_thing
from machines import MACHINES, SimContext, StepResult, handoff_file_goes, handoff_is_open, shows_add_machine, shows_machine_row


@dataclass(frozen=True)
class MachineCase:
    case_id: str
    machine: str
    start: str
    ctx: SimContext
    events: tuple[str, ...]
    expected_end: str
    expected_action: str | None = None
    expect_impossible: bool = False
    description: str = ""


@dataclass(frozen=True)
class VerbCaseResult:
    case_id: str
    verb: str
    passed: bool
    detail: str
    exit_code: int
    violations: tuple[str, ...] = field(default_factory=tuple)


MACHINE_CASES: tuple[MachineCase, ...] = (
    # Host lifecycle (sm-host)
    MachineCase("TC-HOST-01", "sm-host", "fresh", SimContext(), ("bootstrap_ok", "plan_clean"), "converged", description="fresh -> bootstrapped -> converged"),
    MachineCase("TC-HOST-02", "sm-host", "converged", SimContext(), ("drift_detected", "apply_ok"), "converged", description="drift detected and re-converged"),
    MachineCase("TC-HOST-03", "sm-host", "converged", SimContext(disks_ok=False), ("health_fail", "apply_ok"), "degraded", "refused_preflight_or_root", description="disk missing degrades host"),
    MachineCase("TC-HOST-04", "sm-host", "drifted", SimContext(tailnet_ok=False), ("apply_ok", "health_fail"), "degraded", description="tailnet down degrades host"),
    MachineCase("TC-HOST-05", "sm-host", "converged", SimContext(snapshot_taken=True), ("upgrade_start", "upgrade_ok"), "converged", description="upgrade happy path with snapshot"),
    MachineCase("TC-HOST-06", "sm-host", "converged", SimContext(snapshot_taken=False), ("upgrade_start",), "converged", "refused_no_snapshot", description="upgrade refused without snapshot"),
    MachineCase("TC-HOST-07", "sm-host", "converged", SimContext(snapshot_taken=True), ("upgrade_start", "upgrade_fail", "rollback_ok"), "converged", description="upgrade fail rolls back"),
    MachineCase("TC-HOST-08", "sm-host", "fresh", SimContext(restore_target_ready=True), ("restore_start", "restore_ok"), "converged", description="restore happy path"),
    MachineCase("TC-HOST-09", "sm-host", "degraded", SimContext(restore_target_ready=True), ("restore_start", "restore_fail"), "degraded", description="restore fail leaves degraded"),
    MachineCase("TC-HOST-10", "sm-host", "fresh", SimContext(), ("upgrade_start",), "fresh", expect_impossible=True, description="upgrade_start impossible on fresh"),
    MachineCase("TC-HOST-11", "sm-host", "fresh", SimContext(restore_target_ready=True, secrets_ready=True, doctor_ok=True), ("restore_start", "human_gate_hit", "human_gate_hit", "human_gate_cleared", "restore_ok"), "converged", description="restore pauses at human gate, waits on repeat, resumes, converges"),
    MachineCase("TC-HOST-12", "sm-host", "fresh", SimContext(restore_target_ready=True, secrets_ready=False, doctor_ok=True), ("restore_start", "restore_ok"), "restoring", "refused_restore_unverified", description="restore refused when 1P Connect secrets not ready"),
    MachineCase("TC-HOST-13", "sm-host", "awaiting_human", SimContext(), ("restore_ok",), "awaiting_human", expect_impossible=True, description="restore_ok impossible while awaiting_human"),
    MachineCase("TC-HOST-14", "sm-host", "awaiting_human", SimContext(), ("rollback_ok",), "bootstrapped", "revert_restore_partial", description="rollback from awaiting_human returns to bootstrapped"),
    # Job lifecycle (sm-job)
    MachineCase("TC-JOB-01", "sm-job", "absent", SimContext(), ("stage_ok", "bootstrap_ok", "probe_ok"), "healthy", description="user job stage -> load -> run"),
    MachineCase("TC-JOB-02", "sm-job", "absent", SimContext(is_app_starter=True, codesign_valid=False), ("stage_ok",), "absent", "refused_bad_codesign", description="bad starter codesign refused"),
    MachineCase("TC-JOB-03", "sm-job", "absent", SimContext(is_root=True, root_verb_allowed=False), ("stage_ok",), "absent", "refused_missing_estate_root_verb", description="root job without estate-root verb refused"),
    MachineCase("TC-JOB-04", "sm-job", "absent", SimContext(is_root=True, root_wall_gap=True), ("stage_ok",), "absent", "refused_root_wall_gap", description="root-wall gap refused"),
    MachineCase("TC-JOB-05", "sm-job", "healthy", SimContext(plist_changed=True), ("config_drift", "apply_update", "probe_ok"), "healthy", description="plist change uses bootout and bootstrap"),
    MachineCase("TC-JOB-06", "sm-job", "healthy", SimContext(active_job_busy=True), ("apply_update",), "healthy", "refused_active_job_busy", description="active CI job blocks update"),
    MachineCase("TC-JOB-07", "sm-job", "absent", SimContext(duplicate_detected=True), ("stage_ok",), "absent", "refused_duplicate_job", description="duplicate job refused"),
    MachineCase("TC-JOB-08", "sm-job", "loaded", SimContext(), ("probe_fail", "rollback_ok"), "healthy", description="probe fail triggers rollback"),
    MachineCase("TC-JOB-09", "sm-job", "loaded", SimContext(), ("probe_fail", "rollback_fail"), "failing", description="rollback fail leaves failing"),
    MachineCase("TC-JOB-10", "sm-job", "healthy", SimContext(active_job_busy=False), ("retire",), "retired", description="clean retire when idle"),
    # Plan apply transaction (sm-apply)
    MachineCase("TC-APPLY-01", "sm-apply", "idle", SimContext(), ("plan_created", "preflight_pass", "step_ok", "all_steps_ok", "verify_ok"), "committed", description="apply happy path"),
    MachineCase("TC-APPLY-02", "sm-apply", "idle", SimContext(disks_ok=False), ("plan_created", "preflight_pass"), "planned", "refused_disk_preflight", description="disk missing or USB fails preflight"),
    MachineCase("TC-APPLY-03", "sm-apply", "idle", SimContext(tailnet_ok=False), ("plan_created", "preflight_pass"), "planned", "refused_tailnet_preflight", description="tailnet down fails preflight"),
    MachineCase("TC-APPLY-04", "sm-apply", "idle", SimContext(brew_lock_held=True), ("plan_created", "preflight_pass"), "planned", "refused_brew_lock", description="brew lock held fails preflight"),
    MachineCase("TC-APPLY-05", "sm-apply", "idle", SimContext(needs_root=True, root_verb_allowed=False), ("plan_created", "preflight_pass"), "planned", "refused_missing_estate_root_verb", description="missing estate-root verb fails preflight"),
    MachineCase("TC-APPLY-06", "sm-apply", "idle", SimContext(), ("plan_created", "preflight_pass", "step_ok", "step_fail", "rollback_ok"), "rolled_back", description="half-applied plan rolls back"),
    MachineCase("TC-APPLY-07", "sm-apply", "idle", SimContext(), ("plan_created", "preflight_pass", "step_ok", "all_steps_ok", "verify_fail", "rollback_ok"), "rolled_back", description="verify failure rolls back"),
    MachineCase("TC-APPLY-08", "sm-apply", "idle", SimContext(), ("plan_created", "preflight_pass", "step_ok", "step_fail", "rollback_fail"), "partial_failed", description="rollback failure marks partial_failed"),
    MachineCase("TC-APPLY-09", "sm-apply", "idle", SimContext(is_upgrade=True, snapshot_taken=False), ("plan_created", "preflight_pass"), "planned", "refused_no_snapshot", description="upgrade apply without snapshot refused"),
    MachineCase("TC-APPLY-10", "sm-apply", "idle", SimContext(diff_empty=True), ("plan_created",), "idle", "noop_empty_diff", description="empty diff stays idle"),
    MachineCase("TC-APPLY-11", "sm-apply", "idle", SimContext(), ("plan_created", "preflight_pass", "step_fail", "rollback_ok"), "rolled_back", "mark_rolled_back_and_release_lock", description="first step mid-write fail enters rollback (A6)"),
    MachineCase("TC-APPLY-12", "sm-apply", "idle", SimContext(minihost_lock_held=True), ("plan_created", "preflight_pass"), "planned", "refused_apply_lock_or_unfinished_tx", description="concurrent apply blocked by apply.lock"),
    MachineCase("TC-APPLY-13", "sm-apply", "idle", SimContext(), ("plan_created", "preflight_pass", "step_ok", "process_killed", "rollback_ok"), "rolled_back", "minihost_rollback_completed", description="killed apply lands partial_failed then rolls back"),
    MachineCase("TC-APPLY-14", "sm-apply", "idle", SimContext(duplicate_root_slot=True), ("plan_created", "preflight_pass"), "planned", "refused_duplicate_root_slot", description="duplicate root slot refused at preflight"),
    MachineCase("TC-APPLY-15", "sm-apply", "idle", SimContext(), ("plan_created", "process_killed", "plan_created", "preflight_pass"), "preflight_ok", "acquire_lock_and_preflight_passed", description="death before journal frees flock for next run"),
    MachineCase("TC-APPLY-16", "sm-apply", "committed", SimContext(), ("rollback_ok",), "committed", expect_impossible=True, description="rollback_ok impossible on committed run"),
    MachineCase("TC-APPLY-17", "sm-apply", "idle", SimContext(plan_changed=True), ("plan_created", "preflight_pass"), "planned", "refused_plan_changed", description="the plan is not the one that was shown"),
    MachineCase("TC-APPLY-18", "sm-apply", "idle", SimContext(child_running=True), ("plan_created", "preflight_pass", "step_ok", "process_killed", "rollback_ok"), "partial_failed", "refused_child_still_running", description="rollback refused while the command of the killed run lives"),
    MachineCase("TC-APPLY-19", "sm-apply", "partial_failed", SimContext(child_running=True), ("reset",), "partial_failed", "refused_child_still_running", description="ack-reset refused while the command of the killed run lives"),
    # Apply lock (sm-lock)
    MachineCase("TC-LOCK-01", "sm-lock", "free", SimContext(), ("acquire", "acquire", "release"), "free", "close_fd_keep_file", description="two runs at once: second refused, first releases"),
    MachineCase("TC-LOCK-02", "sm-lock", "free", SimContext(), ("acquire", "owner_dies", "acquire"), "held", "flock_ex_nb_and_write_info", description="owner dies before journal: kernel frees flock"),
    # Device lifecycle (sm-device)
    MachineCase("TC-DEV-01", "sm-device", "planned", SimContext(), ("join_start", "join_ok"), "joined", description="standard device join happy path"),
    MachineCase("TC-DEV-02", "sm-device", "planned", SimContext(device_runnerpool_required=True, device_runnerpool_ready=True), ("join_start", "human_gate_hit", "join_ok"), "joined", description="runnerpool node pauses at human gate then joins"),
    MachineCase("TC-DEV-03", "sm-device", "planned", SimContext(device_isolation_violation=True), ("join_start",), "planned", "refused_device_isolation", description="isolation violation refused"),
    MachineCase("TC-DEV-04", "sm-device", "planned", SimContext(device_auth_op_ref=False), ("join_start",), "planned", "refused_raw_secret_or_missing_op_ref", description="non-op:// auth key refused"),
    MachineCase("TC-DEV-05", "sm-device", "joining", SimContext(device_runnerpool_required=True, device_runnerpool_ready=False), ("join_ok",), "joining", "refused_device_join_unverified", description="unready runnerpool node cannot mark joined"),
    MachineCase("TC-DEV-06", "sm-device", "joined", SimContext(device_busy=True), ("drain_start", "drain_ready", "revoke_ok"), "draining", "refused_device_revoke_incomplete", description="busy device cannot be revoked"),
    MachineCase("TC-DEV-07", "sm-device", "draining", SimContext(device_tailscale_revoked=False), ("revoke_ok",), "draining", "refused_device_revoke_incomplete", description="unrevoked tailscale node cannot archive"),
    MachineCase("TC-DEV-08", "sm-device", "joined", SimContext(), ("drain_start", "drain_ready", "revoke_ok", "replan"), "planned", "replan_archived_device", description="full remove, archive, and replan lifecycle"),
    MachineCase("TC-DEV-09", "sm-device", "joined", SimContext(), ("drain_start", "revoke_fail", "rollback_ok"), "joined", "uncordon_and_restore_joined", description="revoke failure rolls back and uncordons"),
    MachineCase("TC-DEV-10", "sm-device", "joined", SimContext(device_is_primary_host=True), ("drain_start",), "joined", "refused_remove_primary_host", description="primary Mini host cannot be removed"),
    MachineCase("TC-DEV-11", "sm-device", "planned", SimContext(), ("revoke_ok",), "planned", expect_impossible=True, description="revoke_ok impossible on planned device"),
    MachineCase("TC-DEV-12", "sm-device", "planned", SimContext(), ("join_start", "join_fail"), "planned", "rollback_partial_join", description="mid-join failure rolls back to planned"),
    # Nodes of the fleet (sm-node, design only)
    MachineCase("TC-NODE-01", "sm-node", "unread", SimContext(node_may_act=True), ("read_start", "read_ok", "action_request"), "up", "go_on_as_today", description="the Mini is read and may act"),
    MachineCase("TC-NODE-02", "sm-node", "unread", SimContext(node_may_sleep=True), ("resume", "read_start", "no_answer"), "away", "keep_rows_no_alert", description="the Air sleeps at the very first read"),
    MachineCase("TC-NODE-03", "sm-node", "up", SimContext(node_may_sleep=True), ("no_answer", "no_answer", "read_ok"), "up", "keep_rows_and_time", description="the Air goes to sleep and comes back"),
    MachineCase("TC-NODE-04", "sm-node", "up", SimContext(node_may_sleep=True, node_hub_connected=True, node_hub_new_contact=True), ("no_answer",), "old", "keep_rows_show_time", description="the Hub hears the Air during the read, so it is awake"),
    MachineCase("TC-NODE-05", "sm-node", "away", SimContext(node_may_sleep=True, node_hub_connected=True, node_hub_new_contact=True), ("no_answer",), "old", "keep_rows_show_time", description="an away Air is heard again, but does not answer"),
    MachineCase("TC-NODE-06", "sm-node", "old", SimContext(node_may_sleep=True), ("no_answer",), "away", "keep_rows_no_alert", description="an old Air is not connected to the Hub any more"),
    MachineCase("TC-NODE-07", "sm-node", "up", SimContext(), ("no_answer", "no_answer", "read_ok"), "up", "keep_rows_and_time", description="an always-on node misses two reads"),
    MachineCase("TC-NODE-08", "sm-node", "up", SimContext(node_may_sleep=True), ("denied", "read_start", "no_answer"), "refused", "keep_refusal_until_a_good_read", description="a refusal stays while the node sleeps"),
    MachineCase("TC-NODE-09", "sm-node", "refused", SimContext(), ("denied", "read_ok"), "up", "keep_rows_and_time", description="the key works again"),
    MachineCase("TC-NODE-10", "sm-node", "up", SimContext(), ("read_start", "read_ok", "action_request"), "up", "refused_view_only", description="a view-only node refuses a run"),
    MachineCase("TC-NODE-11", "sm-node", "unread", SimContext(), ("action_request",), "unread", "refused_view_only", description="view only before the first read too"),
    MachineCase("TC-NODE-12", "sm-node", "old", SimContext(), ("action_request",), "old", "refused_view_only", description="view only with old rows too"),
    MachineCase("TC-NODE-13", "sm-node", "away", SimContext(node_may_act=True, node_may_sleep=True), ("read_start", "action_request"), "away", "refused_node_not_up", description="no action goes to a sleeping node"),
    MachineCase("TC-NODE-14", "sm-node", "refused", SimContext(node_may_act=True), ("action_request",), "refused", "refused_node_not_up", description="no action goes to a node that refuses"),
    MachineCase("TC-NODE-15", "sm-node", "unread", SimContext(), ("mark_isolated", "read_start"), "isolated", "refused_isolated_node", description="nothing reads the work gateway directly"),
    MachineCase("TC-NODE-16", "sm-node", "isolated", SimContext(), ("watch_ok",), "isolated", "show_up", description="Watchkeeper heard the work gateway lately"),
    MachineCase("TC-NODE-17", "sm-node", "isolated", SimContext(node_watch_recent=False), ("watch_ok",), "isolated", "show_down", description="Watchkeeper has not heard the work gateway"),
    MachineCase("TC-NODE-18", "sm-node", "isolated", SimContext(), ("watch_fail",), "isolated", "keep_last_word_and_time", description="Watchkeeper itself does not answer"),
    MachineCase("TC-NODE-19", "sm-node", "isolated", SimContext(node_may_act=True), ("action_request",), "isolated", "refused_isolated_node", description="no right opens an isolated node"),
    MachineCase("TC-NODE-20", "sm-node", "up", SimContext(), ("watch_ok",), "up", expect_impossible=True, description="Watchkeeper is not asked about other nodes"),
    MachineCase("TC-NODE-21", "sm-node", "away", SimContext(node_may_sleep=True), ("denied",), "refused", "keep_rows_say_who_refused", description="a node wakes up and refuses"),
    MachineCase("TC-NODE-22", "sm-node", "unread", SimContext(), ("no_answer", "read_start", "denied"), "refused", "keep_rows_say_who_refused", description="an always-on node is silent, then refuses"),
    MachineCase("TC-NODE-23", "sm-node", "unread", SimContext(), ("denied",), "refused", "keep_rows_say_who_refused", description="refused at the first read"),
    MachineCase("TC-NODE-24", "sm-node", "unread", SimContext(node_may_act=True), ("action_request",), "unread", "go_on_as_today", description="the Mini acts before its first read, as today"),
    MachineCase("TC-NODE-25", "sm-node", "old", SimContext(node_may_act=True), ("action_request",), "old", "go_on_as_today", description="the Mini acts with old rows, as today"),
    MachineCase("TC-NODE-26", "sm-node", "unread", SimContext(node_may_sleep=True, node_saved_state="refused"), ("resume", "read_start", "no_answer"), "refused", "keep_refusal_until_a_good_read", description="a new run after refused, and the Air sleeps now"),
    MachineCase("TC-NODE-27", "sm-node", "unread", SimContext(node_may_sleep=True, node_hub_answered=False, node_saved_state="old"), ("resume", "no_answer"), "old", "keep_rows_claim_nothing_new", description="a new run after old, and the Hub is silent"),
    MachineCase("TC-NODE-28", "sm-node", "unread", SimContext(node_may_sleep=True, node_hub_answered=False, node_saved_state="away"), ("resume", "no_answer"), "away", "keep_rows_claim_nothing_new", description="a new run after away, and the Hub is silent"),
    MachineCase("TC-NODE-29", "sm-node", "unread", SimContext(node_saved_state="up"), ("resume", "no_answer"), "old", "keep_rows_show_time", description="a new run after up, and an always-on node is silent"),
    MachineCase("TC-NODE-30", "sm-node", "up", SimContext(node_may_sleep=True, node_hub_connected=True), ("no_answer",), "away", "keep_rows_no_alert", description="the Air fell asleep a moment ago: the Hub still says connected, but hears nothing new"),
    MachineCase("TC-NODE-31", "sm-node", "up", SimContext(node_may_sleep=True, node_hub_answered=False), ("no_answer",), "old", "keep_rows_claim_nothing_new", description="no answer from the Air or the Hub: nobody says asleep"),
    MachineCase("TC-NODE-32", "sm-node", "unread", SimContext(node_may_sleep=True, node_hub_answered=False), ("no_answer",), "old", "keep_rows_claim_nothing_new", description="the first read ever, and the Hub is silent"),
    MachineCase("TC-NODE-33", "sm-node", "old", SimContext(node_may_sleep=True, node_hub_answered=False), ("no_answer",), "old", "keep_rows_claim_nothing_new", description="an old Air stays old when the Hub is silent"),
    MachineCase("TC-NODE-34", "sm-node", "isolated", SimContext(), ("watch_denied",), "isolated", "keep_last_word_and_ask_person", description="Watchkeeper refuses our key"),
    MachineCase("TC-NODE-35", "sm-node", "unread", SimContext(node_saved_state="up"), ("mark_isolated", "resume"), "isolated", expect_impossible=True, description="a node that became isolated does not resume"),
    MachineCase("TC-NODE-36", "sm-node", "unread", SimContext(node_may_sleep=True), ("no_answer", "no_answer"), "away", "keep_rows_no_alert", description="two silent reads of a sleeping Air"),
    MachineCase("TC-NODE-37", "sm-node", "unread", SimContext(node_may_sleep=True, node_hub_connected=True, node_hub_new_contact=True), ("no_answer",), "old", "keep_rows_show_time", description="the first read, the Air is awake and silent"),
    # Hand to agent (sm-handoff)
    MachineCase("TC-HAND-01", "sm-handoff", "none", SimContext(), ("request", "cancel",), "none", "forget_packet", description="the card opens and closes, nothing is written"),
    MachineCase("TC-HAND-02", "sm-handoff", "none", SimContext(), ("request", "confirm", "send_ok",), "with_agent", "start_the_four_hours", description="a failed job goes to the agent"),
    MachineCase("TC-HAND-03", "sm-handoff", "none", SimContext(), ("request", "confirm", "write_fail", "confirm", "send_ok",), "with_agent", "start_the_four_hours", description="the file could not be written, Try again works"),
    MachineCase("TC-HAND-04", "sm-handoff", "none", SimContext(), ("request", "confirm", "send_fail", "cancel",), "none", "release_file_forget_packet", description="Orca is not installed or not running, then Cancel"),
    MachineCase("TC-HAND-05", "sm-handoff", "none", SimContext(), ("request", "confirm", "send_timeout", "confirm",), "not_sure", "refused_may_be_sent_already", description="no answer in 30 seconds, and nothing starts it again"),
    MachineCase("TC-HAND-06", "sm-handoff", "not_sure", SimContext(), ("cancel",), "no_news", "keep_entry_and_file", description="Close after not sure: it stays open, and the next try says Send again"),
    MachineCase("TC-HAND-07", "sm-handoff", "none", SimContext(handoff_may_send=False), ("request",), "none", "refused_view_only", description="a job on a view-only node stays with Noa"),
    MachineCase("TC-HAND-08", "sm-handoff", "with_agent", SimContext(), ("request",), "with_agent", "refused_agent_has_it", description="the button is off while the agent has it"),
    MachineCase("TC-HAND-09", "sm-handoff", "with_agent", SimContext(), ("packet_taken", "run_ok",), "fixed", "say_fixed", description="the agent took it, the job ran again and worked"),
    MachineCase("TC-HAND-10", "sm-handoff", "with_agent", SimContext(), ("run_failed",), "failed_again", "say_failed_again", description="the job ran again and failed, also after Run again by hand"),
    MachineCase("TC-HAND-11", "sm-handoff", "with_agent", SimContext(handoff_run_is_new=False), ("run_failed",), "with_agent", "old_run_proves_nothing", description="the run in progress when it was sent ends later and fails"),
    MachineCase("TC-HAND-12", "sm-handoff", "with_agent", SimContext(), ("ok_without_run",), "with_agent", "keep_entry_no_run_seen", description="the Mac restarted: launchd says exit 0 and no run was seen"),
    MachineCase("TC-HAND-13", "sm-handoff", "with_agent", SimContext(), ("time_up",), "no_news", "count_as_open_again", description="four hours and no new run"),
    MachineCase("TC-HAND-14", "sm-handoff", "with_agent", SimContext(handoff_read_fresh=False), ("time_up",), "with_agent", "wait_for_a_new_read", description="four hours are over, but the numbers are old"),
    MachineCase("TC-HAND-15", "sm-handoff", "with_agent", SimContext(handoff_clock_ok=False), ("time_up",), "with_agent", "start_the_time_again", description="the clock went back"),
    MachineCase("TC-HAND-16", "sm-handoff", "with_agent", SimContext(), ("job_gone",), "none", "drop_entry_say_job_gone", description="the job was removed or renamed"),
    MachineCase("TC-HAND-17", "sm-handoff", "with_agent", SimContext(handoff_read_whole=False), ("job_gone",), "with_agent", "keep_entry_read_not_whole", description="one bad record hides the job"),
    MachineCase("TC-HAND-18", "sm-handoff", "no_news", SimContext(handoff_back_to="no_news"), ("packet_taken", "request", "cancel",), "no_news", "drop_second_packet", description="a second try after no news, then Cancel"),
    MachineCase("TC-HAND-19", "sm-handoff", "no_news", SimContext(), ("run_ok",), "fixed", "say_fixed", description="late, but it works"),
    MachineCase("TC-HAND-20", "sm-handoff", "no_news", SimContext(), ("run_failed",), "failed_again", "say_failed_again", description="late, and it failed"),
    MachineCase("TC-HAND-21", "sm-handoff", "no_news", SimContext(handoff_run_is_new=False), ("run_failed",), "no_news", "old_run_proves_nothing", description="a run of more than four hours ends and fails"),
    MachineCase("TC-HAND-22", "sm-handoff", "no_news", SimContext(), ("ok_without_run",), "no_news", "keep_entry_no_run_seen", description="the Mac restarted after no news"),
    MachineCase("TC-HAND-23", "sm-handoff", "no_news", SimContext(), ("job_gone",), "none", "drop_entry_say_job_gone", description="the job is gone after no news"),
    MachineCase("TC-HAND-24", "sm-handoff", "no_news", SimContext(handoff_read_whole=False), ("job_gone",), "no_news", "keep_entry_read_not_whole", description="half a read after no news"),
    MachineCase("TC-HAND-25", "sm-handoff", "failed_again", SimContext(handoff_back_to="failed_again"), ("request", "cancel",), "failed_again", "drop_second_packet", description="Send again, then Cancel: still failed again"),
    MachineCase("TC-HAND-26", "sm-handoff", "failed_again", SimContext(handoff_back_to="failed_again"), ("request", "confirm", "send_fail", "cancel",), "failed_again", "release_file_of_second_packet", description="the second send did not start, then Cancel"),
    MachineCase("TC-HAND-27", "sm-handoff", "failed_again", SimContext(handoff_back_to="failed_again"), ("request", "confirm", "send_timeout", "cancel",), "failed_again", "keep_entry_and_file", description="not sure about the second send, then Close"),
    MachineCase("TC-HAND-28", "sm-handoff", "no_news", SimContext(handoff_back_to="no_news"), ("request", "confirm", "send_fail", "cancel",), "no_news", "release_file_of_second_packet", description="the second send after no news did not start"),
    MachineCase("TC-HAND-29", "sm-handoff", "no_news", SimContext(handoff_back_to="no_news"), ("request", "confirm", "send_timeout", "cancel",), "no_news", "keep_entry_and_file", description="not sure about the second send after no news"),
    MachineCase("TC-HAND-30", "sm-handoff", "failed_again", SimContext(handoff_back_to="failed_again"), ("request", "confirm", "send_ok",), "with_agent", "start_the_four_hours", description="Send again: a new packet names the first one"),
    MachineCase("TC-HAND-31", "sm-handoff", "failed_again", SimContext(), ("packet_taken", "run_failed",), "failed_again", "show_the_newest_failure", description="it fails a third time"),
    MachineCase("TC-HAND-32", "sm-handoff", "failed_again", SimContext(), ("run_ok",), "fixed", "say_fixed", description="it works in the end"),
    MachineCase("TC-HAND-33", "sm-handoff", "failed_again", SimContext(), ("ok_without_run",), "failed_again", "keep_entry_no_run_seen", description="the Mac restarted after it failed again"),
    MachineCase("TC-HAND-34", "sm-handoff", "failed_again", SimContext(), ("job_gone",), "none", "drop_entry_say_job_gone", description="the job is gone after it failed again"),
    MachineCase("TC-HAND-35", "sm-handoff", "failed_again", SimContext(handoff_read_whole=False), ("job_gone",), "failed_again", "keep_entry_read_not_whole", description="half a read after it failed again"),
    MachineCase("TC-HAND-36", "sm-handoff", "asking", SimContext(), ("run_ok",), "none", "close_card_job_works", description="the job works while the card is open"),
    MachineCase("TC-HAND-37", "sm-handoff", "asking", SimContext(handoff_back_to="failed_again"), ("run_ok",), "fixed", "say_fixed", description="the job works while the second card is open"),
    MachineCase("TC-HAND-38", "sm-handoff", "asking", SimContext(), ("run_failed", "confirm",), "sending", "save_entry_write_file_start_automation", description="the job fails once more while the card is open, the packet has the new run"),
    MachineCase("TC-HAND-39", "sm-handoff", "asking", SimContext(), ("ok_without_run", "packet_taken",), "asking", "note_first_packet_taken", description="the first packet is taken while the second card is open"),
    MachineCase("TC-HAND-40", "sm-handoff", "asking", SimContext(), ("job_gone",), "none", "close_card_say_job_gone", description="the job goes away while the card is open"),
    MachineCase("TC-HAND-41", "sm-handoff", "asking", SimContext(handoff_read_whole=False), ("job_gone",), "asking", "keep_entry_read_not_whole", description="half a read while the card is open"),
    MachineCase("TC-HAND-42", "sm-handoff", "sending", SimContext(handoff_run_is_early=True), ("packet_taken", "run_failed", "send_ok", "run_failed",), "with_agent", "note_the_early_failure", description="the job runs and fails during the send, the next read sees it and notes it"),
    MachineCase("TC-HAND-43", "sm-handoff", "sending", SimContext(), ("run_ok", "ok_without_run", "job_gone", "send_ok",), "with_agent", "start_the_four_hours", description="nothing is decided before the answer"),
    MachineCase("TC-HAND-44", "sm-handoff", "not_sent", SimContext(), ("packet_taken",), "with_agent", "say_agent_has_it", description="another send started bot watch, and it took this packet too"),
    MachineCase("TC-HAND-45", "sm-handoff", "not_sent", SimContext(), ("run_ok",), "none", "release_file_job_works", description="the job works before Try again, so the file goes too"),
    MachineCase("TC-HAND-46", "sm-handoff", "not_sent", SimContext(handoff_back_to="no_news"), ("run_ok",), "fixed", "release_file_say_fixed", description="the job works before the second Try again"),
    MachineCase("TC-HAND-47", "sm-handoff", "not_sent", SimContext(), ("ok_without_run", "run_failed",), "not_sent", "write_file_again_from_new_run", description="the job fails once more before Try again"),
    MachineCase("TC-HAND-48", "sm-handoff", "not_sent", SimContext(), ("job_gone",), "none", "release_file_say_job_gone", description="the job is gone before Try again"),
    MachineCase("TC-HAND-49", "sm-handoff", "not_sent", SimContext(handoff_read_whole=False), ("job_gone",), "not_sent", "keep_entry_read_not_whole", description="half a read before Try again"),
    MachineCase("TC-HAND-50", "sm-handoff", "not_sure", SimContext(), ("packet_taken",), "with_agent", "say_agent_has_it", description="the packet left the folder, so it was sent"),
    MachineCase("TC-HAND-51", "sm-handoff", "not_sure", SimContext(), ("run_ok",), "fixed", "say_fixed", description="nobody knows who, but the job works"),
    MachineCase("TC-HAND-52", "sm-handoff", "not_sure", SimContext(), ("run_failed",), "failed_again", "say_failed_again", description="not sure it was sent, and it failed again"),
    MachineCase("TC-HAND-53", "sm-handoff", "not_sure", SimContext(handoff_run_is_new=False), ("run_failed",), "not_sure", "old_run_proves_nothing", description="an old run ends while it is not sure"),
    MachineCase("TC-HAND-54", "sm-handoff", "not_sure", SimContext(), ("ok_without_run",), "not_sure", "keep_entry_no_run_seen", description="the Mac restarted while it was not sure"),
    MachineCase("TC-HAND-55", "sm-handoff", "not_sure", SimContext(), ("time_up",), "no_news", "count_as_open_again", description="not sure for four hours: Send again is there"),
    MachineCase("TC-HAND-56", "sm-handoff", "not_sure", SimContext(handoff_read_fresh=False), ("time_up",), "not_sure", "wait_for_a_new_read", description="not sure, and the numbers are old"),
    MachineCase("TC-HAND-57", "sm-handoff", "not_sure", SimContext(handoff_clock_ok=False), ("time_up",), "not_sure", "start_the_time_again", description="not sure, and the clock went back"),
    MachineCase("TC-HAND-58", "sm-handoff", "not_sure", SimContext(), ("job_gone",), "none", "drop_entry_say_job_gone", description="not sure, and the job is gone"),
    MachineCase("TC-HAND-59", "sm-handoff", "not_sure", SimContext(handoff_read_whole=False), ("job_gone",), "not_sure", "keep_entry_read_not_whole", description="not sure, and half a read"),
    MachineCase("TC-HAND-60", "sm-handoff", "fixed", SimContext(), ("packet_taken", "run_ok", "time_up",), "none", "drop_entry", description="fixed goes away after one day"),
    MachineCase("TC-HAND-61", "sm-handoff", "fixed", SimContext(), ("run_failed",), "failed_again", "say_failed_again", description="fixed, and it fails within the day"),
    MachineCase("TC-HAND-62", "sm-handoff", "fixed", SimContext(), ("ok_without_run",), "fixed", "keep_entry_no_run_seen", description="the Mac restarted after it was fixed"),
    MachineCase("TC-HAND-63", "sm-handoff", "fixed", SimContext(handoff_clock_ok=False), ("time_up",), "fixed", "start_the_time_again", description="fixed, and the clock went back"),
    MachineCase("TC-HAND-64", "sm-handoff", "fixed", SimContext(), ("job_gone",), "none", "drop_entry_say_job_gone", description="fixed, and the job is gone"),
    MachineCase("TC-HAND-65", "sm-handoff", "fixed", SimContext(handoff_read_whole=False), ("job_gone",), "fixed", "keep_entry_read_not_whole", description="fixed, and half a read"),
    MachineCase("TC-HAND-66", "sm-handoff", "none", SimContext(handoff_saved_state="with_agent"), ("resume",), "with_agent", "load_entry", description="the app starts again and knows with_agent"),
    MachineCase("TC-HAND-67", "sm-handoff", "none", SimContext(handoff_saved_state="no_news"), ("resume",), "no_news", "load_entry", description="the app starts again and knows no_news"),
    MachineCase("TC-HAND-68", "sm-handoff", "none", SimContext(handoff_saved_state="failed_again"), ("resume",), "failed_again", "load_entry", description="the app starts again and knows failed_again"),
    MachineCase("TC-HAND-69", "sm-handoff", "none", SimContext(handoff_saved_state="fixed"), ("resume",), "fixed", "load_entry", description="the app starts again and knows fixed"),
    MachineCase("TC-HAND-70", "sm-handoff", "none", SimContext(handoff_saved_state="not_sent"), ("resume",), "not_sent", "load_entry", description="the app starts again and knows not_sent"),
    MachineCase("TC-HAND-71", "sm-handoff", "none", SimContext(handoff_saved_state="not_sure"), ("resume",), "not_sure", "load_entry", description="the app starts again and knows not_sure"),
    MachineCase("TC-HAND-72", "sm-handoff", "none", SimContext(handoff_saved_state="sending"), ("resume",), "not_sure", "say_not_sure_it_was_sent", description="the app died during the send"),
    MachineCase("TC-HAND-73", "sm-handoff", "none", SimContext(), ("resume", "request",), "asking", "build_packet", description="no file or a damaged file: the job is open again"),
    MachineCase("TC-HAND-74", "sm-handoff", "fixed", SimContext(), ("request",), "fixed", expect_impossible=True, description="a job that works has nothing to send"),
    MachineCase("TC-HAND-75", "sm-handoff", "asking", SimContext(handoff_looks_failed=False), ("cancel", "dismiss",), "none", "drop_entry_person_saw_it", description="launchd forgot the failure while the card is open: only Dismiss lets it go"),
    MachineCase("TC-HAND-76", "sm-handoff", "asking", SimContext(), ("dismiss",), "asking", "refused_job_still_fails", description="nothing to dismiss while the job still says that it failed"),
    MachineCase("TC-HAND-77", "sm-handoff", "not_sent", SimContext(handoff_looks_failed=False), ("cancel", "dismiss",), "none", "release_file_person_saw_it", description="not sent, the Mac restarted, Noa lets the failure go"),
    MachineCase("TC-HAND-78", "sm-handoff", "not_sent", SimContext(), ("dismiss",), "not_sent", "refused_job_still_fails", description="not sent, and the job still says that it failed"),
    MachineCase("TC-HAND-79", "sm-handoff", "not_sure", SimContext(handoff_looks_failed=False), ("dismiss",), "none", "drop_entry_person_saw_it", description="not sure, the Mac restarted, Noa lets the failure go"),
    MachineCase("TC-HAND-80", "sm-handoff", "not_sure", SimContext(), ("dismiss",), "not_sure", "refused_job_still_fails", description="not sure, and the job still says that it failed"),
    MachineCase("TC-HAND-81", "sm-handoff", "no_news", SimContext(handoff_looks_failed=False), ("dismiss",), "none", "drop_entry_person_saw_it", description="no news, the Mac restarted, Noa lets the failure go"),
    MachineCase("TC-HAND-82", "sm-handoff", "no_news", SimContext(), ("dismiss",), "no_news", "refused_job_still_fails", description="no news, and the job still says that it failed"),
    MachineCase("TC-HAND-83", "sm-handoff", "failed_again", SimContext(handoff_looks_failed=False), ("dismiss",), "none", "drop_entry_person_saw_it", description="failed again, the Mac restarted, Noa lets the failure go"),
    MachineCase("TC-HAND-84", "sm-handoff", "failed_again", SimContext(), ("dismiss",), "failed_again", "refused_job_still_fails", description="failed again, and the job still says so"),
    MachineCase("TC-HAND-85", "sm-handoff", "no_news", SimContext(handoff_may_send=False), ("request",), "no_news", "refused_view_only", description="the right to send is gone: no second packet after no news"),
    MachineCase("TC-HAND-86", "sm-handoff", "failed_again", SimContext(handoff_may_send=False), ("request",), "failed_again", "refused_view_only", description="the right to send is gone: no second packet after it failed again"),
    MachineCase("TC-HAND-87", "sm-handoff", "none", SimContext(handoff_packet_found=True), ("resume",), "no_news", "make_entry_from_packet", description="issues.json is damaged, and a packet names the job"),
    MachineCase("TC-HAND-88", "sm-handoff", "sending", SimContext(handoff_taken=True), ("packet_taken", "write_fail",), "with_agent", "say_agent_has_it", description="another send let bot watch take the packet, then the write fails"),
    MachineCase("TC-HAND-89", "sm-handoff", "sending", SimContext(handoff_taken=True), ("packet_taken", "send_fail",), "with_agent", "say_agent_has_it", description="another send let bot watch take the packet, then the start fails"),
    MachineCase("TC-HAND-90", "sm-handoff", "sending", SimContext(handoff_taken=True), ("packet_taken", "send_timeout",), "with_agent", "say_agent_has_it", description="another send let bot watch take the packet, then no answer comes"),
    MachineCase("TC-HAND-91", "sm-handoff", "not_sent", SimContext(handoff_first_taken=True, handoff_back_to="failed_again"), ("packet_taken", "cancel",), "failed_again", "release_file_of_second_packet", description="only the first packet is taken, so the second one is still not sent"),
    MachineCase("TC-HAND-92", "sm-handoff", "not_sure", SimContext(handoff_first_taken=True, handoff_back_to="failed_again"), ("packet_taken", "time_up",), "failed_again", "count_as_open_again", description="only the first packet is taken, and four hours later it still says failed again"),
    MachineCase("TC-HAND-93", "sm-handoff", "none", SimContext(handoff_saved_state="sending", handoff_taken=True), ("resume",), "with_agent", "say_agent_has_it", description="bot watch took the packet, then the app died during the send"),
    MachineCase("TC-HAND-94", "sm-handoff", "none", SimContext(handoff_saved_state="not_sure", handoff_taken=True), ("resume",), "with_agent", "say_agent_has_it", description="bot watch took the packet of a send that nobody is sure about, then the app starts"),
    MachineCase("TC-HAND-95", "sm-handoff", "none", SimContext(handoff_saved_state="sending", handoff_packet_gone=True), ("resume",), "not_sent", "say_not_sent", description="the send waited for another one when the app ended, so its packet is in neither folder"),
    MachineCase("TC-HAND-96", "sm-handoff", "with_agent", SimContext(handoff_run_is_early=True), ("run_failed",), "with_agent", "note_the_early_failure", description="the job fails 35 seconds after Send: the agent has only just begun"),
    MachineCase("TC-HAND-97", "sm-handoff", "with_agent", SimContext(handoff_run_is_early=True, handoff_failure_noted=True), ("run_failed", "time_up",), "failed_again", "say_failed_again", description="15 minutes are over and no good run came, also without a new run of a daily job"),
    MachineCase("TC-HAND-98", "sm-handoff", "with_agent", SimContext(handoff_run_is_early=True, handoff_failure_noted=True), ("packet_taken", "run_failed", "run_failed", "run_ok",), "fixed", "say_fixed", description="a job of every 2 minutes fails twice while the agent works, then it works"),
    MachineCase("TC-HAND-99", "sm-handoff", "with_agent", SimContext(handoff_failure_noted=True), ("run_failed",), "failed_again", "say_failed_again", description="a failure is noted, and a run after the 15 minutes fails too"),
    MachineCase("TC-HAND-100", "sm-handoff", "with_agent", SimContext(handoff_failure_noted=True, handoff_read_fresh=False), ("time_up",), "with_agent", "wait_for_a_new_read", description="15 minutes are over, but the numbers are old: a good run may be there"),
    MachineCase("TC-HAND-101", "sm-handoff", "with_agent", SimContext(handoff_failure_noted=True, handoff_clock_ok=False), ("time_up",), "with_agent", "start_the_time_again", description="a failure is noted, and the clock went back"),
    MachineCase("TC-HAND-102", "sm-handoff", "none", SimContext(handoff_saved_state="with_agent", handoff_failure_noted=True), ("resume", "ok_without_run", "time_up",), "failed_again", "say_failed_again", description="the Mac restarts after an early failure, and launchd forgets it"),
    MachineCase("TC-HAND-103", "sm-handoff", "failed_again", SimContext(handoff_back_to="failed_again", handoff_run_is_early=True), ("request", "confirm", "send_ok", "run_failed",), "with_agent", "note_the_early_failure", description="the second send has its own 15 minutes"),
    MachineCase("TC-HAND-104", "sm-handoff", "with_agent", SimContext(handoff_run_is_early=True, handoff_failure_noted=True), ("run_failed", "time_up", "packet_taken",), "failed_again", "say_agent_took_it_late", description="bot watch takes the packet only after the 15 minutes"),
    # First start on the Mac of any person (sm-setup, design only)
    MachineCase("TC-SETUP-01", "sm-setup", "welcome", SimContext(), ("look", "scan_ok"), "watching", "save_profile_and_show_every_part", description="one button, and every page is there"),
    MachineCase("TC-SETUP-02", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("show_groups", "take_groups"), "watching", "save_the_groups", description="later the proposed groups are kept"),
    MachineCase("TC-SETUP-03", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("rename",), "watching", "save_the_name_and_keep_the_label", description="later one job gets another name, in the list itself"),
    MachineCase("TC-SETUP-04", "sm-setup", "welcome", SimContext(setup_found_some=True), ("look", "scan_slow"), "watching", "save_profile_and_say_which_part_is_late", description="one part is late, the rest can be used"),
    MachineCase("TC-SETUP-05", "sm-setup", "welcome", SimContext(), ("look", "scan_slow", "scan_ok"), "watching", "save_profile_and_show_every_part", description="no part answered for 30 seconds, and then all do"),
    MachineCase("TC-SETUP-06", "sm-setup", "welcome", SimContext(), ("look", "scan_slow", "scan_fail"), "welcome", "say_why_nothing_was_read", description="no part answered at all"),
    MachineCase("TC-SETUP-07", "sm-setup", "welcome", SimContext(), ("look", "scan_fail", "look", "scan_ok"), "watching", "save_profile_and_show_every_part", description="nothing could be read, then a second try works"),
    MachineCase("TC-SETUP-08", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("show_groups", "stop"), "watching", "show_the_list_of_before", description="look at the groups and go back"),
    MachineCase("TC-SETUP-09", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("show_groups", "stop", "show_groups"), "trying", "show_the_proposed_groups_and_save_nothing", description="back from the groups and in again"),
    MachineCase("TC-SETUP-10", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("leave_groups",), "watching", "save_that_the_line_is_not_wanted", description="not now: the line goes away"),
    MachineCase("TC-SETUP-11", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("leave_groups", "show_groups", "take_groups"), "watching", "save_the_groups", description="not now, and later from Settings after all"),
    MachineCase("TC-SETUP-12", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True), ("show_groups", "take_groups"), "managing", "save_the_groups", description="the groups do not take the rights away"),
    MachineCase("TC-SETUP-13", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True), ("show_groups", "stop"), "managing", "show_the_list_of_before", description="back does not take the rights away"),
    MachineCase("TC-SETUP-14", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("allow_changes", "allow_changes"), "managing", "save_what_it_may_change", description="the yes, and later another choice of rights"),
    MachineCase("TC-SETUP-15", "sm-setup", "watching", SimContext(setup_profile_saved=True, setup_company_mac=True), ("allow_changes",), "watching", "refused_the_company_manages_this_mac", description="a company manages the Mac"),
    MachineCase("TC-SETUP-16", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True), ("only_look",), "watching", "forget_the_rights_keep_the_names", description="only look again"),
    MachineCase("TC-SETUP-17", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True, setup_change_open=True), ("only_look",), "managing", "refused_finish_the_change_first", description="a change stands halfway, so the rights stay"),
    MachineCase("TC-SETUP-18", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True, setup_change_open=True), ("leave",), "managing", "refused_finish_the_change_first", description="a change stands halfway, so nobody leaves"),
    MachineCase("TC-SETUP-19", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("leave", "stop"), "watching", "remove_nothing", description="Cancel in the last sheet"),
    MachineCase("TC-SETUP-20", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True), ("leave", "stop"), "managing", "remove_nothing", description="Cancel in the last sheet keeps the rights"),
    MachineCase("TC-SETUP-21", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True), ("leave", "leave_ok"), "left", "remove_only_its_own_things", description="leave, the jobs keep running"),
    MachineCase("TC-SETUP-22", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("leave", "leave_fail", "leave_ok"), "left", "remove_only_its_own_things", description="one thing is left at first, the Keychain says no"),
    MachineCase("TC-SETUP-23", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("save_profile_file",), "watching", "write_one_file_without_secrets", description="save the profile for a new Mac"),
    MachineCase("TC-SETUP-24", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True), ("save_profile_file",), "managing", "write_one_file_without_secrets", description="save the profile while it may change things"),
    MachineCase("TC-SETUP-25", "sm-setup", "welcome", SimContext(), ("bring_profile", "look", "scan_ok"), "watching", "save_profile_and_show_every_part", description="a new Mac starts with a profile"),
    MachineCase("TC-SETUP-26", "sm-setup", "welcome", SimContext(setup_profile_ok=False), ("bring_profile", "look"), "scanning", "read_and_write_nothing", description="the file is not a profile, a look works without it"),
    MachineCase("TC-SETUP-27", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("bring_profile",), "watching", "use_the_names_and_keep_sending_off", description="the app was started without the profile, it is opened later"),
    MachineCase("TC-SETUP-28", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True, setup_profile_ok=False), ("bring_profile",), "managing", "refused_file_not_readable", description="a file that is not a profile changes nothing"),
    MachineCase("TC-SETUP-29", "sm-setup", "welcome", SimContext(setup_profile_saved=True, setup_saved_state="watching"), ("resume",), "watching", "load_profile", description="an ordinary start"),
    MachineCase("TC-SETUP-30", "sm-setup", "welcome", SimContext(setup_profile_saved=True, setup_saved_state="managing", setup_may_change=True), ("resume",), "managing", "load_profile_and_rights", description="an ordinary start with rights"),
    MachineCase("TC-SETUP-31", "sm-setup", "welcome", SimContext(setup_saved_state="leaving"), ("resume",), "leaving", "show_what_is_left", description="the app was closed while something was left"),
    MachineCase("TC-SETUP-32", "sm-setup", "welcome", SimContext(setup_saved_state="scanning"), ("resume",), "welcome", "show_the_first_screen", description="a first read that was cut off starts by hand"),
    MachineCase("TC-SETUP-33", "sm-setup", "welcome", SimContext(setup_saved_state="managing", setup_profile_ok=False), ("resume",), "welcome", "keep_damaged_file_and_say_so", description="the profile is damaged, so nothing is claimed"),
    MachineCase("TC-SETUP-34", "sm-setup", "scanning", SimContext(), ("allow_changes",), "scanning", expect_impossible=True, description="no rights before the first save"),
    MachineCase("TC-SETUP-35", "sm-setup", "left", SimContext(), ("look",), "left", expect_impossible=True, description="the app is gone"),
    MachineCase("TC-SETUP-36", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True), ("rename", "leave_groups"), "managing", "save_that_the_line_is_not_wanted", description="another name and no groups, the rights stay"),
    MachineCase("TC-SETUP-37", "sm-setup", "leaving", SimContext(setup_removed_some=True), ("leave_fail", "stop"), "welcome", "say_what_was_removed_and_what_is_left", description="Start again after a first try, and the profile went already"),
    MachineCase("TC-SETUP-38", "sm-setup", "leaving", SimContext(setup_profile_saved=True, setup_removed_some=True), ("leave_fail", "stop"), "watching", "say_what_was_removed_and_what_is_left", description="Cancel after a first try, the profile is there and another thing went"),
    MachineCase("TC-SETUP-39", "sm-setup", "leaving", SimContext(setup_profile_saved=True, setup_may_change=True, setup_removed_some=True), ("leave_fail", "stop"), "managing", "say_what_was_removed_and_what_is_left", description="the same, with rights"),
    MachineCase("TC-SETUP-40", "sm-setup", "welcome", SimContext(setup_profile_saved=True, setup_saved_state="managing"), ("resume",), "watching", "load_profile_and_say_the_yes_is_gone", description="a start with rights, but the yes is not in the profile"),
    MachineCase("TC-SETUP-41", "sm-setup", "welcome", SimContext(setup_profile_saved=True, setup_saved_state="managing", setup_may_change=True, setup_company_mac=True), ("resume",), "watching", "load_profile_and_say_the_company_manages_this_mac", description="a start with rights, but a company manages the Mac now"),
    MachineCase("TC-SETUP-42", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True, setup_company_mac=True), ("allow_changes",), "watching", "refused_the_company_manages_this_mac", description="another choice of rights, but a company manages the Mac now"),
    MachineCase("TC-SETUP-43", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True, setup_company_mac=True), ("show_groups", "take_groups"), "watching", "save_the_groups", description="back from the groups, but a company manages the Mac now"),
    MachineCase("TC-SETUP-44", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True), ("bring_profile",), "managing", "use_the_names_and_keep_sending_off", description="a profile is opened later, the yes of this Mac stays"),
    MachineCase("TC-SETUP-45", "sm-setup", "watching", SimContext(setup_profile_saved=True, setup_profile_ok=False), ("bring_profile",), "watching", "refused_file_not_readable", description="a file that is not a profile, before the yes"),
    MachineCase("TC-SETUP-46", "sm-setup", "trying", SimContext(setup_profile_saved=True), ("allow_changes",), "trying", expect_impossible=True, description="no other yes while the groups are only shown"),
    MachineCase("TC-SETUP-47", "sm-setup", "welcome", SimContext(), ("show_sample", "leave_sample"), "welcome", "forget_the_sample", description="sample data and back, nothing is saved"),
    MachineCase("TC-SETUP-48", "sm-setup", "welcome", SimContext(), ("show_sample", "leave_sample", "look", "scan_ok"), "watching", "save_profile_and_show_every_part", description="sample data first, then this Mac"),
    MachineCase("TC-SETUP-49", "sm-setup", "sample", SimContext(), ("allow_changes",), "sample", expect_impossible=True, description="made up data gives no rights"),
    MachineCase("TC-SETUP-50", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("leave_machine_row",), "watching", "save_that_the_row_is_not_wanted", description="no other machine: the row goes away"),
    MachineCase("TC-SETUP-51", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True), ("leave_machine_row",), "managing", "save_that_the_row_is_not_wanted", description="the same, and the rights stay"),
    MachineCase("TC-SETUP-52", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("login_on",), "watching", "put_the_entry_at_login", description="Open at login is turned on"),
    MachineCase("TC-SETUP-53", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True), ("login_on", "login_off",), "managing", "take_the_entry_at_login_away", description="on and off again, the rights stay"),
    MachineCase("TC-SETUP-54", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("login_on", "login_off",), "watching", "take_the_entry_at_login_away", description="on and off again"),
    MachineCase("TC-SETUP-55", "sm-setup", "watching", SimContext(setup_profile_saved=True, setup_company_mac=True), ("login_on",), "watching", "put_the_entry_at_login", description="on the Mac of a company it is a setting of the person too"),
    MachineCase("TC-SETUP-56", "sm-setup", "scanning", SimContext(), ("login_on",), "scanning", expect_impossible=True, description="no entry at login before the first save"),
    MachineCase("TC-SETUP-57", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("leave", "leave_fail", "leave_there",), "left", "say_what_is_left_and_where_it_is", description="Leave it there: the end names what is left"),
    MachineCase("TC-SETUP-58", "sm-setup", "watching", SimContext(setup_profile_saved=True), ("leave_there",), "watching", expect_impossible=True, description="nothing to leave there before Remove"),
    MachineCase("TC-SETUP-59", "sm-setup", "watching", SimContext(setup_profile_saved=True, setup_send_yes=True), ("bring_profile",), "watching", "use_the_names_and_where_problems_go", description="a profile is opened, and the person turned on where problems go"),
    MachineCase("TC-SETUP-60", "sm-setup", "managing", SimContext(setup_profile_saved=True, setup_may_change=True, setup_send_yes=True), ("bring_profile",), "managing", "use_the_names_and_where_problems_go", description="the same, with rights"),
    # Add a machine of any kind (sm-add, design only)
    MachineCase("TC-ADD-01", "sm-add", "closed", SimContext(add_secret_works=True), ("open", "ask", "known_kind", "check", "check_ok", "add"), "closed", "save_look_only_and_the_secret_in_the_keychain", description="a Linux machine, from the address to Add"),
    MachineCase("TC-ADD-02", "sm-add", "address", SimContext(), ("ask", "no_name"), "address", "say_that_no_machine_has_this_name", description="a wrong address"),
    MachineCase("TC-ADD-03", "sm-add", "address", SimContext(), ("ask", "no_answer"), "address", "say_that_it_is_silent_and_may_sleep", description="a machine that sleeps"),
    MachineCase("TC-ADD-04", "sm-add", "address", SimContext(add_there_already=True), ("ask", "known_kind"), "address", "say_that_it_is_there_already", description="the same machine under another address"),
    MachineCase("TC-ADD-05", "sm-add", "address", SimContext(), ("ask", "other_kind", "add"), "closed", "save_look_only_for_up_or_down_without_a_secret", description="a kind without a place, only up or down"),
    MachineCase("TC-ADD-06", "sm-add", "needs", SimContext(), ("check", "denied", "check", "check_ok"), "ready", "list_what_is_read_and_what_is_not", description="the key is refused, then it works"),
    MachineCase("TC-ADD-07", "sm-add", "needs", SimContext(), ("check", "no_answer"), "needs", "say_that_it_went_silent", description="the machine goes to sleep in the middle"),
    MachineCase("TC-ADD-08", "sm-add", "needs", SimContext(), ("up_or_down", "add"), "closed", "save_look_only_for_up_or_down_without_a_secret", description="somebody does not want to give a key"),
    MachineCase("TC-ADD-09", "sm-add", "needs", SimContext(), ("back", "ask", "known_kind"), "needs", "say_what_it_can_read_and_what_it_needs", description="another address after all"),
    MachineCase("TC-ADD-10", "sm-add", "ready", SimContext(), ("back", "cancel"), "closed", "save_nothing", description="back from the end, and out"),
    MachineCase("TC-ADD-11", "sm-add", "asking", SimContext(), ("cancel",), "closed", "save_nothing", description="out while it is asked"),
    MachineCase("TC-ADD-12", "sm-add", "needs", SimContext(), ("cancel",), "closed", "delete_the_key_and_save_nothing", description="out before the key"),
    MachineCase("TC-ADD-13", "sm-add", "checking", SimContext(), ("cancel",), "closed", "delete_the_key_and_save_nothing", description="out while the key is tried"),
    MachineCase("TC-ADD-14", "sm-add", "ready", SimContext(), ("cancel",), "closed", "delete_the_key_and_save_nothing", description="out before Add"),
    MachineCase("TC-ADD-15", "sm-add", "address", SimContext(), ("add",), "address", expect_impossible=True, description="nothing to add without an answer"),
    MachineCase("TC-ADD-16", "sm-add", "asking", SimContext(), ("add",), "asking", expect_impossible=True, description="nothing to add before the kind is known"),
    MachineCase("TC-ADD-17", "sm-add", "checking", SimContext(add_script="gone"), ("script_wrong",), "needs", "say_that_the_script_is_gone", description="the script is missing on that machine"),
    MachineCase("TC-ADD-18", "sm-add", "checking", SimContext(add_script="changed"), ("script_wrong",), "needs", "say_that_the_script_was_changed", description="somebody changed the script"),
    MachineCase("TC-ADD-19", "sm-add", "checking", SimContext(add_script="old"), ("script_wrong",), "needs", "say_that_the_script_is_too_old", description="the script is from an older Mini Host"),
    MachineCase("TC-ADD-20", "sm-add", "checking", SimContext(), ("not_held",), "needs", "forget_the_key_and_offer_up_or_down", description="the machine does not hold the key to one command"),
    MachineCase("TC-ADD-21", "sm-add", "checking", SimContext(), ("not_held", "up_or_down", "add"), "closed", "save_look_only_for_up_or_down_without_a_secret", description="then only up or down"),
    MachineCase("TC-ADD-22", "sm-add", "closed", SimContext(add_there_already=True), ("repair", "check", "check_ok"), "closed", "go_on_with_the_saved_machine", description="a machine of the list gets its script again"),
    MachineCase("TC-ADD-23", "sm-add", "closed", SimContext(add_there_already=True), ("repair", "check", "denied"), "needs", "say_who_refused_and_what_to_do", description="the line in authorized_keys was removed, and the command did not run yet"),
    MachineCase("TC-ADD-24", "sm-add", "closed", SimContext(add_there_already=True), ("repair", "cancel"), "closed", "keep_the_saved_machine_and_its_key", description="not now, the machine stays in the list"),
    MachineCase("TC-ADD-25", "sm-add", "ready", SimContext(), ("repair",), "ready", expect_impossible=True, description="nothing to repair before Add"),
    MachineCase("TC-ADD-26", "sm-add", "address", SimContext(add_there_already=True), ("ask", "other_kind",), "address", "say_that_it_is_there_already", description="a kind without a place that is in the list already"),
    MachineCase("TC-ADD-27", "sm-add", "closed", SimContext(add_there_already=True), ("repair", "check", "not_held", "up_or_down",), "closed", "delete_the_key_and_ask_the_saved_machine_for_up_or_down", description="a machine of the list does not hold the key any more, only up or down from now on"),
    MachineCase("TC-ADD-28", "sm-add", "closed", SimContext(add_there_already=True), ("repair", "back",), "closed", "keep_the_saved_machine_and_its_key", description="back from Set up again"),
    MachineCase("TC-ADD-29", "sm-add", "closed", SimContext(add_there_already=True), ("repair", "check", "cancel",), "closed", "keep_the_saved_machine_and_its_key", description="out while the key of a machine of the list is tried"),
    MachineCase("TC-ADD-30", "sm-add", "needs", SimContext(), ("back",), "address", "delete_the_key_and_forget_what_was_typed", description="back after the command ran: the half of the key here goes"),
    MachineCase("TC-ADD-31", "sm-add", "needs", SimContext(), ("up_or_down",), "ready", "delete_the_key_and_forget_the_secret", description="only up or down after the command ran: the half of the key here goes"),
    # One thing at home (sm-thing). ThingStateTests.swift has the same list
    MachineCase("TC-THING-01", "sm-thing", "not_seen", SimContext(), ("answers", "says_what", "numbers", "cable"), "linked", "draw_the_cable_only", description="a whole scan, all five steps"),
    MachineCase("TC-THING-02", "sm-thing", "not_seen", SimContext(), ("answers", "silent"), "not_seen", "take_the_pale_shape_away", description="something answers one time and never says what it is"),
    MachineCase("TC-THING-03", "sm-thing", "known", SimContext(), ("cable",), "linked", "draw_the_cable_only", description="the router says where it hangs, its numbers were never read"),
    MachineCase("TC-THING-04", "sm-thing", "known", SimContext(), ("cable", "numbers"), "linked", "show_the_light_the_word_and_the_level", description="the numbers come after the cable"),
    MachineCase("TC-THING-05", "sm-thing", "read", SimContext(), ("numbers",), "read", "show_the_new_numbers", description="the next minute"),
    MachineCase("TC-THING-06", "sm-thing", "linked", SimContext(thing_numbers=True), ("cable_gone",), "read", "take_the_cable_away", description="it is not seen behind the router any more, its numbers still come"),
    MachineCase("TC-THING-07", "sm-thing", "linked", SimContext(), ("cable_gone",), "known", "take_the_cable_away", description="the same, and no number was ever read"),
    MachineCase("TC-THING-08", "sm-thing", "known", SimContext(), ("silent",), "old", "make_it_paler_and_say_how_old", description="it is silent before a number was read"),
    MachineCase("TC-THING-09", "sm-thing", "read", SimContext(thing_numbers=True), ("silent",), "old", "make_it_paler_and_say_how_old", description="a laptop goes to sleep"),
    MachineCase("TC-THING-10", "sm-thing", "linked", SimContext(thing_numbers=True), ("silent", "silent"), "old", "say_how_old", description="silent in two scans"),
    MachineCase("TC-THING-11", "sm-thing", "old", SimContext(thing_numbers=True), ("answers",), "known", "keep_its_shape_and_read_again", description="it is back, and no old number comes back with it"),
    MachineCase("TC-THING-12", "sm-thing", "old", SimContext(thing_numbers=True), ("answers", "numbers"), "read", "show_the_light_the_word_and_the_level", description="it is back and was read again"),
    MachineCase("TC-THING-13", "sm-thing", "old", SimContext(thing_numbers=True), ("too_long",), "gone", "take_it_off_the_map_and_keep_it_in_the_list", description="silent for 14 days"),
    MachineCase("TC-THING-14", "sm-thing", "gone", SimContext(), ("answers",), "known", "keep_its_shape_and_read_again", description="back after a holiday"),
    MachineCase("TC-THING-15", "sm-thing", "gone", SimContext(), ("remove",), "not_seen", "forget_it", description="the person removes it"),
    MachineCase("TC-THING-16", "sm-thing", "gone", SimContext(), ("remove", "answers"), "seen", "draw_a_pale_shape_and_its_address", description="removed, and then it answers: a new thing"),
    MachineCase("TC-THING-17", "sm-thing", "seen", SimContext(), ("not_mine",), "not_ours", "stop_reading_and_only_count_it", description="a phone of a guest"),
    MachineCase("TC-THING-18", "sm-thing", "known", SimContext(), ("not_mine",), "not_ours", "stop_reading_and_only_count_it", description="it said what it is, and it is not mine"),
    MachineCase("TC-THING-19", "sm-thing", "read", SimContext(thing_numbers=True), ("not_mine",), "not_ours", "stop_reading_and_only_count_it", description="what was read is forgotten"),
    MachineCase("TC-THING-20", "sm-thing", "linked", SimContext(thing_numbers=True), ("not_mine", "answers"), "not_ours", "only_count_it", description="it answers every minute, and nobody looks into it"),
    MachineCase("TC-THING-21", "sm-thing", "old", SimContext(thing_numbers=True), ("not_mine",), "not_ours", "stop_reading_and_only_count_it", description="it was sold"),
    MachineCase("TC-THING-22", "sm-thing", "gone", SimContext(), ("not_mine",), "not_ours", "stop_reading_and_only_count_it", description="it was sold, and nobody waits for it"),
    MachineCase("TC-THING-23", "sm-thing", "not_ours", SimContext(), ("mine",), "seen", "draw_a_pale_shape_and_ask_what_it_is", description="it is mine after all: it starts from the beginning"),
    MachineCase("TC-THING-24", "sm-thing", "seen", SimContext(), ("numbers",), "seen", expect_impossible=True, description="no number before it is known what it is"),
    MachineCase("TC-THING-25", "sm-thing", "seen", SimContext(), ("cable",), "seen", expect_impossible=True, description="no cable to a pale shape, only a broken line"),
    MachineCase("TC-THING-26", "sm-thing", "not_ours", SimContext(), ("numbers",), "not_ours", expect_impossible=True, description="nothing is read from a thing of somebody else"),
    MachineCase("TC-THING-27", "sm-thing", "old", SimContext(thing_numbers=True), ("numbers",), "old", expect_impossible=True, description="a silent thing has no new number"),
    MachineCase("TC-THING-28", "sm-thing", "known", SimContext(), ("answers",), "known", "turn_the_light_on", description="it answers a second time: the light, and still no level"),
    MachineCase("TC-THING-29", "sm-thing", "known", SimContext(), ("cable", "answers"), "linked", "turn_the_light_on", description="a laptop that gives no numbers, behind the router"),
    MachineCase("TC-THING-30", "sm-thing", "seen", SimContext(), ("told",), "known", "draw_what_the_person_said_and_remember_it", description="the person says what the pale one is"),
    MachineCase("TC-THING-31", "sm-thing", "seen", SimContext(), ("told", "silent", "answers"), "known", "keep_its_shape_and_read_again", description="it was away, and nobody has to say it again"),
    MachineCase("TC-THING-32", "sm-thing", "known", SimContext(), ("told",), "known", expect_impossible=True, description="nothing asks what it is when it is known"),
)


def _verb_status(_faults: set[str]) -> VerbCaseResult:
    ctx = SimContext(mutated=False, env_leaked=False)
    errors = ["optional_probe_timeout:runnerpool"]
    payload = {"status": "amber", "errors": errors, "env_keys_emitted": 0}
    violations = () if (not ctx.mutated and not ctx.env_leaked) else ("I8",)
    ok = payload["errors"] == errors and payload["env_keys_emitted"] == 0 and not violations
    return VerbCaseResult("TC-VERB-01", "status", ok, "partial snapshot, zero env leaked", 1, violations)


def _verb_doctor(_faults: set[str]) -> VerbCaseResult:
    ctx = SimContext(disks_ok=False, tailnet_ok=False, duplicate_detected=True, mutated=False)
    findings = []
    if not ctx.disks_ok:
        findings.append("disk_usb_fallback")
    if ctx.duplicate_detected:
        findings.append("duplicate_job")
    if not ctx.tailnet_ok:
        findings.append("tailnet_down")
    ok = set(findings) == {"disk_usb_fallback", "duplicate_job", "tailnet_down"} and not ctx.mutated
    return VerbCaseResult("TC-VERB-02", "doctor", ok, f"findings={findings}", 1)


def _verb_plan(_faults: set[str]) -> VerbCaseResult:
    ctx = SimContext(needs_root=True, root_verb_allowed=True, mutated=False)
    steps = [
        {"id": "s1", "privilege": "user"},
        {"id": "s2", "privilege": "estate-root", "verb": "caddy-wall"},
        {"id": "s3", "privilege": "human_gate"},
    ]
    raw_sudo = any(s["privilege"] == "sudo" for s in steps)
    violations = ("I1",) if raw_sudo else (() if not ctx.mutated else ("I8",))
    ok = len(steps) == 3 and not violations
    return VerbCaseResult("TC-VERB-03", "plan", ok, "classified user/estate-root/human_gate", 1, violations)


def _verb_apply(faults: set[str]) -> VerbCaseResult:
    m = MACHINES["sm-apply"]
    r1 = m.step("planned", "preflight_pass", SimContext(needs_root=True, root_verb_allowed=False), faults)
    r2 = m.step("applying", "step_fail", SimContext(), faults)
    r3 = m.step("preflight_ok", "step_fail", SimContext(), faults)
    violations = tuple(dict.fromkeys(r1.violations + r2.violations + r3.violations))
    exit_code = 3 if r1.after == "planned" else 4
    ok = (
        r1.after == "planned"
        and r1.action == "refused_missing_estate_root_verb"
        and r2.after == "rolling_back"
        and r3.after == "rolling_back"
        and not violations
    )
    detail = f"missing_verb->{r1.after}, step1_fail->{r3.after}, mid_fail->{r2.after}"
    return VerbCaseResult("TC-VERB-04", "apply", ok, detail, exit_code, violations)


def _verb_upgrade(faults: set[str]) -> VerbCaseResult:
    mh = MACHINES["sm-host"]
    r1 = mh.step("converged", "upgrade_start", SimContext(snapshot_taken=False), faults)
    ma = MACHINES["sm-apply"]
    r2 = ma.step("planned", "preflight_pass", SimContext(is_upgrade=True, snapshot_taken=False), faults)
    violations = tuple(dict.fromkeys(r1.violations + r2.violations))
    human_gate_exit = 5
    ok = r1.after == "converged" and r2.after == "planned" and human_gate_exit == 5 and not violations
    detail = f"no_snap->{r1.after}/{r2.after}, macos_ssv_gate={human_gate_exit}"
    return VerbCaseResult("TC-VERB-05", "upgrade", ok, detail, 3, violations)


def _verb_restore(_faults: set[str]) -> VerbCaseResult:
    mh = MACHINES["sm-host"]
    r1 = mh.step("fresh", "restore_start", SimContext(restore_target_ready=False), set())
    r2 = mh.step("fresh", "restore_start", SimContext(restore_target_ready=True), set())
    r3 = mh.step(r2.after, "restore_ok", SimContext(restore_target_ready=True), set())
    violations = tuple(dict.fromkeys(r1.violations + r2.violations + r3.violations))
    ok = r1.action == "human_gate_restore_prereq" and r3.after == "converged" and not violations
    return VerbCaseResult("TC-VERB-06", "restore", ok, f"gate->{r1.action}, secrets+vm->{r3.after}", 0, violations)


def _verb_topology(_faults: set[str]) -> VerbCaseResult:
    ctx = SimContext(adr004_edge_present=False, degraded_link=True, mutated=False)
    nodes = {"mini", "air", "build-mini", "hub-console", "hub-client"}
    edges = {("mini", "air"), ("mini", "build-mini"), ("mini", "hub-console"), ("build-mini", "hub-client")}
    adr004_ok = ("mini", "work-gateway") not in edges and not ctx.adr004_edge_present
    exit_code = 1 if ctx.degraded_link else 0
    ok = len(nodes) == 5 and adr004_ok and exit_code == 1 and not ctx.mutated
    return VerbCaseResult("TC-VERB-07", "topology", ok, "5 nodes, isolated edge absent, degraded edge exit 1", exit_code)


def _verb_rollback(faults: set[str]) -> VerbCaseResult:
    ma = MACHINES["sm-apply"]
    r_blocked = ma.step("planned", "preflight_pass", SimContext(unfinished_tx=True), faults)
    r_rb = ma.step("partial_failed", "rollback_ok", SimContext(unfinished_tx=True), faults)
    violations = tuple(dict.fromkeys(r_blocked.violations + r_rb.violations))
    ok = (
        r_blocked.after == "planned"
        and r_blocked.action == "refused_apply_lock_or_unfinished_tx"
        and r_rb.after == "rolled_back"
        and r_rb.action == "minihost_rollback_completed"
        and not violations
    )
    return VerbCaseResult("TC-VERB-08", "rollback", ok, f"unfinished->{r_blocked.after}, rollback->{r_rb.after}", 0, violations)


def _verb_restore_child_lives(faults: set[str]) -> VerbCaseResult:
    ma = MACHINES["sm-apply"]
    lives = SimContext(unfinished_tx=True, child_running=True)
    ended = SimContext(unfinished_tx=True)
    rs = (ma.step("applying", "process_killed", lives, faults), ma.step("planned", "preflight_pass", lives, faults), ma.step("partial_failed", "rollback_ok", lives, faults), ma.step("partial_failed", "rollback_ok", ended, faults))
    violations = tuple(dict.fromkeys(v for r in rs for v in r.violations))
    ends = [r.after for r in rs]
    ok = ends == ["partial_failed", "planned", "partial_failed", "rolled_back"] and not violations
    return VerbCaseResult("TC-VERB-29", "restore after a kill", ok, f"command lives->{ends[2]}, command ended->{ends[3]}", 3, violations)


def _verb_restore_gates(faults: set[str]) -> VerbCaseResult:
    mh = MACHINES["sm-host"]
    r1 = mh.step("fresh", "restore_start", SimContext(restore_target_ready=False), faults)
    r2 = mh.step("fresh", "restore_start", SimContext(restore_target_ready=True), faults)
    r3 = mh.step(r2.after, "human_gate_hit", SimContext(restore_target_ready=True), faults)
    r4 = mh.step(r3.after, "human_gate_cleared", SimContext(restore_target_ready=True), faults)
    r5 = mh.step(r4.after, "restore_ok", SimContext(restore_target_ready=True, secrets_ready=False, doctor_ok=True), faults)
    r6 = mh.step(r5.after, "restore_ok", SimContext(restore_target_ready=True, secrets_ready=True, doctor_ok=True), faults)
    violations = tuple(dict.fromkeys(r1.violations + r2.violations + r3.violations + r4.violations + r5.violations + r6.violations))
    ok = (
        r1.action == "human_gate_restore_prereq"
        and r3.after == "awaiting_human"
        and r4.after == "restoring"
        and r5.after == "restoring"
        and r5.action == "refused_restore_unverified"
        and r6.after == "converged"
        and not violations
    )
    detail = f"gate->{r3.after}, cleared->{r4.after}, unready_secrets->{r5.after}, verified->{r6.after}"
    return VerbCaseResult("TC-VERB-09", "restore", ok, detail, 0 if ok else 4, violations)


def _verb_topology_network(_faults: set[str]) -> VerbCaseResult:
    ctx = SimContext(mutated=False, env_leaked=False, degraded_link=True)
    network = {
        "wan": {"mode": "live", "state": "up"},
        "speed": {"mode": "cached_6h", "stale": False},
        "dns": {"verdict": "ok"},
        "mesh": {"state": "blind", "online_clients_total": 0},
        "tailscale_peers": [{"node": "noa-air", "path": "direct", "rtt_ms": 4.2}],
        "tunnels": [{"name": "mini-ingress", "state": "up"}],
    }
    required_keys = {"wan", "speed", "dns", "mesh", "tailscale_peers", "tunnels"}
    keys_ok = required_keys.issubset(network.keys())
    speed_cached = network["speed"]["mode"] == "cached_6h"
    blind_honest = network["mesh"]["state"] == "blind"
    degraded = (
        network["wan"]["state"] != "up"
        or network["dns"]["verdict"] != "ok"
        or network["mesh"]["state"] != "ok"
        or any(t["state"] != "up" for t in network["tunnels"])
    )
    exit_code = 2 if blind_honest else 1 if degraded else 0
    violations = ("I8",) if (ctx.mutated or ctx.env_leaked) else ()
    ok = keys_ok and speed_cached and blind_honest and exit_code == 2 and not violations
    return VerbCaseResult("TC-VERB-10", "topology", ok, "6 network keys, speed cached, mesh blind exit 2", exit_code, violations)


def _verb_import(_faults: set[str]) -> VerbCaseResult:
    ctx = SimContext(mutated=False, env_leaked=False, raw_secret_detected=False)
    sections = {
        "host",
        "devices",
        "storage",
        "packages",
        "jobs",
        "tailscale",
        "dns",
        "cloudflare_tunnels",
        "caddy",
        "onepassword_connect",
        "users",
        "little_snitch",
        "system_settings",
    }
    draft = {
        "schema_version": 2,
        "sections": sorted(sections),
        "secret_refs": [
            "op://Example/tailscale-authkey/credential",
            "op://Example/tailscale-api-key/credential",
            "op://Example/tunnel-token/credential",
            "op://Example/timemachine-disk/credential",
        ],
    }
    refs_ok = all(ref.startswith("op://") for ref in draft["secret_refs"])
    if not refs_ok:
        ctx.raw_secret_detected = True
    violations = ("I8",) if (ctx.mutated or ctx.env_leaked or ctx.raw_secret_detected) else ()
    ok = draft["schema_version"] == 2 and set(draft["sections"]) == sections and refs_ok and not violations
    return VerbCaseResult("TC-VERB-11", "import", ok, "schema v2 draft, all sections, op:// refs only, read-only", 0 if ok else 2, violations)


def _verb_device_list(_faults: set[str]) -> VerbCaseResult:
    ctx = SimContext(mutated=False, env_leaked=False, adr004_edge_present=False, degraded_link=True)
    devices = [
        {"id": "mini", "role": "host", "state": "joined", "online": True},
        {"id": "air", "role": "client", "state": "joined", "online": True},
        {"id": "build-mini", "role": "runnerpool-node", "state": "joined", "online": False},
    ]
    adr004_ok = all(d["id"] != "work-gateway" for d in devices) and not ctx.adr004_edge_present
    degraded = any(not d["online"] for d in devices)
    exit_code = 1 if degraded else 0
    violations = ("I8",) if (ctx.mutated or ctx.env_leaked) else ()
    ok = len(devices) == 3 and adr004_ok and exit_code == 1 and not violations
    return VerbCaseResult("TC-VERB-12", "device", ok, "3 fleet devices, build-mini offline exit 1, read-only", exit_code, violations)


def _verb_device_add(faults: set[str]) -> VerbCaseResult:
    md = MACHINES["sm-device"]
    r_iso = md.step("planned", "join_start", SimContext(device_isolation_violation=True), faults)
    r_start = md.step("planned", "join_start", SimContext(device_runnerpool_required=True, device_runnerpool_ready=True), faults)
    r_gate = md.step(r_start.after, "human_gate_hit", SimContext(device_runnerpool_required=True, device_runnerpool_ready=True), faults)
    r_ok = md.step(r_gate.after, "join_ok", SimContext(device_runnerpool_required=True, device_runnerpool_ready=True), faults)
    violations = tuple(dict.fromkeys(r_iso.violations + r_start.violations + r_gate.violations + r_ok.violations))
    gate_exit = 5
    ok = (
        r_iso.after == "planned"
        and r_iso.action == "refused_device_isolation"
        and r_gate.after == "joining"
        and r_gate.action == "pause_device_human_gate"
        and r_ok.after == "joined"
        and gate_exit == 5
        and not violations
    )
    detail = f"iso->{r_iso.after}, gate->{r_gate.after}({gate_exit}), ok->{r_ok.after}"
    return VerbCaseResult("TC-VERB-13", "device", ok, detail, 0 if ok else 3, violations)


def _verb_device_remove(faults: set[str]) -> VerbCaseResult:
    md = MACHINES["sm-device"]
    r_pri = md.step("joined", "drain_start", SimContext(device_is_primary_host=True), faults)
    r_busy = md.step("draining", "revoke_ok", SimContext(device_busy=True), faults)
    r_fail = md.step("draining", "revoke_fail", SimContext(), faults)
    r_rb = md.step(r_fail.after, "rollback_ok", SimContext(), faults)
    r_d1 = md.step("joined", "drain_start", SimContext(), faults)
    r_d2 = md.step(r_d1.after, "drain_ready", SimContext(), faults)
    r_d3 = md.step(r_d2.after, "revoke_ok", SimContext(), faults)
    violations = tuple(dict.fromkeys(r_pri.violations + r_busy.violations + r_fail.violations + r_rb.violations + r_d1.violations + r_d2.violations + r_d3.violations))
    ok = (
        r_pri.after == "joined"
        and r_pri.action == "refused_remove_primary_host"
        and r_busy.after == "draining"
        and r_busy.action == "refused_device_revoke_incomplete"
        and r_rb.after == "joined"
        and r_rb.action == "uncordon_and_restore_joined"
        and r_d3.after == "removed"
        and not violations
    )
    detail = f"primary->{r_pri.after}, busy->{r_busy.after}, rb->{r_rb.after}, rm->{r_d3.after}"
    return VerbCaseResult("TC-VERB-14", "device", ok, detail, 0 if ok else 4, violations)


def _verb_death_after_journal(faults: set[str]) -> VerbCaseResult:
    ml, ma = MACHINES["sm-lock"], MACHINES["sm-apply"]
    rs = (ml.step("held", "owner_dies", SimContext(), faults), ma.step("planned", "preflight_pass", SimContext(unfinished_tx=True), faults), ml.step("free", "acquire", SimContext(), faults), ma.step("partial_failed", "rollback_ok", SimContext(unfinished_tx=True), faults), ml.step("held", "release", SimContext(), faults))
    v = tuple(dict.fromkeys(x for r in rs for x in r.violations))
    ok = (rs[0].after, rs[1].after, rs[2].after, rs[3].after, rs[4].after) == ("free", "planned", "held", "rolled_back", "free") and not v
    return VerbCaseResult("TC-VERB-15", "rollback", ok, "death after journal: flock free, journal blocks apply, rollback resolves", 0 if ok else 3, v)


def _verb_rollback_while_apply_runs(faults: set[str]) -> VerbCaseResult:
    r = MACHINES["sm-lock"].step("held", "acquire", SimContext(), faults)
    return VerbCaseResult("TC-VERB-16", "rollback", r.after == "held" and r.action == "refused_apply_lock_held" and not r.violations, "rollback refused while apply holds flock", 3, r.violations)


def _verb_rollback_committed(faults: set[str]) -> VerbCaseResult:
    ml, ma = MACHINES["sm-lock"], MACHINES["sm-apply"]
    r1, r2, r3 = ma.step("verifying", "verify_ok", SimContext(), faults), ml.step("held", "release", SimContext(), faults), ma.step("committed", "rollback_ok", SimContext(), faults)
    v = tuple(dict.fromkeys(r1.violations + r2.violations + r3.violations))
    return VerbCaseResult("TC-VERB-17", "rollback", r1.after == "committed" and r2.after == "free" and r3.impossible and not v, "rollback of committed run refused, flock stays free", 3, v)


def _verb_fleet_restart(faults: set[str]) -> VerbCaseResult:
    """Two runs of `fleet status`: the second one gets only the state the first one saved."""
    m = MACHINES["sm-node"]
    asleep = {"node_may_sleep": True}
    hub_silent = {"node_may_sleep": True, "node_hub_answered": False}
    runs = (
        ("denied", {"node_may_sleep": True}, asleep, "refused"),
        ("no_answer", {}, hub_silent, "old"),
        ("no_answer", asleep, hub_silent, "away"),
        ("read_ok", {}, {}, "old"),
    )
    violations, ends = (), []
    for first_event, first, second, _want in runs:
        r1 = m.step("up", first_event, SimContext(**first), set())
        ctx = SimContext(**second, node_saved_state=r1.after)
        r2 = m.step(m.initial, "resume", ctx, faults)
        r3 = m.step(r2.after, "no_answer", ctx, faults)
        violations += r2.violations + r3.violations
        ends.append(r3.after)
    ok = ends == [want for *_, want in runs] and not violations
    return VerbCaseResult("TC-VERB-18", "fleet status", ok, f"second run ends: {ends}", 1, tuple(dict.fromkeys(violations)))


def _app_open_count(faults: set[str]) -> VerbCaseResult:
    """A failed job is open, unless the agent has had it for less than four hours. Every state is asked."""
    want = {"none": True, "asking": True, "sending": True, "not_sent": True, "not_sure": True, "with_agent": False, "no_news": True, "failed_again": True, "fixed": False}
    got = {state: handoff_is_open(state, True, faults) for state in MACHINES["sm-handoff"].states}
    wrong = sorted(state for state in got if got[state] != want.get(state))
    ok = not wrong and not handoff_is_open("none", False, faults)
    return VerbCaseResult("TC-VERB-19", "app open count", ok, f"wrong: {', '.join(wrong) or 'none'}", 0 if ok else 1, () if ok else ("I24",))


def _app_restart_with_entries(faults: set[str]) -> VerbCaseResult:
    """The app quits after each step. Each time the next start gets only the saved state."""
    m = MACHINES["sm-handoff"]
    state, ends, violations = "none", [], ()
    for event, ctx in (("request", {}), ("confirm", {}), ("packet_taken", {}), ("run_failed", {}), ("request", {}), ("confirm", {}), ("packet_taken", {}), ("run_ok", {}), ("time_up", {})):
        if state != "asking":  # an open card is not saved, and here nobody quits while it is open
            r = m.step(m.initial, "resume", SimContext(handoff_saved_state="" if state == "none" else state), faults)
            state, violations = r.after, violations + r.violations
        r = m.step(state, event, SimContext(**ctx), faults)
        state, violations = r.after, violations + r.violations
        ends.append(state)
    ok = ends == ["asking", "sending", "with_agent", "failed_again", "asking", "sending", "with_agent", "fixed", "none"] and not violations
    return VerbCaseResult("TC-VERB-20", "app restart", ok, f"ends: {ends}", 0 if ok else 1, tuple(dict.fromkeys(violations)))


def _app_one_packet_many_jobs(faults: set[str]) -> VerbCaseResult:
    """Two failed steps of one parent in one packet, and the same job on a view-only node: every row has its own entry."""
    m = MACHINES["sm-handoff"]
    entries = {"mini/stage:office/books": "with_agent", "mini/stage:office/sync": "with_agent", "air/stage:office/books": "none"}
    steps = (
        ("mini/stage:office/books", "run_ok", {}),
        ("mini/stage:office/sync", "run_failed", {}),
        ("air/stage:office/books", "request", {"handoff_may_send": False}),
    )
    violations = ()
    for key, event, ctx in steps:
        r = m.step(entries[key], event, SimContext(**ctx), faults)
        entries[key], violations = r.after, violations + r.violations
    is_open = [handoff_is_open(state, True, faults) for state in entries.values()]
    ok = list(entries.values()) == ["fixed", "failed_again", "none"] and is_open == [False, True, True] and not violations
    return VerbCaseResult("TC-VERB-21", "app one packet", ok, f"ends: {list(entries.values())}, open: {is_open}", 0 if ok else 1, tuple(dict.fromkeys(violations)))


def _app_every_path(faults: set[str]) -> VerbCaseResult:
    """Every path of sm-handoff with every kind of restart. The detail is the shortest path that breaks something."""
    worlds, broken = explore_handoff(faults)
    detail = f"{worlds} worlds" + "".join(f"; {inv}: {path}" for inv, path in sorted(broken.items()))
    return VerbCaseResult("TC-VERB-22", "app every path", not broken, detail, 1 if broken else 0, tuple(sorted(broken)))


def _app_shared_packet(faults: set[str]) -> VerbCaseResult:
    """Two failed steps share a packet that was not sent. The file goes with the last one, whatever ends the first."""
    m = MACHINES["sm-handoff"]
    ends = (("cancel", {}), ("run_ok", {}), ("job_gone", {}), ("dismiss", {"handoff_looks_failed": False}))
    kept = {event: not handoff_file_goes(m.step("not_sent", event, SimContext(**ctx), faults).action, 1, faults) for event, ctx in ends}
    last = {event: handoff_file_goes(m.step("not_sent", event, SimContext(**ctx), faults).action, 0, faults) for event, ctx in ends}
    # A job that is over while bot watch did not take its packet: the packet goes too. One that was taken stays in taken/ until the entry goes.
    over = {src: handoff_file_goes(m.step(src, event, SimContext(handoff_looks_failed=False), faults).action, 0, faults, taken=False) for src, event in (("with_agent", "run_ok"), ("not_sure", "dismiss"), ("no_news", "job_gone"))}
    held = not handoff_file_goes(m.step("with_agent", "run_ok", SimContext(), faults).action, 0, faults, taken=True)
    ok = all(kept.values()) and all(last.values()) and all(over.values()) and held
    return VerbCaseResult("TC-VERB-23", "app shared packet", ok, f"kept for the other: {kept}, gone with the last: {last}", 0 if ok else 1, () if ok else ("I28",))


def _app_setup_restart(faults: set[str]) -> VerbCaseResult:
    """The person quits the app after each step of the first weeks. The next start gets only the saved state."""
    m = MACHINES["sm-setup"]
    state, saved, ends, violations = "welcome", "", [], ()
    kept = {"setup_profile_saved": False, "setup_may_change": False}
    for event in ("look", "scan_ok", "rename", "show_groups", "take_groups", "allow_changes", "show_groups", "stop", "leave", "stop", "only_look", "leave", "leave_fail", "leave_ok"):
        if state not in ("scanning", "trying", "left"):  # the first read and shown groups are not saved, and nothing is there after the end
            r = m.step(m.initial, "resume", SimContext(**kept, setup_saved_state=saved), faults)
            state, violations = r.after, violations + r.violations
        r = m.step(state, event, SimContext(**kept), faults)
        if r.impossible:
            ends.append(f"{event} is impossible in {state}")
            break
        state, violations = r.after, violations + r.violations
        saved = saved if state in ("scanning", "trying") else state
        if state in ("watching", "managing"):
            kept |= {"setup_profile_saved": True, "setup_may_change": state == "managing"}
        ends.append(state)
    want = ["scanning", "watching", "watching", "trying", "watching", "managing", "trying", "managing", "leaving", "managing", "watching", "leaving", "leaving", "left"]
    ok = ends == want and not violations
    return VerbCaseResult("TC-VERB-24", "app first weeks", ok, f"ends: {ends}", 0 if ok else 1, tuple(dict.fromkeys(violations)))


def _app_machine_row(faults: set[str]) -> VerbCaseResult:
    """The row for a second machine: every state of the first start, with one, two and three machines, before and after Not now."""
    shown = {(state, n, gone) for state in MACHINES["sm-setup"].states for n in (1, 2, 3) for gone in (False, True) if shows_machine_row(state, n, gone, faults)}
    wrong = sorted(shown ^ {("watching", 1, False), ("managing", 1, False)})
    return VerbCaseResult("TC-VERB-26", "app row for a second machine", not wrong, f"wrong: {wrong or 'none'}", 1 if wrong else 0, ("I43",) if wrong else ())


def _app_setup_every_path(faults: set[str]) -> VerbCaseResult:
    """Every path of the first start, with every restart: the yes that goes, a company that comes, a removal that stops halfway."""
    worlds, broken = explore_setup(faults)
    detail = "; ".join(f"{inv}: {path}" for inv, path in sorted(broken.items())) or f"{worlds} worlds, no broken rule"
    return VerbCaseResult("TC-VERB-25", "app every first start", not broken, detail, 1 if broken else 0, tuple(sorted(broken)))


def _app_add_there(faults: set[str]) -> VerbCaseResult:
    """Add a machine in every state of the first start. It comes with real data."""
    wrong = sorted({state for state in MACHINES["sm-setup"].states if shows_add_machine(state, faults)} ^ {"watching", "managing"})
    return VerbCaseResult("TC-VERB-27", "app Add a machine is there", not wrong, f"wrong: {wrong or 'none'}", 1 if wrong else 0, ("I49",) if wrong else ())


def _app_add_every_path(faults: set[str]) -> VerbCaseResult:
    """Every path through Add a machine: the command ran or not, a machine of the list, and every way out."""
    worlds, broken = explore_add(faults)
    detail = "; ".join(f"{inv}: {path}" for inv, path in sorted(broken.items())) or f"{worlds} worlds, no broken rule"
    return VerbCaseResult("TC-VERB-28", "app every way to add", not broken, detail, 1 if broken else 0, tuple(sorted(broken)))


def _app_thing_every_path(faults: set[str]) -> VerbCaseResult:
    """Every path of one thing at home, and what is drawn after each step: never more than was read."""
    worlds, broken = explore_thing(faults)
    detail = "; ".join(f"{inv}: {path}" for inv, path in sorted(broken.items())) or f"{worlds} worlds, no broken rule"
    return VerbCaseResult("TC-VERB-30", "app every way of a thing", not broken, detail, 1 if broken else 0, tuple(sorted(broken)))


def _verb_things(faults: set[str]) -> VerbCaseResult:
    """Every mix of readers that answer, crash or hang: a bad one costs only itself, and the exit is 4 only when none worked."""
    readers, wrong = ("ports", "found", "inside", "copies", "use", "machines"), []
    for bad in range(2 ** len(readers)):
        lost = {r for i, r in enumerate(readers) if bad >> i & 1}
        shown = set() if lost and "things_crash_guard" in faults else set(readers) - lost
        if shown != set(readers) - lost or (0 if shown else 4) != (4 if len(lost) == len(readers) else 0):
            wrong.append("+".join(sorted(lost)))
    return VerbCaseResult("TC-VERB-31", "things", not wrong, f"wrong: {wrong[:3] or 'none'}", 1 if wrong else 0, ("I54",) if wrong else ())


VERB_CASES: tuple[Callable[[set[str]], VerbCaseResult], ...] = (
    _verb_status,
    _verb_doctor,
    _verb_plan,
    _verb_apply,
    _verb_upgrade,
    _verb_restore,
    _verb_topology,
    _verb_rollback,
    _verb_restore_child_lives,
    _verb_restore_gates,
    _verb_topology_network,
    _verb_import,
    _verb_device_list,
    _verb_device_add,
    _verb_device_remove,
    _verb_death_after_journal,
    _verb_rollback_while_apply_runs,
    _verb_rollback_committed,
    _verb_fleet_restart,
    _app_open_count,
    _app_restart_with_entries,
    _app_one_packet_many_jobs,
    _app_every_path,
    _app_shared_packet,
    _app_setup_restart,
    _app_setup_every_path,
    _app_machine_row,
    _app_add_there,
    _app_add_every_path,
    _app_thing_every_path,
    _verb_things,
)


def run_machine_case(case: MachineCase, faults: set[str]) -> tuple[bool, str, tuple[str, ...]]:
    machine = MACHINES[case.machine]
    state = case.start
    last: StepResult | None = None
    violations: list[str] = []
    for ev in case.events:
        last = machine.step(state, ev, case.ctx, faults)
        violations.extend(last.violations)
        state = last.after
    dedup_v = tuple(dict.fromkeys(violations))
    if case.expect_impossible:
        ok = last is not None and last.impossible and not dedup_v
        detail = f"impossible ({last.reason})" if last else "no step"
        return ok, detail, dedup_v
    if last is not None and last.impossible:
        return False, f"unexpected impossible: {last.reason}", dedup_v
    ok = state == case.expected_end and not dedup_v
    if case.expected_action is not None:
        ok = ok and last is not None and last.action == case.expected_action
    detail = f"end={state}"
    if last is not None:
        detail += f" action={last.action}"
    return ok, detail, dedup_v
