package device

import "fmt"

var allStates = []State{StatePlanned, StateJoining, StateJoined, StateDraining, StateRemoved}

var allEvents = []Event{
	EventJoinStart, EventHumanGateHit, EventJoinOK, EventJoinFail,
	EventDrainStart, EventDrainReady, EventRevokeOK, EventRevokeFail,
	EventRollbackOK, EventReplan,
}

type transition struct {
	id     string
	src    State
	event  Event
	guard  func(SMContext, map[string]bool) bool
	action string
	dst    State
}

var transitions = []transition{
	{"D1a", StatePlanned, EventJoinStart, func(c SMContext, f map[string]bool) bool {
		return c.DeviceIsolationViolation && !f["device_isolation_guard"]
	}, "refused_device_isolation", StatePlanned},
	{"D1a_fault", StatePlanned, EventJoinStart, func(c SMContext, f map[string]bool) bool {
		return c.DeviceIsolationViolation && f["device_isolation_guard"]
	}, "fault_joined_isolation_violation", StateJoining},
	{"D1b", StatePlanned, EventJoinStart, func(c SMContext, _ map[string]bool) bool {
		return c.MinihostLockHeld || c.UnfinishedTx
	}, "refused_apply_lock_or_unfinished_tx", StatePlanned},
	{"D1c", StatePlanned, EventJoinStart, func(c SMContext, _ map[string]bool) bool {
		return !c.DeviceAuthOpRef
	}, "refused_raw_secret_or_missing_op_ref", StatePlanned},
	{"D1d", StatePlanned, EventJoinStart, always, "begin_device_join", StateJoining},
	{"D2", StateJoining, EventHumanGateHit, always, "pause_device_human_gate", StateJoining},
	{"D3a", StateJoining, EventJoinOK, func(c SMContext, _ map[string]bool) bool {
		return c.DeviceTailscaleReady && c.DeviceSSHReady && (!c.DeviceRunnerpoolRequired || c.DeviceRunnerpoolReady)
	}, "mark_device_joined", StateJoined},
	{"D3r", StateJoining, EventJoinOK, always, "refused_device_join_unverified", StateJoining},
	{"D4", StateJoining, EventJoinFail, always, "rollback_partial_join", StatePlanned},
	{"D6a", StateJoined, EventDrainStart, func(c SMContext, _ map[string]bool) bool {
		return c.DeviceIsPrimaryHost
	}, "refused_remove_primary_host", StateJoined},
	{"D6b", StateJoined, EventDrainStart, func(c SMContext, _ map[string]bool) bool {
		return c.MinihostLockHeld || c.UnfinishedTx
	}, "refused_apply_lock_or_unfinished_tx", StateJoined},
	{"D6c", StateJoined, EventDrainStart, always, "begin_device_drain", StateDraining},
	{"D7", StateDraining, EventHumanGateHit, always, "pause_revoke_human_gate", StateDraining},
	{"D8a", StateDraining, EventDrainReady, func(c SMContext, _ map[string]bool) bool {
		return c.DeviceBusy
	}, "refused_device_busy", StateDraining},
	{"D8b", StateDraining, EventDrainReady, always, "mark_device_drained", StateDraining},
	{"D9a", StateDraining, EventRevokeOK, func(c SMContext, _ map[string]bool) bool {
		return !c.DeviceBusy && c.DeviceTailscaleRevoked && c.DeviceSSHRevoked
	}, "archive_device_removed", StateRemoved},
	{"D9a_fault", StateDraining, EventRevokeOK, func(c SMContext, f map[string]bool) bool {
		return (c.DeviceBusy || !c.DeviceTailscaleRevoked || !c.DeviceSSHRevoked) && f["device_revoke_guard"]
	}, "fault_removed_without_drain_or_revoke", StateRemoved},
	{"D9r", StateDraining, EventRevokeOK, always, "refused_device_revoke_incomplete", StateDraining},
	{"D10", StateDraining, EventRevokeFail, always, "trigger_drain_rollback", StateDraining},
	{"D11", StateDraining, EventRollbackOK, always, "uncordon_and_restore_joined", StateJoined},
	{"D12", StateRemoved, EventReplan, always, "replan_archived_device", StatePlanned},
}

type pair struct {
	state State
	event Event
}

var impossiblePairs = map[pair]string{
	{StatePlanned, EventHumanGateHit}: "device has not started joining",
	{StatePlanned, EventJoinOK}:       "device has not started joining",
	{StatePlanned, EventJoinFail}:     "device has not started joining",
	{StatePlanned, EventDrainStart}:   "device has not started joining",
	{StatePlanned, EventDrainReady}:   "device has not started joining",
	{StatePlanned, EventRevokeOK}:     "device has not started joining",
	{StatePlanned, EventRevokeFail}:   "device has not started joining",
	{StatePlanned, EventRollbackOK}:   "device has not started joining",
	{StatePlanned, EventReplan}:       "device has not started joining",

	{StateJoining, EventJoinStart}:  "join transaction already owns the device",
	{StateJoining, EventDrainStart}: "join transaction already owns the device",
	{StateJoining, EventDrainReady}: "join transaction already owns the device",
	{StateJoining, EventRevokeOK}:   "join transaction already owns the device",
	{StateJoining, EventRevokeFail}: "join transaction already owns the device",
	{StateJoining, EventRollbackOK}: "partial join rolls back via join_fail; minihost rollback does not revert device journals",
	{StateJoining, EventReplan}:     "join transaction already owns the device",

	{StateJoined, EventJoinStart}:    "already joined; must drain before revoking or replanning",
	{StateJoined, EventHumanGateHit}: "already joined; must drain before revoking or replanning",
	{StateJoined, EventJoinOK}:       "already joined; must drain before revoking or replanning",
	{StateJoined, EventJoinFail}:     "already joined; must drain before revoking or replanning",
	{StateJoined, EventDrainReady}:   "already joined; must drain before revoking or replanning",
	{StateJoined, EventRevokeOK}:     "already joined; must drain before revoking or replanning",
	{StateJoined, EventRevokeFail}:   "already joined; must drain before revoking or replanning",
	{StateJoined, EventRollbackOK}:   "already joined; must drain before revoking or replanning",
	{StateJoined, EventReplan}:       "already joined; must drain before revoking or replanning",

	{StateDraining, EventJoinStart}:  "drain and revocation must finish or roll back first",
	{StateDraining, EventJoinOK}:     "drain and revocation must finish or roll back first",
	{StateDraining, EventJoinFail}:   "drain and revocation must finish or roll back first",
	{StateDraining, EventDrainStart}: "drain and revocation must finish or roll back first",
	{StateDraining, EventReplan}:     "drain and revocation must finish or roll back first",

	{StateRemoved, EventJoinStart}:    "removed device must be replanned first",
	{StateRemoved, EventHumanGateHit}: "removed device must be replanned first",
	{StateRemoved, EventJoinOK}:       "removed device must be replanned first",
	{StateRemoved, EventJoinFail}:     "removed device must be replanned first",
	{StateRemoved, EventDrainStart}:   "removed device must be replanned first",
	{StateRemoved, EventDrainReady}:   "removed device must be replanned first",
	{StateRemoved, EventRevokeOK}:     "removed device must be replanned first",
	{StateRemoved, EventRevokeFail}:   "removed device must be replanned first",
	{StateRemoved, EventRollbackOK}:   "removed device must be replanned first",
}

func always(SMContext, map[string]bool) bool { return true }

// Step advances sm-device by one event and runs invariant checks I10 and I11.
func Step(state State, event Event, ctx SMContext, faults map[string]bool) StepResult {
	if reason, bad := impossiblePairs[pair{state, event}]; bad {
		return StepResult{
			TID: "IMPOSSIBLE", Before: state, Event: event, After: state,
			Action: "impossible", Impossible: true, Reason: reason,
		}
	}
	for _, tr := range transitions {
		if tr.src == state && tr.event == event && tr.guard(ctx, faults) {
			return StepResult{
				TID: tr.id, Before: state, Event: event, After: tr.dst,
				Action: tr.action, Violations: CheckInvariants(state, event, ctx, tr.dst, tr.action),
			}
		}
	}
	return StepResult{
		TID: "UNHANDLED", Before: state, Event: event, After: state,
		Action: "unhandled", Impossible: true, Reason: fmt.Sprintf("unhandled pair (%s, %s)", state, event),
	}
}

// CheckInvariants verifies independent invariants I10 and I11.
func CheckInvariants(before State, event Event, ctx SMContext, after State, _ string) []string {
	var out []string
	if before == StatePlanned && event == EventJoinStart && after == StateJoining {
		if ctx.DeviceIsolationViolation || !ctx.DeviceAuthOpRef {
			out = append(out, "I10")
		}
	}
	if before == StateJoining && event == EventJoinOK && after == StateJoined {
		if !ctx.DeviceTailscaleReady || !ctx.DeviceSSHReady || (ctx.DeviceRunnerpoolRequired && !ctx.DeviceRunnerpoolReady) {
			out = append(out, "I10")
		}
	}
	if before == StateJoined && event == EventDrainStart && after == StateDraining && ctx.DeviceIsPrimaryHost {
		out = append(out, "I11")
	}
	if before == StateDraining && event == EventRevokeOK && after == StateRemoved {
		if ctx.DeviceBusy || !ctx.DeviceTailscaleRevoked || !ctx.DeviceSSHRevoked {
			out = append(out, "I11")
		}
	}
	return out
}

// VerifyCompleteness proves every (state, event) pair is handled or impossible and all states are reachable.
func VerifyCompleteness() []string {
	var errs []string
	handled := make(map[pair]bool, len(transitions))
	for _, tr := range transitions {
		handled[pair{tr.src, tr.event}] = true
	}
	for _, st := range allStates {
		for _, ev := range allEvents {
			p := pair{st, ev}
			_, inImp := impossiblePairs[p]
			if handled[p] && inImp {
				errs = append(errs, fmt.Sprintf("(%s, %s) both handled and impossible", st, ev))
			} else if !handled[p] && !inImp {
				errs = append(errs, fmt.Sprintf("(%s, %s) unhandled", st, ev))
			}
		}
	}
	seen := map[State]bool{StatePlanned: true}
	queue := []State{StatePlanned}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, tr := range transitions {
			if tr.src == cur && !seen[tr.dst] {
				seen[tr.dst] = true
				queue = append(queue, tr.dst)
			}
		}
	}
	for _, st := range allStates {
		if !seen[st] {
			errs = append(errs, fmt.Sprintf("unreachable state %s", st))
		}
	}
	return errs
}
