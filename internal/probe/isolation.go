package probe

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
)

// isolatedListed returns the isolated host that a Tailscale client lists as a peer, or "". The error says why the client
// gave no answer that can prove anything.
func isolatedListed(ctx context.Context, r CmdRunner, cfg *config.Config, name string, args ...string) (host string, err error) {
	var st struct {
		BackendState string
		Peer         map[string]struct {
			HostName, DNSName  string
			TailscaleIPs, Tags []string
		}
	}
	if err := gate.ReadJSON(r.Run(ctx, name, args...), &st); err != nil {
		return "", err
	} else if st.BackendState != "Running" {
		return "", fmt.Errorf("state is %q", st.BackendState)
	}
	for _, p := range st.Peer {
		dns, _, _ := strings.Cut(p.DNSName, ".")
		for _, text := range append([]string{dns, p.HostName}, p.TailscaleIPs...) {
			if to := cfg.IsolatedAs(text); to != "" {
				return to, nil
			}
		}
		for _, tag := range p.Tags {
			if tag == "tag:egress" {
				return dns, nil
			}
		}
	}
	return "", nil
}

// checkIsolation reads both Tailscale clients of the Mini. Only the service client can fail. That the app client, signed
// in as the owner, lists an isolated host is a known and accepted exception, docs/design/FLEET-DESIGN.md.
func checkIsolation(ctx context.Context, r CmdRunner, cfg *config.Config, add findingFn) {
	switch host, err := isolatedListed(ctx, r, cfg, "/opt/homebrew/opt/tailscale/bin/tailscale", "--socket", "/var/run/tailscaled.socket", "status", "--json"); {
	case err != nil:
		add("tailnet", "isolation", "warn", "", "not read: the Tailscale service gave no answer ("+err.Error()+")")
	case host != "":
		add("tailnet", "isolation", "fail", "device_isolation_violation", "the Tailscale service lists "+host)
	default:
		add("tailnet", "isolation", "pass", "", "the Tailscale service lists no isolated host")
	}
	switch host, err := isolatedListed(ctx, r, cfg, "/Applications/Tailscale.app/Contents/MacOS/Tailscale", "status", "--json"); {
	case errors.Is(err, fs.ErrNotExist): // nobody installed the app
	case err != nil:
		add("tailnet", "isolation-app", "skip", "", "not read: the Tailscale app gave no answer ("+err.Error()+")")
	case host != "":
		add("tailnet", "isolation-app", "pass", "known_exception", "the Tailscale app lists "+host+". Accepted: Mini Host never connects to it")
	}
}
