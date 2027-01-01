package device

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/probe"
)

const (
	brewTailscaleBin    = "/opt/homebrew/opt/tailscale/bin/tailscale"
	brewTailscaleSocket = "/var/run/tailscaled.socket"
	appTailscaleBin     = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
)

var (
	validDeviceIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	validAliasRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	validRoleSet    = map[string]bool{
		"host": true, "client": true, "runnerpool-node": true, "runnerpool-hub": true, "workstation": true,
	}
)

type tsPeer struct {
	HostName     string   `json:"HostName"`
	DNSName      string   `json:"DNSName"`
	TailscaleIPs []string `json:"TailscaleIPs"`
	Online       bool     `json:"Online"`
	Expired      bool     `json:"Expired"` // its key ended
	Tags         []string `json:"Tags"`
}

type tsStatus struct {
	BackendState   string                          `json:"BackendState"`
	Self           tsPeer                          `json:"Self"`
	Peer           map[string]tsPeer               `json:"Peer"`
	CurrentTailnet struct{ MagicDNSSuffix string } `json:"CurrentTailnet"`
}

// personalTailnet is the tailnet of this host, from its settings or from its own row in the devices. When nobody wrote it down, that of
// the other device counts as ours: then device remove takes the device off Tailscale, or stops, and never passes over it.
func personalTailnet(cfg *config.Config, other string) string {
	if cfg == nil {
		return other
	}
	for _, d := range cfg.Devices {
		if d.PrimaryHost {
			other = cmp.Or(d.Tailnet, other)
		}
	}
	return cmp.Or(cfg.Network.Tailscale.Tailnet, other)
}

func isValidOpRef(ref string) bool {
	return strings.HasPrefix(ref, "op://") && !strings.HasPrefix(ref, "op://TODO") // private-data: allow the form of a reference, it names no vault
}

func failRes(verb, id string, dryRun bool, st State, code, msg string, exit int) (*OpResult, int) {
	return &OpResult{
		SchemaVersion: 2, Verb: verb, DeviceID: id, DryRun: dryRun,
		InitialState: st, FinalState: st, ErrorCode: code, Message: msg, Steps: []PlanStep{},
	}, exit
}

func txErrorCode(err error) string {
	if errors.Is(err, ErrUnfinishedTx) {
		return "unfinished_tx_exists"
	}
	return "apply_lock_held"
}

func newPlanID(verb, id string, now time.Time) string {
	tag := strings.ReplaceAll(verb, " ", "-")
	return fmt.Sprintf("%s-%s-%s", tag, id, now.UTC().Format("20060102T150405Z"))
}

func findDevice(cfg *config.Config, id string) (config.DeviceSpec, bool) {
	for _, d := range cfg.Devices {
		if d.ID == id {
			return d, true
		}
	}
	return config.DeviceSpec{}, false
}

func hasRole(d config.DeviceSpec, role string) bool {
	if d.Role == role {
		return true
	}
	for _, r := range d.Roles {
		if r == role {
			return true
		}
	}
	return false
}

func peerShortName(p tsPeer) string {
	if p.DNSName != "" {
		if h, _, ok := strings.Cut(strings.TrimSuffix(p.DNSName, "."), "."); ok && h != "" {
			return strings.ToLower(h)
		}
	}
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p.HostName), " ", "-"))
}

// isPeer: the address, the full name or the short name is enough.
func isPeer(p tsPeer, tailnet, tsName, tsIP string) bool {
	return tsIP != "" && slices.Contains(p.TailscaleIPs, tsIP) ||
		tailnet != "" && strings.EqualFold(strings.TrimSuffix(p.DNSName, "."), strings.TrimSuffix(tsName+"."+tailnet, ".")) ||
		peerShortName(p) == strings.ToLower(tsName)
}

// probeTailscalePeer takes an entry whose key ended only when there is no other: a machine that joined again leaves it behind.
func probeTailscalePeer(ctx context.Context, r probe.CmdRunner, tailnet, tsName, tsIP string) (found, online bool, foundIP string) {
	isLive := false
	check := func(raw string) {
		if raw == "" {
			return
		}
		var st tsStatus
		if json.Unmarshal([]byte(raw), &st) != nil {
			return
		}
		for _, p := range st.Peer {
			if isPeer(p, tailnet, tsName, tsIP) {
				found, online, isLive = true, p.Online, !p.Expired
				if len(p.TailscaleIPs) > 0 {
					foundIP = p.TailscaleIPs[0]
				}
				if isLive {
					return
				}
			}
		}
	}
	if res := r.Run(ctx, brewTailscaleBin, "--socket", brewTailscaleSocket, "status", "--json"); res.Err == nil && res.ExitCode == 0 {
		check(res.Stdout)
	}
	if !isLive {
		if res := r.Run(ctx, appTailscaleBin, "status", "--json"); res.Err == nil && res.ExitCode == 0 {
			check(res.Stdout)
		}
	}
	return found, online, foundIP
}

func lookupTailscaleAdminIP(ctx context.Context, r probe.CmdRunner, tsAdminBin, tsName string) (found bool, ip string) {
	res := r.Run(ctx, tsAdminBin, "devices")
	if res.Err != nil || res.ExitCode != 0 || strings.TrimSpace(res.Stdout) == "" {
		return false, ""
	}
	want := strings.ToLower(tsName)
	for _, line := range strings.Split(res.Stdout, "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && strings.ToLower(f[1]) == want {
			return true, f[2]
		}
	}
	return false, ""
}

func isHumanGateText(s string) bool {
	l := strings.ToLower(s)
	for _, tok := range []string{"human_gate", "2fa", "approval", "permission denied", "host key verification failed", "sudo", "pf anchor", "physical"} {
		if strings.Contains(l, tok) {
			return true
		}
	}
	return false
}

func renderSSHConfig(d config.DeviceSpec) string {
	target := d.TailscaleName
	if d.TailscaleIP != "" {
		target = d.TailscaleIP
	} else if d.Tailnet != "" && !strings.Contains(d.TailscaleName, ".") {
		target = d.TailscaleName + "." + d.Tailnet
	}
	user := d.SSHUser
	if user == "" {
		user = "admin"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Managed by minihost device add (%s)\n", d.ID)
	if d.SSHKeyRef != "" {
		fmt.Fprintf(&b, "# ssh_key_ref: %s\n", d.SSHKeyRef)
	}
	fmt.Fprintf(&b, "Host %s\n  HostName %s\n  User %s\n  IdentitiesOnly yes\n  BatchMode yes\n", d.SSHAlias, target, user)
	return b.String()
}

type rpNodeDoc struct {
	Nodes []struct {
		Name      string `json:"name"`
		State     string `json:"state"`
		Connected bool   `json:"connected"`
		Capacity  struct {
			ActiveLeases []string `json:"active_leases"`
			Plan         struct {
				Groups map[string]struct {
					Running int `json:"running"`
				} `json:"groups"`
			} `json:"plan"`
		} `json:"capacity"`
		Telemetry struct {
			VMs []struct {
				State string `json:"state"`
			} `json:"vms"`
		} `json:"telemetry"`
	} `json:"nodes"`
}

func queryRunnerpoolNode(ctx context.Context, r probe.CmdRunner, hubURL string, names ...string) (enrolled, ready, busy bool, matchedName string) {
	args := []string{"node", "ls"}
	if hubURL != "" {
		args = append(args, "--hub", hubURL)
	}
	args = append(args, "--json")
	res := r.Run(ctx, "runnerpool", args...)
	if res.Err != nil || res.ExitCode != 0 || strings.TrimSpace(res.Stdout) == "" {
		return false, false, false, ""
	}
	var doc rpNodeDoc
	if json.Unmarshal([]byte(res.Stdout), &doc) != nil {
		return false, false, false, ""
	}
	want := map[string]bool{}
	for _, n := range names {
		if n != "" {
			want[strings.ToLower(n)] = true
		}
	}
	for _, n := range doc.Nodes {
		if !want[strings.ToLower(n.Name)] {
			continue
		}
		isBusy := strings.EqualFold(n.State, "busy") || len(n.Capacity.ActiveLeases) > 0
		for _, vm := range n.Telemetry.VMs {
			if strings.EqualFold(vm.State, "busy") {
				isBusy = true
			}
		}
		for _, g := range n.Capacity.Plan.Groups {
			if g.Running > 0 {
				isBusy = true
			}
		}
		return true, strings.EqualFold(n.State, "ready") && n.Connected, isBusy, n.Name
	}
	return false, false, false, ""
}

func AddDevice(ctx context.Context, cfg *config.Config, opts AddOptions) (*OpResult, int) {
	if opts.DryRun && opts.Apply {
		return failRes("device add", opts.ID, true, "", "usage_or_config", "--dry-run and --apply are mutually exclusive", ExitUsageOrConfig)
	}
	dryRun := !opts.Apply
	if opts.ID == "" || !validDeviceIDRe.MatchString(opts.ID) {
		return failRes("device add", opts.ID, dryRun, "", "usage_or_config", "device id must match ^[a-z0-9][a-z0-9-]*$", ExitUsageOrConfig)
	}
	if !validRoleSet[opts.Role] {
		return failRes("device add", opts.ID, dryRun, "", "usage_or_config", fmt.Sprintf("unknown device role %q", opts.Role), ExitUsageOrConfig)
	}
	if opts.TailscaleName == "" || opts.SSHAlias == "" || !validAliasRe.MatchString(opts.SSHAlias) || strings.Contains(opts.SSHAlias, "..") {
		return failRes("device add", opts.ID, dryRun, "", "usage_or_config", "--tailscale-name and safe --ssh-alias are required", ExitUsageOrConfig)
	}
	if opts.RunnerpoolJoin && opts.HubURL == "" {
		return failRes("device add", opts.ID, dryRun, "", "usage_or_config", "--hub is required with --runnerpool-join", ExitUsageOrConfig)
	}
	for _, s := range append([]string{opts.ID, opts.Role, opts.TailscaleName, opts.TailscaleIP, opts.Tailnet, opts.SSHAlias, opts.SSHUser, opts.SSHKeyRef, opts.AuthKeyRef, opts.HubURL}, opts.Tags...) {
		if err := config.ScanSecretsString(s); err != nil {
			return failRes("device add", opts.ID, dryRun, StatePlanned, "raw_secret_or_missing_op_ref", err.Error(), ExitUsageOrConfig)
		}
	}
	isBarred, badName := false, error(nil)
	if cfg != nil {
		isBarred, badName = cfg.CheckNewDevice(config.DeviceSpec{ID: opts.ID, TailscaleName: opts.TailscaleName, TailscaleIP: opts.TailscaleIP, SSHAlias: opts.SSHAlias, RunnerpoolHub: opts.HubURL})
	}
	if isBarred || cfg != nil && slices.ContainsFunc(opts.Tags, func(tag string) bool { return strings.EqualFold(tag, "tag:egress") }) {
		Step(StatePlanned, EventJoinStart, SMContext{DeviceAuthOpRef: true, DeviceIsolationViolation: true}, nil)
		return failRes("device add", opts.ID, dryRun, StatePlanned, "device_isolation_violation", "refused by an isolation rule: this machine is kept apart", ExitRefused)
	}
	if cfg == nil || cfg.HostTools == nil {
		return failRes("device add", opts.ID, dryRun, "", "usage_or_config", "there is no "+config.HostToolsFile+", so nobody knows which machines Mini Host must never connect to: write it next to minihost.toml with never_connect in [say]", ExitUsageOrConfig)
	}
	if badName != nil {
		return failRes("device add", opts.ID, dryRun, "", "usage_or_config", badName.Error(), ExitUsageOrConfig)
	}
	authRef := opts.AuthKeyRef
	if authRef == "" && cfg != nil {
		authRef = cfg.Network.Tailscale.AuthKeyRef
	}
	if !isValidOpRef(authRef) {
		_ = Step(StatePlanned, EventJoinStart, SMContext{DeviceAuthOpRef: false}, nil)
		return failRes("device add", opts.ID, dryRun, StatePlanned, "raw_secret_or_missing_op_ref", "tailscale auth key must be an op:// reference (not raw or op://TODO)", ExitUsageOrConfig) // private-data: allow the form of a reference, it names no vault
	}
	if opts.SSHKeyRef != "" && !isValidOpRef(opts.SSHKeyRef) {
		return failRes("device add", opts.ID, dryRun, StatePlanned, "raw_secret_or_missing_op_ref", "ssh_key_ref must be an op:// reference (not raw or op://TODO)", ExitUsageOrConfig) // private-data: allow the form of a reference, it names no vault
	}

	pTailnet := personalTailnet(cfg, opts.Tailnet)
	tailnet := opts.Tailnet
	if tailnet == "" {
		tailnet = pTailnet
	}
	sshUser := opts.SSHUser
	if sshUser == "" {
		sshUser = "admin"
	}
	curState := StatePlanned
	if existing, ok := findDevice(cfg, opts.ID); ok {
		switch State(existing.State) {
		case StateJoined, StateDraining:
			return failRes("device add", opts.ID, dryRun, State(existing.State), "device_already_exists", fmt.Sprintf("device %q already exists in state %s", opts.ID, existing.State), ExitRefused)
		case StateRemoved:
			curState = Step(StateRemoved, EventReplan, SMContext{}, nil).After
		case StateJoining:
			curState = StateJoining
		}
	}
	for _, d := range cfg.Devices {
		if d.ID == opts.ID || d.State == "removed" {
			continue
		}
		if d.SSHAlias == opts.SSHAlias || strings.EqualFold(d.SecondaryTS, opts.TailscaleName) || (strings.EqualFold(d.TailscaleName, opts.TailscaleName) && strings.EqualFold(d.Tailnet, tailnet)) {
			return failRes("device add", opts.ID, dryRun, curState, "device_already_exists", fmt.Sprintf("ssh_alias or tailscale_name conflicts with active device %q", d.ID), ExitRefused)
		}
	}
	if opts.Tx != nil {
		if err := opts.Tx.CheckReady(); err != nil {
			Step(StatePlanned, EventJoinStart, SMContext{DeviceAuthOpRef: true, MinihostLockHeld: errors.Is(err, ErrApplyLockHeld), UnfinishedTx: errors.Is(err, ErrUnfinishedTx)}, nil)
			return failRes("device add", opts.ID, dryRun, curState, txErrorCode(err), err.Error(), ExitRefused)
		}
	}
	spec := config.DeviceSpec{
		ID: opts.ID, Role: opts.Role, Roles: []string{opts.Role}, State: string(StatePlanned),
		Tailnet: tailnet, TailscaleName: opts.TailscaleName, TailscaleIP: opts.TailscaleIP,
		SSHAlias: opts.SSHAlias, SSHUser: sshUser, SSHKeyRef: opts.SSHKeyRef,
		Tags: opts.Tags, RunnerpoolHub: opts.HubURL, ExpectedServices: []string{},
	}
	if opts.RunnerpoolJoin {
		spec.ExpectedServices = []string{"so.console.runnerpool"}
	}
	// An older Runnerpool build still uses <prefix>.runnerpool-supervisor, so a known machine keeps its own setting.
	if existing, ok := findDevice(cfg, opts.ID); ok && len(existing.ExpectedServices) > 0 {
		spec.ExpectedServices = existing.ExpectedServices
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tsAdmin := opts.TailscaleAdminBin
	if tsAdmin == "" {
		if err := cfg.Need("tailscale_admin"); err != nil && tailnet == pTailnet {
			return failRes("device add", opts.ID, dryRun, curState, "script_missing", err.Error(), ExitRefused)
		}
		tsAdmin = cfg.Tool("tailscale_admin")
	}
	sshDir := filepath.Join(opts.Home, ".ssh", "config.d")
	sshConfPath := filepath.Join(sshDir, opts.SSHAlias+".conf")

	r, w := opts.Runner, opts.Writer
	if r == nil {
		r = &probe.OSRunner{}
	}
	if w == nil {
		w = &OSWriter{Cfg: cfg}
	}
	// Before the lock and the first write: the file that Load would refuse, and the machine that ssh would reach.
	if raw, err := w.ReadFile(opts.ConfigPath); err == nil {
		if _, err := UpsertDeviceInTOML(string(raw), spec, cfg.HostTools); err != nil {
			return failRes("device add", opts.ID, dryRun, curState, "usage_or_config", err.Error(), ExitUsageOrConfig)
		}
	}
	var warnings []string
	if isKnown, err := gate.CheckNew(ctx, r, cfg, spec); err != nil && (isKnown || !dryRun) {
		return failRes("device add", opts.ID, dryRun, curState, "device_isolation_violation", err.Error(), ExitRefused)
	} else if err != nil {
		warnings = append(warnings, err.Error())
	}

	known, _ := findDevice(cfg, opts.ID) // a planned device can have other names in the file
	kept := protectedAs(cfg, spec, known)
	if dryRun {
		if kept != "" {
			warnings = append(warnings, kept)
		}
		steps := []PlanStep{
			{Name: "manifest_plan", Status: "planned", Detail: "write [[devices]] entry with state=joining"},
			{Name: "tailscale_join", Status: "planned", Detail: "verify or enroll node using " + authRef, HumanGate: tailnet != pTailnet || len(opts.Tags) > 0, CommandHint: "tailscale-admin devices"},
			{Name: "ssh_config", Status: "planned", Detail: "write " + sshConfPath + " and probe BatchMode=yes"},
		}
		if opts.RunnerpoolJoin {
			steps = append(steps, PlanStep{Name: "runnerpool_join", Status: "planned", Detail: "runnerpool node add " + sshUser + "@" + opts.SSHAlias + " --hub-url " + opts.HubURL, HumanGate: true})
		}
		steps = append(steps, PlanStep{Name: "manifest_join", Status: "planned", Detail: "mark [[devices]] state=joined after probes pass"})
		return &OpResult{
			SchemaVersion: 2, Verb: "device add", DeviceID: opts.ID, DryRun: true,
			InitialState: curState, FinalState: StateJoined,
			Message: "dry-run only; pass --apply to execute", Steps: steps, Warnings: warnings,
		}, ExitOK
	}

	if kept != "" {
		return failRes("device add", opts.ID, false, curState, "device_is_protected", kept, ExitRefused)
	}
	if opts.Tx == nil {
		return failRes("device add", opts.ID, false, curState, "usage_or_config", "tx manager is required for --apply", ExitUsageOrConfig)
	}
	planID := newPlanID("device add", opts.ID, now)
	tx, err := opts.Tx.Acquire(planID, "device add", opts.ID)
	if err != nil {
		return failRes("device add", opts.ID, false, curState, txErrorCode(err), err.Error(), ExitRefused)
	}
	defer func() { _ = tx.Release() }()
	res := &OpResult{
		SchemaVersion: 2, Verb: "device add", DeviceID: opts.ID, PlanID: planID,
		InitialState: curState, FinalState: curState, Steps: []PlanStep{},
	}
	if err := tx.BackupFile(opts.ConfigPath); err != nil {
		_ = tx.SetStatus("failed", "backup_failed")
		_ = tx.Release()
		res.ErrorCode, res.Message = "backup_failed", err.Error()
		return res, ExitPartialOrRollback
	}
	_ = tx.BackupFile(sshConfPath)
	if curState == StatePlanned {
		curState = Step(StatePlanned, EventJoinStart, SMContext{DeviceAuthOpRef: true}, nil).After
	}
	res.FinalState = curState
	_ = tx.SetStatus("applying", "")

	nodeAdded := false
	rollback := func(code, msg string) (*OpResult, int) {
		_ = tx.SetStatus("rolling_back", code)
		Step(StateJoining, EventJoinFail, SMContext{}, nil)
		var rbErrs []string
		if nodeAdded {
			rmArgs := []string{"node", "rm", opts.ID}
			if opts.HubURL != "" {
				rmArgs = append(rmArgs, "--hub", opts.HubURL)
			}
			_ = w.RunMutating(ctx, "runnerpool", rmArgs...)
			res.Reverted = append(res.Reverted, "runnerpool_rm")
		}
		if err := tx.RestoreFile(sshConfPath, w); err != nil {
			rbErrs = append(rbErrs, "ssh config restore: "+err.Error())
		} else {
			res.Reverted = append(res.Reverted, "ssh_config")
		}
		if err := tx.RestoreFile(opts.ConfigPath, w); err != nil {
			rbErrs = append(rbErrs, "manifest restore: "+err.Error())
		} else {
			if raw, rerr := w.ReadFile(opts.ConfigPath); rerr == nil {
				if parsed, perr := config.Parse(string(raw)); perr == nil {
					if d, ok := findDevice(parsed, opts.ID); ok && d.State == string(StateJoining) {
						d.State = string(StatePlanned)
						if fixed, uerr := UpsertDeviceInTOML(string(raw), d, cfg.HostTools); uerr == nil {
							_ = w.WriteFileAtomic(opts.ConfigPath, []byte(fixed), 0o600)
						}
					}
				}
			}
			res.Reverted = append(res.Reverted, "manifest")
		}
		res.ErrorCode, res.Message, res.FinalState = code, msg, StatePlanned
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

	writeManifestState := func(st State) error {
		spec.State = string(st)
		raw, rerr := w.ReadFile(opts.ConfigPath)
		if rerr != nil {
			return rerr
		}
		updated, uerr := UpsertDeviceInTOML(string(raw), spec, cfg.HostTools)
		if uerr != nil {
			return uerr
		}
		return w.WriteFileAtomic(opts.ConfigPath, []byte(updated), 0o600)
	}
	if err := writeManifestState(StateJoining); err != nil {
		return rollback("device_join_unverified", err.Error())
	}
	_ = tx.RecordStep("manifest_joining", "ok", "")
	res.Steps = append(res.Steps, PlanStep{Name: "manifest_joining", Status: "ok"})

	pauseGate := func(step, reason, cmd, url string) (*OpResult, int) {
		Step(StateJoining, EventHumanGateHit, SMContext{}, nil)
		res.ErrorCode = "human_gate_required"
		res.Message = reason
		res.FinalState = StateJoining
		res.HumanGate = &HumanGateInfo{Step: step, Reason: reason, Command: cmd, URL: url}
		res.Steps = append(res.Steps, PlanStep{Name: step, Status: "human_gate", Detail: reason, HumanGate: true, CommandHint: cmd})
		_ = tx.RecordStep(step, "human_gate", reason)
		_ = tx.SetStatus("awaiting_human", res.ErrorCode)
		_ = tx.Release()
		return res, ExitHumanGate
	}

	// Step 1: Tailscale presence and optional set-ip.
	tsFound, tsOnline, tsDiscIP := probeTailscalePeer(ctx, r, tailnet, opts.TailscaleName, opts.TailscaleIP)
	if !tsFound && tailnet == pTailnet {
		tsFound, tsDiscIP = lookupTailscaleAdminIP(ctx, r, tsAdmin, opts.TailscaleName)
		tsOnline = tsFound
	}
	if _, err := netip.ParseAddr(tsDiscIP); err != nil && tsDiscIP != "" {
		return rollback("device_isolation_violation", fmt.Sprintf("Tailscale gives %q, which is no address, so nobody can tell whether it is barred", tsDiscIP))
	}
	if cfg.IsolatedAs(tsDiscIP) != "" {
		return rollback("device_isolation_violation", "the address that Tailscale gives belongs to a machine that is kept apart: "+tsDiscIP)
	}
	if !tsFound || !tsOnline {
		url := tailscaleMachinesURL
		if len(opts.Tags) > 0 {
			url = tailscaleACLsURL
		}
		cmd := fmt.Sprintf("tailscale up --hostname=%s --authkey=$(op read %s)", opts.TailscaleName, authRef)
		return pauseGate("tailscale_join", "Tailscale node is not enrolled or online; approve device and retry", cmd, url)
	}
	if opts.TailscaleIP == "" && tsDiscIP != "" {
		spec.TailscaleIP = tsDiscIP
	}
	if tailnet == pTailnet && opts.TailscaleIP != "" && tsDiscIP != "" && tsDiscIP != opts.TailscaleIP {
		sr := w.RunMutating(ctx, tsAdmin, "set-ip", opts.TailscaleName, opts.TailscaleIP)
		if sr.Err != nil || sr.ExitCode != 0 {
			return rollback("device_join_unverified", "tailscale-admin set-ip failed: "+strings.TrimSpace(sr.Stderr))
		}
	}
	_ = tx.RecordStep("tailscale_join", "ok", tsDiscIP)
	res.Steps = append(res.Steps, PlanStep{Name: "tailscale_join", Status: "ok", Detail: tsDiscIP})

	// Step 2: SSH config drop-in and non-interactive probe.
	if err := w.MkdirAll(sshDir, 0o700); err != nil {
		return rollback("device_join_unverified", err.Error())
	}
	if err := w.WriteFileAtomic(sshConfPath, []byte(renderSSHConfig(spec)), 0o600); err != nil {
		return rollback("device_join_unverified", err.Error())
	}
	if mainCfg, rerr := r.ReadFile(filepath.Join(opts.Home, ".ssh", "config")); rerr == nil && !strings.Contains(string(mainCfg), "config.d") {
		res.Warnings = append(res.Warnings, "~/.ssh/config is missing Include config.d/*")
	}
	// Once more, because the new file can lead ssh to another machine.
	if _, err := gate.CheckNew(ctx, r, cfg, spec); err != nil {
		return rollback("device_isolation_violation", err.Error())
	}
	sshRes := r.Run(ctx, "/usr/bin/ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", opts.SSHAlias, "true")
	if sshRes.Err != nil || sshRes.ExitCode != 0 {
		detail := strings.TrimSpace(sshRes.Stderr + " " + sshRes.Stdout)
		if isHumanGateText(detail) {
			return pauseGate("ssh_probe", "initial SSH key bootstrap or host key approval required", fmt.Sprintf("ssh-copy-id %s@%s", sshUser, opts.TailscaleName), "")
		}
		return rollback("device_join_unverified", "ssh probe failed: "+detail)
	}
	_ = tx.RecordStep("ssh_config", "ok", sshConfPath)
	res.Steps = append(res.Steps, PlanStep{Name: "ssh_config", Status: "ok", Detail: sshConfPath})

	// Step 3: Optional Runnerpool join.
	rpReady := false
	if opts.RunnerpoolJoin {
		_, rpReady, _, _ = queryRunnerpoolNode(ctx, r, opts.HubURL, opts.ID, opts.TailscaleName)
		if !rpReady {
			addArgs := []string{"node", "add", sshUser + "@" + opts.SSHAlias, "--hub-url", opts.HubURL, "--json"}
			if len(opts.Tags) > 0 {
				addArgs = append(addArgs, "--tags", strings.Join(opts.Tags, ","))
			}
			nodeAdded = true
			ar := w.RunMutating(ctx, "runnerpool", addArgs...)
			detail := strings.TrimSpace(ar.Stderr + " " + ar.Stdout)
			if ar.ExitCode == ExitHumanGate || isHumanGateText(detail) {
				nodeAdded = false
				return pauseGate("runnerpool_join", "Runnerpool join requires operator approval or remote pf setup", "runnerpool "+strings.Join(addArgs, " "), "")
			}
			if ar.Err != nil || ar.ExitCode != 0 {
				return rollback("device_join_unverified", "runnerpool node add failed: "+detail)
			}
			_, rpReady, _, _ = queryRunnerpoolNode(ctx, r, opts.HubURL, opts.ID, opts.TailscaleName)
		}
		_ = tx.RecordStep("runnerpool_join", "ok", opts.HubURL)
		res.Steps = append(res.Steps, PlanStep{Name: "runnerpool_join", Status: "ok", Detail: opts.HubURL})
	}

	// Step 4: Verify sm-device join_ok (I10) and commit.
	smCtx := SMContext{
		DeviceTailscaleReady:     tsFound && tsOnline,
		DeviceSSHReady:           true,
		DeviceRunnerpoolRequired: opts.RunnerpoolJoin,
		DeviceRunnerpoolReady:    rpReady,
	}
	sr := Step(StateJoining, EventJoinOK, smCtx, nil)
	if sr.After != StateJoined || len(sr.Violations) > 0 {
		return rollback("device_join_unverified", "join verification failed: "+sr.Action)
	}
	if err := writeManifestState(StateJoined); err != nil {
		return rollback("device_join_unverified", err.Error())
	}
	_ = tx.RecordStep("manifest_joined", "ok", "")
	_ = tx.SetStatus("committed", "")
	_ = tx.Release()
	res.FinalState = StateJoined
	res.Message = "device joined"
	res.Steps = append(res.Steps, PlanStep{Name: "manifest_joined", Status: "ok"})
	return res, ExitOK
}
