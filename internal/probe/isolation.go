package probe

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
)

// isolatedListed returns the isolated host that a Tailscale client lists as a peer, or "". ok is false when the client
// gave no answer that can prove anything.
func isolatedListed(ctx context.Context, r CmdRunner, cfg *config.Config, name string, args ...string) (host string, ok bool) {
	res := r.Run(ctx, name, args...)
	var st struct {
		BackendState string
		Peer         map[string]struct {
			HostName, DNSName  string
			TailscaleIPs, Tags []string
		}
	}
	if res.Err != nil || res.ExitCode != 0 || json.Unmarshal([]byte(res.Stdout), &st) != nil || st.BackendState != "Running" {
		return "", false
	}
	for _, p := range st.Peer {
		dns, _, _ := strings.Cut(p.DNSName, ".")
		for _, text := range append([]string{dns, p.HostName}, p.TailscaleIPs...) {
			if to := cfg.IsolatedAs(text); to != "" {
				return to, true
			}
		}
		for _, tag := range p.Tags {
			if tag == "tag:egress" {
				return dns, true
			}
		}
	}
	return "", true
}

// checkIsolation reads both Tailscale clients of the Mini. Only the service client can fail. That the app client, signed
// in as the owner, lists an isolated host is a known and accepted exception, docs/design/FLEET-DESIGN.md.
func checkIsolation(ctx context.Context, r CmdRunner, cfg *config.Config, add findingFn) {
	switch host, ok := isolatedListed(ctx, r, cfg, "/opt/homebrew/opt/tailscale/bin/tailscale", "--socket", "/var/run/tailscaled.socket", "status", "--json"); {
	case !ok:
		add("tailnet", "isolation", "warn", "", "not checked: the Tailscale service gave no answer")
	case host != "":
		add("tailnet", "isolation", "fail", "device_isolation_violation", "the Tailscale service lists "+host)
	default:
		add("tailnet", "isolation", "pass", "", "the Tailscale service lists no isolated host")
	}
	if host, _ := isolatedListed(ctx, r, cfg, "/Applications/Tailscale.app/Contents/MacOS/Tailscale", "status", "--json"); host != "" {
		add("tailnet", "isolation-app", "pass", "known_exception", "the Tailscale app lists "+host+". Accepted: Mini Host never connects to it")
	}
}
