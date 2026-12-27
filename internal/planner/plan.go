package planner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/jobnames"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/starter"
)

type Options struct {
	Runner        probe.CmdRunner
	ConfigPath    string
	RepoRoot      string
	Home          string
	UserAgentsDir string
	RootDaemonDir string
	Target        string
	Now           time.Time
}

type Plan struct {
	SchemaVersion     int        `json:"schema_version"`
	GeneratedAt       string     `json:"generated_at"`
	PlanID            string     `json:"plan_id"`
	Host              string     `json:"host"`
	Target            string     `json:"target"`
	DiffEmpty         bool       `json:"diff_empty"`
	DuplicateRootSlot bool       `json:"duplicate_root_slot"`
	RefusalCode       string     `json:"refusal_code,omitempty"`
	Steps             []PlanStep `json:"steps"`
	Notes             []PlanStep `json:"notes,omitempty"` // what changes only how macOS shows a job, and only a person can do. No work for today
	IgnoredUnmanaged  []string   `json:"ignored_unmanaged"`
	Errors            []string   `json:"errors"`
	// ErrorsOf has the same errors by the target that was planned.
	ErrorsOf   map[string][]string `json:"errors_of,omitempty"`
	NotSetUp   []string            `json:"not_set_up,omitempty"`  // names of host-tools.toml that this host does not have
	NoSettings bool                `json:"no_settings,omitempty"` // then nothing is ever planned
}

type PlanStep struct {
	ID              string `json:"id"`
	Target          string `json:"target"`
	Action          string `json:"action"`
	Subject         string `json:"subject"`
	Summary         string `json:"summary"`
	Privilege       string `json:"privilege"`
	EstateRootVerb  string `json:"estate_root_verb,omitempty"`
	RootSlot        string `json:"root_slot,omitempty"`
	RollbackKind    string `json:"rollback_kind"`
	RequiresBootout bool   `json:"requires_bootout"`
	CommandHint     string `json:"command_hint,omitempty"`
	Desired         string `json:"desired,omitempty"`
	Live            string `json:"live,omitempty"`

	SourceBytes   []byte `json:"-"`
	SourceSHA256  string `json:"source_sha256,omitempty"`
	StarterSHA256 string `json:"starter_sha256,omitempty"`
}

var (
	validTargets = map[string]bool{
		"all": true, "disks": true, "network": true, "users": true, "packages": true, "rootwall": true, "jobs": true,
	}
	targetRank = map[string]int{
		"disks": 0, "network": 1, "users": 2, "packages": 3, "rootwall": 4, "jobs": 5,
	}
	allowedEstateRootVerbs = map[string]bool{
		"install": true, "caddy-wall": true, "hb-url": true, "restic-stable": true,
		"setup": true, "job": true, "subjob": true, "mdutil": true, "tmutil-exclude": true, "run-reviewed": true,
	}
	ipv4LineRe = regexp.MustCompile(`^\s*0\s*:\s*([0-9]+\.[0-9]+\.[0-9]+\.[0-9]+)\s*$`)
)

func BuildPlan(ctx context.Context, cfg *config.Config, opts Options) (*Plan, int, error) {
	tgt := probe.DefStr(opts.Target, "all")
	if !validTargets[tgt] {
		return nil, 2, fmt.Errorf("unknown plan target %q", tgt)
	}
	r := opts.Runner
	if r == nil {
		r = &probe.OSRunner{EstateRootBin: cfg.RootWall.EstateRootBin}
	}
	repo := probe.RepoRootFromConfig(opts.ConfigPath, opts.RepoRoot)
	userDir := probe.DefStr(opts.UserAgentsDir, filepath.Join(opts.Home, "Library", "LaunchAgents"))
	rootDir := probe.DefStr(opts.RootDaemonDir, "/Library/LaunchDaemons")
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	p := &Plan{
		SchemaVersion:    1,
		GeneratedAt:      now.UTC().Format(time.RFC3339),
		Host:             cfg.Host.Name,
		Target:           tgt,
		Steps:            []PlanStep{},
		IgnoredUnmanaged: []string{},
		Errors:           []string{},
		ErrorsOf:         map[string][]string{},
	}
	if cfg.NoSettings {
		p.DiffEmpty, p.NoSettings = true, true
		return p, 0, nil
	}
	addStep := func(s PlanStep) { p.Steps = append(p.Steps, s) }
	addNote := func(s PlanStep) { s.ID = fmt.Sprintf("n%d", len(p.Notes)+1); p.Notes = append(p.Notes, s) }
	errOf := func(target string) func(string) {
		return func(msg string) {
			p.Errors, p.ErrorsOf[target] = append(p.Errors, msg), append(p.ErrorsOf[target], msg)
		}
	}
	want := func(name string) bool { return tgt == "all" || tgt == name }

	if want("disks") {
		p.NotSetUp = append(p.NotSetUp, cfg.NotSetUp("disk_links")...)
		planDisks(ctx, r, cfg, addStep, errOf("disks"))
	}
	if want("network") {
		p.NotSetUp = append(p.NotSetUp, cfg.NotSetUp("tailnet")...)
		for _, gone := range cfg.Gone("tailnet") {
			errOf("network")(gone)
		}
		planNetwork(ctx, r, cfg, addStep, errOf("network"))
	}
	if want("users") {
		planUsers(ctx, r, cfg, repo, addStep, errOf("users"))
	}
	if want("packages") {
		planPackages(r, cfg, repo, addStep)
	}
	if want("rootwall") {
		planRootWall(r, cfg, addStep)
	}
	if want("jobs") {
		p.NotSetUp = append(p.NotSetUp, cfg.NotSetUp("jobs", "root_manifest", "systems")...)
		for _, gone := range cfg.Gone("jobs") {
			errOf("jobs")(gone)
		}
		if bad := jobnames.Problem(); bad != "" {
			errOf("jobs")(bad) // apply stops on it: a job with an unknown second name looks missing
		}
		p.IgnoredUnmanaged = planJobs(ctx, r, cfg, repo, userDir, rootDir, probe.RunsPath(opts.Home), now, addStep, addNote, errOf("jobs"))
	}

	orderAndNumberSteps(p)
	sort.Strings(p.Errors)
	sort.Strings(p.IgnoredUnmanaged)

	seenSlots := map[string]bool{}
	for _, s := range p.Steps {
		if s.RootSlot == "" {
			continue
		}
		if seenSlots[s.RootSlot] {
			p.DuplicateRootSlot = true
			p.RefusalCode = "duplicate_root_slot"
			return p, 3, nil
		}
		seenSlots[s.RootSlot] = true
	}
	if len(p.Errors) > 0 {
		return p, 2, nil
	}
	p.DiffEmpty = len(p.Steps) == 0
	if p.DiffEmpty {
		return p, 0, nil
	}
	return p, 1, nil
}

func orderAndNumberSteps(p *Plan) {
	sort.SliceStable(p.Steps, func(i, j int) bool {
		ci := isCaddyStep(p.Steps[i])
		cj := isCaddyStep(p.Steps[j])
		if ci != cj {
			return !ci
		}
		ri, rj := targetRank[p.Steps[i].Target], targetRank[p.Steps[j].Target]
		if ri != rj {
			return ri < rj
		}
		if p.Steps[i].Subject != p.Steps[j].Subject {
			return p.Steps[i].Subject < p.Steps[j].Subject
		}
		return p.Steps[i].Action < p.Steps[j].Action
	})
	for i := range p.Steps {
		p.Steps[i].ID = fmt.Sprintf("s%d", i+1)
	}
	p.PlanID = ComputePlanID(p.Host, p.Target, p.Steps)
}

// ComputePlanID returns a deterministic content-based ID for a plan.
func ComputePlanID(host, target string, steps []PlanStep) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\n", host, target)
	for _, s := range steps {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%t\x00%s\x00%s\x00%s\n",
			s.ID, s.Target, s.Action, s.Subject, s.Privilege,
			s.EstateRootVerb, s.RootSlot, s.RollbackKind, s.RequiresBootout,
			s.CommandHint, s.Desired, s.Live)
	}
	return "plan-" + hex.EncodeToString(h.Sum(nil))[:16]
}

func sha256Full(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func sha256Short(b []byte) string {
	return sha256Full(b)[:23]
}

func desiredJobSpec(j config.JobSpec, bundleID, srcHash, starterPath, starterHash, reqTeam string) string {
	spec := fmt.Sprintf("domain=%s;pkg=%s;bundle=%s;src=%s", j.Domain, j.Packaging, bundleID, j.PlistSource)
	if srcHash != "" {
		spec += ";" + srcHash
	}
	if j.Packaging == "app-starter" {
		spec += fmt.Sprintf(";starter=%s;starter_sha256=%s;team=%s", starterPath, starterHash, reqTeam)
	}
	return spec
}

func isCaddyStep(s PlanStep) bool {
	return s.RollbackKind == "caddy-wall-self" || s.EstateRootVerb == "caddy-wall"
}

func planDisks(ctx context.Context, r probe.CmdRunner, cfg *config.Config, add func(PlanStep), addErr func(string)) {
	df := r.Run(ctx, "/bin/df", "-k", cfg.Storage.Internal.Mount)
	if df.Err != nil {
		addErr("df probe failed: " + df.Err.Error())
	} else if df.ExitCode != 0 {
		add(PlanStep{Target: "disks", Action: "mount_volume", Subject: cfg.Storage.Internal.Mount, Summary: "internal mount unreadable", Privilege: "human_gate", RollbackKind: "none", Desired: "mounted", Live: "unreadable"})
	} else if pct := probe.ParseDFUsedPct(df.Stdout); pct >= cfg.Storage.Internal.MaxUsedPct {
		add(PlanStep{
			Target: "disks", Action: "reclaim_internal_disk", Subject: cfg.Storage.Internal.Mount,
			Summary:   fmt.Sprintf("%s is %d%% used (threshold <%d%%)", cfg.Storage.Internal.Mount, pct, cfg.Storage.Internal.MaxUsedPct),
			Privilege: "human_gate", RollbackKind: "none", CommandHint: cfg.Say("reclaim_disk", "See what takes the space in System Settings, General, Storage"),
			Desired: fmt.Sprintf("<%d%%", cfg.Storage.Internal.MaxUsedPct), Live: fmt.Sprintf(">=%d%%", cfg.Storage.Internal.MaxUsedPct),
		})
	}
	// An unread table is a plan error: apply must not run on a disk link nobody saw.
	links := probe.HostDiskLinks(ctx, r.Run, cfg)
	if links.NotRead != "" {
		addErr(links.NotRead)
	}
	for _, ext := range cfg.Storage.External {
		volPath := "/Volumes/" + ext.Volume
		di := r.Run(ctx, "/usr/sbin/diskutil", "info", volPath)
		if di.Err != nil {
			addErr("diskutil probe failed for " + ext.Volume + ": " + di.Err.Error())
			continue
		}
		if di.ExitCode != 0 {
			add(PlanStep{Target: "disks", Action: "mount_volume", Subject: ext.Volume, Summary: ext.Volume + " is not mounted", Privilege: "human_gate", RollbackKind: "none", Desired: "mounted", Live: "unmounted"})
			continue
		}
		info := probe.ParseKV(di.Stdout)
		bus := probe.DefStr(links.Table[ext.Volume][0], info["Protocol"])
		if links.Judged() && !strings.EqualFold(bus, ext.RequiredBus) {
			add(PlanStep{Target: "disks", Action: "fix_disk_bus", Subject: ext.Volume, Summary: fmt.Sprintf("expected %s, got %s", ext.RequiredBus, bus), Privilege: "human_gate", RollbackKind: "none", Desired: ext.RequiredBus, Live: bus})
		}
		if ext.OwnersEnabled && !strings.EqualFold(info["Owners"], "Enabled") {
			add(PlanStep{
				Target: "disks", Action: "enable_volume_owners", Subject: ext.Volume,
				Summary: ext.Volume + " requires Owners: Enabled", Privilege: "human_gate", RollbackKind: "none",
				CommandHint: config.Command("", "sudo diskutil enableOwnership %s", volPath),
				Desired:     "Enabled", Live: probe.DefStr(info["Owners"], "Disabled"),
			})
		}
		if ext.Encrypted && !strings.EqualFold(info["FileVault"], "Yes") && !strings.EqualFold(info["Encryption"], "Yes") && !strings.EqualFold(info["Encrypted"], "Yes") {
			add(PlanStep{
				Target: "disks", Action: "enable_volume_encryption", Subject: ext.Volume,
				Summary: ext.Volume + " is not encrypted (expected encrypted APFS)", Privilege: "human_gate", RollbackKind: "none",
				Desired: "encrypted", Live: "unencrypted",
			})
		}
	}
}

func planNetwork(ctx context.Context, r probe.CmdRunner, cfg *config.Config, add func(PlanStep), addErr func(string)) {
	script := cfg.Tool("tailnet")
	args := []string{script}
	if cfg.Network.Tailscale.PeerProbeIP != "" {
		args = append(args, cfg.Network.Tailscale.PeerProbeIP)
	}
	var res probe.CmdResult
	if script != "" {
		res = r.Run(ctx, "/bin/bash", args...)
	}
	if script == "" {
		// Nobody asked, so no node is down.
	} else if res.Err != nil {
		addErr("mini-tailnet-doctor probe failed: " + res.Err.Error())
	} else {
		up, _, ar := probe.ParseTailnetOutput(res.Stdout)
		for _, n := range cfg.Network.Tailscale.Nodes {
			if !up[n.Name] {
				add(PlanStep{Target: "network", Action: "start_tailscale_node", Subject: n.Name, Summary: "This name of the Mac is not in Tailscale, or does not answer", Privilege: "human_gate", RollbackKind: "none", Desired: "up:" + n.ExpectedIP, Live: "down"})
			}
		}
		if ar {
			add(PlanStep{
				Target: "network", Action: "disable_accept_routes", Subject: "Tailscale.app",
				Summary: "accept-routes=true violates dual-tailnet invariant", Privilege: "user", RollbackKind: "none",
				CommandHint: "/Applications/Tailscale.app/Contents/MacOS/Tailscale set --accept-routes=false",
				Desired:     "accept-routes=false", Live: "accept-routes=true",
			})
		}
	}
	if cfg.Host.LANInterface != "" && cfg.Host.LANIP != "" {
		ipc := r.Run(ctx, "/usr/sbin/ipconfig", "getsummary", cfg.Host.LANInterface)
		if ipc.Err != nil {
			addErr("ipconfig probe failed: " + ipc.Err.Error())
		} else if ipc.ExitCode == 0 {
			if got := parseIPConfigIPv4(ipc.Stdout); got != "" && got != cfg.Host.LANIP {
				add(PlanStep{
					Target: "network", Action: "fix_lan_ip", Subject: cfg.Host.LANInterface,
					Summary: fmt.Sprintf("expected %s, got %s", cfg.Host.LANIP, got), Privilege: "human_gate", RollbackKind: "none",
					Desired: cfg.Host.LANIP, Live: got,
				})
			}
		}
	}
}

func parseIPConfigIPv4(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		if m := ipv4LineRe.FindStringSubmatch(line); len(m) == 2 {
			return m[1]
		}
	}
	return ""
}

func planUsers(ctx context.Context, r probe.CmdRunner, cfg *config.Config, repo string, add func(PlanStep), addErr func(string)) {
	users := make([]config.UserSpec, len(cfg.UserList))
	copy(users, cfg.UserList)
	sort.Slice(users, func(i, j int) bool { return users[i].Name < users[j].Name })
	for _, u := range users {
		name := u.Name
		var reasons []string
		ur := r.Run(ctx, "/usr/bin/dscl", ".", "-read", "/Users/"+name, "UniqueID", "PrimaryGroupID")
		if ur.Err != nil {
			addErr("dscl user probe failed for " + name + ": " + ur.Err.Error())
			continue
		}
		if ur.ExitCode != 0 {
			reasons = append(reasons, "user missing")
		} else {
			kv := probe.ParseKV(ur.Stdout)
			if u.UID > 0 && kv["UniqueID"] != strconv.Itoa(u.UID) {
				reasons = append(reasons, fmt.Sprintf("uid %s != %d", kv["UniqueID"], u.UID))
			}
			if u.GID > 0 && kv["PrimaryGroupID"] != strconv.Itoa(u.GID) {
				reasons = append(reasons, fmt.Sprintf("gid %s != %d", kv["PrimaryGroupID"], u.GID))
			}
		}
		if u.Group != "" {
			gr := r.Run(ctx, "/usr/bin/dscl", ".", "-read", "/Groups/"+u.Group, "PrimaryGroupID")
			if gr.Err != nil {
				addErr("dscl group probe failed for " + u.Group + ": " + gr.Err.Error())
				continue
			}
			if gr.ExitCode != 0 {
				reasons = append(reasons, "group "+u.Group+" missing")
			} else if u.GID > 0 && probe.ParseKV(gr.Stdout)["PrimaryGroupID"] != strconv.Itoa(u.GID) {
				reasons = append(reasons, fmt.Sprintf("group %s gid mismatch", u.Group))
			}
		}
		if st, err := r.Stat("/Users/" + name); err == nil {
			if !st.Exists {
				reasons = append(reasons, "home missing")
			} else if u.HomeMode != "" {
				if wantMode, perr := strconv.ParseUint(u.HomeMode, 8, 32); perr == nil && uint32(st.Mode) != uint32(wantMode) {
					reasons = append(reasons, fmt.Sprintf("home mode %04o != %04o", st.Mode, wantMode))
				}
			}
		}
		if len(reasons) > 0 {
			hint := ""
			if u.BootstrapCmd != "" {
				script := u.BootstrapCmd
				if !filepath.IsAbs(script) {
					script = filepath.Join(repo, script)
				}
				hint = config.Command("", "sudo bash %s", script)
			}
			add(PlanStep{
				Target: "users", Action: "bootstrap_user", Subject: name,
				Summary: strings.Join(reasons, "; "), Privilege: "human_gate", RollbackKind: "none", CommandHint: hint,
				Desired: fmt.Sprintf("uid=%d gid=%d group=%s mode=%s", u.UID, u.GID, u.Group, u.HomeMode),
				Live:    strings.Join(reasons, "; "),
			})
		}
	}
}

func planPackages(r probe.CmdRunner, cfg *config.Config, repo string, add func(PlanStep)) {
	for _, f := range cfg.Packages.BrewFormulae {
		if st, _ := r.Stat(filepath.Join("/opt/homebrew/opt", filepath.Base(f))); !st.Exists {
			add(PlanStep{
				Target: "packages", Action: "install_formula", Subject: f,
				Summary: "brew formula not installed", Privilege: "user", RollbackKind: "user-backup",
				CommandHint: "brew install " + f, Desired: "installed:" + f, Live: "absent",
			})
		}
	}
	for _, c := range cfg.Packages.BrewCasks {
		if st, _ := r.Stat(filepath.Join("/opt/homebrew/Caskroom", filepath.Base(c))); !st.Exists {
			add(PlanStep{
				Target: "packages", Action: "install_cask", Subject: c,
				Summary: "brew cask not installed", Privilege: "user", RollbackKind: "user-backup",
				CommandHint: "brew install --cask " + c, Desired: "installed:" + c, Live: "absent",
			})
		}
	}
	for _, one := range [][2]string{{"agent_pins", cfg.Packages.AgentPinsFile}, {"ollama_models", cfg.Packages.OllamaPins}} {
		p := one[1]
		if p == "" || cfg.Path(one[0]) == "" {
			continue // a host that never named one misses none
		}
		if st, _ := r.Stat(filepath.Join(repo, p)); !st.Exists {
			add(PlanStep{Target: "packages", Action: "restore_pins_file", Subject: p, Summary: "pins file missing", Privilege: "user", RollbackKind: "user-backup", Desired: "present:" + p, Live: "absent"})
		}
	}
}

// InstallRootHelperText says how the root helper of this host gets there.
func InstallRootHelperText(cfg *config.Config) string {
	return cfg.Say("install_root_helper", "Put the root helper of this Mac at "+cfg.RootWall.EstateRootBin+", owned by root:wheel with mode 0755. Until then Mini Host changes nothing that needs root")
}

func hardenText(cfg *config.Config, path string, link bool) string {
	const byHand = "This path has a control character in its name, so no command is shown. List its folder with ls -lB, then set the owner root:wheel and the mode by hand"
	other := config.Command(byHand, "sudo chown root:wheel %s && sudo chmod go-w %s", path, path)
	if link {
		other = config.Command(byHand, "Put the real file or folder in place of the link %s, owned by root:wheel and not writable by others", path)
	}
	return cfg.Say("harden_root_wall", other)
}

func planRootWall(r probe.CmdRunner, cfg *config.Config, add func(PlanStep)) {
	checkGap := func(p string) probe.PathStat {
		st, err := r.Stat(p)
		if err != nil {
			return probe.PathStat{}
		}
		if !st.Exists {
			return st
		}
		if st.IsSymlink || st.UID != 0 || st.Mode&0o022 != 0 {
			add(PlanStep{
				Target: "rootwall", Action: "harden_root_wall", Subject: p,
				Summary:   fmt.Sprintf("uid=%d mode=%o symlink=%v", st.UID, st.Mode, st.IsSymlink),
				Privilege: "human_gate", RollbackKind: "none",
				CommandHint: hardenText(cfg, p, st.IsSymlink),
				Desired:     "uid=0 mode&022=0 symlink=false",
				Live:        fmt.Sprintf("uid=%d mode=%o symlink=%v", st.UID, st.Mode, st.IsSymlink),
			})
		}
		return st
	}
	if st := checkGap(cfg.RootWall.LibexecDir); st.Exists && st.IsDir {
		if entries, err := r.ReadDir(cfg.RootWall.LibexecDir); err == nil {
			for _, e := range entries {
				sub := filepath.Join(cfg.RootWall.LibexecDir, e.Name())
				ss, serr := r.Stat(sub)
				if serr != nil || !ss.Exists {
					continue
				}
				if ss.IsDir && ss.Mode == 0o700 {
					if _, derr := r.ReadDir(sub); os.IsPermission(derr) {
						continue
					}
				}
				if ss.IsSymlink || ss.UID != 0 || ss.Mode&0o022 != 0 {
					add(PlanStep{
						Target: "rootwall", Action: "harden_root_wall", Subject: sub,
						Summary:   fmt.Sprintf("uid=%d mode=%o symlink=%v", ss.UID, ss.Mode, ss.IsSymlink),
						Privilege: "human_gate", RollbackKind: "none",
						CommandHint: hardenText(cfg, sub, ss.IsSymlink),
						Desired:     "uid=0 mode&022=0 symlink=false",
						Live:        fmt.Sprintf("uid=%d mode=%o symlink=%v", ss.UID, ss.Mode, ss.IsSymlink),
					})
				}
			}
		}
	}
	checkGap(cfg.RootWall.LogDir)
	erStat := checkGap(cfg.RootWall.EstateRootBin)
	if !erStat.Exists {
		add(PlanStep{
			Target: "rootwall", Action: "install_estate_root", Subject: cfg.RootWall.EstateRootBin,
			Summary: "estate-root dispatcher missing", Privilege: "human_gate", RollbackKind: "none",
			CommandHint: InstallRootHelperText(cfg),
			Desired:     "present:" + cfg.RootWall.EstateRootBin, Live: "absent",
		})
	}
}

func parsePayloadManifestSlots(data []byte) map[string]string {
	slots := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "revoked ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		slot, src := fields[0], fields[2]
		if strings.HasSuffix(slot, "-sudoers") {
			continue
		}
		if _, rel, ok := strings.Cut(src, ":"); ok { // the name of the repo, and the file in it
			slots[rel] = slot
		}
	}
	return slots
}

func planJobs(ctx context.Context, r probe.CmdRunner, cfg *config.Config, repo, userDir, rootDir, runsPath string, now time.Time, add, note func(PlanStep), addErr func(string)) []string {
	looping := probe.LoopProven(ctx, r, runsPath, now)
	// restart_job is kickstart -k, which would end a run that may be fine. So a job that runs now gets it only when it is
	// always on and proven to loop. status is stricter and can show a failure that has no step here. The history is read
	// only for a running always-on job with a bad exit.
	failed := func(id string, code int, running bool, plist []byte) bool {
		return code != 0 && (!running || (probe.ReadPlistMeta(plist).StartMode() == "always_on" && looping(id)))
	}
	manifestData, _ := r.ReadFile(cfg.Tool("root_manifest"))
	slotByPath := parsePayloadManifestSlots(manifestData)

	lcRes := r.Run(ctx, "/bin/launchctl", "list")
	if lcRes.Err != nil {
		addErr("launchctl list probe failed: " + lcRes.Err.Error())
	}
	lcMap := probe.ParseLaunchctlList(lcRes.Stdout)

	managed := map[string]bool{}
	if b, err := r.ReadFile(cfg.Tool("systems")); err == nil {
		var doc struct{ Jobs map[string]string }
		if json.Unmarshal(b, &doc) == nil {
			for lbl := range doc.Jobs {
				managed[lbl] = true
			}
		}
	}
	mjBin := cfg.Tool("jobs")

	for lbl := range managed {
		managed[jobnames.Other(lbl)] = true
	}
	for _, j := range cfg.Jobs {
		managed[j.Label], managed[jobnames.Other(j.Label)] = true, true
		isRoot := j.Domain == "system"
		liveDir := userDir
		if isRoot {
			liveDir = rootDir
		}
		wantLabel := j.Label
		j.Label = jobnames.Live(j.Label, func(l string) bool { _, err := r.ReadFile(filepath.Join(liveDir, l+".plist")); return err == nil })
		priv, erVerb, rootSlot, rbKind := classifyJob(j.Domain, j.EstateRootVerb, slotByPath[j.PlistSource])
		livePath := filepath.Join(liveDir, j.Label+".plist")
		liveBytes, liveErr := r.ReadFile(livePath)
		var wantBytes []byte
		var srcHash string
		if j.PlistSource != "" && !filepath.IsAbs(j.PlistSource) && !strings.HasPrefix(j.PlistSource, "~/") {
			var werr error
			wantBytes, werr = r.ReadFile(filepath.Join(repo, j.PlistSource))
			if werr != nil {
				srcHash = "missing"
			} else {
				srcHash = sha256Full(wantBytes)
			}
		}
		bundleID := j.AssociatedBundleID
		var starterPath, starterHash, reqTeam string
		if j.Packaging == "app-starter" {
			bundleID = probe.DefStr(j.AssociatedBundleID, probe.DefStr(cfg.App.BundleID, starter.DefaultBundleID))
			starterPath = probe.DefStr(cfg.App.StarterPath, starter.DefaultStarterPath)
			reqTeam = cfg.RootWall.RequiredTeam
			if sb, serr := r.ReadFile(starterPath); serr != nil {
				starterHash = "missing"
			} else {
				starterHash = sha256Full(sb)
			}
		}
		desired := desiredJobSpec(j, bundleID, srcHash, starterPath, starterHash, reqTeam)
		if liveErr != nil {
			add(PlanStep{
				Target: "jobs", Action: "stage_job", Subject: j.Label,
				Summary: "live plist missing at " + livePath, Privilege: priv,
				EstateRootVerb: erVerb, RootSlot: rootSlot, RollbackKind: rbKind, RequiresBootout: false,
				Desired: desired, Live: "absent",
				SourceBytes: append([]byte(nil), wantBytes...), SourceSHA256: srcHash, StarterSHA256: starterHash,
			})
			continue
		}
		if len(wantBytes) > 0 {
			reason, onlyShown := plistSemanticDrift(j.Label, j.Packaging, j.AssociatedBundleID, liveBytes, wantBytes)
			if onlyShown && priv == "human_gate" {
				note(PlanStep{Target: "jobs", Action: "update_job", Subject: j.Label, Summary: reason, Privilege: priv, RollbackKind: rbKind})
			} else if reason != "" {
				if j.Label != wantLabel { // the source still carries the other Label: applying it would undo the rename
					addErr(j.Label + ": " + reason + "; the config still names " + wantLabel + ", so nothing is planned")
					continue
				}
				add(PlanStep{
					Target: "jobs", Action: "update_job", Subject: j.Label,
					Summary: reason, Privilege: priv,
					EstateRootVerb: erVerb, RootSlot: rootSlot, RollbackKind: rbKind, RequiresBootout: true,
					Desired: desired, Live: sha256Short(liveBytes),
					SourceBytes: append([]byte(nil), wantBytes...), SourceSHA256: srcHash, StarterSHA256: starterHash,
				})
				continue
			}
		}
		if !isRoot {
			e, loaded := lcMap[j.Label]
			if !loaded {
				add(PlanStep{
					Target: "jobs", Action: "bootstrap_job", Subject: j.Label,
					Summary: "user LaunchAgent not loaded", Privilege: priv,
					RollbackKind: rbKind, RequiresBootout: false,
					Desired: "loaded:" + sha256Short(liveBytes), Live: "unloaded",
				})
			} else if failed("user:"+j.Label, e[1], e[0] >= 0, liveBytes) {
				add(PlanStep{
					Target: "jobs", Action: "restart_job", Subject: j.Label,
					Summary: fmt.Sprintf("user LaunchAgent last exit %d", e[1]), Privilege: priv,
					RollbackKind: rbKind, RequiresBootout: false,
					Desired: "running:exit=0", Live: "failed:" + sha256Short(liveBytes),
				})
			}
			continue
		}
		if mjBin == "" {
			continue
		}
		stRes := r.Run(ctx, "/bin/bash", mjBin, "status", j.Label)
		if stRes.Err != nil {
			addErr("mini-jobs status failed for " + j.Label + ": " + stRes.Err.Error())
			continue
		}
		if stRes.ExitCode == 0 {
			st := probe.ParseMiniJobsStatus(probe.ScrubLaunchctlEnv(stRes.Stdout))
			if st.LastExitCode != nil && failed("root:"+j.Label, *st.LastExitCode, st.Running, liveBytes) {
				rb := rbKind
				if priv == "estate-root" && rb == "estate-root-slot" {
					rb = "job-inverse"
				}
				add(PlanStep{
					Target: "jobs", Action: "restart_job", Subject: j.Label,
					Summary: fmt.Sprintf("root LaunchDaemon last exit %d", *st.LastExitCode), Privilege: priv,
					EstateRootVerb: erVerb, RootSlot: rootSlot, RollbackKind: rb, RequiresBootout: false,
					Desired: "running:exit=0", Live: "failed:" + sha256Short(liveBytes),
				})
			}
		}
	}

	ignoredSet := map[string]bool{}
	for _, dir := range []string{rootDir, userDir} {
		entries, err := r.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".plist") {
				continue
			}
			lbl := strings.TrimSuffix(e.Name(), ".plist")
			if managed[lbl] {
				continue
			}
			if probe.IsAllowlisted(lbl, cfg.UnmanagedAllowlist.Prefixes, cfg.UnmanagedAllowlist.Labels) {
				ignoredSet[lbl] = true
			}
		}
	}
	ignored := make([]string, 0, len(ignoredSet))
	for lbl := range ignoredSet {
		ignored = append(ignored, lbl)
	}
	return ignored
}

func classifyJob(domain, explicitVerb, manifestSlot string) (priv, erVerb, rootSlot, rbKind string) {
	if domain != "system" {
		return "user", "", "", "user-backup"
	}
	if explicitVerb == "caddy-wall" {
		return "estate-root", "caddy-wall", probe.DefStr(manifestSlot, "caddy-wall"), "caddy-wall-self"
	}
	if explicitVerb != "" && allowedEstateRootVerbs[explicitVerb] {
		if explicitVerb == "job" || explicitVerb == "subjob" {
			return "estate-root", explicitVerb, "", "job-inverse"
		}
		return "estate-root", explicitVerb, probe.DefStr(manifestSlot, explicitVerb), "estate-root-slot"
	}
	if manifestSlot != "" {
		return "estate-root", "install", manifestSlot, "estate-root-slot"
	}
	return "human_gate", "", "", "none"
}

// plistSemanticDrift says what differs. onlyShown: the job runs the same, macOS only shows it under another name in Login Items.
func plistSemanticDrift(label, packaging, wantBundleID string, liveBytes, wantBytes []byte) (reason string, onlyShown bool) {
	live := probe.ReadPlistMeta(liveBytes)
	want := probe.ReadPlistMeta(wantBytes)
	if len(want.ProgramArguments) > 0 {
		target := want.ProgramArguments[0]
		matched := false
		for _, arg := range live.ProgramArguments {
			if arg == target {
				matched = true
				break
			}
		}
		if !matched && len(live.ProgramArguments) > 0 && strings.Contains(live.ProgramArguments[0], "/libexec/jobs/"+label) {
			matched = true
		}
		if !matched {
			return "ProgramArguments diverged from manifest source", false
		}
	}
	if packaging == "app-starter" && wantBundleID != "" {
		found := false
		for _, b := range live.AssociatedBundleIdentifiers {
			if jobnames.SameApp(b, wantBundleID) {
				found = true
				break
			}
		}
		if !found {
			return "missing AssociatedBundleIdentifiers " + wantBundleID, true
		}
	}
	return "", false
}
