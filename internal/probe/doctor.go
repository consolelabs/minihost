package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/jobnames"
)

type DoctorOptions struct {
	Runner                                CmdRunner
	ConfigPath, RepoRoot, Home            string
	UserAgentsDir, RootDaemonDir, Section string
	VMTarget                              string
	ProbeTimeout                          time.Duration
	NoSudo, LoginItems                    bool
	Now                                   time.Time
}

type timeoutRunner struct {
	CmdRunner
	timeout time.Duration
}

func (t timeoutRunner) Run(ctx context.Context, name string, args ...string) CmdResult {
	c, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	return t.CmdRunner.Run(c, name, args...)
}

func (t timeoutRunner) HTTPGetStatus(ctx context.Context, url string) (int, error) {
	c, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	return t.CmdRunner.HTTPGetStatus(c, url)
}

type DoctorReport struct {
	SchemaVersion int             `json:"schema_version"`
	CheckedAt     string          `json:"checked_at"`
	Host          string          `json:"host"`
	VMTarget      string          `json:"vm_target,omitempty"`
	Section       string          `json:"section"`
	Summary       DoctorSummary   `json:"summary"`
	Findings      []DoctorFinding `json:"findings"`
	Errors        []string        `json:"errors"`
	NoSettings    bool            `json:"no_settings,omitempty"`
}

type DoctorSummary struct {
	Pass      int `json:"pass"`
	Warn      int `json:"warn"`
	Fail      int `json:"fail"`
	Skip      int `json:"skip"`
	VMSkipped int `json:"vm_skipped,omitempty"`
}

type DoctorFinding struct {
	Section string `json:"section"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
}

type findingFn func(section, name, status, code, msg string)

var validSections = map[string]bool{
	"all": true, "disks": true, "tailnet": true, "jobs": true, "rootwall": true,
	"codesign": true, "packages": true, "backups": true, "dotfiles": true, "littlesnitch": true, "secrets": true,
}

// DoctorRunLimit bounds a whole doctor run. Several probes in a row can each use their own limit up.
func DoctorRunLimit(perProbe time.Duration) time.Duration { return 4 * perProbe }

func CollectDoctor(ctx context.Context, cfg *config.Config, opts DoctorOptions) (*DoctorReport, int, error) {
	sec := defStr(opts.Section, "all")
	if !validSections[sec] {
		return nil, 2, fmt.Errorf("unknown doctor section %q", sec)
	}
	r := opts.Runner
	if r == nil {
		r = &OSRunner{EstateRootBin: cfg.RootWall.EstateRootBin}
	}
	pt := opts.ProbeTimeout
	if pt <= 0 {
		pt = 15 * time.Second
	}
	r = timeoutRunner{CmdRunner: r, timeout: pt}
	repo := repoRootFromConfig(opts.ConfigPath, opts.RepoRoot)
	userDir := defStr(opts.UserAgentsDir, filepath.Join(opts.Home, "Library", "LaunchAgents"))
	rootDir := defStr(opts.RootDaemonDir, "/Library/LaunchDaemons")
	// Each row names a job as it is installed now. The caller keeps its own list.
	live := *cfg
	live.Jobs = slices.Clone(cfg.Jobs)
	for i, j := range live.Jobs {
		dir := jobDir(j, userDir, rootDir)
		live.Jobs[i].Label = jobnames.Live(j.Label, func(l string) bool { st, _ := r.Stat(filepath.Join(dir, l+".plist")); return st.Exists })
	}
	cfg = &live
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rep := &DoctorReport{SchemaVersion: 1, CheckedAt: now.UTC().Format(time.RFC3339), Host: cfg.Host.Name, VMTarget: opts.VMTarget, Section: sec, Findings: []DoctorFinding{}, Errors: []string{}, NoSettings: cfg.NoSettings}
	groups := []struct {
		section string
		run     func(add findingFn, addErr func(string))
	}{
		{"disks", func(add findingFn, addErr func(string)) { checkDisks(ctx, r, cfg, opts.VMTarget, add, addErr) }},
		{"tailnet", func(add findingFn, addErr func(string)) {
			checkTailnet(ctx, r, cfg, add, addErr)
			checkIsolation(ctx, r, cfg, add)
		}},
		{"secrets", func(add findingFn, _ func(string)) { checkSecrets(ctx, r, cfg, opts.Home, add) }},
		{"jobs", func(add findingFn, addErr func(string)) {
			if gap := cfg.GuardGap(); gap != "" {
				add("jobs", config.HostToolsFile, "warn", "", gap)
			}
			for _, fault := range cfg.ProtectedFaults() {
				add("jobs", config.HostToolsFile, "warn", "", fault)
			}
			if lost := cfg.Lost(); len(lost) > 0 {
				add("jobs", config.HostToolsFile, "warn", "", "the file is not there, so nothing looks at what "+config.ManifestFile+" says about "+strings.Join(lost, ", "))
			}
			for _, name := range cfg.HostTools.Unknown() {
				add("jobs", config.HostToolsFile, "warn", "", "this CLI does not know the name "+name+", so nothing uses it")
			}
			for _, name := range cfg.HostTools.BadSay() {
				add("jobs", config.HostToolsFile, "warn", "", "the text "+name+" has a control character, an unknown word in braces, or one in quote marks, so a general text is shown")
			}
			checkJobs(ctx, r, cfg, opts.Home, userDir, rootDir, opts.LoginItems, add, addErr)
		}},
		{"rootwall", func(add findingFn, addErr func(string)) { checkRootWall(ctx, r, cfg, opts.NoSudo, add, addErr) }},
		{"codesign", func(add findingFn, addErr func(string)) { checkCodesign(ctx, r, cfg, userDir, rootDir, add, addErr) }},
		{"packages", func(add findingFn, _ func(string)) { checkPackages(r, cfg, repo, add) }},
		{"backups", func(add findingFn, _ func(string)) { checkBackups(ctx, r, cfg, opts.VMTarget, add) }},
		{"dotfiles", func(add findingFn, _ func(string)) { checkDotfiles(ctx, r, add) }},
		{"littlesnitch", func(add findingFn, _ func(string)) {
			if st, _ := r.Stat("/Applications/Little Snitch.app"); st.Exists {
				add("littlesnitch", "app-presence", "pass", "", "Little Snitch.app present (.xpl unread)")
			} else {
				add("littlesnitch", "app-presence", "warn", "", "Little Snitch.app not found")
			}
		}},
	}
	// The sections only read and share nothing, so they run side by side. Each keeps its own list, so the order stays.
	findings, errs := make([][]DoctorFinding, len(groups)), make([][]string, len(groups))
	var wg sync.WaitGroup
	for i, g := range groups {
		if sec != "all" && sec != g.section || cfg.NoSettings && g.section != "disks" { // nobody said how the rest should be
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			g.run(func(section, name, status, code, msg string) {
				if cfg.NoSettings && status == "skip" {
					return
				}
				findings[i] = append(findings[i], DoctorFinding{Section: section, Name: name, Status: status, Code: code, Message: msg})
			}, func(msg string) { errs[i] = append(errs[i], msg) })
		}()
	}
	wg.Wait()
	for i := range groups {
		rep.Findings = append(rep.Findings, findings[i]...)
		rep.Errors = append(rep.Errors, errs[i]...)
	}
	for _, f := range rep.Findings {
		switch f.Status {
		case "pass":
			rep.Summary.Pass++
		case "warn":
			rep.Summary.Warn++
		case "fail":
			rep.Summary.Fail++
		case "skip":
			rep.Summary.Skip++
		case "vm-skipped":
			rep.Summary.VMSkipped++
		}
	}
	sort.Strings(rep.Errors)
	if len(rep.Errors) > 0 {
		return rep, 2, nil
	}
	if rep.Summary.Fail > 0 || rep.Summary.Warn > 0 {
		return rep, 1, nil
	}
	return rep, 0, nil
}

func jobDir(j config.JobSpec, userDir, rootDir string) string {
	if j.Domain == "system" {
		return rootDir
	}
	return userDir
}

// addMissing says why a part was not asked: its script is gone, or this host has none.
func addMissing(cfg *config.Config, section, id, tool string, add findingFn) {
	if gone := cfg.Gone(tool); len(gone) > 0 {
		add(section, id, "fail", "", gone[0])
	} else {
		add(section, id, "skip", "", config.NotSetUp)
	}
}

// loadedJob asks for a host job by its old name. The answer holds the name that is loaded. No answer gets a row too.
func loadedJob(ctx context.Context, r CmdRunner, cfg *config.Config, section, label string, add findingFn) (miniJobStatus, bool) {
	script := cfg.Tool("jobs")
	if script == "" {
		addMissing(cfg, section, label, "jobs", add)
		return miniJobStatus{}, false
	}
	res := r.Run(ctx, "/bin/bash", script, "status", label)
	if res.Err != nil || res.ExitCode != 0 {
		add(section, label, "warn", "", fmt.Sprintf("no state for %s or %s: %s", label, jobnames.Other(label), defStr(strings.TrimSpace(res.Stderr), "mini-jobs status failed")))
		return miniJobStatus{}, false
	}
	p := parseMiniJobsStatus(ScrubLaunchctlEnv(res.Stdout))
	p.Label = defStr(p.Label, label)
	return p, true
}

func checkDisks(ctx context.Context, r CmdRunner, cfg *config.Config, vmTarget string, add findingFn, addErr func(string)) {
	if df := r.Run(ctx, "/bin/df", "-k", cfg.Storage.Internal.Mount); df.Err != nil {
		addErr("df probe failed: " + df.Err.Error())
		add("disks", "internal-capacity", "fail", "disk_missing", "df crashed on "+cfg.Storage.Internal.Mount)
	} else if df.ExitCode != 0 {
		add("disks", "internal-capacity", "fail", "disk_missing", "df failed on "+cfg.Storage.Internal.Mount)
	} else if pct := parseDFUsedPct(df.Stdout); pct >= cfg.Storage.Internal.MaxUsedPct {
		add("disks", "internal-capacity", "warn", "", fmt.Sprintf("%s is %d%% used (threshold <%d%%)", cfg.Storage.Internal.Mount, pct, cfg.Storage.Internal.MaxUsedPct))
	} else {
		add("disks", "internal-capacity", "pass", "", fmt.Sprintf("%s is %d%% used", cfg.Storage.Internal.Mount, pct))
	}
	fastID, fast := ThunderboltDisk(cfg)
	if fast == "" {
		fastID = "disk"
	}
	if vmTarget != "" {
		msg := "hardware-only check skipped on --vm-target " + vmTarget
		add("disks", fastID+"-link", "vm-skipped", "", msg)
		for _, ext := range cfg.Storage.External {
			add("disks", ext.ID+"-mount", "vm-skipped", "", msg)
		}
		return
	}
	dlc := HostDiskLinks(ctx, r.Run, cfg)
	code, fault := dlc.Fault(cfg)
	if dlc.NotRead != "" {
		addErr(dlc.NotRead)
	}
	switch {
	case dlc.NotSetUp || len(cfg.Gone("disk_links")) > 0:
		addMissing(cfg, "disks", "disk_links", "disk_links", add)
	case dlc.NotRead != "":
		add("disks", fastID+"-link", "warn", "", dlc.NotRead)
	case code != "":
		add("disks", fastID+"-link", "fail", code, fault)
	case fast == "" && needsThunderbolt(cfg):
		add("disks", fastID+"-link", "warn", "", "thunderbolt_volume in host-tools.toml does not name the one disk that disk-link-check judges")
	case fast == "":
		add("disks", fastID+"-link", "pass", "", "the settings name no disk that must be on Thunderbolt")
	default:
		add("disks", fastID+"-link", "pass", "", fast+" linked over Thunderbolt")
	}
	for _, ext := range cfg.Storage.External {
		di := r.Run(ctx, "/usr/sbin/diskutil", "info", "/Volumes/"+ext.Volume)
		if di.Err != nil {
			addErr("diskutil probe failed for " + ext.Volume + ": " + di.Err.Error())
			add("disks", ext.ID+"-mount", "fail", "disk_missing", ext.Volume+" probe crashed")
			continue
		}
		if di.ExitCode != 0 {
			add("disks", ext.ID+"-mount", "fail", "disk_missing", ext.Volume+" is not mounted")
			continue
		}
		info := parseKV(di.Stdout)
		if ext.OwnersEnabled {
			if strings.EqualFold(info["Owners"], "Enabled") {
				add("disks", ext.ID+"-owners", "pass", "", ext.Volume+" Owners: Enabled")
			} else {
				add("disks", ext.ID+"-owners", "fail", "", ext.Volume+" Owners not enabled")
			}
		}
		if ext.Encrypted {
			if strings.EqualFold(info["Encryption"], "Yes") || strings.EqualFold(info["FileVault"], "Yes") {
				add("disks", ext.ID+"-encryption", "pass", "", ext.Volume+" encrypted")
			} else {
				add("disks", ext.ID+"-encryption", "warn", "", ext.Volume+" encryption not confirmed")
			}
		}
	}
}

func checkTailnet(ctx context.Context, r CmdRunner, cfg *config.Config, add findingFn, addErr func(string)) {
	// No other section asks these.
	for _, name := range []string{"router", "snapshot", "tailscale_admin", "tunnel"} {
		if len(cfg.Gone(name)) > 0 {
			addMissing(cfg, "tailnet", name, name, add)
		}
	}
	script := cfg.Tool("tailnet")
	if script == "" {
		addMissing(cfg, "tailnet", "tailnet", "tailnet", add)
		return
	}
	args := []string{script}
	if cfg.Network.Tailscale.PeerProbeIP != "" {
		args = append(args, cfg.Network.Tailscale.PeerProbeIP)
	}
	res := r.Run(ctx, "/bin/bash", args...)
	if res.Err != nil {
		addErr("mini-tailnet-doctor probe failed: " + res.Err.Error())
		add("tailnet", "mini-tailnet-doctor", "fail", "tailnet_down", res.Err.Error())
		return
	}
	seen := 0
	for _, line := range strings.Split(StripANSI(res.Stdout), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "✓ "):
			seen++
			add("tailnet", "check", "pass", "", strings.TrimSpace(strings.TrimPrefix(line, "✓ ")))
		case strings.HasPrefix(line, "! "):
			seen++
			add("tailnet", "check", "warn", "", strings.TrimSpace(strings.TrimPrefix(line, "! ")))
		case strings.HasPrefix(line, "✗ "):
			seen++
			add("tailnet", "check", "fail", "tailnet_down", strings.TrimSpace(strings.TrimPrefix(line, "✗ ")))
		}
	}
	if seen == 0 && res.ExitCode != 0 {
		add("tailnet", "mini-tailnet-doctor", "fail", "tailnet_down", fmt.Sprintf("exited %d", res.ExitCode))
	}
}

func checkSecrets(ctx context.Context, r CmdRunner, cfg *config.Config, home string, add findingFn) {
	oc := cfg.Secrets.OnePasswordConnect
	if oc.DaemonJob == "" {
		add("secrets", "1password-connect", "skip", "", config.NotSetUp)
	} else if p, ok := loadedJob(ctx, r, cfg, "secrets", oc.DaemonJob, add); ok && p.Running {
		add("secrets", p.Label, "pass", "", "running")
	} else if ok {
		add("secrets", p.Label, "fail", "", "not running ("+p.LastExitText+")")
	}
	for _, u := range []string{oc.LoopbackURL, oc.TailnetURL} {
		if u == "" {
			continue
		}
		u = strings.TrimSuffix(u, "/") + "/heartbeat"
		if why := cfg.BarredURL(u); why != "" {
			add("secrets", u, "fail", "barred", "not asked: "+why)
		} else if code, err := r.HTTPGetStatus(ctx, u); err != nil || code != 200 {
			add("secrets", u, "fail", "", fmt.Sprintf("expected 200, got %d (err=%v)", code, err))
		} else {
			add("secrets", u, "pass", "", "200 ok")
		}
	}
	for _, j := range cfg.Jobs {
		if j.HeartbeatFile == "" || strings.HasPrefix(j.HeartbeatFile, "op://") {
			continue
		}
		if ps, err := r.Stat(expandPath(j.HeartbeatFile, home)); err != nil {
			add("secrets", j.Label+"-heartbeat", "skip", "", "stat failed (may be root-only)")
		} else if ps.Exists {
			add("secrets", j.Label+"-heartbeat", "pass", "", "heartbeat file present (contents unread)")
		} else {
			add("secrets", j.Label+"-heartbeat", "warn", "", "heartbeat file missing: "+j.HeartbeatFile)
		}
	}
}

func checkJobs(ctx context.Context, r CmdRunner, cfg *config.Config, home, userDir, rootDir string, loginItems bool, add findingFn, addErr func(string)) {
	if bad := jobnames.Problem(); bad != "" {
		add("jobs", jobnames.File, "fail", "", bad)
	}
	if script := cfg.Tool("duplicate_jobs"); script == "" {
		addMissing(cfg, "jobs", "duplicate_jobs", "duplicate_jobs", add)
	} else if dj := r.Run(ctx, script); dj.Err != nil {
		addErr("duplicate-jobs probe failed: " + dj.Err.Error())
		add("jobs", "duplicate-jobs", "fail", "", dj.Err.Error())
	} else if dj.ExitCode == 1 || strings.Contains(dj.Stdout, "DUPLICATE ") {
		add("jobs", "duplicate-jobs", "fail", "duplicate_job", strings.TrimSpace(dj.Stdout))
	} else if dj.ExitCode != 0 {
		add("jobs", "duplicate-jobs", "warn", "", fmt.Sprintf("exited %d", dj.ExitCode))
	} else {
		add("jobs", "duplicate-jobs", "pass", "", strings.TrimSpace(dj.Stdout))
	}
	if script := cfg.Tool("job_systems"); script == "" {
		addMissing(cfg, "jobs", "job_systems", "job_systems", add)
	} else if js := r.Run(ctx, "/bin/bash", script, "check"); js.Err != nil {
		addErr("job-systems probe failed: " + js.Err.Error())
		add("jobs", "job-systems", "warn", "", js.Err.Error())
	} else if js.ExitCode != 0 {
		add("jobs", "job-systems", "warn", "", strings.TrimSpace(js.Stderr+js.Stdout))
	} else {
		add("jobs", "job-systems", "pass", "", "systems.json check ok")
	}
	if entries, err := r.ReadDir(rootDir); err == nil {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".prev") || strings.HasSuffix(e.Name(), ".retired") {
				add("jobs", e.Name(), "warn", "stale_plist_leftover", filepath.Join(rootDir, e.Name()))
			}
		}
	}
	managed := map[string]bool{}
	for _, j := range cfg.Jobs {
		managed[j.Label] = true
	}
	if b, err := r.ReadFile(cfg.Tool("systems")); err == nil {
		var doc struct{ Jobs map[string]string }
		if json.Unmarshal(b, &doc) == nil {
			for lbl := range doc.Jobs {
				managed[lbl] = true
			}
		}
	}
	delete(managed, "") // a job with one name has "" as its second name
	unlisted := 0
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
			if managed[lbl] || managed[jobnames.Other(lbl)] || isAllowlisted(lbl, cfg.UnmanagedAllowlist.Prefixes, cfg.UnmanagedAllowlist.Labels) {
				continue
			}
			unlisted++
			add("jobs", "unmanaged:"+lbl, "warn", "", "not in minihost.toml, systems.json, or unmanaged_allowlist")
		}
	}
	if unlisted == 0 {
		add("jobs", "allowlist", "pass", "", "all inspected plists covered by registry or allowlist")
	}
	if loginItems && cfg.HostTools == nil {
		add("jobs", "login-items", "skip", "", config.NotSetUp)
	} else if loginItems {
		if inv := r.Run(ctx, "/usr/bin/env", "python3", filepath.Join(cfg.StateDir(home), "inventory.py")); inv.Err != nil || inv.ExitCode != 0 {
			add("jobs", "login-items", "warn", "", "inventory.py failed")
		} else {
			add("jobs", "login-items", "pass", "", "login items scraped")
		}
	}
}

func isAllowlisted(label string, prefixes, labels []string) bool {
	for _, l := range labels {
		if label == l {
			return true
		}
	}
	for _, p := range prefixes {
		if strings.HasPrefix(label, p) {
			return true
		}
	}
	return false
}

func checkRootWall(ctx context.Context, r CmdRunner, cfg *config.Config, noSudo bool, add findingFn, addErr func(string)) {
	checkPath := func(p string) PathStat {
		st, err := r.Stat(p)
		if err != nil || !st.Exists {
			add("rootwall", p, "skip", "", "path unavailable")
			return PathStat{}
		}
		if st.IsSymlink || st.UID != 0 || st.Mode&0o022 != 0 {
			add("rootwall", p, "fail", "root_wall_gap", fmt.Sprintf("uid=%d mode=%o symlink=%v", st.UID, st.Mode, st.IsSymlink))
		} else {
			add("rootwall", p, "pass", "", fmt.Sprintf("root-owned mode=%o", st.Mode))
		}
		return st
	}
	if st := checkPath(cfg.RootWall.LibexecDir); st.IsDir {
		if entries, err := r.ReadDir(cfg.RootWall.LibexecDir); err == nil {
			for _, e := range entries {
				sub := filepath.Join(cfg.RootWall.LibexecDir, e.Name())
				ss, _ := r.Stat(sub)
				if !ss.Exists {
					continue
				}
				if ss.IsDir && ss.Mode == 0o700 {
					if _, derr := r.ReadDir(sub); errors.Is(derr, os.ErrPermission) {
						add("rootwall", sub, "skip", "", "root-only 0700 dir, skipped without root")
						continue
					}
				}
				if ss.IsSymlink || ss.UID != 0 || ss.Mode&0o022 != 0 {
					add("rootwall", sub, "fail", "root_wall_gap", fmt.Sprintf("uid=%d mode=%o symlink=%v", ss.UID, ss.Mode, ss.IsSymlink))
				}
			}
		}
	}
	checkPath(cfg.RootWall.LogDir)
	checkPath(cfg.RootWall.EstateRootBin)
	checkManifest := func() {
		path := cfg.Tool("root_manifest")
		if path == "" {
			add("rootwall", "root_manifest", "skip", "", config.NotSetUp)
			return
		}
		b, err := r.ReadFile(path)
		if err != nil || len(strings.TrimSpace(string(b))) == 0 {
			add("rootwall", "payloads.manifest", "warn", "", "could not read git payloads.manifest")
		} else {
			add("rootwall", "payloads.manifest", "pass", "", "git payloads.manifest readable")
		}
	}
	if noSudo {
		add("rootwall", "estate-root-verify", "warn", "", "skipped sudo -n estate-root verify (--no-sudo)")
		checkManifest()
		return
	}
	res := r.Run(ctx, "sudo", "-n", cfg.RootWall.EstateRootBin, "verify")
	if res.Err != nil {
		addErr("estate-root verify probe failed: " + res.Err.Error())
		add("rootwall", "estate-root-verify", "warn", "estate_root_denied", "sudo -n estate-root verify failed: "+res.Err.Error())
		checkManifest()
		return
	}
	if res.ExitCode != 0 {
		add("rootwall", "estate-root-verify", "warn", "estate_root_denied", "sudo -n estate-root verify unavailable")
		checkManifest()
		return
	}
	drifts := 0
	for _, line := range strings.Split(res.Stdout, "\n") {
		l := strings.TrimSpace(line)
		if l != "" && (strings.Contains(l, "MISMATCH") || strings.Contains(l, "not a pinned") || strings.Contains(l, "grant window open") || (strings.Contains(l, " live ") && !strings.Contains(l, "live current") && !strings.Contains(l, "(pinned)"))) {
			drifts++
			add("rootwall", "estate-root-verify", "warn", "", l)
		}
	}
	if drifts == 0 {
		add("rootwall", "estate-root-verify", "pass", "", "all estate-root payloads pinned and current")
	}
}

func checkCodesign(ctx context.Context, r CmdRunner, cfg *config.Config, userDir, rootDir string, add findingFn, addErr func(string)) {
	for _, c := range cfg.Checks {
		if c.Kind != "codesign" {
			continue
		}
		if st, err := r.Stat(c.Path); err == nil && !st.Exists {
			add("codesign", c.Name, "fail", "not_installed", "not installed: "+c.Path)
			continue
		}
		v := r.Run(ctx, "/usr/bin/codesign", "--verify", "--strict", c.Path)
		if v.Err != nil {
			addErr("codesign probe failed for " + c.Path + ": " + v.Err.Error())
			add("codesign", c.Name, "fail", "bad_codesign", "codesign verify crashed for "+c.Path)
			continue
		}
		if v.ExitCode != 0 {
			add("codesign", c.Name, "fail", "bad_codesign", "codesign verify failed for "+c.Path)
			continue
		}
		dv := r.Run(ctx, "/usr/bin/codesign", "-dv", c.Path)
		// Without a team in the settings nobody can say that the right one signed it.
		if signed := slices.ContainsFunc(strings.Split(dv.Stdout+"\n"+dv.Stderr, "\n"), func(l string) bool { return strings.TrimSpace(l) == "TeamIdentifier="+c.TeamID }); c.TeamID == "" || dv.Err != nil || dv.ExitCode != 0 || !signed {
			add("codesign", c.Name, "fail", "bad_codesign", c.Path+" missing TeamIdentifier="+c.TeamID)
		} else {
			add("codesign", c.Name, "pass", "", c.Path+" signed by "+c.TeamID)
		}
	}
	for _, j := range cfg.Jobs {
		if j.Packaging != "app-starter" {
			continue
		}
		name, dir := j.Label+"-bundle-id", jobDir(j, userDir, rootDir)
		b, err := r.ReadFile(filepath.Join(dir, j.Label+".plist"))
		if m := ReadPlistMeta(b); errors.Is(err, os.ErrNotExist) {
			names := strings.TrimSuffix(j.Label+" or "+jobnames.Other(j.Label), " or ")
			add("codesign", name, "warn", "", "no plist for "+names+" in "+dir)
		} else if err != nil {
			add("codesign", name, "warn", "", "plist not read: "+err.Error())
		} else if len(m.AssociatedBundleIdentifiers) > 0 {
			add("codesign", name, "pass", "", m.AssociatedBundleIdentifiers[0])
		} else if j.AssociatedBundleID != "" {
			add("codesign", name, "warn", "", "plist has no AssociatedBundleIdentifiers, minihost.toml wants "+j.AssociatedBundleID)
		}
	}
}

func checkPackages(r CmdRunner, cfg *config.Config, repo string, add findingFn) {
	if st, _ := r.Stat("/opt/homebrew/bin/brew"); st.Exists {
		add("packages", "brew", "pass", "", "brew present")
	} else {
		add("packages", "brew", "warn", "", "/opt/homebrew/bin/brew missing")
	}
	if locks, err := r.ReadDir("/opt/homebrew/var/homebrew/locks"); err == nil {
		held := 0
		for _, e := range locks {
			if f, oerr := os.Open(filepath.Join("/opt/homebrew/var/homebrew/locks", e.Name())); oerr == nil && !e.IsDir() {
				if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
					held++
				} else {
					_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				}
				_ = f.Close()
			}
		}
		if held > 0 {
			add("packages", "brew-locks", "warn", "brew_lock_held", fmt.Sprintf("%d active brew locks", held))
		} else {
			add("packages", "brew-locks", "pass", "", "no active brew locks")
		}
	}
	for _, f := range cfg.Packages.BrewFormulae {
		if st, _ := r.Stat(filepath.Join("/opt/homebrew/opt", filepath.Base(f))); !st.Exists {
			add("packages", "formula:"+f, "warn", "", "not found in /opt/homebrew/opt")
		}
	}
	for _, one := range [][2]string{{"agent_pins", cfg.Packages.AgentPinsFile}, {"ollama_models", cfg.Packages.OllamaPins}} {
		p := one[1]
		if p == "" {
			continue
		}
		if cfg.Path(one[0]) == "" {
			add("packages", p, "skip", "", config.NotSetUp)
		} else if st, _ := r.Stat(filepath.Join(repo, p)); st.Exists {
			add("packages", p, "pass", "", "pins file present")
		} else {
			add("packages", p, "warn", "", "pins file missing")
		}
	}
}

func checkBackups(ctx context.Context, r CmdRunner, cfg *config.Config, vmTarget string, add findingFn) {
	if cfg.HostTools == nil || cfg.RootWall.LibexecDir == "" {
		add("backups", "backup-runner", "skip", "", config.NotSetUp)
	} else if br := r.Run(ctx, filepath.Join(cfg.RootWall.LibexecDir, "backup/backup-runner"), "status"); br.Err != nil || br.ExitCode != 0 {
		add("backups", "backup-runner", "warn", "", "backup-runner status unavailable")
	} else {
		add("backups", "backup-runner", "pass", "", "backup-runner status ok")
	}
	if p, ok := loadedJob(ctx, r, cfg, "backups", "so.console.minihost.backup", add); ok {
		add("backups", p.Label, "pass", "", defStr(p.LastExitText, "loaded"))
	}
	if cfg.Backup.ResticRepo != "" {
		if vmTarget != "" {
			add("backups", "restic-repo", "vm-skipped", "", "hardware-only check skipped on --vm-target "+vmTarget)
		} else if st, _ := r.Stat(cfg.Backup.ResticRepo); st.Exists {
			add("backups", "restic-repo", "pass", "", cfg.Backup.ResticRepo+" present")
		} else {
			add("backups", "restic-repo", "skip", "", "restic repo not readable or unmounted")
		}
	}
}

func checkDotfiles(ctx context.Context, r CmdRunner, add findingFn) {
	res := r.Run(ctx, "chezmoi", "status")
	if res.Err != nil {
		add("dotfiles", "chezmoi", "skip", "", "chezmoi unavailable")
	} else if tr := strings.TrimSpace(res.Stdout); tr == "" {
		add("dotfiles", "chezmoi", "pass", "", "clean")
	} else {
		add("dotfiles", "chezmoi", "warn", "", fmt.Sprintf("%d drifted entries", len(strings.Split(tr, "\n"))))
	}
}
