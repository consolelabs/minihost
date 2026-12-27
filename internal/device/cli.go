package device

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

func splitPositionalAndFlags(args []string, valueFlags map[string]bool) (pos []string, flags []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") && valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	return pos, flags
}

func RunCLI(verb string, args []string, stdout, stderr io.Writer, runner probe.CmdRunner, writer Writer, tx TxManager) int {
	valFlags := map[string]bool{
		"config": true, "timeout": true, "role": true, "tailscale-name": true,
		"tailscale-ip": true, "tailnet": true, "tag": true, "ssh-alias": true,
		"ssh-user": true, "ssh-key-ref": true, "auth-key-ref": true, "hub": true,
		"force-drain-timeout": true,
	}
	pos, flagArgs := splitPositionalAndFlags(args, valFlags)
	fs := flag.NewFlagSet(verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cfgPath, role, tsName, tsIP, tailnet, sshAlias, sshUser, sshKeyRef, authKeyRef, hub string
	var tags stringList
	var rpJoin, dryRun, apply, asJSON, noColor, quiet bool
	var timeout, drainTimeout time.Duration
	fs.StringVar(&cfgPath, "config", "", "manifest path")
	fs.DurationVar(&timeout, "timeout", 30*time.Second, "command timeout")
	fs.BoolVar(&dryRun, "dry-run", false, "preview plan without mutating")
	fs.BoolVar(&apply, "apply", false, "execute mutations")
	fs.BoolVar(&asJSON, "json", false, "emit JSON")
	fs.BoolVar(&noColor, "no-color", false, "disable ANSI color")
	fs.BoolVar(&quiet, "quiet", false, "summary only")
	if verb == "device add" {
		fs.StringVar(&role, "role", "", "device role")
		fs.StringVar(&tsName, "tailscale-name", "", "tailscale node name")
		fs.StringVar(&tsIP, "tailscale-ip", "", "optional tailscale IPv4")
		fs.StringVar(&tailnet, "tailnet", "", "tailnet DNS suffix")
		fs.Var(&tags, "tag", "tailscale ACL tag (repeatable)")
		fs.StringVar(&sshAlias, "ssh-alias", "", "SSH Host alias")
		fs.StringVar(&sshUser, "ssh-user", "admin", "SSH user")
		fs.StringVar(&sshKeyRef, "ssh-key-ref", "", "op:// SSH key ref")
		fs.StringVar(&authKeyRef, "auth-key-ref", "", "op:// Tailscale auth key ref")
		fs.BoolVar(&rpJoin, "runnerpool-join", false, "enroll device in Runnerpool")
		fs.StringVar(&hub, "hub", "", "Runnerpool hub URL")
	} else {
		fs.DurationVar(&drainTimeout, "force-drain-timeout", 0, "drain timeout")
	}
	if err := fs.Parse(flagArgs); err != nil || len(pos) != 1 {
		fmt.Fprintf(stderr, "usage: minihost %s <id> [flags]\n", verb)
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return ExitUsageOrConfig
	}
	home, _ := os.UserHomeDir()
	resolved, isSet, err := config.ResolvePath(cfgPath, home)
	if err == nil && config.WithoutSettings(resolved, isSet) {
		err = errors.New(config.OnlyLooks)
	}
	if err != nil {
		fmt.Fprintf(stderr, "minihost %s: %s\n", verb, err)
		return ExitUsageOrConfig
	}
	cfg, err := config.Load(resolved)
	if err != nil {
		fmt.Fprintf(stderr, "minihost %s: %s\n", verb, err)
		return ExitUsageOrConfig
	}
	if runner == nil {
		runner = &probe.OSRunner{}
	}
	if writer == nil {
		writer = &OSWriter{Cfg: cfg}
	}
	if tx == nil && home != "" {
		tx = &LocalTxManager{StateDir: filepath.Join(home, ".local", "state", "minihost")}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var res *OpResult
	var code int
	if verb == "device add" {
		res, code = AddDevice(ctx, cfg, AddOptions{
			Runner: runner, Writer: writer, Tx: tx, ConfigPath: resolved, Home: home,
			ID: pos[0], Role: role, TailscaleName: tsName, TailscaleIP: tsIP, Tailnet: tailnet,
			SSHAlias: sshAlias, SSHUser: sshUser, SSHKeyRef: sshKeyRef, AuthKeyRef: authKeyRef,
			HubURL: hub, Tags: tags, RunnerpoolJoin: rpJoin,
			DryRun: dryRun, Apply: apply,
		})
	} else {
		res, code = RemoveDevice(ctx, cfg, RemoveOptions{
			Runner: runner, Writer: writer, Tx: tx, ConfigPath: resolved, Home: home,
			ID: pos[0], ForceDrainTimeout: drainTimeout,
			DryRun: dryRun, Apply: apply,
		})
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
	} else {
		renderResult(stdout, res, quiet)
	}
	return code
}

func renderResult(w io.Writer, r *OpResult, quiet bool) {
	mode := "apply"
	if r.DryRun {
		mode = "dry-run"
	}
	state := string(r.FinalState)
	if r.InitialState != "" && r.InitialState != r.FinalState {
		state = string(r.InitialState) + "->" + string(r.FinalState)
	}
	codeTag := ""
	if r.ErrorCode != "" {
		codeTag = " [" + r.ErrorCode + "]"
	}
	fmt.Fprintf(w, "minihost %s %s (%s): state=%s%s\n", r.Verb, r.DeviceID, mode, state, codeTag)
	if r.Message != "" {
		fmt.Fprintf(w, "  %s\n", r.Message)
	}
	if !quiet {
		for _, s := range r.Steps {
			gate := ""
			if s.HumanGate {
				gate = " [human_gate]"
			}
			fmt.Fprintf(w, "  - %-18s %-10s%s %s\n", s.Name, s.Status, gate, s.Detail)
		}
	}
	if r.HumanGate != nil {
		fmt.Fprintf(w, "  human_gate: %s\n", r.HumanGate.Command)
		if r.HumanGate.URL != "" {
			fmt.Fprintf(w, "  console:    %s\n", r.HumanGate.URL)
		}
	}
	if len(r.Reverted) > 0 {
		fmt.Fprintf(w, "  reverted:   %s\n", strings.Join(r.Reverted, ", "))
	}
	for _, warn := range r.Warnings {
		fmt.Fprintf(w, "  warning:    %s\n", warn)
	}
}
