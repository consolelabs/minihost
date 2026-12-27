package upgrade

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

type Options struct {
	Reader            ReadRunner
	Mutator           Mutator
	Tx                TxManager
	ConfigPath        string
	RepoRoot          string
	Home              string
	StateDir          string
	Layer             string
	DryRun            bool
	Apply             bool
	SkipSnapshot      bool
	BrewOptDir        string
	BrewCaskDir       string
	BrewLocksDir      string
	OllamaManifestDir string
	Now               time.Time
	FaultHook         func(phase, stepID string) error
}

type BrewOutdatedItem struct {
	Name           string   `json:"name"`
	Kind           string   `json:"kind"`
	Installed      []string `json:"installed"`
	Current        string   `json:"current"`
	Pinned         bool     `json:"pinned"`
	PinnedVersion  string   `json:"pinned_version,omitempty"`
	Declared       bool     `json:"declared"`
	DeclaredTarget string   `json:"declared_target,omitempty"`
}

type BrewCheck struct {
	OutdatedDeclared   []BrewOutdatedItem `json:"outdated_declared"`
	OutdatedTransitive []BrewOutdatedItem `json:"outdated_transitive"`
	PinnedHeld         []BrewOutdatedItem `json:"pinned_held"`
	MissingTaps        []string           `json:"missing_taps"`
	MissingFormulae    []string           `json:"missing_formulae"`
	MissingCasks       []string           `json:"missing_casks"`
	LockHeld           bool               `json:"lock_held"`
	Warnings           []string           `json:"warnings"`
}

type AgentPinEntry struct {
	Name   string `json:"name"`
	Repo   string `json:"repo"`
	Pinned string `json:"pinned"`
	Hint   string `json:"hint"`
}

type AgentStatus struct {
	Name     string `json:"name"`
	Source   string `json:"source"`
	Current  string `json:"current"`
	Latest   string `json:"latest"`
	AheadBy  int    `json:"ahead_by,omitempty"`
	Risk     string `json:"risk"`
	Evidence string `json:"evidence,omitempty"`
	URL      string `json:"url,omitempty"`
	Hint     string `json:"hint,omitempty"`
	Status   string `json:"status"`
}

type AgentsCheck struct {
	Pins     []AgentPinEntry `json:"pins"`
	Items    []AgentStatus   `json:"items"`
	Warnings []string        `json:"warnings"`
}

type OllamaModelStatus struct {
	Model        string `json:"model"`
	Tag          string `json:"tag"`
	PinnedDigest string `json:"pinned_digest"`
	LiveDigest   string `json:"live_digest,omitempty"`
	Status       string `json:"status"`
	ManifestPath string `json:"manifest_path,omitempty"`
}

type OllamaCheck struct {
	Models   []OllamaModelStatus `json:"models"`
	Warnings []string            `json:"warnings"`
}

type MacOSCheck struct {
	UpdatesAvailable []string `json:"updates_available"`
	AutoOSLive       *bool    `json:"auto_os_live,omitempty"`
	AutoOSDesired    bool     `json:"auto_os_desired"`
	AutoOSDrift      bool     `json:"auto_os_drift"`
	Warnings         []string `json:"warnings"`
}

type CheckReport struct {
	Brew     *BrewCheck   `json:"brew,omitempty"`
	Agents   *AgentsCheck `json:"agents,omitempty"`
	Ollama   *OllamaCheck `json:"ollama,omitempty"`
	MacOS    *MacOSCheck  `json:"macos,omitempty"`
	Warnings []string     `json:"warnings"`
}

type stringList []string

func (s *stringList) UnmarshalJSON(b []byte) error {
	var arr []string
	if err := json.Unmarshal(b, &arr); err == nil {
		*s = arr
		return nil
	}
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		if one != "" {
			*s = []string{one}
		}
		return nil
	}
	return fmt.Errorf("expected string or []string, got %s", string(b))
}

var (
	allLayers   = []string{"brew", "agents", "ollama", "macos"}
	validLayers = map[string]bool{"brew": true, "agents": true, "ollama": true, "macos": true, "all": true}
	securityRe  = regexp.MustCompile(`(?i)cve-[0-9]|vulnerabilit|security (fix|patch|advisor|update|issue|hole|hardening)|remote code execution|(^|[^a-z])rce([^a-z]|$)|sandbox escape|privilege escalation|arbitrary code`)
	breakingRe  = regexp.MustCompile(`(?i)breaking change|breaking:|backward.?incompat|migration required|drop(ped|s)? support`)
	repoSlugRe  = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)
	shortSHARe  = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
	ollamaPinRe = regexp.MustCompile(`^([A-Za-z0-9._/-]+):([A-Za-z0-9._-]+)\s+#\s+(sha256:[0-9a-fA-F]{64})\b`)
	hermesVerRe = regexp.MustCompile(`^Hermes Agent v([0-9]+\.[0-9]+\.[0-9]+)`)
	swUpdateRe  = regexp.MustCompile(`^\s*\* `)
	brewReadEnv = []string{"HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1", "HOMEBREW_NO_ENV_HINTS=1"}
)

func ParseLayers(spec string) ([]string, error) {
	raw := strings.TrimSpace(spec)
	if raw == "" || raw == "all" {
		return append([]string(nil), allLayers...), nil
	}
	seen := map[string]bool{}
	out := []string{}
	for _, part := range strings.Split(raw, ",") {
		tok := strings.TrimSpace(part)
		if tok == "" || !validLayers[tok] {
			return nil, fmt.Errorf("unknown upgrade layer %q (expected brew, agents, ollama, macos, or all)", tok)
		}
		if tok == "all" {
			return append([]string(nil), allLayers...), nil
		}
		if !seen[tok] {
			seen[tok] = true
			out = append(out, tok)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty upgrade layer list")
	}
	return out, nil
}

func SanitizeEvidence(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune(" .,:;()+/_-", r) {
			b.WriteRune(r)
		}
	}
	clean := strings.TrimLeft(b.String(), " \t-")
	if len(clean) > 140 {
		clean = clean[:140]
	}
	return clean
}

func firstEvidence(notes string, re *regexp.Regexp) string {
	for _, line := range strings.Split(notes, "\n") {
		if re.MatchString(line) {
			return SanitizeEvidence(line)
		}
	}
	return ""
}

func ClassifyBump(notes string, untrusted bool) (string, string) {
	if securityRe.MatchString(notes) {
		return "security", firstEvidence(notes, securityRe)
	}
	if breakingRe.MatchString(notes) {
		return "breaking", firstEvidence(notes, breakingRe)
	}
	if untrusted {
		return "untrusted", ""
	}
	return "routine", ""
}

func ParseAgentPins(data []byte) ([]AgentPinEntry, error) {
	entries := []AgentPinEntry{}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 3 {
			return nil, fmt.Errorf("malformed agent-pins line: %q", line)
		}
		name := strings.TrimSpace(parts[0])
		repo := strings.TrimSpace(parts[1])
		pinned := strings.TrimSpace(parts[2])
		hint := ""
		if len(parts) >= 4 {
			hint = strings.TrimSpace(strings.Join(parts[3:], "|"))
		}
		if name == "" || !repoSlugRe.MatchString(repo) || !shortSHARe.MatchString(pinned) {
			return nil, fmt.Errorf("invalid agent-pins entry: %q", line)
		}
		entries = append(entries, AgentPinEntry{Name: name, Repo: repo, Pinned: pinned, Hint: hint})
	}
	return entries, nil
}

func ParseOllamaPins(data []byte) ([]OllamaModelStatus, error) {
	out := []OllamaModelStatus{}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := ollamaPinRe.FindStringSubmatch(line)
		if len(m) != 4 {
			return nil, fmt.Errorf("invalid ollama pin line: %q", line)
		}
		out = append(out, OllamaModelStatus{Model: m[1], Tag: m[2], PinnedDigest: m[3]})
	}
	return out, nil
}

func CollectChecks(ctx context.Context, cfg *config.Config, layers []string, opts Options) (*CheckReport, error) {
	r := opts.Reader
	if r == nil {
		r = NewOSReadRunner(cfg.RootWall.EstateRootBin)
	}
	repo := probe.RepoRootFromConfig(opts.ConfigPath, opts.RepoRoot)
	want := map[string]bool{}
	for _, l := range layers {
		want[l] = true
	}
	rep := &CheckReport{Warnings: []string{}}
	if want["brew"] {
		bc := checkBrew(ctx, r, cfg, opts)
		rep.Brew = bc
		rep.Warnings = append(rep.Warnings, bc.Warnings...)
	}
	if want["agents"] {
		ac, err := checkAgents(ctx, r, cfg, repo)
		if err != nil {
			return nil, err
		}
		rep.Agents = ac
		rep.Warnings = append(rep.Warnings, ac.Warnings...)
	}
	if want["ollama"] {
		oc, err := checkOllama(r, cfg, repo, opts)
		if err != nil {
			return nil, err
		}
		rep.Ollama = oc
		rep.Warnings = append(rep.Warnings, oc.Warnings...)
	}
	if want["macos"] {
		mc := checkMacOS(ctx, r, cfg)
		rep.MacOS = mc
		rep.Warnings = append(rep.Warnings, mc.Warnings...)
	}
	return rep, nil
}

func declaredIndex(items []string) (map[string]string, map[string]string) {
	exact, byBase := make(map[string]string, len(items)), make(map[string]string, len(items))
	for _, it := range items {
		exact[it] = it
		byBase[filepath.Base(it)] = it
	}
	return exact, byBase
}

func matchDeclared(name string, exact, byBase map[string]string) (string, bool) {
	if target, ok := exact[name]; ok {
		return target, true
	}
	if target, ok := byBase[filepath.Base(name)]; ok {
		return target, true
	}
	return "", false
}

func checkBrewLocks(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		fi, err := os.Lstat(p)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		locked := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil
		if !locked {
			_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		}
		_ = f.Close()
		if locked {
			return true
		}
	}
	return false
}

func checkBrew(ctx context.Context, r ReadRunner, cfg *config.Config, opts Options) *BrewCheck {
	optDir := probe.DefStr(opts.BrewOptDir, "/opt/homebrew/opt")
	caskDir := probe.DefStr(opts.BrewCaskDir, "/opt/homebrew/Caskroom")
	locksDir := probe.DefStr(opts.BrewLocksDir, "/opt/homebrew/var/homebrew/locks")
	_, isOS := r.(*OSReadRunner)
	lockHeld := false
	if opts.BrewLocksDir != "" || isOS {
		lockHeld = checkBrewLocks(locksDir)
	}
	bc := &BrewCheck{
		OutdatedDeclared:   []BrewOutdatedItem{},
		OutdatedTransitive: []BrewOutdatedItem{},
		PinnedHeld:         []BrewOutdatedItem{},
		MissingTaps:        []string{},
		MissingFormulae:    []string{},
		MissingCasks:       []string{},
		Warnings:           []string{},
		LockHeld:           lockHeld,
	}
	fExact, fBase := declaredIndex(cfg.Packages.BrewFormulae)
	cExact, cBase := declaredIndex(cfg.Packages.BrewCasks)
	for _, f := range cfg.Packages.BrewFormulae {
		if st, _ := r.Stat(filepath.Join(optDir, filepath.Base(f))); !st.Exists {
			bc.MissingFormulae = append(bc.MissingFormulae, f)
		}
	}
	for _, c := range cfg.Packages.BrewCasks {
		if st, _ := r.Stat(filepath.Join(caskDir, filepath.Base(c))); !st.Exists {
			bc.MissingCasks = append(bc.MissingCasks, c)
		}
	}
	if len(cfg.Packages.BrewTaps) > 0 {
		tapRes := r.RunRead(ctx, brewReadEnv, "/opt/homebrew/bin/brew", "tap")
		if tapRes.Err != nil || tapRes.ExitCode != 0 {
			bc.Warnings = append(bc.Warnings, "brew tap probe failed")
		} else {
			have := map[string]bool{}
			for _, line := range strings.Split(tapRes.Stdout, "\n") {
				if t := strings.TrimSpace(line); t != "" {
					have[t] = true
				}
			}
			for _, t := range cfg.Packages.BrewTaps {
				if !have[t] {
					bc.MissingTaps = append(bc.MissingTaps, t)
				}
			}
		}
	}
	res := r.RunRead(ctx, brewReadEnv, "/opt/homebrew/bin/brew", "outdated", "--json=v2")
	if res.Err != nil || res.ExitCode != 0 {
		bc.Warnings = append(bc.Warnings, "brew outdated probe failed")
		return bc
	}
	var doc struct {
		Formulae []struct {
			Name              string     `json:"name"`
			InstalledVersions stringList `json:"installed_versions"`
			CurrentVersion    string     `json:"current_version"`
			Pinned            bool       `json:"pinned"`
			PinnedVersion     string     `json:"pinned_version"`
		} `json:"formulae"`
		Casks []struct {
			Name              string     `json:"name"`
			InstalledVersions stringList `json:"installed_versions"`
			CurrentVersion    string     `json:"current_version"`
		} `json:"casks"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &doc); err != nil {
		bc.Warnings = append(bc.Warnings, "brew outdated JSON parse failed: "+err.Error())
		return bc
	}
	missingF := map[string]bool{}
	for _, f := range bc.MissingFormulae {
		missingF[f] = true
	}
	missingC := map[string]bool{}
	for _, c := range bc.MissingCasks {
		missingC[c] = true
	}
	for _, f := range doc.Formulae {
		target, declared := matchDeclared(f.Name, fExact, fBase)
		if declared && missingF[target] {
			continue
		}
		item := BrewOutdatedItem{
			Name: f.Name, Kind: "formula", Installed: []string(f.InstalledVersions),
			Current: f.CurrentVersion, Pinned: f.Pinned, PinnedVersion: f.PinnedVersion,
			Declared: declared, DeclaredTarget: target,
		}
		switch {
		case f.Pinned:
			bc.PinnedHeld = append(bc.PinnedHeld, item)
		case declared:
			bc.OutdatedDeclared = append(bc.OutdatedDeclared, item)
		default:
			bc.OutdatedTransitive = append(bc.OutdatedTransitive, item)
		}
	}
	for _, c := range doc.Casks {
		target, declared := matchDeclared(c.Name, cExact, cBase)
		if declared && missingC[target] {
			continue
		}
		item := BrewOutdatedItem{
			Name: c.Name, Kind: "cask", Installed: []string(c.InstalledVersions),
			Current: c.CurrentVersion, Declared: declared, DeclaredTarget: target,
		}
		if declared {
			bc.OutdatedDeclared = append(bc.OutdatedDeclared, item)
		} else {
			bc.OutdatedTransitive = append(bc.OutdatedTransitive, item)
		}
	}
	sort.Strings(bc.MissingTaps)
	sort.Strings(bc.MissingFormulae)
	sort.Strings(bc.MissingCasks)
	return bc
}

func spanReleaseNotes(raw []byte, current string) (latest, url, notes string) {
	var list []struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Body    string `json:"body"`
	}
	if json.Unmarshal(raw, &list) != nil || len(list) == 0 {
		return "", "", ""
	}
	latest = strings.TrimPrefix(list[0].TagName, "v")
	url = list[0].HTMLURL
	stop := len(list)
	for i, rel := range list {
		if strings.TrimPrefix(rel.TagName, "v") == current {
			stop = i
			break
		}
	}
	var sb strings.Builder
	for i := 0; i < stop; i++ {
		sb.WriteString(list[i].Body)
		sb.WriteByte('\n')
	}
	return latest, url, sb.String()
}

func checkAgents(ctx context.Context, r ReadRunner, cfg *config.Config, repo string) (*AgentsCheck, error) {
	ac := &AgentsCheck{Pins: []AgentPinEntry{}, Items: []AgentStatus{}, Warnings: []string{}}
	if cfg.Packages.AgentPinsFile != "" {
		b, err := r.ReadFile(filepath.Join(repo, cfg.Packages.AgentPinsFile))
		if err == nil {
			pins, perr := ParseAgentPins(b)
			if perr != nil {
				return nil, perr
			}
			ac.Pins = pins
		} else {
			ac.Warnings = append(ac.Warnings, "agent-pins file unreadable: "+cfg.Packages.AgentPinsFile)
		}
	}
	for _, p := range ac.Pins {
		url := fmt.Sprintf("https://api.github.com/repos/%s/compare/%s...HEAD", p.Repo, p.Pinned)
		code, body, err := r.HTTPGet(ctx, url)
		if err != nil || code != 200 {
			ac.Warnings = append(ac.Warnings, fmt.Sprintf("could not check %s (GitHub compare failed)", p.Name))
			continue
		}
		var doc struct {
			AheadBy int    `json:"ahead_by"`
			HTMLURL string `json:"html_url"`
			Commits []struct {
				SHA    string `json:"sha"`
				Commit struct {
					Message string `json:"message"`
				} `json:"commit"`
			} `json:"commits"`
		}
		if json.Unmarshal(body, &doc) != nil {
			ac.Warnings = append(ac.Warnings, fmt.Sprintf("could not parse compare JSON for %s", p.Name))
			continue
		}
		if doc.AheadBy == 0 {
			continue
		}
		head := ""
		var msgs strings.Builder
		for _, c := range doc.Commits {
			if len(c.SHA) >= 7 {
				head = c.SHA[:7]
			}
			msgs.WriteString(c.Commit.Message)
			msgs.WriteByte('\n')
		}
		risk, ev := ClassifyBump(msgs.String(), true)
		ac.Items = append(ac.Items, AgentStatus{
			Name: p.Name, Source: "commit-pin", Current: p.Pinned,
			Latest: fmt.Sprintf("%s (+%d)", head, doc.AheadBy), AheadBy: doc.AheadBy,
			Risk: risk, Evidence: ev, URL: doc.HTMLURL, Hint: p.Hint, Status: "outdated",
		})
	}
	python := cfg.Setting("agent_python")
	if st, _ := r.Stat(python); python != "" && st.Exists {
		vr := r.RunRead(ctx, []string{"HERMES_HOME=" + cfg.Setting("agent_home")}, python, "-m", "hermes_cli.main", "--version")
		if vr.Err == nil && vr.ExitCode == 0 {
			first := strings.SplitN(vr.Stdout, "\n", 2)[0]
			if m := hermesVerRe.FindStringSubmatch(first); len(m) == 2 {
				cur := m[1]
				if code, body, err := r.HTTPGet(ctx, "https://api.github.com/repos/NousResearch/hermes-agent/releases?per_page=30"); err == nil && code == 200 {
					lat, url, notes := spanReleaseNotes(body, cur)
					if lat != "" && lat != cur {
						risk, ev := ClassifyBump(notes, false)
						ac.Items = append(ac.Items, AgentStatus{
							Name: "Hermes Agent", Source: "github-release", Current: cur, Latest: lat,
							Risk: risk, Evidence: ev, URL: url,
							Hint: cfg.Say("agent_upgrade", "Install version "+lat+", see "+url, "{version}", lat), Status: "outdated",
						})
					}
				} else {
					ac.Warnings = append(ac.Warnings, "could not check Hermes Agent (GitHub releases failed)")
				}
			}
		}
	}
	if st, _ := r.Stat("/opt/homebrew/bin/openclaw"); st.Exists {
		vr := r.RunRead(ctx, nil, "/opt/homebrew/bin/openclaw", "--version")
		fields := strings.Fields(vr.Stdout)
		if vr.Err == nil && vr.ExitCode == 0 && len(fields) >= 2 {
			cur := strings.TrimPrefix(fields[1], "v")
			nr := r.RunRead(ctx, nil, "/opt/homebrew/bin/npm", "view", "openclaw", "version")
			lat := strings.TrimPrefix(strings.TrimSpace(nr.Stdout), "v")
			if nr.Err != nil || nr.ExitCode != 0 || lat == "" {
				ac.Warnings = append(ac.Warnings, "could not check OpenClaw (npm view failed)")
			} else if lat != cur {
				notes := ""
				if code, body, err := r.HTTPGet(ctx, "https://api.github.com/repos/openclaw/openclaw/releases?per_page=30"); err == nil && code == 200 {
					_, _, notes = spanReleaseNotes(body, cur)
				}
				risk, ev := ClassifyBump(notes, false)
				ac.Items = append(ac.Items, AgentStatus{
					Name: "OpenClaw", Source: "npm-global", Current: cur, Latest: lat,
					Risk: risk, Evidence: ev, URL: "https://github.com/openclaw/openclaw/releases/tag/v" + lat,
					Hint: "npm install -g openclaw@" + lat, Status: "outdated",
				})
			}
		}
	}
	if st, _ := r.Stat("/usr/local/bin/container"); st.Exists {
		vr := r.RunRead(ctx, nil, "/usr/local/bin/container", "--version")
		fields := strings.Fields(vr.Stdout)
		if vr.Err == nil && vr.ExitCode == 0 && len(fields) >= 4 {
			cur := fields[3]
			if code, body, err := r.HTTPGet(ctx, "https://api.github.com/repos/apple/container/releases?per_page=30"); err == nil && code == 200 {
				lat, url, notes := spanReleaseNotes(body, cur)
				if lat != "" && lat != cur {
					risk, ev := ClassifyBump(notes, false)
					ac.Items = append(ac.Items, AgentStatus{
						Name: "apple/container", Source: "github-release", Current: cur, Latest: lat,
						Risk: risk, Evidence: ev, URL: url,
						Hint: cfg.Say("container_upgrade", "Install the package of version "+lat+" from "+url), Status: "outdated",
					})
				}
			} else {
				ac.Warnings = append(ac.Warnings, "could not check apple/container (GitHub releases failed)")
			}
		}
	}
	return ac, nil
}

func readOllamaDigest(r ReadRunner, manifestPath string) (string, error) {
	b, err := r.ReadFile(manifestPath)
	if err != nil {
		return "", err
	}
	var doc struct {
		Config struct {
			Digest string `json:"digest"`
		} `json:"config"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return "", err
	}
	return strings.TrimSpace(doc.Config.Digest), nil
}

func ollamaManifestPath(baseDir, model, tag string) string {
	if strings.Contains(model, "/") {
		return filepath.Join(baseDir, "registry.ollama.ai", model, tag)
	}
	return filepath.Join(baseDir, "registry.ollama.ai", "library", model, tag)
}

func checkOllama(r ReadRunner, cfg *config.Config, repo string, opts Options) (*OllamaCheck, error) {
	baseDir := probe.DefStr(opts.OllamaManifestDir, filepath.Join(opts.Home, ".ollama", "models", "manifests"))
	oc := &OllamaCheck{Models: []OllamaModelStatus{}, Warnings: []string{}}
	if cfg.Packages.OllamaPins == "" {
		return oc, nil
	}
	b, err := r.ReadFile(filepath.Join(repo, cfg.Packages.OllamaPins))
	if err != nil {
		oc.Warnings = append(oc.Warnings, "ollama-models file unreadable: "+cfg.Packages.OllamaPins)
		return oc, nil
	}
	pins, perr := ParseOllamaPins(b)
	if perr != nil {
		return nil, perr
	}
	for _, m := range pins {
		mp := ollamaManifestPath(baseDir, m.Model, m.Tag)
		m.ManifestPath = mp
		live, derr := readOllamaDigest(r, mp)
		switch {
		case derr != nil:
			m.Status = "missing"
		case live != m.PinnedDigest:
			m.LiveDigest = live
			m.Status = "digest_drift"
		default:
			m.LiveDigest = live
			m.Status = "current"
		}
		oc.Models = append(oc.Models, m)
	}
	return oc, nil
}

func checkMacOS(ctx context.Context, r ReadRunner, cfg *config.Config) *MacOSCheck {
	mc := &MacOSCheck{
		UpdatesAvailable: []string{},
		AutoOSDesired:    cfg.SystemSettings.Security.SoftwareUpdateAutoOS,
		Warnings:         []string{},
	}
	su := r.RunRead(ctx, nil, "/usr/sbin/softwareupdate", "-l")
	if su.Err != nil {
		mc.Warnings = append(mc.Warnings, "softwareupdate -l failed: "+su.Err.Error())
	} else {
		for _, line := range strings.Split(su.Stdout+su.Stderr, "\n") {
			if swUpdateRe.MatchString(line) {
				mc.UpdatesAvailable = append(mc.UpdatesAvailable, strings.TrimSpace(line))
			}
		}
	}
	dr := r.RunRead(ctx, nil, "/usr/bin/defaults", "read", "/Library/Preferences/com.apple.SoftwareUpdate", "AutomaticallyInstallMacOSUpdates")
	if dr.Err == nil && dr.ExitCode == 0 {
		val := strings.ToLower(strings.TrimSpace(dr.Stdout))
		var live bool
		switch val {
		case "1", "true":
			live = true
			mc.AutoOSLive = &live
		case "0", "false":
			live = false
			mc.AutoOSLive = &live
		}
		if mc.AutoOSLive != nil && *mc.AutoOSLive != mc.AutoOSDesired {
			mc.AutoOSDrift = true
		}
	}
	return mc
}
