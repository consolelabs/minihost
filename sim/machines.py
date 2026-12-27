"""State machine definitions, completeness checks, and invariant oracle for minihost."""

from __future__ import annotations

from collections import deque
from dataclasses import dataclass, field
from typing import Callable

GuardFn = Callable[["SimContext", set[str]], bool]

BREAKABLE_GUARDS = (
    "root_verb_guard",
    "snapshot_guard",
    "preflight_disk_guard",
    "half_apply_rollback_guard",
    "apply_lock_guard",
    "child_running_guard",
    "things_crash_guard",
    "restore_secrets_guard",
    "device_isolation_guard",
    "device_revoke_guard",
    "node_rights_guard",
    "node_isolation_guard",
    "node_sleep_guard",
    "node_resume_guard",
    "node_contact_guard",
    "node_hub_silence_guard",
    "node_watch_denied_guard",
    "handoff_rights_guard",
    "handoff_resume_guard",
    "handoff_half_sent_guard",
    "handoff_twice_guard",
    "handoff_back_guard",
    "handoff_old_run_guard",
    "handoff_run_proof_guard",
    "handoff_fresh_guard",
    "handoff_clock_guard",
    "handoff_gone_guard",
    "handoff_open_guard",
    "handoff_close_guard",
    "handoff_forgotten_guard",
    "handoff_dismiss_guard",
    "handoff_rebuild_guard",
    "handoff_saved_back_guard",
    "handoff_new_failure_guard",
    "handoff_shared_file_guard",
    "handoff_taken_guard",
    "handoff_first_taken_guard",
    "handoff_early_failure_guard",
    "handoff_noted_failure_guard",
    "handoff_saved_failure_guard",
    "setup_yes_guard",
    "setup_company_guard",
    "setup_open_change_guard",
    "setup_resume_guard",
    "setup_resume_rights_guard",
    "setup_profile_gone_guard",
    "setup_removed_guard",
    "setup_back_guard",
    "setup_remove_guard",
    "setup_found_guard",
    "setup_sample_guard",
    "setup_row_guard",
    "setup_login_guard",
    "setup_leave_there_guard",
    "setup_send_guard",
    "add_there_already_guard",
    "add_look_only_guard",
    "add_held_key_guard",
    "add_key_goes_guard",
    "add_up_only_guard",
    "add_ready_guard",
    "thing_shows_more_guard",
    "thing_old_guard",
    "thing_not_ours_guard",
)


@dataclass
class SimContext:
    root_verb_allowed: bool = True
    disks_ok: bool = True
    tailnet_ok: bool = True
    brew_lock_held: bool = False
    minihost_lock_held: bool = False
    unfinished_tx: bool = False
    child_running: bool = False  # the command of a killed run lives: same process group and same start time
    plan_changed: bool = False
    duplicate_root_slot: bool = False
    snapshot_taken: bool = True
    restore_target_ready: bool = True
    secrets_ready: bool = True
    doctor_ok: bool = True
    is_root: bool = False
    root_wall_gap: bool = False
    is_app_starter: bool = False
    codesign_valid: bool = True
    duplicate_detected: bool = False
    active_job_busy: bool = False
    plist_changed: bool = False
    diff_empty: bool = False
    needs_root: bool = False
    is_upgrade: bool = False
    mutated: bool = False
    env_leaked: bool = False
    adr004_edge_present: bool = False
    degraded_link: bool = False
    device_isolation_violation: bool = False
    device_auth_op_ref: bool = True
    device_tailscale_ready: bool = True
    device_ssh_ready: bool = True
    device_runnerpool_required: bool = False
    device_runnerpool_ready: bool = True
    device_is_primary_host: bool = False
    device_busy: bool = False
    device_tailscale_revoked: bool = True
    device_ssh_revoked: bool = True
    raw_secret_detected: bool = False
    node_may_act: bool = False
    node_may_sleep: bool = False
    node_saved_state: str = ""
    node_hub_answered: bool = True
    node_hub_connected: bool = False
    node_hub_new_contact: bool = False
    node_watch_recent: bool = True
    handoff_may_send: bool = True
    handoff_saved_state: str = ""
    handoff_back_to: str = ""
    handoff_looks_failed: bool = True
    handoff_packet_found: bool = False
    handoff_taken: bool = False
    handoff_packet_gone: bool = False
    handoff_first_taken: bool = False
    handoff_run_is_new: bool = True
    handoff_run_is_early: bool = False
    handoff_failure_noted: bool = False
    handoff_read_fresh: bool = True
    handoff_clock_ok: bool = True
    handoff_read_whole: bool = True
    setup_saved_state: str = ""
    setup_profile_ok: bool = True
    setup_profile_saved: bool = False
    setup_may_change: bool = False
    setup_change_open: bool = False
    setup_company_mac: bool = False
    setup_found_some: bool = False
    setup_removed_some: bool = False
    setup_send_yes: bool = False  # the person turned on "where problems would go" in the sheet that opens a profile
    # Add a machine
    add_there_already: bool = False
    add_secret_works: bool = False  # a key, a reader or an API key passed the check
    thing_numbers: bool = False  # the numbers of this thing were read since it last came back
    add_script: str = ""  # what is wrong with the script there: gone, changed, or else it is too old


@dataclass(frozen=True)
class Transition:
    id: str
    src: str
    event: str
    guard_name: str
    guard: GuardFn
    action: str | Callable[[SimContext, set[str]], str]
    dst: str | Callable[[SimContext, set[str]], str]


@dataclass(frozen=True)
class StepResult:
    machine: str
    tid: str
    before: str
    event: str
    after: str
    action: str
    impossible: bool = False
    reason: str = ""
    violations: tuple[str, ...] = ()


@dataclass
class MachineDef:
    name: str
    initial: str
    states: tuple[str, ...]
    events: tuple[str, ...]
    transitions: tuple[Transition, ...]
    impossible: dict[tuple[str, str], str] = field(default_factory=dict)

    def step(
        self,
        state: str,
        event: str,
        ctx: SimContext,
        faults: set[str] | None = None,
    ) -> StepResult:
        active_faults = faults or set()
        if (state, event) in self.impossible:
            reason = self.impossible[(state, event)]
            return StepResult(
                machine=self.name,
                tid="IMPOSSIBLE",
                before=state,
                event=event,
                after=state,
                action="impossible",
                impossible=True,
                reason=reason,
            )
        for tr in self.transitions:
            if tr.src == state and tr.event == event and tr.guard(ctx, active_faults):
                after = tr.dst(ctx, active_faults) if callable(tr.dst) else tr.dst
                action = tr.action(ctx, active_faults) if callable(tr.action) else tr.action
                violations = check_invariants(self.name, state, event, ctx, after, action)
                return StepResult(
                    machine=self.name,
                    tid=tr.id,
                    before=state,
                    event=event,
                    after=after,
                    action=action,
                    violations=violations,
                )
        raise AssertionError(f"{self.name}: unhandled pair ({state}, {event})")


def _always(_ctx: SimContext, _faults: set[str]) -> bool:
    return True


def _build_host_machine() -> MachineDef:
    states = (
        "fresh",
        "bootstrapped",
        "converged",
        "drifted",
        "degraded",
        "upgrading",
        "restoring",
        "awaiting_human",
    )
    events = (
        "bootstrap_ok",
        "bootstrap_fail",
        "plan_clean",
        "drift_detected",
        "apply_ok",
        "apply_partial_fail",
        "health_fail",
        "upgrade_start",
        "upgrade_ok",
        "upgrade_fail",
        "restore_start",
        "restore_ok",
        "restore_fail",
        "rollback_ok",
        "human_gate_hit",
        "human_gate_cleared",
    )

    def preflight_ok(c: SimContext, _f: set[str]) -> bool:
        return c.root_verb_allowed and c.disks_ok and c.tailnet_ok

    def restore_ready(c: SimContext, _f: set[str]) -> bool:
        return c.restore_target_ready

    def upgrade_allowed(c: SimContext, f: set[str]) -> bool:
        return c.snapshot_taken or ("snapshot_guard" in f)

    def upgrade_action(c: SimContext, _f: set[str]) -> str:
        return "begin_upgrade" if c.snapshot_taken else "begin_upgrade_no_snapshot"

    transitions = (
        Transition("H1", "fresh", "bootstrap_ok", "root_verb_allowed", lambda c, _f: c.root_verb_allowed, "record_bootstrap", "bootstrapped"),
        Transition("H1r", "fresh", "bootstrap_ok", "else", _always, "refused_no_estate_root_verb", "fresh"),
        Transition("H2", "fresh", "bootstrap_fail", "always", _always, "record_bootstrap_error", "fresh"),
        Transition("H3", "fresh", "restore_start", "restore_target_ready", restore_ready, "begin_restore_phases", "restoring"),
        Transition("H3r", "fresh", "restore_start", "else", _always, "human_gate_restore_prereq", "fresh"),
        Transition("H4", "bootstrapped", "plan_clean", "always", _always, "mark_converged", "converged"),
        Transition("H5", "bootstrapped", "drift_detected", "always", _always, "record_drift", "drifted"),
        Transition("H6", "bootstrapped", "apply_ok", "preflight_and_root", preflight_ok, "mark_converged", "converged"),
        Transition("H6r", "bootstrapped", "apply_ok", "else", _always, "refused_preflight_or_root", "bootstrapped"),
        Transition("H7", "bootstrapped", "apply_partial_fail", "always", _always, "record_partial_failure", "degraded"),
        Transition("H8", "bootstrapped", "health_fail", "always", _always, "record_degraded", "degraded"),
        Transition("H9", "bootstrapped", "restore_start", "restore_target_ready", restore_ready, "begin_restore_phases", "restoring"),
        Transition("H9r", "bootstrapped", "restore_start", "else", _always, "human_gate_restore_prereq", "bootstrapped"),
        Transition("H10", "converged", "plan_clean", "always", _always, "noop_clean", "converged"),
        Transition("H11", "converged", "drift_detected", "always", _always, "record_drift", "drifted"),
        Transition("H12", "converged", "health_fail", "always", _always, "record_degraded", "degraded"),
        Transition("H13", "converged", "upgrade_start", "snapshot_guard", upgrade_allowed, upgrade_action, "upgrading"),
        Transition("H13r", "converged", "upgrade_start", "else", _always, "refused_no_snapshot", "converged"),
        Transition("H14", "converged", "restore_start", "restore_target_ready", restore_ready, "begin_restore_phases", "restoring"),
        Transition("H14r", "converged", "restore_start", "else", _always, "human_gate_restore_prereq", "converged"),
        Transition("H15", "drifted", "apply_ok", "preflight_and_root", preflight_ok, "mark_converged", "converged"),
        Transition("H15r", "drifted", "apply_ok", "else", _always, "refused_preflight_or_root", "drifted"),
        Transition("H16", "drifted", "apply_partial_fail", "always", _always, "record_partial_failure", "degraded"),
        Transition("H17", "drifted", "plan_clean", "always", _always, "mark_converged", "converged"),
        Transition("H18", "drifted", "drift_detected", "always", _always, "refresh_drift", "drifted"),
        Transition("H19", "drifted", "health_fail", "always", _always, "record_degraded", "degraded"),
        Transition("H20", "drifted", "restore_start", "restore_target_ready", restore_ready, "begin_restore_phases", "restoring"),
        Transition("H20r", "drifted", "restore_start", "else", _always, "human_gate_restore_prereq", "drifted"),
        Transition("H21", "degraded", "apply_ok", "preflight_and_root", preflight_ok, "mark_converged", "converged"),
        Transition("H21r", "degraded", "apply_ok", "else", _always, "refused_preflight_or_root", "degraded"),
        Transition("H22", "degraded", "apply_partial_fail", "always", _always, "keep_degraded", "degraded"),
        Transition("H23", "degraded", "health_fail", "always", _always, "keep_degraded", "degraded"),
        Transition("H24", "degraded", "drift_detected", "always", _always, "record_drift_while_degraded", "degraded"),
        Transition("H25", "degraded", "rollback_ok", "always", _always, "restored_previous_state", "converged"),
        Transition("H26", "degraded", "restore_start", "restore_target_ready", restore_ready, "begin_restore_phases", "restoring"),
        Transition("H26r", "degraded", "restore_start", "else", _always, "human_gate_restore_prereq", "degraded"),
        Transition("H27", "upgrading", "upgrade_ok", "always", _always, "mark_upgraded", "converged"),
        Transition("H28", "upgrading", "upgrade_fail", "always", _always, "trigger_upgrade_rollback", "degraded"),
        Transition("H29", "upgrading", "rollback_ok", "always", _always, "rollback_to_snapshot", "converged"),
        Transition("H30", "upgrading", "health_fail", "always", _always, "trigger_upgrade_rollback", "degraded"),
        Transition("H31", "restoring", "restore_ok", "secrets_and_doctor_ok", lambda c, _f: c.secrets_ready and c.doctor_ok, "mark_restored", "converged"),
        Transition("H31_fault", "restoring", "restore_ok", "restore_secrets_guard_fault", lambda c, f: (not c.secrets_ready or not c.doctor_ok) and "restore_secrets_guard" in f, "fault_converged_without_secrets_or_doctor", "converged"),
        Transition("H31r", "restoring", "restore_ok", "else", _always, "refused_restore_unverified", "restoring"),
        Transition("H32", "restoring", "restore_fail", "always", _always, "record_restore_failure", "degraded"),
        Transition("H33", "restoring", "rollback_ok", "always", _always, "revert_restore_partial", "bootstrapped"),
        Transition("H34", "restoring", "human_gate_hit", "always", _always, "pause_at_human_gate", "awaiting_human"),
        Transition("H35", "awaiting_human", "human_gate_cleared", "always", _always, "resume_restore_phases", "restoring"),
        Transition("H36", "awaiting_human", "restore_fail", "always", _always, "record_restore_aborted", "degraded"),
        Transition("H37", "awaiting_human", "rollback_ok", "always", _always, "revert_restore_partial", "bootstrapped"),
        Transition("H38", "awaiting_human", "human_gate_hit", "always", _always, "keep_waiting_human_gate", "awaiting_human"),
    )

    impossible: dict[tuple[str, str], str] = {}
    imp_spec = {
        "fresh": (
            ("plan_clean", "drift_detected", "apply_ok", "apply_partial_fail", "health_fail", "upgrade_start", "upgrade_ok", "upgrade_fail", "restore_ok", "restore_fail", "rollback_ok", "human_gate_hit", "human_gate_cleared"),
            "host has not bootstrapped or started restore",
        ),
        "bootstrapped": (
            ("bootstrap_ok", "bootstrap_fail", "upgrade_start", "upgrade_ok", "upgrade_fail", "restore_ok", "restore_fail", "rollback_ok", "human_gate_hit", "human_gate_cleared"),
            "already bootstrapped; upgrades require converged",
        ),
        "converged": (
            ("bootstrap_ok", "bootstrap_fail", "apply_ok", "apply_partial_fail", "upgrade_ok", "upgrade_fail", "restore_ok", "restore_fail", "rollback_ok", "human_gate_hit", "human_gate_cleared"),
            "already converged; no active apply, upgrade, or restore",
        ),
        "drifted": (
            ("bootstrap_ok", "bootstrap_fail", "upgrade_start", "upgrade_ok", "upgrade_fail", "restore_ok", "restore_fail", "rollback_ok", "human_gate_hit", "human_gate_cleared"),
            "must converge before upgrading",
        ),
        "degraded": (
            ("bootstrap_ok", "bootstrap_fail", "plan_clean", "upgrade_start", "upgrade_ok", "upgrade_fail", "restore_ok", "restore_fail", "human_gate_hit", "human_gate_cleared"),
            "degraded host cannot upgrade or claim clean plan",
        ),
        "upgrading": (
            ("bootstrap_ok", "bootstrap_fail", "plan_clean", "drift_detected", "apply_ok", "apply_partial_fail", "upgrade_start", "restore_start", "restore_ok", "restore_fail", "human_gate_hit", "human_gate_cleared"),
            "upgrade transaction already owns the host",
        ),
        "restoring": (
            ("bootstrap_ok", "bootstrap_fail", "plan_clean", "drift_detected", "apply_ok", "apply_partial_fail", "health_fail", "upgrade_start", "upgrade_ok", "upgrade_fail", "restore_start", "human_gate_cleared"),
            "restore transaction already owns the host",
        ),
        "awaiting_human": (
            ("bootstrap_ok", "bootstrap_fail", "plan_clean", "drift_detected", "apply_ok", "apply_partial_fail", "health_fail", "upgrade_start", "upgrade_ok", "upgrade_fail", "restore_start", "restore_ok"),
            "restore paused at human gate; clear gate, fail, or roll back first",
        ),
    }
    for st, (evts, reason) in imp_spec.items():
        for ev in evts:
            impossible[(st, ev)] = reason

    return MachineDef("sm-host", "fresh", states, events, transitions, impossible)


def _stage_guards(prefix: str, src: str) -> tuple[Transition, ...]:
    return (
        Transition(f"{prefix}a", src, "stage_ok", "root_verb_guard", lambda c, f: c.is_root and not c.root_verb_allowed and "root_verb_guard" not in f, "refused_missing_estate_root_verb", src),
        Transition(f"{prefix}a_fault", src, "stage_ok", "root_verb_guard_fault", lambda c, f: c.is_root and not c.root_verb_allowed and "root_verb_guard" in f, "fault_staged_without_estate_root", "staged"),
        Transition(f"{prefix}b", src, "stage_ok", "root_wall_gap", lambda c, _f: c.is_root and c.root_wall_gap, "refused_root_wall_gap", src),
        Transition(f"{prefix}c", src, "stage_ok", "codesign_invalid", lambda c, _f: c.is_app_starter and not c.codesign_valid, "refused_bad_codesign", src),
        Transition(f"{prefix}d", src, "stage_ok", "duplicate_detected", lambda c, _f: c.duplicate_detected, "refused_duplicate_job", src),
        Transition(f"{prefix}e", src, "stage_ok", "else", _always, "stage_artifacts", "staged"),
    )


def _update_guards(prefix: str, src: str, normal_dst: str, normal_action: str) -> tuple[Transition, ...]:
    return (
        Transition(f"{prefix}a", src, "apply_update", "root_verb_guard", lambda c, f: c.is_root and not c.root_verb_allowed and "root_verb_guard" not in f, "refused_missing_estate_root_verb", src),
        Transition(f"{prefix}a_fault", src, "apply_update", "root_verb_guard_fault", lambda c, f: c.is_root and not c.root_verb_allowed and "root_verb_guard" in f, "fault_updated_without_estate_root", "loaded"),
        Transition(f"{prefix}b", src, "apply_update", "active_job_busy", lambda c, _f: c.active_job_busy, "refused_active_job_busy", src),
        Transition(f"{prefix}c", src, "apply_update", "codesign_invalid", lambda c, _f: c.is_app_starter and not c.codesign_valid, "refused_bad_codesign", src),
        Transition(f"{prefix}d", src, "apply_update", "root_wall_gap", lambda c, _f: c.is_root and c.root_wall_gap, "refused_root_wall_gap", src),
        Transition(f"{prefix}e", src, "apply_update", "plist_changed", lambda c, _f: c.plist_changed, "bootout_and_bootstrap", "loaded"),
        Transition(f"{prefix}f", src, "apply_update", "else", _always, normal_action, normal_dst),
    )


def _build_job_machine() -> MachineDef:
    states = (
        "absent",
        "staged",
        "loaded",
        "healthy",
        "drifted",
        "failing",
        "rolling_back",
        "retired",
    )
    events = (
        "stage_ok",
        "stage_refused",
        "bootstrap_ok",
        "bootstrap_fail",
        "probe_ok",
        "probe_fail",
        "config_drift",
        "apply_update",
        "update_refused",
        "rollback_ok",
        "rollback_fail",
        "retire",
    )

    transitions = (
        *_stage_guards("J1", "absent"),
        Transition("J2", "absent", "stage_refused", "always", _always, "record_stage_refusal", "absent"),
        Transition("J3a", "staged", "bootstrap_ok", "root_verb_guard", lambda c, f: c.is_root and not c.root_verb_allowed and "root_verb_guard" not in f, "refused_missing_estate_root_verb", "staged"),
        Transition("J3a_fault", "staged", "bootstrap_ok", "root_verb_guard_fault", lambda c, f: c.is_root and not c.root_verb_allowed and "root_verb_guard" in f, "fault_loaded_without_estate_root", "loaded"),
        Transition("J3b", "staged", "bootstrap_ok", "duplicate_detected", lambda c, _f: c.duplicate_detected, "refused_duplicate_job", "staged"),
        Transition("J3c", "staged", "bootstrap_ok", "root_wall_gap", lambda c, _f: c.is_root and c.root_wall_gap, "refused_root_wall_gap", "staged"),
        Transition("J3d", "staged", "bootstrap_ok", "else", _always, "bootstrap_job", "loaded"),
        Transition("J4", "staged", "bootstrap_fail", "always", _always, "record_bootstrap_failure", "failing"),
        Transition("J5", "staged", "retire", "always", _always, "remove_staged_artifacts", "retired"),
        Transition("J6", "loaded", "probe_ok", "always", _always, "mark_healthy", "healthy"),
        Transition("J7", "loaded", "probe_fail", "always", _always, "begin_job_rollback", "rolling_back"),
        Transition("J8", "loaded", "config_drift", "always", _always, "record_job_drift", "drifted"),
        Transition("J9a", "loaded", "retire", "not_busy", lambda c, _f: not c.active_job_busy, "bootout_and_retire", "retired"),
        Transition("J9b", "loaded", "retire", "else", _always, "refused_active_job_busy", "loaded"),
        Transition("J10", "healthy", "probe_ok", "always", _always, "keep_healthy", "healthy"),
        Transition("J11", "healthy", "probe_fail", "always", _always, "record_probe_failure", "failing"),
        Transition("J12", "healthy", "config_drift", "always", _always, "record_job_drift", "drifted"),
        *_update_guards("J13", "healthy", "healthy", "kickstart_k"),
        Transition("J14", "healthy", "update_refused", "always", _always, "record_update_refusal", "healthy"),
        Transition("J15a", "healthy", "retire", "not_busy", lambda c, _f: not c.active_job_busy, "bootout_and_retire", "retired"),
        Transition("J15b", "healthy", "retire", "else", _always, "refused_active_job_busy", "healthy"),
        *_update_guards("J16", "drifted", "loaded", "kickstart_k_and_reprobe"),
        Transition("J17", "drifted", "update_refused", "always", _always, "record_update_refusal", "drifted"),
        Transition("J18", "drifted", "config_drift", "always", _always, "refresh_job_drift", "drifted"),
        Transition("J19", "drifted", "probe_fail", "always", _always, "record_probe_failure", "failing"),
        Transition("J20a", "drifted", "retire", "not_busy", lambda c, _f: not c.active_job_busy, "bootout_and_retire", "retired"),
        Transition("J20b", "drifted", "retire", "else", _always, "refused_active_job_busy", "drifted"),
        *_update_guards("J21", "failing", "loaded", "kickstart_k_and_reprobe"),
        Transition("J22", "failing", "update_refused", "always", _always, "record_update_refusal", "failing"),
        Transition("J23", "failing", "probe_ok", "always", _always, "recovered_healthy", "healthy"),
        Transition("J24", "failing", "probe_fail", "always", _always, "stay_failing", "failing"),
        Transition("J25", "failing", "rollback_ok", "always", _always, "restored_previous_job", "healthy"),
        Transition("J26a", "failing", "retire", "not_busy", lambda c, _f: not c.active_job_busy, "bootout_and_retire", "retired"),
        Transition("J26b", "failing", "retire", "else", _always, "refused_active_job_busy", "failing"),
        Transition("J27", "rolling_back", "rollback_ok", "always", _always, "restored_previous_job", "healthy"),
        Transition("J28", "rolling_back", "rollback_fail", "always", _always, "record_rollback_failure", "failing"),
        *_stage_guards("J29", "retired"),
        Transition("J30", "retired", "retire", "always", _always, "noop_already_retired", "retired"),
    )

    impossible: dict[tuple[str, str], str] = {}
    imp_spec = {
        "absent": (
            ("bootstrap_ok", "bootstrap_fail", "probe_ok", "probe_fail", "config_drift", "apply_update", "update_refused", "rollback_ok", "rollback_fail", "retire"),
            "nothing exists to load, probe, update, roll back, or retire",
        ),
        "staged": (
            ("stage_ok", "stage_refused", "probe_ok", "probe_fail", "config_drift", "apply_update", "update_refused", "rollback_ok", "rollback_fail"),
            "not yet loaded in launchd",
        ),
        "loaded": (
            ("stage_ok", "stage_refused", "bootstrap_ok", "bootstrap_fail", "apply_update", "update_refused", "rollback_ok", "rollback_fail"),
            "awaiting initial probe",
        ),
        "healthy": (
            ("stage_ok", "stage_refused", "bootstrap_ok", "bootstrap_fail", "rollback_ok", "rollback_fail"),
            "already healthy; rollback starts after failure",
        ),
        "drifted": (
            ("stage_ok", "stage_refused", "bootstrap_ok", "bootstrap_fail", "probe_ok", "rollback_ok", "rollback_fail"),
            "must update or retire before healthy probe",
        ),
        "failing": (
            ("stage_ok", "stage_refused", "bootstrap_ok", "bootstrap_fail", "config_drift", "rollback_fail"),
            "already failing; recover via update, probe, rollback, or retire",
        ),
        "rolling_back": (
            ("stage_ok", "stage_refused", "bootstrap_ok", "bootstrap_fail", "probe_ok", "probe_fail", "config_drift", "apply_update", "update_refused", "retire"),
            "rollback must finish first",
        ),
        "retired": (
            ("stage_refused", "bootstrap_ok", "bootstrap_fail", "probe_ok", "probe_fail", "config_drift", "apply_update", "update_refused", "rollback_ok", "rollback_fail"),
            "retired job must be re-staged first",
        ),
    }
    for st, (evts, reason) in imp_spec.items():
        for ev in evts:
            impossible[(st, ev)] = reason

    return MachineDef("sm-job", "absent", states, events, transitions, impossible)


def _build_apply_machine() -> MachineDef:
    states = (
        "idle",
        "planned",
        "preflight_ok",
        "applying",
        "verifying",
        "committed",
        "rolling_back",
        "rolled_back",
        "partial_failed",
    )
    events = (
        "plan_created",
        "preflight_pass",
        "preflight_fail",
        "step_ok",
        "all_steps_ok",
        "step_fail",
        "verify_ok",
        "verify_fail",
        "rollback_ok",
        "rollback_fail",
        "process_killed",
        "reset",
    )

    transitions = (
        Transition("A1a", "idle", "plan_created", "diff_empty", lambda c, _f: c.diff_empty, "noop_empty_diff", "idle"),
        Transition("A1b", "idle", "plan_created", "else", _always, "store_plan", "planned"),
        Transition("A2a", "planned", "preflight_pass", "apply_lock_guard", lambda c, f: (c.minihost_lock_held or c.unfinished_tx) and "apply_lock_guard" not in f, "refused_apply_lock_or_unfinished_tx", "planned"),
        Transition("A2a_fault", "planned", "preflight_pass", "apply_lock_guard_fault", lambda c, f: (c.minihost_lock_held or c.unfinished_tx) and "apply_lock_guard" in f, "fault_preflight_lock_bypass", "preflight_ok"),
        Transition("A2b", "planned", "preflight_pass", "root_verb_guard", lambda c, f: c.needs_root and not c.root_verb_allowed and "root_verb_guard" not in f, "refused_missing_estate_root_verb", "planned"),
        Transition("A2b_fault", "planned", "preflight_pass", "root_verb_guard_fault", lambda c, f: c.needs_root and not c.root_verb_allowed and "root_verb_guard" in f, "fault_preflight_no_estate_root", "preflight_ok"),
        Transition("A2c", "planned", "preflight_pass", "duplicate_root_slot", lambda c, _f: c.duplicate_root_slot, "refused_duplicate_root_slot", "planned"),
        Transition("A2d", "planned", "preflight_pass", "preflight_disk_guard", lambda c, f: not c.disks_ok and "preflight_disk_guard" not in f, "refused_disk_preflight", "planned"),
        Transition("A2d_fault", "planned", "preflight_pass", "preflight_disk_guard_fault", lambda c, f: not c.disks_ok and "preflight_disk_guard" in f, "fault_preflight_disk_bypass", "preflight_ok"),
        Transition("A2e", "planned", "preflight_pass", "tailnet_down", lambda c, _f: not c.tailnet_ok, "refused_tailnet_preflight", "planned"),
        Transition("A2f", "planned", "preflight_pass", "brew_lock_held", lambda c, _f: c.brew_lock_held, "refused_brew_lock", "planned"),
        Transition("A2g", "planned", "preflight_pass", "snapshot_guard", lambda c, f: c.is_upgrade and not c.snapshot_taken and "snapshot_guard" not in f, "refused_no_snapshot", "planned"),
        Transition("A2g_fault", "planned", "preflight_pass", "snapshot_guard_fault", lambda c, f: c.is_upgrade and not c.snapshot_taken and "snapshot_guard" in f, "fault_preflight_no_snapshot", "preflight_ok"),
        Transition("A2i", "planned", "preflight_pass", "plan_changed", lambda c, _f: c.plan_changed, "refused_plan_changed", "planned"),
        Transition("A2h", "planned", "preflight_pass", "else", _always, "acquire_lock_and_preflight_passed", "preflight_ok"),
        Transition("A3", "planned", "preflight_fail", "always", _always, "record_preflight_failure", "planned"),
        Transition("A4", "planned", "reset", "always", _always, "discard_plan", "idle"),
        Transition("A4k", "planned", "process_killed", "always", _always, "kernel_releases_flock_no_journal", "idle"),
        Transition("A5", "preflight_ok", "step_ok", "always", _always, "journal_step_started", "applying"),
        Transition("A6", "preflight_ok", "step_fail", "half_apply_rollback_guard", lambda _c, f: "half_apply_rollback_guard" not in f, "begin_rollback_first_step", "rolling_back"),
        Transition("A6_fault", "preflight_ok", "step_fail", "half_apply_rollback_guard_fault", lambda _c, f: "half_apply_rollback_guard" in f, "fault_aborted_without_rollback", "planned"),
        Transition("A7", "preflight_ok", "reset", "always", _always, "release_lock_and_discard_plan", "idle"),
        Transition("A8", "preflight_ok", "process_killed", "always", _always, "record_killed_tx_needs_rollback", "partial_failed"),
        Transition("A9", "applying", "step_ok", "always", _always, "journal_next_step", "applying"),
        Transition("A10", "applying", "all_steps_ok", "always", _always, "run_post_verify", "verifying"),
        Transition("A11", "applying", "step_fail", "half_apply_rollback_guard", lambda _c, f: "half_apply_rollback_guard" not in f, "begin_rollback_applied_steps", "rolling_back"),
        Transition("A11_fault", "applying", "step_fail", "half_apply_rollback_guard_fault", lambda _c, f: "half_apply_rollback_guard" in f, "fault_skipped_rollback_committed", "committed"),
        Transition("A12", "applying", "process_killed", "always", _always, "record_killed_tx_needs_rollback", "partial_failed"),
        Transition("A13", "verifying", "verify_ok", "always", _always, "commit_and_release_lock", "committed"),
        Transition("A14", "verifying", "verify_fail", "half_apply_rollback_guard", lambda _c, f: "half_apply_rollback_guard" not in f, "begin_rollback_after_verify_fail", "rolling_back"),
        Transition("A14_fault", "verifying", "verify_fail", "half_apply_rollback_guard_fault", lambda _c, f: "half_apply_rollback_guard" in f, "fault_skipped_rollback_committed", "committed"),
        Transition("A15", "verifying", "process_killed", "always", _always, "record_killed_tx_needs_rollback", "partial_failed"),
        Transition("A16", "rolling_back", "rollback_ok", "always", _always, "mark_rolled_back_and_release_lock", "rolled_back"),
        Transition("A17", "rolling_back", "rollback_fail", "always", _always, "mark_partial_failed_alert", "partial_failed"),
        Transition("A18", "rolling_back", "process_killed", "always", _always, "record_killed_rollback_needs_retry", "partial_failed"),
        Transition("A19", "committed", "reset", "always", _always, "archive_tx", "idle"),
        Transition("A20", "rolled_back", "reset", "always", _always, "archive_tx", "idle"),
        Transition("A21r", "partial_failed", "rollback_ok", "child_running_guard", lambda c, f: c.child_running and "child_running_guard" not in f, "refused_child_still_running", "partial_failed"),
        Transition("A21", "partial_failed", "rollback_ok", "always", _always, "minihost_rollback_completed", "rolled_back"),
        Transition("A22r", "partial_failed", "reset", "child_running_guard", lambda c, f: c.child_running and "child_running_guard" not in f, "refused_child_still_running", "partial_failed"),
        Transition("A22", "partial_failed", "reset", "always", _always, "archive_tx_after_operator_ack", "idle"),
    )

    impossible: dict[tuple[str, str], str] = {}
    imp_spec = {
        "idle": (
            ("preflight_pass", "preflight_fail", "step_ok", "all_steps_ok", "step_fail", "verify_ok", "verify_fail", "rollback_ok", "rollback_fail", "process_killed", "reset"),
            "no plan exists yet",
        ),
        "planned": (
            ("plan_created", "step_ok", "all_steps_ok", "step_fail", "verify_ok", "verify_fail", "rollback_ok", "rollback_fail"),
            "must pass preflight before applying",
        ),
        "preflight_ok": (
            ("plan_created", "preflight_pass", "preflight_fail", "all_steps_ok", "verify_ok", "verify_fail", "rollback_ok", "rollback_fail"),
            "must execute step one before verify or rollback",
        ),
        "applying": (
            ("plan_created", "preflight_pass", "preflight_fail", "verify_ok", "verify_fail", "rollback_ok", "rollback_fail", "reset"),
            "cannot reset or verify before steps finish or fail",
        ),
        "verifying": (
            ("plan_created", "preflight_pass", "preflight_fail", "step_ok", "all_steps_ok", "step_fail", "rollback_ok", "rollback_fail", "reset"),
            "verification must complete first",
        ),
        "committed": (
            ("plan_created", "preflight_pass", "preflight_fail", "step_ok", "all_steps_ok", "step_fail", "verify_ok", "verify_fail", "rollback_ok", "rollback_fail", "process_killed"),
            "committed transaction only archives via reset",
        ),
        "rolling_back": (
            ("plan_created", "preflight_pass", "preflight_fail", "step_ok", "all_steps_ok", "step_fail", "verify_ok", "verify_fail", "reset"),
            "rollback must finish first",
        ),
        "rolled_back": (
            ("plan_created", "preflight_pass", "preflight_fail", "step_ok", "all_steps_ok", "step_fail", "verify_ok", "verify_fail", "rollback_ok", "rollback_fail", "process_killed"),
            "rolled-back transaction only archives via reset",
        ),
        "partial_failed": (
            ("plan_created", "preflight_pass", "preflight_fail", "step_ok", "all_steps_ok", "step_fail", "verify_ok", "verify_fail", "rollback_fail", "process_killed"),
            "only rollback_ok via minihost rollback or operator-acknowledged reset",
        ),
    }
    for st, (evts, reason) in imp_spec.items():
        for ev in evts:
            impossible[(st, ev)] = reason

    return MachineDef("sm-apply", "idle", states, events, transitions, impossible)


def _build_lock_machine() -> MachineDef:
    states = ("free", "held")
    events = ("acquire", "release", "owner_dies")
    transitions = (
        Transition("L1", "free", "acquire", "always", _always, "flock_ex_nb_and_write_info", "held"),
        Transition("L2", "held", "acquire", "apply_lock_guard", lambda _c, f: "apply_lock_guard" not in f, "refused_apply_lock_held", "held"),
        Transition("L2_fault", "held", "acquire", "apply_lock_guard_fault", lambda _c, f: "apply_lock_guard" in f, "fault_concurrent_lock_bypass", "held"),
        Transition("L3", "held", "release", "always", _always, "close_fd_keep_file", "free"),
        Transition("L4", "held", "owner_dies", "always", _always, "kernel_releases_flock", "free"),
    )
    impossible = {
        ("free", "release"): "no process holds apply.lock",
        ("free", "owner_dies"): "no process holds apply.lock",
    }
    return MachineDef("sm-lock", "free", states, events, transitions, impossible)


def _build_device_machine() -> MachineDef:
    states = (
        "planned",
        "joining",
        "joined",
        "draining",
        "removed",
    )
    events = (
        "join_start",
        "human_gate_hit",
        "join_ok",
        "join_fail",
        "drain_start",
        "drain_ready",
        "revoke_ok",
        "revoke_fail",
        "rollback_ok",
        "replan",
    )

    transitions = (
        Transition("D1a", "planned", "join_start", "device_isolation_guard", lambda c, f: c.device_isolation_violation and "device_isolation_guard" not in f, "refused_device_isolation", "planned"),
        Transition("D1a_fault", "planned", "join_start", "device_isolation_guard_fault", lambda c, f: c.device_isolation_violation and "device_isolation_guard" in f, "fault_joined_isolation_violation", "joining"),
        Transition("D1b", "planned", "join_start", "apply_lock_or_unfinished_tx", lambda c, _f: c.minihost_lock_held or c.unfinished_tx, "refused_apply_lock_or_unfinished_tx", "planned"),
        Transition("D1c", "planned", "join_start", "missing_op_ref", lambda c, _f: not c.device_auth_op_ref, "refused_raw_secret_or_missing_op_ref", "planned"),
        Transition("D1d", "planned", "join_start", "else", _always, "begin_device_join", "joining"),
        Transition("D2", "joining", "human_gate_hit", "always", _always, "pause_device_human_gate", "joining"),
        Transition("D3a", "joining", "join_ok", "join_probes_ok", lambda c, _f: c.device_tailscale_ready and c.device_ssh_ready and (not c.device_runnerpool_required or c.device_runnerpool_ready), "mark_device_joined", "joined"),
        Transition("D3r", "joining", "join_ok", "else", _always, "refused_device_join_unverified", "joining"),
        Transition("D4", "joining", "join_fail", "always", _always, "rollback_partial_join", "planned"),
        Transition("D6a", "joined", "drain_start", "primary_host", lambda c, _f: c.device_is_primary_host, "refused_remove_primary_host", "joined"),
        Transition("D6b", "joined", "drain_start", "apply_lock_or_unfinished_tx", lambda c, _f: c.minihost_lock_held or c.unfinished_tx, "refused_apply_lock_or_unfinished_tx", "joined"),
        Transition("D6c", "joined", "drain_start", "else", _always, "begin_device_drain", "draining"),
        Transition("D7", "draining", "human_gate_hit", "always", _always, "pause_revoke_human_gate", "draining"),
        Transition("D8a", "draining", "drain_ready", "device_busy", lambda c, _f: c.device_busy, "refused_device_busy", "draining"),
        Transition("D8b", "draining", "drain_ready", "else", _always, "mark_device_drained", "draining"),
        Transition("D9a", "draining", "revoke_ok", "drained_and_revoked", lambda c, _f: not c.device_busy and c.device_tailscale_revoked and c.device_ssh_revoked, "archive_device_removed", "removed"),
        Transition("D9a_fault", "draining", "revoke_ok", "device_revoke_guard_fault", lambda c, f: (c.device_busy or not c.device_tailscale_revoked or not c.device_ssh_revoked) and "device_revoke_guard" in f, "fault_removed_without_drain_or_revoke", "removed"),
        Transition("D9r", "draining", "revoke_ok", "else", _always, "refused_device_revoke_incomplete", "draining"),
        Transition("D10", "draining", "revoke_fail", "always", _always, "trigger_drain_rollback", "draining"),
        Transition("D11", "draining", "rollback_ok", "always", _always, "uncordon_and_restore_joined", "joined"),
        Transition("D12", "removed", "replan", "always", _always, "replan_archived_device", "planned"),
    )

    impossible: dict[tuple[str, str], str] = {}
    imp_spec = {
        "planned": (
            ("human_gate_hit", "join_ok", "join_fail", "drain_start", "drain_ready", "revoke_ok", "revoke_fail", "rollback_ok", "replan"),
            "device has not started joining",
        ),
        "joining": (
            ("join_start", "drain_start", "drain_ready", "revoke_ok", "revoke_fail", "rollback_ok", "replan"),
            "join transaction already owns the device",
        ),
        "joined": (
            ("join_start", "human_gate_hit", "join_ok", "join_fail", "drain_ready", "revoke_ok", "revoke_fail", "rollback_ok", "replan"),
            "already joined; must drain before revoking or replanning",
        ),
        "draining": (
            ("join_start", "join_ok", "join_fail", "drain_start", "replan"),
            "drain and revocation must finish or roll back first",
        ),
        "removed": (
            ("join_start", "human_gate_hit", "join_ok", "join_fail", "drain_start", "drain_ready", "revoke_ok", "revoke_fail", "rollback_ok"),
            "removed device must be replanned first",
        ),
    }
    for st, (evts, reason) in imp_spec.items():
        for ev in evts:
            impossible[(st, ev)] = reason

    return MachineDef("sm-device", "planned", states, events, transitions, impossible)


def _build_node_machine() -> MachineDef:
    """What Mini Host knows about one node of the fleet. Design only: no Go or Swift code yet.

    Every `minihost fleet status` is a new process. It starts in `unread` and resumes the state saved in the node file.
    """
    states = ("unread", "up", "away", "old", "refused", "isolated")
    events = (
        "mark_isolated",
        "resume",
        "read_start",
        "read_ok",
        "no_answer",
        "denied",
        "watch_ok",
        "watch_fail",
        "watch_denied",
        "action_request",
    )

    def awake(c: SimContext, f: set[str]) -> bool:
        new_contact = c.node_hub_new_contact or "node_contact_guard" in f
        return c.node_hub_answered and c.node_hub_connected and new_contact

    def asleep(c: SimContext, f: set[str]) -> bool:
        return c.node_may_sleep and c.node_hub_answered and not awake(c, f)

    def asleep_guarded(c: SimContext, f: set[str]) -> bool:
        return asleep(c, f) and "node_sleep_guard" not in f

    def asleep_fault(c: SimContext, f: set[str]) -> bool:
        return asleep(c, f) and "node_sleep_guard" in f

    def hub_silent(c: SimContext, f: set[str]) -> bool:
        return c.node_may_sleep and not c.node_hub_answered and "node_hub_silence_guard" not in f

    def hub_silent_fault(c: SimContext, f: set[str]) -> bool:
        return c.node_may_sleep and not c.node_hub_answered and "node_hub_silence_guard" in f

    def view_only(c: SimContext, f: set[str]) -> bool:
        return not c.node_may_act and "node_rights_guard" not in f

    def view_only_fault(c: SimContext, f: set[str]) -> bool:
        return not c.node_may_act and "node_rights_guard" in f

    def saved(state: str) -> GuardFn:
        return lambda c, f: c.node_saved_state == state and "node_resume_guard" not in f

    def no_answer(prefix: str, src: str) -> tuple[Transition, ...]:
        kept = "away" if src == "away" else "old"
        return (
            Transition(f"{prefix}a", src, "no_answer", "node_sleep_guard", asleep_guarded, "keep_rows_no_alert", "away"),
            Transition(f"{prefix}a_fault", src, "no_answer", "node_sleep_guard_fault", asleep_fault, "fault_sleep_shown_as_trouble", "old"),
            Transition(f"{prefix}b", src, "no_answer", "node_hub_silence_guard", hub_silent, "keep_rows_claim_nothing_new", kept),
            Transition(f"{prefix}b_fault", src, "no_answer", "node_hub_silence_guard_fault", hub_silent_fault, "fault_asleep_without_proof", "away"),
            Transition(f"{prefix}c", src, "no_answer", "else", _always, "keep_rows_show_time", "old"),
        )

    def action(prefix: str, src: str) -> tuple[Transition, ...]:
        return (
            Transition(f"{prefix}a", src, "action_request", "node_rights_guard", view_only, "refused_view_only", src),
            Transition(f"{prefix}a_fault", src, "action_request", "node_rights_guard_fault", view_only_fault, "fault_action_on_view_only_node", src),
            Transition(f"{prefix}b", src, "action_request", "else", _always, "go_on_as_today", src),
        )

    transitions = (
        Transition("N1", "unread", "mark_isolated", "always", _always, "never_read_directly", "isolated"),
        Transition("N2a", "unread", "resume", "saved_up", saved("up"), "load_state_reason_rows", "up"),
        Transition("N2b", "unread", "resume", "saved_away", saved("away"), "load_state_reason_rows", "away"),
        Transition("N2c", "unread", "resume", "saved_old", saved("old"), "load_state_reason_rows", "old"),
        Transition("N2d", "unread", "resume", "saved_refused", saved("refused"), "load_state_reason_rows", "refused"),
        Transition("N2e", "unread", "resume", "else", _always, "start_without_rows", "unread"),
        Transition("N3", "unread", "read_start", "always", _always, "read_with_own_time_limit", "unread"),
        Transition("N4", "unread", "read_ok", "always", _always, "keep_rows_and_time", "up"),
        *no_answer("N5", "unread"),
        Transition("N6", "unread", "denied", "always", _always, "keep_rows_say_who_refused", "refused"),
        *action("N7", "unread"),
        Transition("N8", "up", "read_start", "always", _always, "read_with_own_time_limit", "up"),
        Transition("N9", "up", "read_ok", "always", _always, "keep_rows_and_time", "up"),
        *no_answer("N10", "up"),
        Transition("N11", "up", "denied", "always", _always, "keep_rows_say_who_refused", "refused"),
        *action("N12", "up"),
        Transition("N13", "away", "read_start", "always", _always, "read_with_own_time_limit", "away"),
        Transition("N14", "away", "read_ok", "always", _always, "keep_rows_and_time", "up"),
        *no_answer("N15", "away"),
        Transition("N16", "away", "denied", "always", _always, "keep_rows_say_who_refused", "refused"),
        Transition("N17", "away", "action_request", "always", _always, "refused_node_not_up", "away"),
        Transition("N18", "old", "read_start", "always", _always, "read_with_own_time_limit", "old"),
        Transition("N19", "old", "read_ok", "always", _always, "keep_rows_and_time", "up"),
        *no_answer("N20", "old"),
        Transition("N21", "old", "denied", "always", _always, "keep_rows_say_who_refused", "refused"),
        *action("N22", "old"),
        Transition("N23", "refused", "read_start", "always", _always, "read_with_own_time_limit", "refused"),
        Transition("N24", "refused", "read_ok", "always", _always, "keep_rows_and_time", "up"),
        Transition("N25", "refused", "no_answer", "always", _always, "keep_refusal_until_a_good_read", "refused"),
        Transition("N26", "refused", "denied", "always", _always, "keep_rows_say_who_refused", "refused"),
        Transition("N27", "refused", "action_request", "always", _always, "refused_node_not_up", "refused"),
        Transition("N28a", "isolated", "read_start", "node_isolation_guard", lambda _c, f: "node_isolation_guard" not in f, "refused_isolated_node", "isolated"),
        Transition("N28a_fault", "isolated", "read_start", "node_isolation_guard_fault", _always, "fault_isolated_node_read_directly", "isolated"),
        Transition("N29a", "isolated", "watch_ok", "node_watch_recent", lambda c, _f: c.node_watch_recent, "show_up", "isolated"),
        Transition("N29b", "isolated", "watch_ok", "else", _always, "show_down", "isolated"),
        Transition("N30", "isolated", "watch_fail", "always", _always, "keep_last_word_and_time", "isolated"),
        Transition("N31a", "isolated", "watch_denied", "node_watch_denied_guard", lambda _c, f: "node_watch_denied_guard" not in f, "keep_last_word_and_ask_person", "isolated"),
        Transition("N31a_fault", "isolated", "watch_denied", "node_watch_denied_guard_fault", _always, "fault_refused_key_kept_quiet", "isolated"),
        Transition("N32", "isolated", "action_request", "always", _always, "refused_isolated_node", "isolated"),
    )

    impossible: dict[tuple[str, str], str] = {}
    for st in ("unread", "up", "away", "old", "refused"):
        for ev in ("watch_ok", "watch_fail", "watch_denied"):
            impossible[(st, ev)] = "Watchkeeper is asked about isolated nodes only"
    for st in ("up", "away", "old", "refused"):
        impossible[(st, "mark_isolated")] = "an isolation rule is read before anything else"
        impossible[(st, "resume")] = "a run resumes once, before its read"
    for ev in ("resume", "read_ok", "no_answer", "denied", "mark_isolated"):
        impossible[("isolated", ev)] = "no read of an isolated node ever starts"
    return MachineDef("sm-node", "unread", states, events, transitions, impossible)


def _build_handoff_machine() -> MachineDef:
    """One failed job and what became of its packet. IssueMachine.swift has the same table.

    The app keeps one entry per job in a file. Every read of the jobs compares the newest run with the run the entry knows.
    """
    states = ("none", "asking", "sending", "not_sent", "not_sure", "with_agent", "no_news", "failed_again", "fixed")
    events = (
        "resume",
        "request",
        "cancel",
        "confirm",
        "write_fail",
        "send_fail",
        "send_ok",
        "send_timeout",
        "packet_taken",
        "run_ok",
        "run_failed",
        "ok_without_run",
        "time_up",
        "job_gone",
        "dismiss",
    )

    def on(guard: str, test: Callable[[SimContext], bool]) -> GuardFn:
        return lambda c, f: test(c) and guard not in f

    def off(guard: str, test: Callable[[SimContext], bool]) -> GuardFn:
        return lambda c, f: test(c) and guard in f

    def saved(state: str) -> GuardFn:
        return on("handoff_resume_guard", lambda c: c.handoff_saved_state == state)

    def back(tid: str, src: str, action: str) -> tuple[Transition, ...]:
        """Cancel of a second try goes back to where it came from."""
        return (
            Transition(f"{tid}a", src, "cancel", "back_to_failed_again", on("handoff_back_guard", lambda c: c.handoff_back_to == "failed_again"), action, "failed_again"),
            Transition(f"{tid}b", src, "cancel", "back_to_no_news", on("handoff_back_guard", lambda c: c.handoff_back_to == "no_news"), action, "no_news"),
            Transition(f"{tid}a_fault", src, "cancel", "handoff_back_guard_fault", off("handoff_back_guard", lambda c: bool(c.handoff_back_to)), "fault_forgot_a_sent_job", "none"),
        )

    def cancel(tid: str, src: str, action: str, first_action: str) -> tuple[Transition, ...]:
        """Cancel of a first try leaves nothing, but only while the job itself still says that it failed."""
        return (
            *back(tid, src, action),
            Transition(f"{tid}c", src, "cancel", "handoff_forgotten_guard", on("handoff_forgotten_guard", lambda c: not c.handoff_looks_failed), "refused_offer_dismiss", src),
            Transition(tid, src, "cancel", "else", _always, first_action, "none"),
        )

    def dismiss(tid: str, src: str, action: str) -> tuple[Transition, ...]:
        """Noa has seen the failure and lets it go. Only when nothing else shows it any more."""
        return (
            Transition(f"{tid}a", src, "dismiss", "handoff_dismiss_guard", on("handoff_dismiss_guard", lambda c: c.handoff_looks_failed), "refused_job_still_fails", src),
            Transition(f"{tid}b", src, "dismiss", "else", _always, action, "none"),
        )

    def view_only(tid: str, src: str) -> tuple[Transition, ...]:
        return (
            Transition(tid, src, "request", "handoff_rights_guard", on("handoff_rights_guard", lambda c: not c.handoff_may_send), "refused_view_only", src),
            Transition(f"{tid}_fault", src, "request", "handoff_rights_guard_fault", off("handoff_rights_guard", lambda c: not c.handoff_may_send), "fault_packet_for_view_only_node", "asking"),
        )

    def failed(tid: str, src: str) -> tuple[Transition, ...]:
        """An agent that has just begun needs time, so with_agent only notes a failure of the first 15 minutes after Send."""
        return (
            Transition(f"{tid}a", src, "run_failed", "handoff_old_run_guard", on("handoff_old_run_guard", lambda c: not c.handoff_run_is_new), "old_run_proves_nothing", src),
            Transition(f"{tid}a_fault", src, "run_failed", "handoff_old_run_guard_fault", off("handoff_old_run_guard", lambda c: not c.handoff_run_is_new), "fault_old_run_counted", "failed_again"),
            *([Transition(f"{tid}c", src, "run_failed", "handoff_early_failure_guard", on("handoff_early_failure_guard", lambda c: c.handoff_run_is_early), "note_the_early_failure", src)] if src == "with_agent" else []),
            Transition(f"{tid}b", src, "run_failed", "else", _always, "say_failed_again", "failed_again"),
        )

    def unproven(tid: str, src: str) -> tuple[Transition, ...]:
        return (
            Transition(tid, src, "ok_without_run", "handoff_run_proof_guard", on("handoff_run_proof_guard", lambda _c: True), "keep_entry_no_run_seen", src),
            Transition(f"{tid}_fault", src, "ok_without_run", "handoff_run_proof_guard_fault", off("handoff_run_proof_guard", lambda _c: True), "fault_fixed_without_a_run", "fixed"),
        )

    def clock(tid: str, src: str, dst: str) -> tuple[Transition, ...]:
        return (
            Transition(f"{tid}a", src, "time_up", "handoff_clock_guard", on("handoff_clock_guard", lambda c: not c.handoff_clock_ok), "start_the_time_again", src),
            Transition(f"{tid}a_fault", src, "time_up", "handoff_clock_guard_fault", off("handoff_clock_guard", lambda c: not c.handoff_clock_ok), "fault_moved_clock_believed", dst),
        )

    def answer(tid: str, event: str, action: str, dst: str) -> tuple[Transition, ...]:
        """An answer that is no yes. The packet can still be with bot watch: any other send makes it read the whole folder."""
        return (
            Transition(f"{tid}a", "sending", event, "handoff_taken_guard", on("handoff_taken_guard", lambda c: c.handoff_taken), "say_agent_has_it", "with_agent"),
            Transition(tid, "sending", event, "else", _always, action, dst),
        )

    def taken(tid: str, src: str) -> tuple[Transition, ...]:
        return (
            Transition(f"{tid}a", src, "packet_taken", "handoff_first_taken_guard", on("handoff_first_taken_guard", lambda c: c.handoff_first_taken), "note_first_packet_taken", src),
            Transition(f"{tid}b", src, "packet_taken", "else", _always, "say_agent_has_it", "with_agent"),
        )

    def four_hours(tid: str, src: str) -> tuple[Transition, ...]:
        return (
            *clock(tid, src, "no_news"),
            Transition(f"{tid}b", src, "time_up", "handoff_fresh_guard", on("handoff_fresh_guard", lambda c: not c.handoff_read_fresh), "wait_for_a_new_read", src),
            Transition(f"{tid}b_fault", src, "time_up", "handoff_fresh_guard_fault", off("handoff_fresh_guard", lambda c: not c.handoff_read_fresh), "fault_no_news_from_old_numbers", "no_news"),
            *([Transition(f"{tid}d", src, "time_up", "back_to_failed_again", on("handoff_back_guard", lambda c: c.handoff_back_to == "failed_again"), "count_as_open_again", "failed_again")] if src == "not_sure" else []),
            *([Transition(f"{tid}d", src, "time_up", "handoff_noted_failure_guard", on("handoff_noted_failure_guard", lambda c: c.handoff_failure_noted), "say_failed_again", "failed_again")] if src == "with_agent" else []),
            Transition(f"{tid}c", src, "time_up", "else", _always, "count_as_open_again", "no_news"),
        )

    def gone(tid: str, src: str, action: str) -> tuple[Transition, ...]:
        return (
            Transition(f"{tid}a", src, "job_gone", "handoff_gone_guard", on("handoff_gone_guard", lambda c: not c.handoff_read_whole), "keep_entry_read_not_whole", src),
            Transition(f"{tid}a_fault", src, "job_gone", "handoff_gone_guard_fault", off("handoff_gone_guard", lambda c: not c.handoff_read_whole), "fault_dropped_on_half_a_read", "none"),
            Transition(f"{tid}b", src, "job_gone", "else", _always, action, "none"),
        )

    transitions = (
        Transition("W13a", "none", "resume", "saved_with_agent", saved("with_agent"), "load_entry", "with_agent"),
        Transition("W13b", "none", "resume", "saved_no_news", saved("no_news"), "load_entry", "no_news"),
        Transition("W13c", "none", "resume", "saved_failed_again", saved("failed_again"), "load_entry", "failed_again"),
        Transition("W13d", "none", "resume", "saved_fixed", saved("fixed"), "load_entry", "fixed"),
        Transition("W13e", "none", "resume", "saved_not_sent", saved("not_sent"), "load_entry", "not_sent"),
        Transition("W13j", "none", "resume", "handoff_taken_guard", on("handoff_taken_guard", lambda c: c.handoff_taken and c.handoff_saved_state in ("sending", "not_sure")), "say_agent_has_it", "with_agent"),
        Transition("W13k", "none", "resume", "saved_sending_packet_gone", lambda c, f: saved("sending")(c, f) and c.handoff_packet_gone, "say_not_sent", "not_sent"),
        Transition("W13f", "none", "resume", "saved_not_sure", saved("not_sure"), "load_entry", "not_sure"),
        Transition("W13g", "none", "resume", "handoff_half_sent_guard", lambda c, f: saved("sending")(c, f) and "handoff_half_sent_guard" not in f, "say_not_sure_it_was_sent", "not_sure"),
        Transition("W13g_fault", "none", "resume", "handoff_half_sent_guard_fault", lambda c, f: saved("sending")(c, f) and "handoff_half_sent_guard" in f, "fault_half_sent_can_start_twice", "not_sent"),
        Transition("W13i", "none", "resume", "handoff_rebuild_guard", on("handoff_rebuild_guard", lambda c: not c.handoff_saved_state and c.handoff_packet_found), "make_entry_from_packet", "no_news"),
        Transition("W13h", "none", "resume", "else", _always, "start_without_entry", "none"),
        *view_only("W14", "none"),
        Transition("W1", "none", "request", "else", _always, "build_packet", "asking"),
        *cancel("W2", "asking", "drop_second_packet", "forget_packet"),
        Transition("W3", "asking", "confirm", "always", _always, "save_entry_write_file_start_automation", "sending"),
        Transition("W15a", "asking", "run_ok", "second_try", lambda c, _f: bool(c.handoff_back_to), "say_fixed", "fixed"),
        Transition("W15b", "asking", "run_ok", "else", _always, "close_card_job_works", "none"),
        Transition("W16", "asking", "run_failed", "always", _always, "build_packet_from_new_run", "asking"),
        Transition("W17", "asking", "ok_without_run", "always", _always, "keep_entry_no_run_seen", "asking"),
        Transition("W18", "asking", "packet_taken", "always", _always, "note_first_packet_taken", "asking"),
        *gone("W19", "asking", "close_card_say_job_gone"),
        *dismiss("W61", "asking", "drop_entry_person_saw_it"),
        *answer("W4", "write_fail", "keep_packet_no_file", "not_sent"),
        *answer("W5", "send_fail", "keep_packet_and_file", "not_sent"),
        Transition("W6", "sending", "send_ok", "always", _always, "start_the_four_hours", "with_agent"),
        *answer("W10", "send_timeout", "keep_packet_and_file", "not_sure"),
        Transition("W20", "sending", "packet_taken", "always", _always, "wait_for_the_answer", "sending"),
        Transition("W21", "sending", "run_ok", "always", _always, "wait_for_the_answer", "sending"),
        Transition("W22", "sending", "run_failed", "always", _always, "wait_for_the_answer", "sending"),
        Transition("W23", "sending", "ok_without_run", "always", _always, "wait_for_the_answer", "sending"),
        Transition("W24", "sending", "job_gone", "always", _always, "wait_for_the_answer", "sending"),
        Transition("W7", "not_sent", "confirm", "always", _always, "start_automation_with_same_file", "sending"),
        *cancel("W8", "not_sent", "release_file_of_second_packet", "release_file_forget_packet"),
        *taken("W25", "not_sent"),
        Transition("W26a", "not_sent", "run_ok", "second_try", lambda c, _f: bool(c.handoff_back_to), "release_file_say_fixed", "fixed"),
        Transition("W26b", "not_sent", "run_ok", "else", _always, "release_file_job_works", "none"),
        Transition("W27", "not_sent", "run_failed", "always", _always, "write_file_again_from_new_run", "not_sent"),
        Transition("W28", "not_sent", "ok_without_run", "always", _always, "keep_entry_no_run_seen", "not_sent"),
        *gone("W29", "not_sent", "release_file_say_job_gone"),
        *dismiss("W62", "not_sent", "release_file_person_saw_it"),
        *back("W11", "not_sure", "keep_entry_and_file"),
        Transition("W11", "not_sure", "cancel", "handoff_close_guard", on("handoff_close_guard", lambda _c: True), "keep_entry_and_file", "no_news"),
        Transition("W11_fault", "not_sure", "cancel", "handoff_close_guard_fault", off("handoff_close_guard", lambda _c: True), "fault_closed_and_forgotten", "none"),
        Transition("W12", "not_sure", "confirm", "handoff_twice_guard", on("handoff_twice_guard", lambda _c: True), "refused_may_be_sent_already", "not_sure"),
        Transition("W12_fault", "not_sure", "confirm", "handoff_twice_guard_fault", off("handoff_twice_guard", lambda _c: True), "fault_started_twice", "sending"),
        *taken("W30", "not_sure"),
        Transition("W31", "not_sure", "run_ok", "always", _always, "say_fixed", "fixed"),
        *failed("W32", "not_sure"),
        *unproven("W33", "not_sure"),
        *four_hours("W34", "not_sure"),
        *gone("W35", "not_sure", "drop_entry_say_job_gone"),
        *dismiss("W63", "not_sure", "drop_entry_person_saw_it"),
        Transition("W36", "with_agent", "request", "always", _always, "refused_agent_has_it", "with_agent"),
        Transition("W37", "with_agent", "packet_taken", "always", _always, "say_agent_has_it", "with_agent"),
        Transition("W38", "with_agent", "run_ok", "always", _always, "say_fixed", "fixed"),
        *failed("W39", "with_agent"),
        *unproven("W40", "with_agent"),
        *four_hours("W41", "with_agent"),
        *gone("W42", "with_agent", "drop_entry_say_job_gone"),
        *view_only("W43r", "no_news"),
        Transition("W43", "no_news", "request", "always", _always, "build_packet_naming_the_first", "asking"),
        Transition("W44", "no_news", "packet_taken", "always", _always, "say_agent_took_it_late", "no_news"),
        Transition("W45", "no_news", "run_ok", "always", _always, "say_fixed", "fixed"),
        *failed("W46", "no_news"),
        *unproven("W47", "no_news"),
        *gone("W48", "no_news", "drop_entry_say_job_gone"),
        *dismiss("W64", "no_news", "drop_entry_person_saw_it"),
        *view_only("W49r", "failed_again"),
        Transition("W49", "failed_again", "request", "always", _always, "build_packet_naming_the_first", "asking"),
        Transition("W50", "failed_again", "packet_taken", "always", _always, "say_agent_took_it_late", "failed_again"),
        Transition("W51", "failed_again", "run_ok", "always", _always, "say_fixed", "fixed"),
        Transition("W52", "failed_again", "run_failed", "always", _always, "show_the_newest_failure", "failed_again"),
        *unproven("W53", "failed_again"),
        *gone("W54", "failed_again", "drop_entry_say_job_gone"),
        *dismiss("W65", "failed_again", "drop_entry_person_saw_it"),
        Transition("W55", "fixed", "packet_taken", "always", _always, "say_agent_took_it_late", "fixed"),
        Transition("W56", "fixed", "run_ok", "always", _always, "keep_the_first_good_run", "fixed"),
        Transition("W57", "fixed", "run_failed", "always", _always, "say_failed_again", "failed_again"),
        Transition("W58", "fixed", "ok_without_run", "always", _always, "keep_entry_no_run_seen", "fixed"),
        *clock("W59", "fixed", "none"),
        Transition("W59b", "fixed", "time_up", "else", _always, "drop_entry", "none"),
        *gone("W60", "fixed", "drop_entry_say_job_gone"),
    )

    handled = {(tr.src, tr.event) for tr in transitions}
    reasons = {
        "none": "nothing was sent, so there is no entry to change",
        "asking": "the card is open and nothing has started yet",
        "sending": "the answer of the automation comes first, both buttons are off",
        "not_sent": "the automation did not start, only Try again or Cancel",
        "not_sure": "the answer never came, and nothing starts it again",
        "with_agent": "the packet was sent already",
        "no_news": "the packet was sent already, and its four hours are over",
        "failed_again": "the packet was sent already, and it stays open until a run works",
        "fixed": "the job works, there is nothing to send",
    }
    impossible = {(st, ev): reasons[st] for st in states for ev in events if (st, ev) not in handled}
    return MachineDef("sm-handoff", "none", states, events, transitions, impossible)


# What issues.json holds of one entry. doc_check.py compares it with the example in STATE-MACHINES.md.
HANDOFF_ENTRY_FIELDS = ("job", "state", "state_at", "back_to", "failed_at", "exit", "sent_at", "first_packet", "packet", "first_sent_at", "try", "older_packets", "first_taken", "taken", "unsure", "closed_in_send", "unclear_run", "failed_after_send", "left_send", "mark")


def _build_setup_machine() -> MachineDef:
    """The first start on the Mac of any person, and the way out again. Design only: no Go or Swift code yet.

    One button, then the pages with real data. Nothing is written before `watching`. Names and groups come later, in the list itself.
    """
    states = ("welcome", "sample", "scanning", "watching", "trying", "managing", "leaving", "left")
    events = (
        "resume",
        "look",
        "show_sample",
        "leave_sample",
        "bring_profile",
        "scan_slow",
        "scan_ok",
        "scan_fail",
        "show_groups",
        "take_groups",
        "leave_groups",
        "leave_machine_row",
        "rename",
        "stop",
        "save_profile_file",
        "allow_changes",
        "only_look",
        "leave",
        "leave_ok",
        "leave_fail",
        "leave_there",
        "login_on",
        "login_off",
    )

    def on(guard: str, test: Callable[[SimContext], bool]) -> GuardFn:
        return lambda c, f: test(c) and guard not in f

    def off(guard: str, test: Callable[[SimContext], bool]) -> GuardFn:
        return lambda c, f: test(c) and guard in f

    def saved(state: str) -> GuardFn:
        return on("setup_resume_guard", lambda c: (c.setup_profile_ok or state == "leaving") and c.setup_saved_state == state and (state not in ("watching", "managing") or c.setup_profile_saved))

    def may_manage(ctx: SimContext, faults: set[str]) -> bool:
        """The yes stands in the profile, and no company manages this Mac."""
        return ctx.setup_profile_saved and ctx.setup_may_change and (not ctx.setup_company_mac or "setup_company_guard" in faults)

    def back(tid: str, src: str, event: str, action: str, always_saved: bool = False) -> tuple[Transition, ...]:
        """Back to the state that was there before: rights and names stay as they were. Nobody comes back to managing without a yes, or on the Mac of a company."""
        return (
            Transition(f"{tid}a_fault", src, event, "setup_back_guard_fault", off("setup_back_guard", lambda c: may_manage(c, set())), "fault_rights_lost_on_the_way_back", "watching"),
            Transition(f"{tid}a", src, event, "setup_may_change and !setup_company_mac", may_manage, action, "managing"),
            Transition(f"{tid}b", src, event, "else" if always_saved else "setup_profile_saved", lambda c, _f: always_saved or c.setup_profile_saved, action, "watching"),
        )

    def first_save(tid: str, src: str, event: str, action: str) -> tuple[Transition, ...]:
        """The first save starts the watching. It never starts the managing: that is a yes of its own."""
        return (
            Transition(f"{tid}_fault", src, event, "setup_yes_guard_fault", off("setup_yes_guard", lambda _c: True), "fault_managing_without_a_yes", "managing"),
            Transition(f"{tid}_login_fault", src, event, "setup_login_guard_fault", off("setup_login_guard", lambda _c: True), "fault_put_the_entry_at_login", "watching"),
            Transition(tid, src, event, "else", _always, action, "watching"),
        )

    def open_change(tid: str, src: str, event: str, dst: str) -> tuple[Transition, ...]:
        return (
            Transition(f"{tid}a", src, event, "setup_change_open", on("setup_open_change_guard", lambda c: c.setup_change_open), "refused_finish_the_change_first", src),
            Transition(f"{tid}a_fault", src, event, "setup_change_open_fault", off("setup_open_change_guard", lambda c: c.setup_change_open), "fault_open_change_left_behind", dst),
        )

    transitions = (
        *(Transition(f"S1{letter}", "welcome", "resume", f"saved_{state}", saved(state), action, state) for letter, state, action in (
            ("c", "watching", "load_profile"), ("e", "leaving", "show_what_is_left"))),
        Transition("S1d_fault", "welcome", "resume", "setup_resume_rights_guard_fault", lambda c, f: saved("managing")(c, f) and "setup_resume_rights_guard" in f, "fault_managing_from_the_saved_state_alone", "managing"),
        Transition("S1d", "welcome", "resume", "saved_managing and setup_may_change and !setup_company_mac", lambda c, f: saved("managing")(c, f) and may_manage(c, f), "load_profile_and_rights", "managing"),
        Transition("S1h", "welcome", "resume", "saved_managing and setup_company_mac", lambda c, f: saved("managing")(c, f) and c.setup_company_mac, "load_profile_and_say_the_company_manages_this_mac", "watching"),
        Transition("S1i", "welcome", "resume", "saved_managing", saved("managing"), "load_profile_and_say_the_yes_is_gone", "watching"),
        Transition("S1f", "welcome", "resume", "!setup_profile_ok", lambda c, _f: not c.setup_profile_ok, "keep_damaged_file_and_say_so", "welcome"),
        Transition("S1g", "welcome", "resume", "else", _always, "show_the_first_screen", "welcome"),
        Transition("S2", "welcome", "look", "always", _always, "read_and_write_nothing", "scanning"),
        Transition("S37", "welcome", "show_sample", "always", _always, "show_made_up_data_and_save_nothing", "sample"),
        Transition("S38_fault", "sample", "leave_sample", "setup_sample_guard_fault", off("setup_sample_guard", lambda _c: True), "fault_sample_kept_as_real_data", "watching"),
        Transition("S38", "sample", "leave_sample", "else", _always, "forget_the_sample", "welcome"),
        Transition("S3a", "welcome", "bring_profile", "setup_profile_ok", lambda c, _f: c.setup_profile_ok, "show_what_the_file_holds", "welcome"),
        Transition("S3b", "welcome", "bring_profile", "else", _always, "refused_file_not_readable", "welcome"),
        Transition("S4a", "scanning", "scan_slow", "setup_found_some", on("setup_found_guard", lambda c: c.setup_found_some), "save_profile_and_say_which_part_is_late", "watching"),
        Transition("S4a_fault", "scanning", "scan_slow", "setup_found_guard_fault", off("setup_found_guard", lambda c: c.setup_found_some), "fault_found_things_thrown_away", "welcome"),
        Transition("S4b", "scanning", "scan_slow", "else", _always, "say_what_it_waits_for", "scanning"),
        *first_save("S5", "scanning", "scan_ok", "save_profile_and_show_every_part"),
        Transition("S6", "scanning", "scan_fail", "always", _always, "say_why_nothing_was_read", "welcome"),
        *(t for n, yes, state in ((27, 46, "watching"), (28, 47, "managing")) for t in (
            Transition(f"S{yes}_fault", state, "bring_profile", "setup_send_guard_fault", off("setup_send_guard", lambda c: c.setup_profile_ok), "fault_use_the_names_and_where_problems_go", state),
            Transition(f"S{yes}", state, "bring_profile", "setup_profile_ok and setup_send_yes", lambda c, _f: c.setup_profile_ok and c.setup_send_yes, "use_the_names_and_where_problems_go", state),
            Transition(f"S{n}a", state, "bring_profile", "setup_profile_ok", lambda c, _f: c.setup_profile_ok, "use_the_names_and_keep_sending_off", state),
            Transition(f"S{n}b", state, "bring_profile", "else", _always, "refused_file_not_readable", state))),
        Transition("S29", "watching", "rename", "always", _always, "save_the_name_and_keep_the_label", "watching"),
        Transition("S30", "managing", "rename", "always", _always, "save_the_name_and_keep_the_label", "managing"),
        Transition("S31", "watching", "show_groups", "always", _always, "show_the_proposed_groups_and_save_nothing", "trying"),
        Transition("S32", "managing", "show_groups", "always", _always, "show_the_proposed_groups_and_save_nothing", "trying"),
        *back("S33", "trying", "take_groups", "save_the_groups", always_saved=True),
        *back("S34", "trying", "stop", "show_the_list_of_before", always_saved=True),
        Transition("S35", "watching", "leave_groups", "always", _always, "save_that_the_line_is_not_wanted", "watching"),
        Transition("S36", "managing", "leave_groups", "always", _always, "save_that_the_line_is_not_wanted", "managing"),
        Transition("S39", "watching", "leave_machine_row", "always", _always, "save_that_the_row_is_not_wanted", "watching"),
        Transition("S40", "managing", "leave_machine_row", "always", _always, "save_that_the_row_is_not_wanted", "managing"),
        *(Transition(f"S{n}", state, event, "always", _always, action, state) for n, state, event, action in (
            (41, "watching", "login_on", "put_the_entry_at_login"), (42, "managing", "login_on", "put_the_entry_at_login"),
            (43, "watching", "login_off", "take_the_entry_at_login_away"), (44, "managing", "login_off", "take_the_entry_at_login_away"))),
        Transition("S16", "watching", "save_profile_file", "always", _always, "write_one_file_without_secrets", "watching"),
        Transition("S17a", "watching", "allow_changes", "setup_company_mac", on("setup_company_guard", lambda c: c.setup_company_mac), "refused_the_company_manages_this_mac", "watching"),
        Transition("S17a_fault", "watching", "allow_changes", "setup_company_guard_fault", off("setup_company_guard", lambda c: c.setup_company_mac), "fault_managing_a_company_mac", "managing"),
        Transition("S17b", "watching", "allow_changes", "else", _always, "save_what_it_may_change", "managing"),
        Transition("S18", "watching", "leave", "always", _always, "list_what_was_put_here", "leaving"),
        Transition("S20", "managing", "save_profile_file", "always", _always, "write_one_file_without_secrets", "managing"),
        Transition("S21a", "managing", "allow_changes", "setup_company_mac", on("setup_company_guard", lambda c: c.setup_company_mac), "refused_the_company_manages_this_mac", "watching"),
        Transition("S21", "managing", "allow_changes", "else", _always, "save_what_it_may_change", "managing"),
        *open_change("S22", "managing", "only_look", "watching"),
        Transition("S22b", "managing", "only_look", "else", _always, "forget_the_rights_keep_the_names", "watching"),
        *open_change("S23", "managing", "leave", "leaving"),
        Transition("S23b", "managing", "leave", "else", _always, "list_what_was_put_here", "leaving"),
        Transition("S24c_fault", "leaving", "stop", "setup_profile_gone_guard_fault", off("setup_profile_gone_guard", lambda c: not c.setup_profile_saved), "fault_as_if_the_profile_was_there", "watching"),
        Transition("S24c", "leaving", "stop", "!setup_profile_saved", lambda c, _f: not c.setup_profile_saved, "say_what_was_removed_and_what_is_left", "welcome"),
        Transition("S24d", "leaving", "stop", "setup_removed_some and setup_may_change and !setup_company_mac", lambda c, f: "setup_removed_guard" not in f and c.setup_removed_some and may_manage(c, f), "say_what_was_removed_and_what_is_left", "managing"),
        Transition("S24e", "leaving", "stop", "setup_removed_some", on("setup_removed_guard", lambda c: c.setup_removed_some), "say_what_was_removed_and_what_is_left", "watching"),
        *back("S24", "leaving", "stop", "remove_nothing"),
        Transition("S25_fault", "leaving", "leave_ok", "setup_remove_guard_fault", off("setup_remove_guard", lambda _c: True), "fault_a_job_of_the_person_is_gone", "left"),
        Transition("S25", "leaving", "leave_ok", "setup_remove_guard", _always, "remove_only_its_own_things", "left"),
        Transition("S26", "leaving", "leave_fail", "always", _always, "say_what_is_left_and_how_to_remove_it", "leaving"),
        Transition("S45_fault", "leaving", "leave_there", "setup_leave_there_guard_fault", off("setup_leave_there_guard", lambda _c: True), "fault_say_that_nothing_is_left", "left"),
        Transition("S45", "leaving", "leave_there", "always", _always, "say_what_is_left_and_where_it_is", "left"),
    )

    handled = {(t.src, t.event) for t in transitions}
    why = {
        "welcome": "nothing was read and nothing was saved yet",
        "sample": "the data is made up, and the way back comes first",
        "scanning": "the pages fill by themselves, and this ends after 30 seconds",
        "watching": "the first read is over",
        "trying": "Keep, Back or another page comes first",
        "managing": "the first read is over",
        "leaving": "Remove or Cancel comes first",
        "left": "the removal is over. Opened again, the app starts from the beginning",
    }
    impossible = {(st, ev): why[st] for st in states for ev in events if (st, ev) not in handled}
    return MachineDef("sm-setup", "welcome", states, events, transitions, impossible)


def _build_add_machine() -> MachineDef:
    """The sheet Add a machine. Design only: no Go or Swift code yet.

    First the address, then the app finds out what kind of machine it is, and says what it can read there and what it needs.
    Nothing is saved before Add, and every way out but Add deletes the half of the key on this Mac. A machine of the list
    keeps its key: `add_there_already` in `needs` and `checking` means that repair opened the sheet. A new machine starts with only looking. Over SSH the key makes that true: it can run
    one reading script and nothing else. A check tries more than that, and a key that can do more is never used.
    """
    states = ("closed", "address", "asking", "needs", "checking", "ready")
    events = ("open", "ask", "known_kind", "other_kind", "no_name", "no_answer", "check", "up_or_down", "check_ok", "denied", "script_wrong", "not_held", "repair", "add", "back", "cancel")

    def there(tid: str, src: str, event: str, action: str, dst: str, fault_dst: str) -> tuple[Transition, ...]:
        """The machine stands in the list. Nothing here leads to Add, or it would stand there two times."""
        return (
            Transition(tid, src, event, "add_there_already", lambda c, f: c.add_there_already and "add_there_already_guard" not in f, action, dst),
            Transition(f"{tid}_fault", src, event, "add_there_already_fault", lambda c, f: c.add_there_already and "add_there_already_guard" in f, "fault_one_machine_two_times", fault_dst),
        )

    def out(tid: str, src: str, event: str, action: str, dst: str) -> tuple[Transition, ...]:
        """Out of the sheet, or back to the address: the half of the key on this Mac goes."""
        return (
            Transition(f"{tid}_fault", src, event, "add_key_goes_guard_fault", lambda _c, f: "add_key_goes_guard" in f, "fault_leave_the_key_behind_and_save_nothing", dst),
            Transition(tid, src, event, "else", _always, action, dst),
        )

    transitions = (
        Transition("M1", "closed", "open", "always", _always, "look_who_is_on_this_network", "address"),
        Transition("M2", "address", "ask", "always", _always, "ask_what_answers_without_a_key", "asking"),
        *there("M3a", "asking", "known_kind", "say_that_it_is_there_already", "address", "needs"),
        Transition("M3b", "asking", "known_kind", "else", _always, "say_what_it_can_read_and_what_it_needs", "needs"),
        *there("M19", "asking", "other_kind", "say_that_it_is_there_already", "address", "ready"),
        Transition("M4", "asking", "other_kind", "else", _always, "offer_up_or_down_and_say_how_to_ask", "ready"),
        Transition("M5", "asking", "no_name", "always", _always, "say_that_no_machine_has_this_name", "address"),
        Transition("M6", "asking", "no_answer", "always", _always, "say_that_it_is_silent_and_may_sleep", "address"),
        Transition("M7", "needs", "check", "always", _always, "read_once_with_the_key", "checking"),
        *there("M20", "needs", "up_or_down", "delete_the_key_and_ask_the_saved_machine_for_up_or_down", "closed", "ready"),
        Transition("M8_fault", "needs", "up_or_down", "add_up_only_guard_fault", lambda _c, f: "add_up_only_guard" in f, "fault_keep_the_key_for_up_or_down", "ready"),
        Transition("M8", "needs", "up_or_down", "else", _always, "delete_the_key_and_forget_the_secret", "ready"),
        Transition("M21", "needs", "back", "add_there_already", lambda c, _f: c.add_there_already, "keep_the_saved_machine_and_its_key", "closed"),
        *out("M9", "needs", "back", "delete_the_key_and_forget_what_was_typed", "address"),
        Transition("M10a", "checking", "check_ok", "add_there_already", lambda c, _f: c.add_there_already, "go_on_with_the_saved_machine", "closed"),
        Transition("M10b", "checking", "check_ok", "else", _always, "list_what_is_read_and_what_is_not", "ready"),
        Transition("M11", "checking", "denied", "always", _always, "say_who_refused_and_what_to_do", "needs"),
        Transition("M12", "checking", "no_answer", "always", _always, "say_that_it_went_silent", "needs"),
        Transition("M16a", "checking", "script_wrong", "add_script_gone", lambda c, _f: c.add_script == "gone", "say_that_the_script_is_gone", "needs"),
        Transition("M16b", "checking", "script_wrong", "add_script_changed", lambda c, _f: c.add_script == "changed", "say_that_the_script_was_changed", "needs"),
        Transition("M16c", "checking", "script_wrong", "else", _always, "say_that_the_script_is_too_old", "needs"),
        Transition("M17_fault", "checking", "not_held", "add_held_key_guard_fault", lambda _c, f: "add_held_key_guard" in f, "fault_use_a_key_that_can_do_more", "ready"),
        Transition("M17", "checking", "not_held", "always", _always, "forget_the_key_and_offer_up_or_down", "needs"),
        Transition("M18", "closed", "repair", "always", _always, "show_the_command_for_the_saved_machine", "needs"),
        Transition("M13_fault", "ready", "add", "add_look_only_guard_fault", lambda _c, f: "add_look_only_guard" in f, "fault_save_with_the_right_to_change", "closed"),
        Transition("M13", "ready", "add", "add_secret_works", lambda c, _f: c.add_secret_works, "save_look_only_and_the_secret_in_the_keychain", "closed"),
        Transition("M24", "ready", "add", "else", _always, "save_look_only_for_up_or_down_without_a_secret", "closed"),
        *out("M14", "ready", "back", "delete_the_key_and_forget_what_was_typed", "address"),
        *(Transition(f"M15{letter}", state, "cancel", "always", _always, "save_nothing", "closed") for letter, state in zip("ab", ("address", "asking"))),
        *(Transition(tid, state, "cancel", "add_there_already", lambda c, _f: c.add_there_already, "keep_the_saved_machine_and_its_key", "closed") for tid, state in (("M22", "needs"), ("M23", "checking"))),
        *(t for letter, state in zip("cde", ("needs", "checking", "ready")) for t in out(f"M15{letter}", state, "cancel", "delete_the_key_and_save_nothing", "closed")),
    )
    handled = {(t.src, t.event) for t in transitions}
    why = {
        "closed": "the sheet is not open",
        "address": "nobody was asked yet",
        "asking": "the answer of the machine comes first, or Cancel",
        "needs": "Check now, Only up or down, Back or Cancel",
        "checking": "the answer of the machine comes first, or Cancel",
        "ready": "Add, Back or Cancel",
    }
    impossible = {(st, ev): why[st] for st in states for ev in events if (st, ev) not in handled}
    return MachineDef("sm-add", "closed", states, events, transitions, impossible)


def _build_thing_machine() -> MachineDef:
    """One thing at home, from the first answer to the last. `ThingState.swift` in the core of the app follows it, no page draws from it yet.

    A state says what was read, and `thing_drawing` says what may be drawn for it. A cable can be seen before a number is read
    (the router says who hangs where), so `linked` alone does not allow a level: `thing_numbers` does.
    """
    states = ("not_seen", "seen", "known", "read", "linked", "old", "gone", "not_ours")
    events = ("answers", "says_what", "told", "numbers", "cable", "cable_gone", "silent", "too_long", "remove", "not_mine", "mine")
    more = lambda _c, f: "thing_shows_more_guard" in f

    transitions = (
        Transition("T1", "not_seen", "answers", "always", _always, "draw_a_pale_shape_and_its_address", "seen"),
        Transition("T2_fault", "seen", "says_what", "thing_shows_more_guard_fault", more, "fault_draw_its_shape_and_a_guessed_level", "known"),
        Transition("T2", "seen", "says_what", "else", _always, "draw_its_own_shape", "known"),
        Transition("T20", "seen", "told", "always", _always, "draw_what_the_person_said_and_remember_it", "known"),
        Transition("T3", "seen", "silent", "always", _always, "take_the_pale_shape_away", "not_seen"),
        Transition("T19a", "known", "answers", "always", _always, "turn_the_light_on", "known"),
        Transition("T4", "known", "numbers", "always", _always, "show_the_light_the_word_and_the_level", "read"),
        Transition("T5_fault", "known", "cable", "thing_shows_more_guard_fault", more, "fault_draw_the_cable_and_a_guessed_level", "linked"),
        Transition("T5", "known", "cable", "else", _always, "draw_the_cable_only", "linked"),
        Transition("T6", "read", "numbers", "always", _always, "show_the_new_numbers", "read"),
        Transition("T7", "read", "cable", "always", _always, "draw_the_cable_only", "linked"),
        Transition("T19b", "linked", "answers", "always", _always, "turn_the_light_on", "linked"),
        Transition("T8", "linked", "numbers", "always", _always, "show_the_light_the_word_and_the_level", "linked"),
        Transition("T9a", "linked", "cable_gone", "thing_numbers", lambda c, _f: c.thing_numbers, "take_the_cable_away", "read"),
        Transition("T9b", "linked", "cable_gone", "else", _always, "take_the_cable_away", "known"),
        *(
            t
            for letter, state in zip("abc", ("known", "read", "linked"))
            for t in (
                Transition(f"T10{letter}_fault", state, "silent", "thing_old_guard_fault", lambda _c, f: "thing_old_guard" in f, "fault_show_old_numbers_as_new", state),
                Transition(f"T10{letter}", state, "silent", "else", _always, "make_it_paler_and_say_how_old", "old"),
            )
        ),
        Transition("T11", "old", "answers", "always", _always, "keep_its_shape_and_read_again", "known"),
        Transition("T12", "old", "silent", "always", _always, "say_how_old", "old"),
        Transition("T13", "old", "too_long", "always", _always, "take_it_off_the_map_and_keep_it_in_the_list", "gone"),
        Transition("T14", "gone", "answers", "always", _always, "keep_its_shape_and_read_again", "known"),
        Transition("T15", "gone", "remove", "always", _always, "forget_it", "not_seen"),
        *(Transition(f"T16{letter}", state, "not_mine", "always", _always, "stop_reading_and_only_count_it", "not_ours") for letter, state in zip("abcdef", ("seen", "known", "read", "linked", "old", "gone"))),
        Transition("T17_fault", "not_ours", "answers", "thing_not_ours_guard_fault", lambda _c, f: "thing_not_ours_guard" in f, "fault_look_into_a_thing_of_somebody_else", "known"),
        Transition("T17", "not_ours", "answers", "else", _always, "only_count_it", "not_ours"),
        Transition("T18", "not_ours", "mine", "always", _always, "draw_a_pale_shape_and_ask_what_it_is", "seen"),
    )
    handled = {(t.src, t.event) for t in transitions}
    why = {
        "not_seen": "nothing answered yet",
        "seen": "what it is comes first. A cable that is seen now is found again by the next scan",
        "known": "it said what it is, and no cable was seen",
        "read": "its numbers say that it answers, and no cable was seen",
        "linked": "it said what it is, and it answers",
        "old": "nothing comes from a thing that is silent",
        "gone": "nothing comes from a thing that is gone",
        "not_ours": "nobody looks into it any more",
    }
    impossible = {(st, ev): why[st] for st in states for ev in events if (st, ev) not in handled}
    return MachineDef("sm-thing", "not_seen", states, events, transitions, impossible)


def thing_drawing(state: str, alive: bool, numbers: bool, cable: bool, faults: set[str] | None = None) -> frozenset[str]:
    """What is drawn for a thing, on every page. `guess` is the pale plain box with a broken line. An old thing keeps its shape and its cable, not its level. `alive`: it answered again, or gave a number. `numbers` and `cable`: they were read. All since it last came back."""
    if state in ("not_seen", "seen", "not_ours"):
        return frozenset({"seen": {"guess"}, "not_ours": {"count"}}.get(state, ()))
    parts = {"shape"} | ({"pale"} if state in ("old", "gone") else set())
    if state not in ("old", "gone") and (numbers or "thing_shows_more_guard" in (faults or set())):
        parts.add("level")
    if alive and state in ("known", "read", "linked"):
        parts.add("light")
    if state in ("linked", "old") and cable:
        parts.add("cable")
    return frozenset(parts)


def handoff_back_to(state: str, event: str, before: str, after: str, run_is_new: bool, faults: set[str] | None = None) -> str:
    """Where Cancel leads from now on. `before` is the value so far, `after` the state the event ended in."""
    if event == "request" and after == "asking":
        return state if state in ("no_news", "failed_again") else ""
    if after not in ("asking", "sending", "not_sent", "not_sure"):
        return ""
    # A second try goes on while the job fails once more: from now on it has failed again.
    if event == "run_failed" and state in ("asking", "not_sent") and before and run_is_new and "handoff_new_failure_guard" not in (faults or set()):
        return "failed_again"
    return before


def handoff_failure_noted(action: str, before: bool, after: str) -> bool:
    """Is `failed_after_send` set from now on? Only with_agent has it, and each way out of that state clears it."""
    return after == "with_agent" and (before or action == "note_the_early_failure")


def handoff_file_goes(action: str, other_entries: int, faults: set[str] | None = None, taken: bool = True) -> bool:
    """Does the packet leave handoff/? One packet can belong to several failed steps of a parent, and the last one lets it go.

    A job that is over takes its packet back while bot watch did not take it, so nobody works on an old failure.
    """
    over = not taken and (action == "say_fixed" or action.startswith("drop_entry"))
    return (action.startswith("release_file") or over) and (other_entries == 0 or "handoff_shared_file_guard" in (faults or set()))


def handoff_is_open(state: str, job_failed: bool, faults: set[str] | None = None) -> bool:
    """Does this job count in the sidebar, on Overview and in the menu bar?"""
    if state == "none":
        return job_failed
    if state == "no_news" and "handoff_open_guard" in (faults or set()):
        return False
    return state not in ("with_agent", "fixed")


def shows_machine_row(state: str, machines: int, not_wanted: bool, faults: set[str] | None = None) -> bool:
    """Does Overview end with the row "Another machine?"? Once, for somebody with one Mac, and never while it reads or shows made up data."""
    return state in ("watching", "managing") and machines == 1 and (not not_wanted or "setup_row_guard" in (faults or set()))


def shows_add_machine(state: str, faults: set[str] | None = None) -> bool:
    """Is Add a machine there, in Settings and on its page Machines? Not with made up data, and not before the first read is over."""
    return state in ("watching", "managing") or ("add_ready_guard" in (faults or set()) and state in ("sample", "scanning"))


def check_invariants(
    machine_name: str,
    before: str,
    event: str,
    ctx: SimContext,
    after: str,
    action: str,
) -> tuple[str, ...]:
    """Independent invariant oracle checked on every transition step."""
    violations: list[str] = []

    if action.startswith("fault_") and "estate_root" in action:
        violations.append("I1")
    if machine_name == "sm-job" and ctx.is_root and not ctx.root_verb_allowed and after != before:
        violations.append("I1")
    if machine_name == "sm-apply" and ctx.needs_root and not ctx.root_verb_allowed and after == "preflight_ok":
        violations.append("I1")

    if machine_name == "sm-lock" and action == "fault_concurrent_lock_bypass":
        violations.append("I2")

    if machine_name == "sm-apply" and after == "preflight_ok":
        if (
            not ctx.disks_ok
            or not ctx.tailnet_ok
            or ctx.brew_lock_held
            or ctx.minihost_lock_held
            or ctx.unfinished_tx
            or ctx.duplicate_root_slot
        ):
            violations.append("I2")

    if machine_name == "sm-apply" and (
        (before == "preflight_ok" and event == "step_fail" and after != "rolling_back")
        or (before == "applying" and event == "step_fail" and after != "rolling_back")
        or (before == "verifying" and event == "verify_fail" and after != "rolling_back")
    ):
        violations.append("I3")

    if machine_name == "sm-apply" and before == "partial_failed" and ctx.child_running and after != before:
        violations.append("I50")

    if machine_name == "sm-job" and ctx.duplicate_detected and after in ("staged", "loaded") and before != after:
        violations.append("I4")

    if machine_name == "sm-job" and ctx.is_root and ctx.root_wall_gap and after in ("staged", "loaded") and before != after:
        violations.append("I5")

    if machine_name == "sm-host" and after == "upgrading" and not ctx.snapshot_taken:
        violations.append("I6")
    if machine_name == "sm-apply" and ctx.is_upgrade and not ctx.snapshot_taken and after == "preflight_ok":
        violations.append("I6")

    if ctx.mutated or ctx.env_leaked or ctx.raw_secret_detected:
        violations.append("I8")

    if machine_name == "sm-host" and before == "restoring" and event == "restore_ok" and after == "converged":
        if not ctx.secrets_ready or not ctx.doctor_ok:
            violations.append("I9")

    if machine_name == "sm-device":
        if before == "planned" and event == "join_start" and after == "joining":
            if ctx.device_isolation_violation or not ctx.device_auth_op_ref:
                violations.append("I10")
        if before == "joining" and event == "join_ok" and after == "joined":
            if not ctx.device_tailscale_ready or not ctx.device_ssh_ready or (
                ctx.device_runnerpool_required and not ctx.device_runnerpool_ready
            ):
                violations.append("I10")
        if before == "joined" and event == "drain_start" and after == "draining" and ctx.device_is_primary_host:
            violations.append("I11")
        if before == "draining" and event == "revoke_ok" and after == "removed":
            if ctx.device_busy or not ctx.device_tailscale_revoked or not ctx.device_ssh_revoked:
                violations.append("I11")

    if machine_name == "sm-node":
        if event == "action_request" and not action.startswith("refused_") and (
            not ctx.node_may_act or before in ("away", "refused", "isolated")
        ):
            violations.append("I12")
        if before == "isolated" and event == "read_start" and not action.startswith("refused_"):
            violations.append("I13")
        if event == "no_answer" and before != "refused" and ctx.node_may_sleep:
            seen_awake = ctx.node_hub_connected and ctx.node_hub_new_contact
            if ctx.node_hub_answered and not seen_awake and after != "away":
                violations.append("I14")
            if not ctx.node_hub_answered and after == "away" and before != "away":
                violations.append("I15")
        if event == "resume" and ctx.node_saved_state and after != ctx.node_saved_state:
            violations.append("I16")
        if event == "watch_denied" and "ask_person" not in action:
            violations.append("I17")

    if machine_name == "sm-handoff":
        sent = before in ("not_sure", "with_agent", "no_news", "failed_again")
        if event == "request" and not ctx.handoff_may_send and after == "asking":
            violations.append("I12")
        if event == "resume":
            want = {"": "no_news" if ctx.handoff_packet_found else "none", "sending": "not_sure"}.get(ctx.handoff_saved_state, ctx.handoff_saved_state)
            if ctx.handoff_taken and want == "not_sure":
                want = "with_agent"
            never_written = ctx.handoff_saved_state == "sending" and ctx.handoff_packet_gone and not ctx.handoff_taken
            if never_written:
                want = "not_sent"
            if after == "not_sent" and not never_written and ctx.handoff_saved_state == "sending":
                violations.append("I19")
            elif after != want:
                violations.append("I18" if ctx.handoff_saved_state else "I25")
        if before == "not_sure" and after == "sending":
            violations.append("I19")
        if event == "dismiss" and after != before and ctx.handoff_looks_failed:
            violations.append("I26")
        if sent and after != before and (event == "ok_without_run" or (event == "run_failed" and not ctx.handoff_run_is_new and before != "failed_again")):
            violations.append("I20")
        if before == "with_agent" and event == "run_failed" and ctx.handoff_run_is_new and ctx.handoff_run_is_early != (after == "with_agent"):
            violations.append("I20" if ctx.handoff_run_is_early else "I27")
        if before == "with_agent" and event == "time_up" and ctx.handoff_failure_noted and after == "no_news":
            violations.append("I27")
        if event == "time_up" and after != before and (not ctx.handoff_clock_ok or (before != "fixed" and not ctx.handoff_read_fresh)):
            violations.append("I21")
        if event == "job_gone" and after != before and not ctx.handoff_read_whole:
            violations.append("I22")
        if event == "cancel" and ctx.handoff_back_to and after != ctx.handoff_back_to:
            violations.append("I23")
        if event == "cancel" and after == "none" and (before == "not_sure" or not ctx.handoff_looks_failed):
            violations.append("I25")

    if machine_name == "sm-setup":
        enters = after == "managing" and (before != "managing" or event == "allow_changes")
        if enters and event != "allow_changes" and not (ctx.setup_may_change and ctx.setup_profile_saved):
            violations.append("I29")
        if enters and ctx.setup_company_mac:
            violations.append("I30")
        if event in ("only_look", "leave") and before == "managing" and after in ("watching", "leaving") and ctx.setup_change_open:
            violations.append("I31")
        if event == "resume" and ctx.setup_profile_ok and ctx.setup_saved_state not in ("", "scanning"):
            may = ctx.setup_may_change and not ctx.setup_company_mac
            if after != ("watching" if ctx.setup_saved_state == "managing" and not may else ctx.setup_saved_state) and not (after == "managing" and not may):
                violations.append("I32")
            if ctx.setup_saved_state == "managing" and after == "watching" and "_and_say_" not in action:
                violations.append("I32")
        if before in ("trying", "leaving") and event in ("take_groups", "stop") and ctx.setup_profile_saved and ctx.setup_may_change and not ctx.setup_company_mac and after != "managing":
            violations.append("I33")
        if event == "leave_ok" and "only_its_own" not in action:
            violations.append("I34")
        if before == "scanning" and event == "scan_slow" and ctx.setup_found_some and after != "watching":
            violations.append("I35")
        saves = before == "scanning" and event in ("scan_ok", "scan_slow")
        if after in ("watching", "trying", "managing") and not ctx.setup_profile_saved and not saves:
            violations.append("I36")
        if before == "leaving" and event == "stop" and (ctx.setup_removed_some or not ctx.setup_profile_saved) and not action.startswith("say_what_was_removed"):
            violations.append("I37")
        if before == "sample" and after not in ("sample", "welcome"):
            violations.append("I42")
        if ("put_the_entry_at_login" in action) != (event == "login_on"):
            violations.append("I44")
        if after == "left" and (event == "leave_there") != action.startswith("say_what_is_left_and_where"):
            violations.append("I45")
        if event == "bring_profile" and "where_problems_go" in action and not ctx.setup_send_yes:
            violations.append("I48")

    if machine_name == "sm-add":
        if before not in ("closed", "") and after == "closed" and event != "add" and not action.endswith("save_nothing") and not ("the_saved_machine" in action and ctx.add_there_already):
            violations.append("I38")
        if event == "add" and "look_only" not in action:
            violations.append("I39")
        if ctx.add_there_already and (after == "ready" or event == "add" or (before == "asking" and after == "needs")):
            violations.append("I40")
        if event == "not_held" and (after != "needs" or not action.startswith("forget_the_key")):
            violations.append("I41")
        if before in ("needs", "checking", "ready") and event in ("cancel", "back") and not action.startswith("keep_the_saved_machine" if ctx.add_there_already else "delete_the_key"):
            violations.append("I46")
        if (event == "up_or_down" and after != before and "delete_the_key" not in action) or (event == "add" and "the_secret" in action and not ctx.add_secret_works):
            violations.append("I47")

    if machine_name == "sm-thing":
        if "guessed" in action or ("the_level" in action and event != "numbers"):
            violations.append("I51")
        if event == "silent" and before != "seen" and after != "old":
            violations.append("I52")
        if (event == "not_mine" or before == "not_ours" and event != "mine") and after != "not_ours":
            violations.append("I53")

    return tuple(dict.fromkeys(violations))


def verify_completeness(machine: MachineDef) -> list[str]:
    """Prove every (state, event) pair is handled or impossible, with full reachability."""
    errors: list[str] = []
    handled = {(tr.src, tr.event) for tr in machine.transitions}
    for st in machine.states:
        for ev in machine.events:
            in_h = (st, ev) in handled
            in_i = (st, ev) in machine.impossible
            if in_h and in_i:
                errors.append(f"{machine.name}: ({st}, {ev}) both handled and impossible")
            elif not in_h and not in_i:
                errors.append(f"{machine.name}: ({st}, {ev}) unhandled and not marked impossible")

    seen = {machine.initial}
    queue = deque([machine.initial])
    while queue:
        cur = queue.popleft()
        for tr in machine.transitions:
            if tr.src == cur and isinstance(tr.dst, str) and tr.dst not in seen:
                seen.add(tr.dst)
                queue.append(tr.dst)
    unreachable = sorted(set(machine.states) - seen)
    if unreachable:
        errors.append(f"{machine.name}: unreachable states {unreachable}")
    return errors


MACHINES: dict[str, MachineDef] = {
    "sm-host": _build_host_machine(),
    "sm-job": _build_job_machine(),
    "sm-apply": _build_apply_machine(),
    "sm-device": _build_device_machine(),
    "sm-lock": _build_lock_machine(),
    "sm-node": _build_node_machine(),
    "sm-handoff": _build_handoff_machine(),
    "sm-setup": _build_setup_machine(),
    "sm-add": _build_add_machine(),
    "sm-thing": _build_thing_machine(),
}
