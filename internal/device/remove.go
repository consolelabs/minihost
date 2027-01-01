package device

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/probe"
)

func remoteRevokeSSHKeyCmd(deviceID string) string {
	marker := "minihost:" + deviceID
	return fmt.Sprintf("if [ -f ~/.ssh/authorized_keys ]; then grep -vF %q ~/.ssh/authorized_keys > ~/.ssh/authorized_keys.tmp && mv ~/.ssh/authorized_keys.tmp ~/.ssh/authorized_keys; fi", marker)
}

func isTailscaleRevoked(ctx context.Context, r probe.CmdRunner, tsAdminBin, pTailnet, tailnet, tsName, tsIP string) (known bool, present bool) {
	if tailnet == pTailnet {
		res := r.Run(ctx, tsAdminBin, "devices")
		if res.Err == nil && res.ExitCode == 0 && strings.TrimSpace(res.Stdout) != "" {
			want := strings.ToLower(tsName)
			for _, line := range strings.Split(res.Stdout, "\n") {
				if f := strings.Fields(line); len(f) >= 2 && strings.ToLower(f[1]) == want {
					return true, true
				}
			}
			return true, false
		}
	}
	found, _, _ := probeTailscalePeer(ctx, r, tailnet, tsName, tsIP)
	return found, found
}

// lookInTailnet asks the two Tailscale clients about a device of a tailnet that is not ours. isGone needs a client that saw it: one that runs,
// is in that tailnet, and does not list the device. A client that was not read, or that is in another tailnet, proves nothing.
// A device with share_mode was only shared with this Mac, which is never in that tailnet: then each client that is installed has to run and not list it.
func lookInTailnet(ctx context.Context, r probe.CmdRunner, dev config.DeviceSpec) (isListed, isGone bool) {
	running, silent := 0, 0
	for _, res := range []probe.CmdResult{
		r.Run(ctx, brewTailscaleBin, "--socket", brewTailscaleSocket, "status", "--json"),
		r.Run(ctx, appTailscaleBin, "status", "--json"),
	} {
		var st tsStatus
		err := gate.ReadJSON(res, &st)
		for _, p := range st.Peer {
			isListed = isListed || isPeer(p, dev.Tailnet, dev.TailscaleName, dev.TailscaleIP)
		}
		_, own, _ := strings.Cut(strings.TrimSuffix(st.Self.DNSName, "."), ".")
		own = cmp.Or(strings.TrimSuffix(st.CurrentTailnet.MagicDNSSuffix, "."), own)
		if err == nil && st.BackendState == "Running" && own != "" {
			running++
			isGone = isGone || strings.EqualFold(own, strings.TrimSuffix(dev.Tailnet, "."))
		} else if !errors.Is(err, fs.ErrNotExist) {
			silent++
		}
	}
	isShareOver := dev.ShareMode != "" && running > 0 && silent == 0
	return isListed, (isGone || isShareOver) && !isListed
}

func RemoveDevice(ctx context.Context, cfg *config.Config, opts RemoveOptions) (*OpResult, int) {
	if opts.DryRun && opts.Apply {
		return failRes("device remove", opts.ID, true, "", "usage_or_config", "--dry-run and --apply are mutually exclusive", ExitUsageOrConfig)
	}
	dryRun := !opts.Apply
	if opts.ID == "" {
		return failRes("device remove", opts.ID, dryRun, "", "usage_or_config", "device id is required", ExitUsageOrConfig)
	}
	dev, ok := findDevice(cfg, opts.ID)
	if !ok {
		return failRes("device remove", opts.ID, dryRun, "", "device_not_found", fmt.Sprintf("device %q not found", opts.ID), ExitUsageOrConfig)
	}
	curState := State(dev.State)
	if dev.PrimaryHost || dev.ID == "mini" {
		Step(StateJoined, EventDrainStart, SMContext{DeviceIsPrimaryHost: true}, nil)
		return failRes("device remove", opts.ID, dryRun, curState, "device_is_primary_host", "refused to drain or remove the primary Mini host", ExitRefused)
	}
	if curState != StateJoined && curState != StateDraining {
		return failRes("device remove", opts.ID, dryRun, curState, "device_invalid_state", fmt.Sprintf("cannot remove device in state %q (expected joined or draining)", curState), ExitRefused)
	}
	if opts.Tx != nil {
		if err := opts.Tx.CheckReady(); err != nil {
			Step(StateJoined, EventDrainStart, SMContext{MinihostLockHeld: errors.Is(err, ErrApplyLockHeld), UnfinishedTx: errors.Is(err, ErrUnfinishedTx)}, nil)
			return failRes("device remove", opts.ID, dryRun, curState, txErrorCode(err), err.Error(), ExitRefused)
		}
	}

	r, w := opts.Runner, opts.Writer
	if r == nil {
		r = &probe.OSRunner{}
	}
	if w == nil {
		w = &OSWriter{Cfg: cfg}
	}
	pTailnet := personalTailnet(cfg, dev.Tailnet)
	extTailnet := dev.Tailnet != "" && dev.Tailnet != pTailnet
	tsAdmin := opts.TailscaleAdminBin
	if tsAdmin == "" {
		if err := cfg.Need("tailscale_admin"); err != nil && !extTailnet {
			return failRes("device remove", opts.ID, dryRun, curState, "script_missing", err.Error(), ExitRefused)
		}
		tsAdmin = cfg.Tool("tailscale_admin")
	}
	sshConfPath := filepath.Join(opts.Home, ".ssh", "config.d", dev.SSHAlias+".conf")
	rpMaybe := dev.RunnerpoolHub != "" || hasRole(dev, "runnerpool-node")
	rpEnrolled, _, rpBusy, rpName := false, false, false, dev.ID
	if rpMaybe {
		var matched string
		rpEnrolled, _, rpBusy, matched = queryRunnerpoolNode(ctx, r, dev.RunnerpoolHub, dev.ID, dev.TailscaleName)
		if matched != "" {
			rpName = matched
		}
	}

	kept := protectedAs(cfg, dev)
	if dryRun {
		var warnings []string
		if kept != "" {
			warnings = append(warnings, kept)
		}
		if rpBusy {
			return failRes("device remove", opts.ID, true, curState, "device_busy", "device has active Runnerpool jobs; wait for jobs to finish before removing", ExitRefused)
		}
		steps := []PlanStep{}
		if rpEnrolled {
			steps = append(steps, PlanStep{Name: "runnerpool_drain", Status: "planned", Detail: "runnerpool node drain " + rpName})
		}
		steps = append(steps,
			PlanStep{Name: "ssh_key_revoke", Status: "planned", Detail: "revoke minihost SSH key on " + dev.SSHAlias + " before Tailscale removal"},
			PlanStep{Name: "ssh_config_remove", Status: "planned", Detail: "remove " + sshConfPath},
			PlanStep{Name: "tailscale_revoke", Status: "planned", Detail: "revoke " + dev.TailscaleName + " on " + dev.Tailnet, HumanGate: extTailnet, CommandHint: tailscaleMachinesURL},
		)
		if rpEnrolled {
			steps = append(steps, PlanStep{Name: "runnerpool_rm", Status: "planned", Detail: "runnerpool node rm " + rpName})
		}
		steps = append(steps, PlanStep{Name: "manifest_archive", Status: "planned", Detail: "set state=removed and archived_at"})
		return &OpResult{
			SchemaVersion: 2, Verb: "device remove", DeviceID: opts.ID, DryRun: true,
			InitialState: curState, FinalState: StateRemoved,
			Message: "dry-run only; pass --apply to execute", Steps: steps, Warnings: warnings,
		}, ExitOK
	}

	if kept != "" {
		return failRes("device remove", opts.ID, false, curState, "device_is_protected", kept, ExitRefused)
	}
	if opts.Tx == nil {
		return failRes("device remove", opts.ID, false, curState, "usage_or_config", "tx manager is required for --apply", ExitUsageOrConfig)
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	planID := newPlanID("device remove", opts.ID, now)
	tx, err := opts.Tx.Acquire(planID, "device remove", opts.ID)
	if err != nil {
		return failRes("device remove", opts.ID, false, curState, txErrorCode(err), err.Error(), ExitRefused)
	}
	defer func() { _ = tx.Release() }()
	res := &OpResult{
		SchemaVersion: 2, Verb: "device remove", DeviceID: opts.ID, PlanID: planID,
		InitialState: curState, FinalState: curState, Steps: []PlanStep{},
	}
	if err := tx.BackupFile(opts.ConfigPath); err != nil {
		_ = tx.SetStatus("failed", "backup_failed")
		_ = tx.Release()
		res.ErrorCode, res.Message = "backup_failed", err.Error()
		return res, ExitPartialOrRollback
	}
	if dev.SSHAlias != "" {
		_ = tx.BackupFile(sshConfPath)
	}

	writeManifest := func(st State, archivedAt string) error {
		dev.State, dev.ArchivedAt = string(st), archivedAt
		raw, rerr := w.ReadFile(opts.ConfigPath)
		if rerr != nil {
			return rerr
		}
		updated, uerr := UpsertDeviceInTOML(string(raw), dev, cfg.HostTools)
		if uerr != nil {
			return uerr
		}
		return w.WriteFileAtomic(opts.ConfigPath, []byte(updated), 0o600)
	}

	wasDraining := curState == StateDraining
	if curState == StateJoined {
		curState = Step(StateJoined, EventDrainStart, SMContext{}, nil).After
	}
	res.FinalState = curState
	_ = tx.SetStatus("applying", "")
	if err := writeManifest(StateDraining, ""); err != nil {
		_ = tx.SetStatus("failed", "device_revoke_incomplete")
		_ = tx.Release()
		res.ErrorCode, res.Message = "device_revoke_incomplete", err.Error()
		return res, ExitPartialOrRollback
	}
	_ = tx.RecordStep("manifest_draining", "ok", "")

	cordoned := false
	rollback := func(code, msg string) (*OpResult, int) {
		_ = tx.SetStatus("rolling_back", code)
		Step(StateDraining, EventRevokeFail, SMContext{}, nil)
		Step(StateDraining, EventRollbackOK, SMContext{}, nil)
		var rbErrs []string
		if dev.SSHAlias != "" {
			if err := tx.RestoreFile(sshConfPath, w); err != nil {
				rbErrs = append(rbErrs, "ssh config restore: "+err.Error())
			} else {
				res.Reverted = append(res.Reverted, "ssh_config")
			}
		}
		if cordoned {
			resArgs := []string{"node", "resume", rpName}
			if dev.RunnerpoolHub != "" {
				resArgs = append(resArgs, "--hub", dev.RunnerpoolHub)
			}
			rr := w.RunMutating(ctx, "runnerpool", resArgs...)
			if rr.Err != nil || rr.ExitCode != 0 {
				rbErrs = append(rbErrs, "runnerpool resume: "+strings.TrimSpace(rr.Stderr))
			} else {
				res.Reverted = append(res.Reverted, "runnerpool_uncordon")
			}
		}
		if err := tx.RestoreFile(opts.ConfigPath, w); err != nil {
			rbErrs = append(rbErrs, "manifest restore: "+err.Error())
		} else {
			if raw, rerr := w.ReadFile(opts.ConfigPath); rerr == nil {
				if parsed, perr := config.Parse(string(raw)); perr == nil {
					if d, ok := findDevice(parsed, opts.ID); ok && d.State == string(StateDraining) {
						d.State, d.ArchivedAt = string(StateJoined), ""
						if fixed, uerr := UpsertDeviceInTOML(string(raw), d, cfg.HostTools); uerr == nil {
							_ = w.WriteFileAtomic(opts.ConfigPath, []byte(fixed), 0o600)
						}
					}
				}
			}
			res.Reverted = append(res.Reverted, "manifest")
		}
		res.ErrorCode, res.Message, res.FinalState = code, msg, StateJoined
		if len(rbErrs) > 0 {
			res.ErrorCode = "rollback_failed"
			res.Message = msg + "; rollback errors: " + strings.Join(rbErrs, "; ")
			_ = tx.SetStatus("partial_failed", res.ErrorCode)
			return res, ExitPartialOrRollback
		}
		_ = tx.SetStatus("rolled_back", code)
		_ = tx.Release()
		return res, ExitPartialOrRollback
	}

	pauseGate := func(step, reason, cmd, url string) (*OpResult, int) {
		Step(StateDraining, EventHumanGateHit, SMContext{}, nil)
		res.ErrorCode = "human_gate_required"
		res.Message = reason
		res.FinalState = StateDraining
		res.HumanGate = &HumanGateInfo{Step: step, Reason: reason, Command: cmd, URL: url}
		res.Steps = append(res.Steps, PlanStep{Name: step, Status: "human_gate", Detail: reason, HumanGate: true, CommandHint: cmd})
		_ = tx.RecordStep(step, "human_gate", reason)
		_ = tx.SetStatus("awaiting_human", res.ErrorCode)
		_ = tx.Release()
		return res, ExitHumanGate
	}

	// Step 1: Runnerpool cordon and drain before revoking SSH or Tailscale.
	if rpEnrolled {
		drainArgs := []string{"node", "drain", rpName}
		if dev.RunnerpoolHub != "" {
			drainArgs = append(drainArgs, "--hub", dev.RunnerpoolHub)
		}
		drainArgs = append(drainArgs, "--json")
		dr := w.RunMutating(ctx, "runnerpool", drainArgs...)
		if dr.Err != nil || dr.ExitCode != 0 {
			return rollback("device_revoke_incomplete", "runnerpool drain failed: "+strings.TrimSpace(dr.Stderr))
		}
		cordoned = true
		_, _, busyNow, _ := queryRunnerpoolNode(ctx, r, dev.RunnerpoolHub, dev.ID, dev.TailscaleName)
		if busyNow && opts.ForceDrainTimeout > 0 {
			deadline := time.Now().Add(opts.ForceDrainTimeout)
			for busyNow {
				rem := time.Until(deadline)
				if rem <= 0 {
					break
				}
				wait := 50 * time.Millisecond
				if rem < wait {
					wait = rem
				}
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					break
				case <-timer.C:
				}
				if ctx.Err() != nil {
					break
				}
				_, _, busyNow, _ = queryRunnerpoolNode(ctx, r, dev.RunnerpoolHub, dev.ID, dev.TailscaleName)
			}
		}
		if busyNow {
			Step(StateDraining, EventDrainReady, SMContext{DeviceBusy: true}, nil)
			res.ErrorCode = "device_busy"
			res.Message = "Runnerpool node still has active leases; refusing to revoke SSH or Tailscale"
			res.FinalState = StateDraining
			res.Steps = append(res.Steps, PlanStep{Name: "runnerpool_drain", Status: "refused", Detail: res.Message})
			_ = tx.RecordStep("runnerpool_drain", "refused", res.Message)
			_ = tx.SetStatus("refused", res.ErrorCode)
			_ = tx.Release()
			return res, ExitRefused
		}
		Step(StateDraining, EventDrainReady, SMContext{DeviceBusy: false}, nil)
		_ = tx.RecordStep("runnerpool_drain", "ok", rpName)
		res.Steps = append(res.Steps, PlanStep{Name: "runnerpool_drain", Status: "ok", Detail: rpName})
	}

	// Step 2 (MUST precede Tailscale revoke): take back SSH key and remove local ssh config.
	if dev.SSHAlias != "" {
		skipSSH := false
		if wasDraining {
			if _, rerr := w.ReadFile(sshConfPath); errors.Is(rerr, os.ErrNotExist) {
				skipSSH = true
			}
		}
		if skipSSH {
			_ = tx.RecordStep("ssh_key_revoke", "skipped", "already revoked before resuming")
			_ = tx.RecordStep("ssh_config_remove", "skipped", sshConfPath)
			res.Steps = append(res.Steps,
				PlanStep{Name: "ssh_key_revoke", Status: "skipped", Detail: "already revoked before resuming"},
				PlanStep{Name: "ssh_config_remove", Status: "skipped", Detail: sshConfPath},
			)
		} else {
			sr := w.RunMutating(ctx, "/usr/bin/ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", dev.SSHAlias, remoteRevokeSSHKeyCmd(dev.ID))
			if sr.Err != nil || sr.ExitCode != 0 {
				detail := strings.TrimSpace(sr.Stderr + " " + sr.Stdout)
				if sr.ExitCode == ExitHumanGate || isHumanGateText(detail) {
					return pauseGate("ssh_key_revoke", "remote SSH key removal requires operator action", fmt.Sprintf("ssh %s", dev.SSHAlias), "")
				}
				return rollback("device_revoke_incomplete", "ssh key revoke failed: "+detail)
			}
			_ = tx.RecordStep("ssh_key_revoke", "ok", dev.SSHAlias)
			res.Steps = append(res.Steps, PlanStep{Name: "ssh_key_revoke", Status: "ok", Detail: dev.SSHAlias})
			if err := w.RemoveFile(sshConfPath); err != nil {
				return rollback("device_revoke_incomplete", "ssh config removal failed: "+err.Error())
			}
			_ = tx.RecordStep("ssh_config_remove", "ok", sshConfPath)
			res.Steps = append(res.Steps, PlanStep{Name: "ssh_config_remove", Status: "ok", Detail: sshConfPath})
		}
	}
	sshRevoked := true

	// Step 3 (MUST follow SSH revoke): revoke Tailscale node.
	tsRevoked := false
	if extTailnet {
		isListed, isGone := lookInTailnet(ctx, r, dev)
		if isListed {
			return pauseGate("tailscale_revoke", "external org tailnet node must be removed in the Tailscale admin console", "Remove "+dev.TailscaleName+" in "+dev.Tailnet+" then re-run minihost device remove "+dev.ID+" --apply", tailscaleMachinesURL)
		}
		if !isGone && dev.ShareMode != "" {
			return pauseGate("tailscale_revoke", "nobody saw that the Tailscale node is gone: a Tailscale client of this Mac is off or gave no answer", "End the share of "+dev.TailscaleName+", turn on each Tailscale client of this Mac, then re-run minihost device remove "+dev.ID+" --apply", tailscaleMachinesURL)
		}
		if !isGone {
			return pauseGate("tailscale_revoke", "nobody saw that the Tailscale node is gone: no Tailscale client of this Mac that is in "+dev.Tailnet+" gave an answer", "Remove "+dev.TailscaleName+" in "+dev.Tailnet+", turn on a Tailscale client of this Mac in that tailnet, then re-run minihost device remove "+dev.ID+" --apply", tailscaleMachinesURL)
		}
		tsRevoked = true
	} else {
		known, present := isTailscaleRevoked(ctx, r, tsAdmin, pTailnet, dev.Tailnet, dev.TailscaleName, dev.TailscaleIP)
		if known && !present {
			tsRevoked = true
		} else {
			tr := w.RunMutating(ctx, tsAdmin, "delete-device", dev.TailscaleName)
			if tr.Err == nil && tr.ExitCode == 0 {
				tsRevoked = true
			} else {
				detail := strings.TrimSpace(tr.Stderr + " " + tr.Stdout)
				if tr.ExitCode == ExitHumanGate || isHumanGateText(detail) || strings.Contains(detail, "tailscale-admin devices") {
					return pauseGate("tailscale_revoke", "Tailscale node removal requires console approval or 2FA", "Remove "+dev.TailscaleName+" at "+tailscaleMachinesURL+" then re-run minihost device remove "+dev.ID+" --apply", tailscaleMachinesURL)
				}
				return rollback("device_revoke_incomplete", "tailscale revoke failed: "+detail)
			}
		}
	}
	_ = tx.RecordStep("tailscale_revoke", "ok", dev.TailscaleName)
	res.Steps = append(res.Steps, PlanStep{Name: "tailscale_revoke", Status: "ok", Detail: dev.TailscaleName})

	postRevokeGate := func(step, actionDetail string) (*OpResult, int) {
		sshUser := dev.SSHUser
		if sshUser == "" {
			sshUser = "admin"
		}
		reAddRole := dev.Role
		if reAddRole == "" {
			reAddRole = "client"
		}
		reason := fmt.Sprintf("%s after the SSH key and Tailscale node were already revoked; local file restore cannot undo SSH key or Tailscale node revocation", actionDetail)
		finish := fmt.Sprintf("re-run minihost device remove %s --apply", dev.ID)
		if step == "runnerpool_rm" {
			rmArgs := []string{"node", "rm", rpName}
			if dev.RunnerpoolHub != "" {
				rmArgs = append(rmArgs, "--hub", dev.RunnerpoolHub)
			}
			rmArgs = append(rmArgs, "--json")
			finish = fmt.Sprintf("runnerpool %s && minihost device remove %s --apply", strings.Join(rmArgs, " "), dev.ID)
		} else if step == "manifest_archive" {
			finish = fmt.Sprintf("fix %s and re-run minihost device remove %s --apply", opts.ConfigPath, dev.ID)
		}
		cmd := fmt.Sprintf("To finish removal: %s; to bring the device back instead: re-enroll on Tailscale via tailscale up --hostname=%s, restore SSH access via ssh-copy-id %s@%s, then re-add with minihost device add %s --role %s --tailscale-name %s --ssh-alias %s --apply", finish, dev.TailscaleName, sshUser, dev.TailscaleName, dev.ID, reAddRole, dev.TailscaleName, dev.SSHAlias)
		return pauseGate(step, reason, cmd, tailscaleMachinesURL)
	}

	// Step 4: Remove Runnerpool node record (without --force).
	if rpEnrolled {
		rmArgs := []string{"node", "rm", rpName}
		if dev.RunnerpoolHub != "" {
			rmArgs = append(rmArgs, "--hub", dev.RunnerpoolHub)
		}
		rmArgs = append(rmArgs, "--json")
		rr := w.RunMutating(ctx, "runnerpool", rmArgs...)
		if rr.Err != nil || rr.ExitCode != 0 {
			detail := strings.TrimSpace(rr.Stderr + " " + rr.Stdout)
			if detail == "" && rr.Err != nil {
				detail = rr.Err.Error()
			}
			return postRevokeGate("runnerpool_rm", fmt.Sprintf("runnerpool node rm failed (%s)", detail))
		}
		_ = tx.RecordStep("runnerpool_rm", "ok", rpName)
		res.Steps = append(res.Steps, PlanStep{Name: "runnerpool_rm", Status: "ok", Detail: rpName})
	}

	// Step 5: Verify sm-device revoke_ok (I11) and archive entry.
	sr := Step(StateDraining, EventRevokeOK, SMContext{
		DeviceBusy: false, DeviceTailscaleRevoked: tsRevoked, DeviceSSHRevoked: sshRevoked,
	}, nil)
	if sr.After != StateRemoved || len(sr.Violations) > 0 {
		return rollback("device_revoke_incomplete", "revoke invariant failed: "+sr.Action)
	}
	if err := writeManifest(StateRemoved, now.UTC().Format(time.RFC3339)); err != nil {
		if sshRevoked && tsRevoked {
			return postRevokeGate("manifest_archive", fmt.Sprintf("manifest archive failed (%s)", err.Error()))
		}
		return rollback("device_revoke_incomplete", err.Error())
	}
	_ = tx.RecordStep("manifest_archive", "ok", "")
	_ = tx.SetStatus("committed", "")
	_ = tx.Release()
	res.FinalState = StateRemoved
	res.Message = "device removed and archived"
	res.Steps = append(res.Steps, PlanStep{Name: "manifest_archive", Status: "ok"})
	return res, ExitOK
}
