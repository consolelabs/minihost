package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/consolelabs/minihost"
	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/device"
	"github.com/consolelabs/minihost/internal/devices"
	"github.com/consolelabs/minihost/internal/executor"
	"github.com/consolelabs/minihost/internal/fleet"
	"github.com/consolelabs/minihost/internal/importer"
	"github.com/consolelabs/minihost/internal/jobnames"
	"github.com/consolelabs/minihost/internal/planner"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/restore"
	"github.com/consolelabs/minihost/internal/topology"
	"github.com/consolelabs/minihost/internal/tx"
	"github.com/consolelabs/minihost/internal/upgrade"
)

type readOnlyAdapter struct{ probe.CmdRunner }

func (a readOnlyAdapter) RunMutate(context.Context, string, ...string) probe.CmdResult {
	return probe.CmdResult{ExitCode: 2, Err: errors.New("mutating runner unavailable")}
}
func (a readOnlyAdapter) EstateRoot(context.Context, bool, string, ...string) probe.CmdResult {
	return probe.CmdResult{ExitCode: 2, Err: errors.New("mutating runner unavailable")}
}
func (a readOnlyAdapter) WriteFileAtomic(string, []byte, fs.FileMode) error {
	return errors.New("mutating runner unavailable")
}
func (a readOnlyAdapter) RemoveFile(string) error { return errors.New("mutating runner unavailable") }
func (a readOnlyAdapter) MkdirAll(string, fs.FileMode) error {
	return errors.New("mutating runner unavailable")
}
func (a readOnlyAdapter) Symlink(string, string) error {
	return errors.New("mutating runner unavailable")
}

func asTxRunner(r probe.CmdRunner, erBin string) tx.Runner {
	if tr, ok := r.(tx.Runner); ok {
		return tr
	}
	if osr, ok := r.(*probe.OSRunner); ok {
		if osr.EstateRootBin == "" && erBin != "" {
			osr.EstateRootBin = erBin
		}
		return &tx.OSRunner{ReadRunner: osr, EstateRootBin: erBin}
	}
	return readOnlyAdapter{r}
}

// stdin is read by `fleet status --mini-status -` and `agent serve` only.
var stdin io.Reader = os.Stdin

// cliVersion is the time and the commit of the source, so two builds can be put in order. Go stamps both into the binary.
func cliVersion(info *debug.BuildInfo) string {
	set := map[string]string{}
	if info != nil {
		for _, s := range info.Settings {
			set[s.Key] = s.Value
		}
	}
	at, err := time.Parse(time.RFC3339, set["vcs.time"])
	if err != nil || len(set["vcs.revision"]) < 9 {
		return "unknown"
	}
	v := at.UTC().Format("20060102.150405") + "-" + set["vcs.revision"][:9]
	if set["vcs.modified"] == "true" {
		v += "-modified"
	}
	return v
}

func commandContext(verb string, timeout time.Duration) (context.Context, context.CancelFunc) {
	if verb == "fleet status" || verb == "fleet push" {
		sigCtx, stopSig := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		ctx, cancel := context.WithTimeout(sigCtx, timeout)
		return ctx, func() {
			cancel()
			stopSig()
		}
	}
	return context.WithTimeout(context.Background(), timeout)
}

// restoreContext ends on Ctrl-C, SIGTERM or a closed terminal, so the running command ends with restore. nohup still works.
func restoreContext() (context.Context, context.CancelFunc) {
	sigs := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		sigs = append(sigs, syscall.SIGHUP)
	}
	// A reader of stderr that is gone must not end the run in the middle of a command. Ignore would also reach that command.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	return signal.NotifyContext(context.Background(), sigs...)
}

func fleetPushOptions(runner probe.CmdRunner, home, nodeID, sourcePath string, apply bool, timeout time.Duration) fleet.PushOptions {
	return fleet.PushOptions{
		Runner: runner, Home: home, NodeID: nodeID, SourcePath: sourcePath, Apply: apply, Timeout: timeout,
	}
}

// configState finds the settings of this host. The problem is one word and never text of the file: "missing", "not_readable",
// "not_valid", or "pointer" when ~/.config/minihost/config.toml itself cannot be used. Empty when every verb can load them.
// badFile is host-tools.toml when the problem is there, and empty when it is in path.
func configState(flagPath, home string) (path, problem, badFile string, cfg *config.Config) {
	path, _, err := config.ResolvePath(flagPath, home)
	if err != nil {
		return "", "pointer", "", nil
	}
	var pathErr *fs.PathError
	cfg, err = config.Load(path)
	if tools := (*config.HostToolsError)(nil); errors.As(err, &tools) {
		badFile = tools.Path
	}
	switch {
	case err == nil:
		return path, "", "", cfg
	case errors.Is(err, fs.ErrNotExist) && badFile == "":
		return path, "missing", "", nil
	case errors.As(err, &pathErr):
		return path, "not_readable", badFile, nil
	}
	return path, "not_valid", badFile, nil
}

func run(args []string, stdout, stderr io.Writer, runner probe.CmdRunner) int {
	verb, rest := splitVerbRaw(args)
	if verb == "device add" || verb == "device remove" {
		return device.RunCLI(verb, rest, stdout, stderr, runner, nil, nil)
	}
	if verb == "follow" {
		return runFollow(rest, stdout, stderr)
	}
	if verb == "add" || verb == "added" {
		return runAdd(verb, rest, stdout, stderr, runner)
	}
	if strings.HasPrefix(verb, "copy") {
		return runCopy(verb, rest, stdout, stderr, runner)
	}
	if strings.HasPrefix(verb, "storage") {
		return runStorage(verb, rest, stdout, stderr, runner)
	}
	if verb == "apps" {
		return runApps(rest, stdout, stderr, runner)
	}
	flagArgs, posArgs := splitFlagsAndPos(rest)
	fs := flag.NewFlagSet("minihost", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var only, cfgPath, sysFilter, section, speedDir, target, roleFilter, stateFilter, lsRulesPath, layer, vmTarget, phaseName, planIDFlag, miniStatus, nodeID, sourcePath, measure string
	var asJSON, noColor, quiet, incStages, noSudo, loginItems bool
	var asASCII, asDOT, peers, noNetwork, speedTest, includeRemoved, live, includeUnmanaged bool
	var dryRunFlag, applyFlag, latestFlag, ackResetFlag, skipSnapshot, last, kept bool
	var timeout time.Duration
	fs.StringVar(&cfgPath, "config", "", "minihost.toml, or the folder with it")
	fs.StringVar(&sysFilter, "system", "", "system id filter")
	fs.StringVar(&section, "section", "all", "doctor or import section")
	fs.StringVar(&speedDir, "speed-dir", "", "disabled in read-only mode")
	fs.StringVar(&target, "target", "all", "plan/apply target scope")
	fs.StringVar(&roleFilter, "role", "", "device role filter")
	fs.StringVar(&stateFilter, "state", "", "device state filter")
	fs.StringVar(&lsRulesPath, "lsrules", "", "optional Little Snitch JSON export (never .xpl)")
	fs.BoolVar(&includeRemoved, "include-removed", false, "include archived removed devices")
	fs.BoolVar(&includeUnmanaged, "include-unmanaged", false, "include allowlisted plists as comments")
	fs.BoolVar(&live, "live", false, "correlate live tailscale, ssh, and runnerpool state")
	fs.BoolVar(&asJSON, "json", false, "emit JSON")
	fs.BoolVar(&asASCII, "ascii", false, "emit ASCII topology")
	fs.BoolVar(&asDOT, "dot", false, "emit DOT topology")
	fs.BoolVar(&peers, "peers", false, "probe peer SSH reachability")
	fs.BoolVar(&noNetwork, "no-network", false, "skip live network probes")
	fs.BoolVar(&speedTest, "speed-test", false, "run opt-in networkQuality speed test")
	fs.BoolVar(&noColor, "no-color", false, "disable ANSI color")
	fs.BoolVar(&quiet, "quiet", false, "summary only")
	fs.BoolVar(&incStages, "include-stages", true, "include runner stages")
	fs.BoolVar(&noSudo, "no-sudo", false, "skip sudo -n estate-root verify")
	fs.BoolVar(&loginItems, "login-items", false, "opt-in Login Items scrape")
	fs.StringVar(&layer, "layer", "all", "upgrade layer (brew, agents, ollama, macos, all)")
	fs.StringVar(&vmTarget, "vm-target", "", "restore/doctor: lume VM name; hardware-only checks report vm-skipped")
	fs.StringVar(&phaseName, "phase", "all", "restore phase (system, users, network, disks, secrets, packages, daemons, verify, all)")
	fs.BoolVar(&dryRunFlag, "dry-run", false, "preview changes without mutating")
	fs.BoolVar(&applyFlag, "apply", false, "execute mutations")
	fs.BoolVar(&latestFlag, "latest", false, "select latest transaction journal")
	fs.BoolVar(&ackResetFlag, "ack-reset", false, "archive partial_failed journal after manual recovery")
	fs.BoolVar(&skipSnapshot, "skip-snapshot", false, "skip creating a new snapshot where allowed")
	fs.StringVar(&planIDFlag, "plan-id", "", "confirmed plan id required for apply/rollback --apply")
	fs.BoolVar(&last, "last", false, "fleet status: print what the last run knew, read no node")
	fs.BoolVar(&kept, "kept", false, "status --json: a slow part may come from an earlier read, up to 15 minutes old, read_at says from when")
	fs.StringVar(&miniStatus, "mini-status", "", "fleet status: - takes an answer of minihost status --json on standard input")
	fs.StringVar(&nodeID, "node", "", "fleet status: one node only")
	fs.StringVar(&sourcePath, "source", "", "fleet push: path to signed minihost CLI binary")
	fs.StringVar(&measure, "measure", "", "fleet push: on or off, if that Mac also measures what its programs use. Copies nothing")
	fs.StringVar(&only, "only", "", "things: only these readers, with commas (ports, found, inside, copies, use, machines)")
	fs.DurationVar(&timeout, "timeout", 30*time.Second, "time limit of the command; for doctor and restore the limit of one probe (a whole doctor run gets 4 times that); for things the limit of one reader (45s)")
	if err := fs.Parse(flagArgs); err != nil || fs.NArg() > 0 || verb == "" {
		fmt.Fprintln(stderr, "usage: minihost <status|doctor|plan|apply|rollback|upgrade|restore|topology|import|device list|add|remove|fleet status|fleet push|node status|add|added|things|things sample|apps|copy make|look|run|compare|home-devices|storage|storage measure|storage clean|agent serve|agent text|agent connect|follow|version> [flags]")
		return 2
	}
	timeoutSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "timeout" {
			timeoutSet = true
		}
	})
	fail := func(msg string) int { fmt.Fprintf(stderr, "minihost: %s\n", msg); return 2 }
	if dryRunFlag && applyFlag {
		return fail("--dry-run and --apply are mutually exclusive")
	}
	if kept && (verb != "status" || !asJSON) {
		return fail("--kept is for status --json, which says how old each part is")
	}
	dryRun := !applyFlag
	if verb == "version" {
		info, _ := debug.ReadBuildInfo()
		if asJSON {
			// Mini Host shows where the settings of this host are, and says why they cannot be used.
			home, _ := os.UserHomeDir()
			path, problem, badFile, cfg := configState(cfgPath, home)
			answer := map[string]any{"schema_version": 2, "release": minihost.Version, "version": cliVersion(info), "config_path": path, "config_found": problem == "", "reads": config.Reads}
			if where, isSet, err := config.ResolvePath(cfgPath, home); err == nil && config.WithoutSettings(where, isSet) {
				answer["no_settings"] = true
			}
			if problem != "" {
				answer["config_error"] = problem
			}
			var tools *config.HostTools
			if cfg != nil {
				// What the app itself needs of the settings.
				tools, answer["pending_dir"], answer["job_names"] = cfg.HostTools, cfg.PendingDir(home), jobnames.OldLabels()
				if id := cfg.Setting("watch_automation"); id != "" {
					answer["watch_automation"] = id
				}
			}
			if tools != nil {
				say := maps.Clone(tools.Say)
				for _, name := range tools.BadSay() {
					delete(say, strings.TrimPrefix(name, "say."))
				}
				if len(say) > 0 {
					answer["say"] = say
				}
			}
			if tools != nil && len(tools.Gone) > 0 {
				answer["scripts_gone"] = tools.Gone
			}
			if unknown := tools.Unknown(); len(unknown) > 0 {
				answer["unknown_names"] = unknown
			}
			if badFile != "" {
				answer["config_error_file"] = badFile
			}
			// With an error only the reason counts: "ok" next to it would say that all is fine.
			if fit := config.Fit(path, cliVersion(info)); fit != "" && (fit != "ok" || problem == "") {
				answer["config_fit"] = fit
			}
			writeJSON(stdout, answer)
		} else {
			// The build stays the second word: scripts may read it there.
			fmt.Fprintln(stdout, "minihost "+cliVersion(info)+" (release "+minihost.Version+")")
		}
		return 0
	}
	if verb != "status" && verb != "doctor" && verb != "plan" && verb != "apply" && verb != "rollback" && verb != "upgrade" && verb != "restore" && verb != "topology" && verb != "import" && verb != "device list" && verb != "fleet status" && verb != "fleet push" && verb != "node status" && verb != "things" && verb != "things read" && verb != "things sample" && verb != "home-devices" && verb != "agent serve" && verb != "agent text" && verb != "agent connect" {
		return fail(fmt.Sprintf("%q is not in this build (status, doctor, plan, apply, rollback, upgrade, restore, topology, import, device list, device add, device remove, fleet status, fleet push, node status, add, add ask, add check, add forget, add script, added, things, things sample, apps, copy make, copy look, copy run, copy compare, home-devices, storage, storage measure, storage clean, agent serve, agent text, agent connect, follow, version only)", verb))
	}
	if verb != "rollback" && verb != "fleet push" && verb != "things read" && len(posArgs) > 0 {
		return fail("unexpected positional argument: " + posArgs[0])
	}
	if verb == "topology" && ((asJSON && asDOT) || (asJSON && asASCII) || (asASCII && asDOT)) {
		return fail("topology format flags --ascii, --json, and --dot are mutually exclusive")
	}
	if verb == "doctor" && speedDir != "" {
		return fail("--speed-dir writes a test file and is disabled in read-only mode")
	}
	if verb == "fleet status" && ((miniStatus != "" && miniStatus != "-") || (miniStatus != "" && last)) {
		return fail("--mini-status takes only - (standard input), and not together with --last")
	}
	if startedBy != "" && runsHostScripts(verb, last || miniStatus != "") {
		return fail(fmt.Sprintf("a script that %q runs has called \"minihost %s\". That would run the scripts of this host again, without an end, so it stops here. Take the call out of the script (%s is set)", startedBy, verb, childOf))
	}
	if strings.HasPrefix(verb, "agent ") {
		return runAgent(verb, cfgPath, applyFlag, asJSON, stdout, stderr, runner)
	}
	measureSet := false
	fs.Visit(func(f *flag.Flag) { measureSet = measureSet || f.Name == "measure" })
	if measureSet && (verb != "fleet push" || measure != "on" && measure != "off") { // an empty word must not become a push
		return fail("--measure is on or off, and only for fleet push")
	}
	if strings.HasPrefix(verb, "things") {
		if !timeoutSet {
			timeout = 45 * time.Second
		}
		return runThings(verb, posArgs, cfgPath, only, timeout, asJSON, stdout, stderr, runner)
	}
	if only != "" {
		return fail("--only is for things")
	}
	home, _ := os.UserHomeDir()
	if verb == "node status" {
		info, _ := debug.ReadBuildInfo()
		nodeTimeout := 6 * time.Second
		if timeoutSet && timeout > 0 && timeout < nodeTimeout {
			nodeTimeout = timeout
		}
		ctx, cancel := context.WithTimeout(context.Background(), nodeTimeout)
		defer cancel()
		ns, code := fleet.CollectNodeStatus(ctx, fleet.NodeStatusOptions{
			Runner: runner, Home: home, Version: cliVersion(info), Timeout: nodeTimeout,
		})
		if asJSON {
			writeJSON(stdout, ns)
		} else {
			ns.Print(stdout)
		}
		return code
	}
	limit := timeout
	if verb == "doctor" {
		limit = probe.DoctorRunLimit(timeout)
	}
	ctx, cancel := commandContext(verb, limit)
	defer cancel()

	resolved, isSet, err := config.ResolvePath(cfgPath, home)
	if err == nil && slices.Contains([]string{"apply", "rollback", "restore", "upgrade", "fleet push"}, verb) && config.WithoutSettings(resolved, isSet) {
		return fail(verb + ": " + config.OnlyLooks)
	}
	if verb == "rollback" {
		if len(posArgs) > 1 {
			return fail("rollback accepts at most one <plan_id>")
		}
		planID := ""
		if len(posArgs) == 1 {
			planID = posArgs[0]
		}
		erBin := ""
		var cfg *config.Config
		if err == nil {
			if loaded, cerr := config.Load(resolved); cerr == nil {
				cfg = loaded
				erBin = cfg.RootWall.EstateRootBin
			}
		}
		res, code, err := executor.Rollback(ctx, executor.RollbackOptions{
			Runner: asTxRunner(runner, erBin), Store: tx.NewStore(home),
			PlanID: planID, Latest: latestFlag, DryRun: dryRun, AckReset: ackResetFlag,
			ExpectedPlanID: planIDFlag, ExplicitConfigPath: cfgPath, Home: home, Config: cfg,
		})
		if err != nil {
			return fail(err.Error())
		}
		if asJSON {
			writeJSON(stdout, res)
		} else {
			printRollback(stdout, res, quiet)
		}
		return code
	}

	if err != nil && verb != "import" {
		return fail(err.Error())
	}
	if verb == "import" {
		if resolved != "" {
			jobnames.Load(filepath.Dir(resolved)) // import runs without a config too, so config.Load is not called
		}
		res, code, ierr := importer.RunImport(ctx, importer.Options{
			Runner: runner, ConfigPath: resolved, Home: home,
			Sections: section, IncludeUnmanaged: includeUnmanaged, LSRulesPath: lsRulesPath,
		})
		if ierr != nil {
			return fail(ierr.Error())
		}
		if asJSON {
			writeJSON(stdout, res)
		} else {
			fmt.Fprint(stdout, res.TOML)
			if !quiet {
				for _, w := range res.Warnings {
					fmt.Fprintf(stderr, "minihost import warning: %s\n", w)
				}
			}
		}
		return code
	}
	cfg, err := config.LoadOrBuiltIn(resolved, isSet, func() string { return ownName(ctx, runner) })
	if err != nil {
		return fail(err.Error())
	}
	if r, ok := runner.(*probe.OSRunner); ok {
		if r.EstateRootBin == "" {
			r.EstateRootBin = cfg.RootWall.EstateRootBin
		}
		r.AllowSpeedTest = verb == "topology" && speedTest
	}
	if verb == "apply" {
		res, code, err := executor.Apply(ctx, cfg, executor.ApplyOptions{
			Runner: asTxRunner(runner, cfg.RootWall.EstateRootBin), Store: tx.NewStore(home),
			ConfigPath: resolved, ExplicitConfigPath: cfgPath, Home: home, Target: target,
			DryRun: dryRun, ExpectedPlanID: planIDFlag,
		})
		if err != nil {
			return fail(err.Error())
		}
		if asJSON {
			writeJSON(stdout, res)
		} else {
			printApply(stdout, res, quiet)
		}
		return code
	}
	if verb == "restore" {
		// Steps carry their own deadlines: --timeout per probe, 30m per action.
		rctx := context.Background()
		if !dryRun {
			var stop context.CancelFunc
			rctx, stop = restoreContext()
			defer stop()
		}
		var live io.Writer
		if !quiet {
			live = stderr // stdout is the report or the JSON
		}
		res, code, err := restore.Run(rctx, cfg, restore.Options{
			Runner: asTxRunner(runner, cfg.RootWall.EstateRootBin), Store: tx.NewStore(home),
			ConfigPath: resolved, Home: home, VMTarget: vmTarget, Phase: phaseName, DryRun: dryRun, ProbeTimeout: timeout, Progress: live,
		})
		if err != nil {
			if asJSON {
				writeJSON(stdout, res)
			}
			return fail(err.Error())
		}
		if asJSON {
			writeJSON(stdout, res)
		} else {
			printRestore(stdout, res, quiet)
		}
		return code
	}
	if verb == "status" {
		snap, code := probe.CollectStatus(ctx, cfg, probe.StatusOptions{
			Runner: runner, ConfigPath: resolved, Home: home, SystemFilter: sysFilter, IncludeStages: incStages, RunsPath: probe.RunsPath(home),
			KeptPath: probe.KeptPath(home), UseKept: kept,
		})
		if kept {
			// Only a program asks each minute, and without the spaces for a person the answer is half as long.
			writeCompactJSON(stdout, snap)
		} else if asJSON {
			writeJSON(stdout, snap)
		} else {
			printStatus(stdout, snap, quiet)
		}
		return code
	}
	if verb == "plan" {
		p, code, err := planner.BuildPlan(ctx, cfg, planner.Options{
			Runner: runner, ConfigPath: resolved, Home: home, Target: target,
		})
		if err != nil {
			return fail(err.Error())
		}
		if asJSON {
			writeJSON(stdout, p)
		} else {
			printPlan(stdout, p, quiet)
		}
		return code
	}
	if verb == "upgrade" {
		stateDir := ""
		if home != "" {
			stateDir = filepath.Join(home, ".local", "state", "minihost")
		}
		var reader upgrade.ReadRunner
		if rr, ok := runner.(upgrade.ReadRunner); ok {
			reader = rr
		} else if _, ok := runner.(*probe.OSRunner); ok {
			reader = upgrade.NewOSReadRunner(cfg.RootWall.EstateRootBin)
		} else {
			reader = upgrade.AdaptProbeRunner(runner)
		}
		var mut upgrade.Mutator
		if applyFlag {
			if mm, ok := runner.(upgrade.Mutator); ok {
				mut = mm
			} else if _, ok := runner.(*probe.OSRunner); ok {
				mut = &upgrade.OSMutator{}
			} else {
				return fail("upgrade --apply requires a Mutator runner")
			}
		}
		var tx upgrade.TxManager
		if tm, ok := runner.(upgrade.TxManager); ok {
			tx = tm
		} else if stateDir != "" {
			tx = upgrade.NewFileTxStore(stateDir)
		}
		rep, code, err := upgrade.RunUpgrade(ctx, cfg, upgrade.Options{
			Reader: reader, Mutator: mut, Tx: tx, ConfigPath: resolved, Home: home, StateDir: stateDir,
			Layer: layer, DryRun: dryRunFlag, Apply: applyFlag, SkipSnapshot: skipSnapshot,
		})
		if err != nil {
			return fail(err.Error())
		}
		if asJSON {
			writeJSON(stdout, rep)
		} else {
			upgrade.RenderReport(stdout, rep, quiet)
		}
		return code
	}
	if verb == "home-devices" {
		// Names and addresses of the devices of people: only on standard output, never in a file.
		rep, code := topology.CollectHomeDevices(ctx, runner, cfg.Tool("router"))
		if asJSON {
			writeJSON(stdout, rep)
		} else {
			rep.Print(stdout)
		}
		return code
	}
	if verb == "topology" {
		stateDir := ""
		if home != "" {
			stateDir = filepath.Join(home, ".local", "state", "minihost")
		}
		rep, code, err := topology.CollectTopology(ctx, cfg, topology.Options{
			Runner: runner, ConfigPath: resolved, Home: home, StateDir: stateDir,
			SystemFilter: sysFilter, Peers: peers, NoNetwork: noNetwork, SpeedTest: speedTest,
		})
		if err != nil {
			return fail(err.Error())
		}
		switch {
		case asJSON:
			writeJSON(stdout, rep)
		case asDOT:
			topology.RenderDOT(stdout, rep)
		default:
			topology.RenderASCII(stdout, rep, quiet)
		}
		return code
	}
	if verb == "device list" {
		rep, code, err := devices.ListDevices(ctx, cfg, devices.ListOptions{
			Runner: runner, ConfigPath: resolved, Role: roleFilter, State: stateFilter,
			IncludeRemoved: includeRemoved, Live: live,
		})
		if err != nil {
			return fail(err.Error())
		}
		if asJSON {
			writeJSON(stdout, rep)
		} else {
			devices.RenderTable(stdout, rep, quiet)
		}
		return code
	}
	if verb == "fleet status" {
		info, _ := debug.ReadBuildInfo()
		opts := fleet.Options{Runner: runner, ConfigPath: resolved, Home: home, Version: cliVersion(info), NodeID: nodeID, Last: last}
		if miniStatus == "-" {
			opts.MiniStatus = stdin
		}
		rep, code, err := fleet.Status(ctx, cfg, opts)
		if err != nil {
			if asJSON {
				writeJSON(stdout, rep)
			}
			return fail(err.Error())
		}
		if asJSON {
			writeJSON(stdout, rep)
		} else {
			rep.Print(stdout)
		}
		return code
	}
	if verb == "fleet push" {
		if len(posArgs) != 1 {
			return fail("fleet push requires one <node>")
		}
		push := fleetPushOptions(runner, home, posArgs[0], sourcePath, applyFlag, timeout)
		push.Measure = measure
		res, code, err := fleet.Push(ctx, cfg, push)
		if asJSON {
			writeJSON(stdout, res)
		} else {
			res.Print(stdout)
		}
		if err != nil && !asJSON && res.Error == "" {
			return fail(err.Error())
		}
		return code
	}
	rep, code, err := probe.CollectDoctor(ctx, cfg, probe.DoctorOptions{
		Runner: runner, ConfigPath: resolved, Home: home, Section: section, VMTarget: vmTarget, NoSudo: noSudo, LoginItems: loginItems, ProbeTimeout: timeout,
	})
	if err != nil {
		return fail(err.Error())
	}
	if asJSON {
		writeJSON(stdout, rep)
	} else {
		printDoctor(stdout, rep, quiet)
	}
	return code
}

// ownName is the name of this Mac, as System Settings shows it.
func ownName(ctx context.Context, r probe.CmdRunner) string {
	name := strings.TrimSpace(r.Run(ctx, "/usr/sbin/scutil", "--get", "ComputerName").Stdout)
	if name == "" {
		name, _ = os.Hostname()
		name = strings.TrimSuffix(name, ".local")
	}
	return cmp.Or(name, "this-mac")
}

func isValueFlag(a string) bool {
	return a == "--config" || a == "--timeout" || a == "--system" || a == "--section" ||
		a == "--speed-dir" || a == "--target" || a == "--role" || a == "--state" ||
		a == "--lsrules" || a == "--layer" || a == "--vm-target" || a == "--phase" ||
		a == "--plan-id" || a == "-plan-id" || a == "--mini-status" || a == "--node" ||
		a == "--source" || a == "--measure" || a == "--only" || a == "--parts" || a == "--out" ||
		a == "--name" || a == "--kind"
}

func splitVerbRaw(args []string) (string, []string) {
	verb := ""
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if verb == "" && !strings.HasPrefix(a, "-") {
			verb = a
			if (verb == "device" || verb == "fleet" || verb == "node" || verb == "things" || verb == "copy" || verb == "agent" || verb == "storage") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				verb = verb + " " + args[i]
			}
			continue
		}
		rest = append(rest, a)
		if verb == "" && isValueFlag(a) && i+1 < len(args) {
			i++
			rest = append(rest, args[i])
		}
	}
	return verb, rest
}

func splitFlagsAndPos(args []string) ([]string, []string) {
	flags := make([]string, 0, len(args))
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if isValueFlag(a) && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	return flags, pos
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeCompactJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func printNotSetUp(w io.Writer, names []string) {
	if len(names) > 0 {
		fmt.Fprintf(w, "%s: %s\n", config.NotSetUp, strings.Join(names, ", "))
	}
}

func printStatus(w io.Writer, s *probe.HostStatus, quiet bool) {
	fmt.Fprintf(w, "Mini Host: %s  status=%s  load=%.2f/%.2f/%.2f (%dc)  swap=%.1f/%.1f GiB\n",
		s.Host, s.Status, s.Metrics.Load1, s.Metrics.Load5, s.Metrics.Load15,
		s.CoreCount, s.Metrics.SwapUsedMB/1024, s.Metrics.SwapTotalMB/1024)
	if quiet {
		return
	}
	if !slices.Contains(s.NotSetUp, "checks") {
		fmt.Fprintf(w, "Checks:    %d pass, %d fail\n", len(s.Checks.Passes), len(s.Checks.Failures))
	}
	dp, tp := make([]string, 0, len(s.Disks)), make([]string, 0, len(s.Tailnet))
	for _, d := range s.Disks {
		st := "ok"
		if d.NotRead {
			st = "not read"
		} else if !d.OK {
			st = "FAIL"
		}
		dp = append(dp, fmt.Sprintf("%s %s %s", d.Volume, d.Link, st))
	}
	for _, n := range s.Tailnet {
		st := "ok"
		if !n.Running {
			st = "DOWN"
		}
		tp = append(tp, fmt.Sprintf("%s (%s) %s", n.Name, n.IP, st))
	}
	fmt.Fprintf(w, "Disks:     %s\nTailnet:   %s\nPending:   %d scripts in minihost-root\n",
		strings.Join(dp, " | "), strings.Join(tp, " | "), len(s.PendingScripts))
	printNotSetUp(w, s.NotSetUp)
	for _, e := range s.Errors {
		fmt.Fprintf(w, "Error:     %s\n", e)
	}
}

func printDoctor(w io.Writer, r *probe.DoctorReport, quiet bool) {
	vmSkip := ""
	if r.Summary.VMSkipped > 0 {
		vmSkip = fmt.Sprintf(", %d vm-skipped", r.Summary.VMSkipped)
	}
	fmt.Fprintf(w, "minihost doctor (%s): %d pass, %d warn, %d fail, %d skip%s\n", r.Host, r.Summary.Pass, r.Summary.Warn, r.Summary.Fail, r.Summary.Skip, vmSkip)
	for _, f := range r.Findings {
		if quiet && (f.Status == "pass" || f.Status == "skip" || f.Status == "vm-skipped") {
			continue
		}
		code := ""
		if f.Code != "" {
			code = " [" + f.Code + "]"
		}
		fmt.Fprintf(w, "  %-4s %-12s %s%s: %s\n", strings.ToUpper(f.Status), f.Section, f.Name, code, f.Message)
	}
	for _, e := range r.Errors {
		fmt.Fprintf(w, "  ERR  %s\n", e)
	}
}

func printPlan(w io.Writer, p *planner.Plan, quiet bool) {
	if p.NoSettings {
		fmt.Fprintf(w, "minihost plan (%s): nothing is planned, this Mac has no settings\n", p.Host)
		return
	}
	status := "drift"
	if p.RefusalCode != "" {
		status = "refused:" + p.RefusalCode
	} else if len(p.Errors) > 0 {
		status = "error"
	} else if p.DiffEmpty {
		status = "clean"
	}
	fmt.Fprintf(w, "minihost plan (%s): %s  steps=%d  target=%s  id=%s\n", p.Host, status, len(p.Steps), p.Target, p.PlanID)
	if quiet {
		for _, e := range p.Errors {
			fmt.Fprintf(w, "  ERR  %s\n", e)
		}
		return
	}
	for _, s := range p.Steps {
		rb := s.RollbackKind
		if s.EstateRootVerb != "" {
			rb = s.EstateRootVerb + "/" + rb
		}
		fmt.Fprintf(w, "  %-4s %-9s %-12s %-28s %-22s %s: %s\n", s.ID, s.Target, s.Privilege, rb, s.Action, s.Subject, s.Summary)
		if s.CommandHint != "" {
			fmt.Fprintf(w, "       hint: %s\n", s.CommandHint)
		}
	}
	for _, s := range p.Notes {
		fmt.Fprintf(w, "  NOTE %s: %s, it only changes how macOS shows the job\n", s.Subject, s.Summary)
	}
	if len(p.IgnoredUnmanaged) > 0 {
		fmt.Fprintf(w, "Ignored (allowlist): %d\n", len(p.IgnoredUnmanaged))
	}
	printNotSetUp(w, p.NotSetUp)
	for _, e := range p.Errors {
		fmt.Fprintf(w, "  ERR  %s\n", e)
	}
}

// toDo says "run:" only before a command. All our sentences start with a capital letter, and none of the commands does.
func toDo(text string) string {
	if first, _ := utf8.DecodeRuneInString(text); unicode.IsUpper(first) {
		return text
	}
	return "run: " + text
}

func printApply(w io.Writer, r *executor.ApplyResult, quiet bool) {
	mode := "apply"
	if r.DryRun {
		mode = "dry-run"
	}
	fmt.Fprintf(w, "minihost apply (%s, %s): state=%s  steps=%d  applied=%d  reverted=%d  id=%s\n",
		r.Host, mode, r.FinalState, len(r.Steps), len(r.Applied), len(r.Reverted), r.PlanID)
	if !quiet {
		for _, s := range r.Steps {
			fmt.Fprintf(w, "  %-4s %-9s %-12s %-22s %s: %s\n", s.ID, s.Target, s.Privilege, s.Action, s.Subject, s.Summary)
		}
	}
	if r.HumanGate != nil {
		fmt.Fprintf(w, "  GATE %s: %s\n", r.HumanGate.Code, r.HumanGate.Reason)
		if r.HumanGate.Command != "" {
			fmt.Fprintf(w, "       %s\n", toDo(r.HumanGate.Command))
		}
	}
	if r.ErrorCode != nil && r.HumanGate == nil {
		fmt.Fprintf(w, "  ERR  [%s] %s\n", *r.ErrorCode, r.Error)
	}
	if !quiet && len(r.Reverted) > 0 {
		fmt.Fprintf(w, "  reverted: %s\n", strings.Join(r.Reverted, ", "))
	}
	if !quiet && len(r.NotReverted) > 0 {
		fmt.Fprintf(w, "  not reverted (nothing was undone): %s\n", strings.Join(r.NotReverted, ", "))
	}
}

func printRollback(w io.Writer, r *executor.RollbackResult, quiet bool) {
	mode := "apply"
	if r.DryRun {
		mode = "dry-run"
	}
	fmt.Fprintf(w, "minihost rollback (%s): state=%s  reverted=%d  id=%s\n", mode, r.FinalState, len(r.Reverted), r.PlanID)
	if !quiet {
		for _, s := range r.Steps {
			fmt.Fprintf(w, "  %-4s %-9s %-12s %-22s %s\n", s.ID, s.Target, s.Privilege, s.Action, s.Subject)
		}
	}
	if r.HumanGate != nil {
		fmt.Fprintf(w, "  GATE %s: %s\n", r.HumanGate.Code, r.HumanGate.Reason)
		if r.HumanGate.Command != "" {
			fmt.Fprintf(w, "       %s\n", toDo(r.HumanGate.Command))
		}
	}
	if r.ErrorCode != nil && r.HumanGate == nil {
		fmt.Fprintf(w, "  ERR  [%s] %s\n", *r.ErrorCode, r.Error)
	}
	if !quiet && len(r.Reverted) > 0 {
		fmt.Fprintf(w, "  reverted: %s\n", strings.Join(r.Reverted, ", "))
	}
	if !quiet && len(r.NotReverted) > 0 {
		fmt.Fprintf(w, "  not reverted (nothing was undone): %s\n", strings.Join(r.NotReverted, ", "))
	}
}

func printRestore(w io.Writer, r *restore.Result, quiet bool) {
	mode := "apply"
	if r.DryRun {
		mode = "dry-run"
	}
	vm := ""
	if r.VMTarget != "" {
		vm = " vm=" + r.VMTarget
	}
	fmt.Fprintf(w, "minihost restore (%s, %s%s): state=%s  completed=%d/%d  secrets_ready=%t  doctor_ok=%t\n",
		r.Host, mode, vm, r.HostState, len(r.CompletedPhases), len(restore.Phases), r.SecretsReady, r.DoctorOK)
	if r.Notice != "" {
		fmt.Fprintf(w, "  NOTE       %s\n", r.Notice)
	}
	for _, c := range r.Checks {
		if quiet && (c.Status == restore.StatusPass || c.Status == restore.StatusVMSkipped) {
			continue
		}
		fmt.Fprintf(w, "  %-10s %-9s %-26s %s\n", strings.ToUpper(c.Status), c.Phase, c.ID, c.Detail)
		if c.Status == restore.StatusGate {
			fmt.Fprintf(w, "  %-10s %s\n", c.Gate, toDo(c.Command))
		}
	}
	if r.ErrorCode != "" && r.ErrorCode != tx.CodeHumanGateRequired {
		fmt.Fprintf(w, "  ERR  [%s] %s\n", r.ErrorCode, r.Error)
	}
}

// childOf is in the environment of every command that Mini Host starts: the verb that started it.
const childOf = "MINIHOST_CHILD_OF"

// startedBy is the verb of the Mini Host that started this one, through a script. It is empty for a person, the app and launchd.
var startedBy string

// runsHostScripts says that a command runs the scripts of the owner. One of these can call Mini Host, so such a command never runs in another one.
func runsHostScripts(verb string, noStatus bool) bool {
	switch verb {
	case "status", "doctor", "plan", "apply", "upgrade", "restore", "topology", "import", "home-devices":
		return true
	case "fleet status": // it makes the status of this host itself
		return !noStatus
	}
	return false
}

func main() {
	startedBy = os.Getenv(childOf)
	verb, _ := splitVerbRaw(os.Args[1:])
	os.Setenv(childOf, "minihost "+verb)
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, &probe.OSRunner{}))
}
