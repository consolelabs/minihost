package gate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
)

// The Mini runs two Tailscale clients, a brew one and the app.
var tailscaleClients = []struct {
	name string
	cmd  []string
}{
	{"Tailscale service", []string{"/opt/homebrew/opt/tailscale/bin/tailscale", "--socket", "/var/run/tailscaled.socket", "status", "--json"}},
	{"Tailscale app", []string{"/Applications/Tailscale.app/Contents/MacOS/Tailscale", "status", "--json"}},
}

// Environ is the environment for a program that Mini Host starts. The binary of the Tailscale app is the app and its command line in one:
// without the variable it can start as the app, and then it prints a line for people and ends with 0.
func Environ(name string) []string {
	if filepath.Base(name) == "Tailscale" {
		return append(os.Environ(), "TAILSCALE_BE_CLI=1")
	}
	return os.Environ()
}

// ReadJSON puts the answer of a program into v. The error says why it does not count. v then has what could be read of it: that can prove
// that something is there, and never that it is not.
func ReadJSON(res CmdResult, v any) error {
	notJSON := json.Unmarshal([]byte(res.Stdout), v)
	switch {
	case res.Err != nil:
		return res.Err
	case res.ExitCode != 0:
		return fmt.Errorf("exit code %d", res.ExitCode)
	case notJSON != nil:
		return errors.New("no JSON in its answer")
	}
	return nil
}

type tailscalePeer struct {
	HostName, DNSName string
	TailscaleIPs      []string
}

// tailscaleName is the first part of the DNS name. Only that is given by Tailscale: a Mac picks its HostName itself.
func (p tailscalePeer) tailscaleName() string {
	name, _, _ := strings.Cut(p.DNSName, ".")
	return name
}

type tailscaleStatus struct {
	BackendState string
	Self         tailscalePeer
	Peer         map[string]tailscalePeer
}

// askTailscale returns the answer of one client, or an error that says why it proves nothing.
func askTailscale(ctx context.Context, r Runner, cmd []string) (tailscaleStatus, error) {
	var st tailscaleStatus
	res := r.Run(ctx, cmd[0], cmd[1:]...)
	switch err := ReadJSON(res, &st); {
	case res.Err != nil:
		return st, fmt.Errorf("did not run: %w", err)
	case err != nil:
		return st, err
	case st.BackendState != "Running":
		return st, fmt.Errorf("state is %q", st.BackendState)
	case st.Self.tailscaleName() == "":
		return st, errors.New("no DNS name for this Mac")
	}
	return st, nil
}

// SSHHost is the host that ssh would call for an alias, or "". The user counts, because a Match block of the ssh config
// can send one login elsewhere. Without a user ssh takes its own. The rest of the answer names key files, so it stays here.
func SSHHost(ctx context.Context, r Runner, alias, user string) string {
	return sshSettings(ctx, r, alias, user)["hostname"]
}

func sshSettings(ctx context.Context, r Runner, alias, user string) map[string]string {
	args := []string{"-G"}
	if user != "" {
		args = append(args, "-l", user)
	}
	res := r.Run(ctx, "/usr/bin/ssh", append(args, "--", alias)...)
	if res.Err != nil || res.ExitCode != 0 {
		return nil
	}
	out := map[string]string{}
	for _, line := range strings.Split(res.Stdout, "\n") {
		if key, v, ok := strings.Cut(line, " "); ok && slices.Contains([]string{"hostname", "user", "port", "proxyjump", "proxycommand"}, key) {
			out[key] = strings.TrimSpace(v)
		}
	}
	return out
}

// CheckNew is the check of the machines in the settings for one device that is not in the config yet: which machines would ssh reach, with those it jumps over?
// isKnown is false when ssh did not say it. Tailscale may be silent here, then only the list and the file count.
func CheckNew(ctx context.Context, r Runner, cfg *config.Config, d config.DeviceSpec) (isKnown bool, err error) {
	one := *cfg
	one.Devices = []config.DeviceSpec{d}
	f, _ := AskClients(ctx, r)
	for _, user := range []string{"", d.SSHUser} { // the first ssh goes without a user, Runnerpool goes with one
		way := []sshStop{{d.SSHAlias, user, false}}
		for i := 0; i < len(way); i++ {
			if i == 500 {
				return true, fmt.Errorf("ssh_alias %q goes over too many machines", d.SSHAlias)
			}
			set := sshSettings(ctx, r, way[i].name, way[i].user)
			hosts := []string{way[i].name, set["hostname"]}
			if way[i].isNumber {
				hosts, _ = hostsIn(set["hostname"])
			}
			for _, host := range hosts {
				f.SSHHosts[d.ID] = host
				if err := one.CheckMachine(f); err != nil {
					return host != "", errors.New(strings.TrimPrefix(err.Error(), "devices[0] "))
				}
			}
			stops, text, err := sshStops(way[i].name, set)
			if to := cfg.BarredIn(text); to != "" {
				return true, fmt.Errorf("violates the isolation rule (ssh to %s goes over %s, which is kept apart)", d.ID, to)
			}
			if err != nil {
				return true, fmt.Errorf("ssh_alias %q: %w", d.SSHAlias, err)
			}
			for _, stop := range stops {
				if !slices.Contains(way, stop) {
					way = append(way, stop)
				}
			}
		}
	}
	return true, nil
}

// AskClients asks both clients which names and addresses the machines have. silent are the ones that did not count, and why.
func AskClients(ctx context.Context, r Runner) (f config.MachineFacts, silent []string) {
	f = config.MachineFacts{Peers: map[string][]string{}, SSHHosts: map[string]string{}}
	for _, c := range tailscaleClients {
		st, err := askTailscale(ctx, r, c.cmd)
		if err != nil {
			silent = append(silent, c.name+": "+err.Error()+", its machines were not compared")
			continue
		}
		f.SelfNames = append(f.SelfNames, st.Self.tailscaleName())
		for _, p := range st.Peer {
			for _, name := range []string{p.tailscaleName(), p.DNSName, p.HostName} {
				f.Peers[name] = append(f.Peers[name], p.TailscaleIPs...)
			}
		}
	}
	return f, silent
}
