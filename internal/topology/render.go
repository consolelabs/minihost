package topology

import (
	"fmt"
	"io"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
)

func RenderASCII(w io.Writer, rep *TopologyReport, quiet bool) {
	fmt.Fprintf(w, "minihost topology (%s)\n", rep.Host)
	for _, iso := range rep.IsolationRules {
		fmt.Fprintf(w, "  kept apart: %s -/- %s: %s", iso.From, iso.To, strings.ReplaceAll(iso.Status, "_", " "))
		if iso.Reason != "" {
			fmt.Fprintf(w, " (%s)", iso.Reason)
		}
		fmt.Fprintln(w)
	}
	if quiet {
		for _, e := range rep.Errors {
			fmt.Fprintf(w, "  ERR  %s\n", e)
		}
		return
	}
	fmt.Fprintln(w, "\nMachines:")
	for _, m := range rep.Machines {
		up := fmt.Sprint(m.Reachable)
		if m.NotRead {
			up = "not read"
		}
		fmt.Fprintf(w, "  %-21s ips=%s reachable=%s\n", m.ID, strings.Join(m.TailnetIPs, ","), up)
	}
	fmt.Fprintln(w, "\nLinks:")
	for _, l := range rep.Links {
		fmt.Fprintf(w, "  %s -> %s [%s] %s\n", l.From, l.To, l.Kind, l.Status)
	}
	fmt.Fprintln(w, "\nDisks:")
	for _, d := range rep.Disks {
		state := fmt.Sprintf("used=%d%% ok=%v", d.UsedPct, d.OK)
		switch {
		case d.NotRead && d.UsedPct == 0:
			state = "not read"
		case d.NotRead:
			state = fmt.Sprintf("used=%d%% not read", d.UsedPct)
		case !d.Mounted:
			state = "not connected"
		case d.UsedPct == 0:
			state = fmt.Sprintf("used=not read ok=%v", d.OK)
		}
		fmt.Fprintf(w, "  %-10s %-12s %-12s %s\n", d.ID, d.Volume, d.Bus, state)
	}
	if n := rep.Network; n != nil {
		fmt.Fprintf(w, "\nNetwork:\n  WAN:   %s ip=%s derp=%s udp=%v\n", n.WAN.State, n.WAN.PublicIP, n.WAN.PreferredDERP, n.WAN.UDPDirect)
		fmt.Fprintf(w, "  Speed: mode=%s stale=%v cached_at=%s\n", n.Speed.Mode, n.Speed.Stale, n.Speed.CachedAt)
		dot, dnssec := fmt.Sprint(n.DNS.DoTEnabled), fmt.Sprint(n.DNS.DNSSECEnabled)
		if n.DNS.DoTNotRead {
			dot = "not read"
		}
		if n.DNS.DNSSECNotRead {
			dnssec = "not read"
		}
		fmt.Fprintf(w, "  DNS:   %s dot=%s dnssec=%s local=%s\n", n.DNS.Verdict, dot, dnssec, strings.Join(n.DNS.LocalResolvers, ","))
		if n.Mesh.Reason != "" {
			fmt.Fprintf(w, "  Mesh:  %s\n", n.Mesh.Reason)
		} else {
			fmt.Fprintf(w, "  Mesh:  %s router=%s online=%d offline=%d\n", n.Mesh.State, n.Mesh.MainRouter, n.Mesh.OnlineClientsTotal, n.Mesh.OfflineClientsKnown)
		}
		for _, node := range n.Mesh.Nodes {
			fmt.Fprintf(w, "    %-12s role=%-4s online=%v clients=%d %s\n", node.Alias, node.Role, node.Online, node.OnlineClients, node.Backhaul)
		}
		fmt.Fprintf(w, "  Tunnels:\n")
		for _, t := range n.Tunnels {
			fmt.Fprintf(w, "    %-18s state=%s restarts=%d\n", t.Name, t.State, t.Restarts)
		}
	}
	if len(rep.NotSetUp) > 0 {
		fmt.Fprintf(w, "\n%s: %s\n", config.NotSetUp, strings.Join(rep.NotSetUp, ", "))
	}
	for _, e := range rep.Errors {
		fmt.Fprintf(w, "  ERR  %s\n", e)
	}
}

func RenderDOT(w io.Writer, rep *TopologyReport) {
	fmt.Fprintln(w, "digraph minihost_topology {")
	fmt.Fprintln(w, "  rankdir=LR;")
	for _, m := range rep.Machines {
		fmt.Fprintf(w, "  %q [label=%q];\n", m.ID, m.ID+" ("+m.Hostname+")")
	}
	for _, l := range rep.Links {
		fmt.Fprintf(w, "  %q -> %q [label=%q];\n", l.From, l.To, l.Kind+" "+l.Status)
	}
	for _, iso := range rep.IsolationRules {
		fmt.Fprintf(w, "  // kept apart: %s -/- %s (%s)\n", iso.From, iso.To, strings.ReplaceAll(iso.Status, "_", " "))
	}
	fmt.Fprintln(w, "}")
}
