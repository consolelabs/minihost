package importer

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

func q(s string) string { return strconv.Quote(s) }
func arr(items []string) string {
	ps := make([]string, len(items))
	for i, s := range items {
		ps[i] = q(s)
	}
	return "[" + strings.Join(ps, ", ") + "]"
}
func arrW(b *strings.Builder, key string, items []string) {
	if one := arr(items); len(items) == 0 || len(key)+3+len(one) <= 240 {
		fmt.Fprintf(b, "%s = %s\n", key, one)
		return
	}
	fmt.Fprintf(b, "%s = [\n", key)
	ln := "  "
	for i, s := range items {
		tok := q(s)
		if i+1 < len(items) {
			tok += ","
		}
		if len(ln) > 2 && len(ln)+1+len(tok) > 240 {
			b.WriteString(ln + "\n")
			ln = "  " + tok
		} else if len(ln) > 2 {
			ln += " " + tok
		} else {
			ln += tok
		}
	}
	b.WriteString(ln + "\n]\n")
}
func kvs(b *strings.Builder, pairs ...string) {
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			fmt.Fprintf(b, "%s = %s\n", pairs[i], q(pairs[i+1]))
		}
	}
}
func kva(b *strings.Builder, k string, v []string) {
	if len(v) > 0 {
		fmt.Fprintf(b, "%s = %s\n", k, arr(v))
	}
}
func kvb(b *strings.Builder, k string, v bool) {
	if v {
		fmt.Fprintf(b, "%s = true\n", k)
	}
}
func kvi(b *strings.Builder, k string, v int) {
	if v != 0 {
		fmt.Fprintf(b, "%s = %d\n", k, v)
	}
}
func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func renderDraft(d *draft) string {
	var b strings.Builder
	c, sel := &d.cfg, d.selected
	if len(d.leftOut) > 0 {
		b.WriteString("# host-tools.toml does not name what reads these parts. Each is left out, or its line says what is written instead:\n")
	}
	for _, words := range d.leftOut {
		fmt.Fprintf(&b, "# - %s\n", words)
	}
	fmt.Fprintf(&b, "schema_version = %d\n", c.SchemaVersion)
	if sel["host"] {
		fmt.Fprintf(&b, "[host]\nname = %s\nlocal_hostname = %s\ntimezone = %s\nlan_interface = %s\nlan_ip = %s\nautologin_user = %s\nfilevault = %v\nsystems_file = %s\n",
			q(c.Host.Name), q(c.Host.LocalHostname), q(c.Host.Timezone), q(c.Host.LANInterface), q(c.Host.LANIP), q(c.Host.AutologinUser), c.Host.FileVault, q(c.Host.SystemsFile))
	}
	if sel["devices"] {
		for _, dev := range c.Devices {
			fmt.Fprintf(&b, "[[devices]]\nid = %s\nrole = %s\nroles = %s\nstate = %s\n", q(dev.ID), q(dev.Role), arr(dev.Roles), q(dev.State))
			kvs(&b, "tailnet", dev.Tailnet, "tailscale_name", dev.TailscaleName, "tailscale_ip", dev.TailscaleIP, "secondary_ts", dev.SecondaryTS, "share_mode", dev.ShareMode, "ssh_alias", dev.SSHAlias, "ssh_user", dev.SSHUser, "ssh_key_ref", dev.SSHKeyRef, "runnerpool_hub", dev.RunnerpoolHub)
			kva(&b, "tags", dev.Tags)
			fmt.Fprintf(&b, "expected_services = %s\n", arr(dev.ExpectedServices))
			kvb(&b, "primary_host", dev.PrimaryHost)
		}
		for _, iso := range c.DeviceIsolation {
			fmt.Fprintf(&b, "[[devices.isolation]]\nfrom = %s\nto = %s\nexpected = %s\nreason = %s\n", q(iso.From), q(iso.To), q(iso.Expected), q(iso.Reason))
			kva(&b, "also_named", iso.AlsoNamed)
		}
	}
	if sel["storage"] {
		fmt.Fprintf(&b, "[storage.internal]\nmount = %s\nmax_used_pct = %d\n", q(c.Storage.Internal.Mount), c.Storage.Internal.MaxUsedPct)
		for _, e := range c.Storage.External {
			fmt.Fprintf(&b, "[[storage.external]]\nid = %s\nvolume = %s\nmount = %s\ntier = %s\nrequired_bus = %s\n", q(e.ID), q(e.Volume), q(e.Mount), q(e.Tier), q(e.RequiredBus))
			if note := d.quotaNotes[e.Volume]; note != "" {
				fmt.Fprintf(&b, "# %s\n", note)
			}
			kvi(&b, "quota_gb", e.QuotaGB)
			kvi(&b, "max_used_pct", e.MaxUsedPct)
			fmt.Fprintf(&b, "owners_enabled = %v\nencrypted = %v\n", e.OwnersEnabled, e.Encrypted)
			kvs(&b, "passphrase_ref", e.PassphraseRef)
		}
		for _, sl := range c.Storage.Symlinks {
			fmt.Fprintf(&b, "[[storage.symlinks]]\npath = %s\ntarget = %s\n", q(sl.Path), q(sl.Target))
		}
	}
	if sel["packages"] {
		p := &c.Packages
		b.WriteString("[packages]\n")
		kvs(&b, "brewfile_source", p.BrewfileSource)
		for _, row := range []struct {
			k string
			v []string
		}{{"brew_taps", p.BrewTaps}, {"brew_formulae", p.BrewFormulae}, {"brew_casks", p.BrewCasks}, {"mas_apps", p.MasApps}, {"uv_tools", p.UVTools}, {"cargo_crates", p.CargoCrates}, {"npm_globals", p.NPMGlobals}} {
			arrW(&b, row.k, row.v)
		}
		kvs(&b, "agent_pins_file", p.AgentPinsFile, "ollama_pins", p.OllamaPins)
		if len(p.BrewFormulaOpts) > 0 {
			b.WriteString("[packages.brew_formula_opts]\n")
			for _, k := range sortedKeys(p.BrewFormulaOpts) {
				o, ps := p.BrewFormulaOpts[k], []string{}
				if len(o.Args) > 0 {
					ps = append(ps, "args = "+arr(o.Args))
				}
				if o.Link != nil {
					ps = append(ps, fmt.Sprintf("link = %v", *o.Link))
				}
				if o.RestartService != "" {
					ps = append(ps, "restart_service = "+q(o.RestartService))
				}
				fmt.Fprintf(&b, "%s = { %s }\n", k, strings.Join(ps, ", "))
			}
		}
	}
	if sel["tailscale"] {
		ts := &c.Network.Tailscale
		fmt.Fprintf(&b, "[network.tailscale]\ntailnet = %s\npeer_probe_ip = %s\nmagic_dns = %v\nauth_key_ref = %s\n[network.tailscale.acl]\nsource = %s\npolicy_url = %s\napi_token_ref = %s\nssh_rules_note = %s\n",
			q(ts.Tailnet), q(ts.PeerProbeIP), ts.MagicDNS, q(ts.AuthKeyRef), q(ts.ACL.Source), q(ts.ACL.PolicyURL), q(ts.ACL.APITokenRef), q(ts.ACL.SSHRulesNote))
		for _, n := range ts.Nodes {
			fmt.Fprintf(&b, "[[network.tailscale.nodes]]\nname = %s\nkind = %s\n", q(n.Name), q(n.Kind))
			kvs(&b, "socket", n.Socket)
			fmt.Fprintf(&b, "expected_ip = %s\ntags = %s\nssh = %v\naccept_routes = %v\n", q(n.ExpectedIP), arr(n.Tags), n.SSH, n.AcceptRoutes)
			if len(n.BoundPorts) > 0 {
				ps := make([]string, len(n.BoundPorts))
				for i, v := range n.BoundPorts {
					ps[i] = strconv.Itoa(v)
				}
				fmt.Fprintf(&b, "bound_ports = [%s]\n", strings.Join(ps, ", "))
			}
			kvs(&b, "auth_key_ref", n.AuthKeyRef)
		}
		for _, sv := range ts.Serve {
			fmt.Fprintf(&b, "[[network.tailscale.serve]]\nnode = %s\nproto = %s\nlisten_port = %d\ntarget = %s\ntailnet_only = %v\n", q(sv.Node), q(sv.Proto), sv.ListenPort, q(sv.Target), sv.TailnetOnly)
		}
		fmt.Fprintf(&b, "[network.tailscale.funnel]\nenabled = %v\nroutes = %s\n[network.tailscale.exit_node]\nadvertise = %v\nuse_exit_node = %s\nallow_lan_access = %v\n",
			ts.Funnel.Enabled, arr(ts.Funnel.Routes), ts.ExitNode.Advertise, q(ts.ExitNode.UseExitNode), ts.ExitNode.AllowLANAccess)
	}
	if sel["dns"] {
		dns := &c.Network.DNS
		fmt.Fprintf(&b, "[network.dns]\nrouter_ip = %s\ndot_enabled = %v\ndnssec_enabled = %v\n", q(dns.RouterIP), dns.DoTEnabled, dns.DNSSECEnabled)
		arrW(&b, "dot_upstreams", dns.DoTUpstreams)
		kvs(&b, "router_cred_ref", dns.RouterCredRef)
		fmt.Fprintf(&b, "local_resolvers = %s\ncolima_docker_dns = %s\n", arr(dns.LocalResolvers), arr(dns.ColimaDockerDNS))
		for _, r := range dns.Records {
			fmt.Fprintf(&b, "[[network.dns.records]]\nzone = %s\nname = %s\ntype = %s\nvalue = %s\nproxied = %v\n", q(r.Zone), q(r.Name), q(r.Type), q(r.Value), r.Proxied)
		}
	}
	if sel["tunnels"] {
		for _, t := range c.Network.CloudflareTunnels {
			fmt.Fprintf(&b, "[[network.cloudflare_tunnels]]\nname = %s\njob = %s\nsubjob = %s\naccount_scope = %s\ntoken_ref = %s\n", q(t.Name), q(t.Job), q(t.Subjob), q(t.AccountScope), q(t.TokenRef))
			kvs(&b, "token_file", t.TokenFile, "config_file", t.ConfigFile)
			fmt.Fprintf(&b, "ingress = %s\n", arr(t.Ingress))
		}
	}
	if sel["caddy"] {
		cd := &c.Network.Caddy
		fmt.Fprintf(&b, "[network.caddy]\nconfig_source = %s\nsecrets_env = %s\ncf_dns_token_ref = %s\nbasic_auth_ref = %s\n", q(cd.ConfigSource), q(cd.SecretsEnv), q(cd.CFDNSTokenRef), q(cd.BasicAuthRef))
		for _, s := range cd.Sites {
			fmt.Fprintf(&b, "[[network.caddy.sites]]\nhost = %s\nbind = %s\n", q(s.Host), q(s.Bind))
			kvs(&b, "tls", s.TLS, "auth", s.Auth, "redirect", s.Redirect)
			if len(s.Routes) > 0 {
				arrW(&b, "routes", s.Routes)
			}
			kvs(&b, "unknown_action", s.UnknownAction)
		}
	}
	if sel["connect"] {
		oc := &c.Secrets.OnePasswordConnect
		fmt.Fprintf(&b, "[secrets.onepassword_connect]\nruntime = %s\nloopback_url = %s\ntailnet_url = %s\ndaemon_job = %s\nforwarder_job = %s\ncredentials_file = %s\ncredentials_ref = %s\ntoken_file = %s\ntoken_ref = %s\nvaults = %s\nverify_cmd = %s\n",
			q(oc.Runtime), q(oc.LoopbackURL), q(oc.TailnetURL), q(oc.DaemonJob), q(oc.ForwarderJob), q(oc.CredentialsFile), q(oc.CredentialsRef), q(oc.TokenFile), q(oc.TokenRef), arr(oc.Vaults), q(oc.VerifyCmd))
	}
	if sel["users"] {
		for _, g := range c.Groups {
			fmt.Fprintf(&b, "[[groups]]\nname = %s\ngid = %d\n", q(g.Name), g.GID)
		}
		for _, u := range c.UserList {
			fmt.Fprintf(&b, "[[users]]\nname = %s\nuid = %d\ngroup = %s\ngid = %d\nrole = %s\nshell = %s\n", q(u.Name), u.UID, q(u.Group), u.GID, q(u.Role), q(u.Shell))
			kvb(&b, "hidden", u.Hidden)
			kvb(&b, "refuse_staff", u.RefuseStaff)
			kvs(&b, "home_mode", u.HomeMode, "operator_acl", u.OperatorACL, "password_ref", u.PasswordRef, "bootstrap_cmd", u.BootstrapCmd)
			kva(&b, "extra_groups", u.ExtraGroups)
		}
	}
	if sel["littlesnitch"] {
		ls := &c.Firewall.LittleSnitch
		fmt.Fprintf(&b, "[firewall.little_snitch]\ninstalled = %v\napp_path = %s\nxpl_read_policy = %s\n", ls.Installed, q(ls.AppPath), q(ls.XPLReadPolicy))
		for _, r := range ls.RequiredRules {
			fmt.Fprintf(&b, "[[firewall.little_snitch.required_rules]]\nprocess = %s\ndirection = %s\nremote = %s\nports = %s\naction = %s\n", q(r.Process), q(r.Direction), q(r.Remote), q(r.Ports), q(r.Action))
		}
	}
	if sel["system"] {
		ss := &c.SystemSettings
		fmt.Fprintf(&b, "[system_settings.power]\nautorestart = %d\nsleep = %d\ndisksleep = %d\npowernap = %d\n[system_settings.security]\nfilevault = %v\nautologin_user = %s\nsshd_keys_only = %v\nsoftwareupdate_auto_os = %v\n[system_settings.sysctl]\n",
			ss.Power.Autorestart, ss.Power.Sleep, ss.Power.Disksleep, ss.Power.Powernap, ss.Security.FileVault, q(ss.Security.AutologinUser), ss.Security.SSHDKeysOnly, ss.Security.SoftwareUpdateAutoOS)
		for _, k := range sortedKeys(ss.Sysctl) {
			fmt.Fprintf(&b, "%s = %d\n", q(k), ss.Sysctl[k])
		}
		fmt.Fprintf(&b, "[system_settings.pf]\nenabled = %v\njob = %s\n", ss.PF.Enabled, q(ss.PF.Job))
		for _, a := range ss.PF.Anchors {
			fmt.Fprintf(&b, "[[system_settings.pf.anchors]]\nsubjob = %s\nevery = %s\nanchor = %s\nloader = %s\n", q(a.Subjob), q(a.Every), q(a.Anchor), q(a.Loader))
		}
		fmt.Fprintf(&b, "[system_settings.sudoers]\nmanaged_by = %s\n", q(ss.Sudoers.ManagedBy))
		arrW(&b, "files", ss.Sudoers.Files)
	}
	if sel["jobs"] {
		if d.includeUnmanag {
			for _, u := range d.unmanaged {
				fmt.Fprintf(&b, "# unmanaged: %s\n", u)
			}
		}
		for _, j := range c.Jobs {
			fmt.Fprintf(&b, "[[jobs]]\nlabel = %s\nuser = %s\nownership = %s\nsystem_id = %s\npackaging = %s\n", q(j.Label), q(j.User), q(j.Ownership), q(j.SystemID), q(j.Packaging))
			kvs(&b, "domain", j.Domain, "associated_bundle_id", j.AssociatedBundleID, "estate_root_verb", j.EstateRootVerb, "plist_source", j.PlistSource, "heartbeat_file", j.HeartbeatFile)
			kvb(&b, "active_guard", j.ActiveGuard)
		}
		// After the jobs: a strict TOML reader takes no table [jobs.x] in front of the first [[jobs]].
		if d.scanNote != "" {
			fmt.Fprintf(&b, "# %s\n", d.scanNote)
		}
		b.WriteString("[jobs.scopes]\n")
		arrW(&b, "scan_dirs", c.JobScopes.ScanDirs)
		b.WriteString("# Jobs on this Mac that came with an app or with Homebrew, or that the settings of now leave alone.\n[jobs.unmanaged_allowlist]\n")
		arrW(&b, "prefixes", c.UnmanagedAllowlist.Prefixes)
		arrW(&b, "labels", c.UnmanagedAllowlist.Labels)
	}
	if d.wantAll {
		rw := &c.RootWall
		fmt.Fprintf(&b, "[root_wall]\nlibexec_dir = %s\nlog_dir = %s\nestate_root_bin = %s\nrequired_team = %s\n", q(rw.LibexecDir), q(rw.LogDir), q(rw.EstateRootBin), q(rw.RequiredTeam))
		for _, ch := range c.Checks {
			fmt.Fprintf(&b, "[[checks]]\nname = %s\nkind = %s\n", q(ch.Name), q(ch.Kind))
			kvs(&b, "url", ch.URL, "cmd", ch.Cmd, "expect_contains", ch.ExpectContains, "path", ch.Path, "team_id", ch.TeamID)
			kvi(&b, "expect_status", ch.ExpectStatus)
		}
		if len(c.Monitoring) > 0 {
			var m struct {
				OwnerPlane    string `json:"owner_plane"`
				ManageSending bool   `json:"manage_sending"`
			}
			_ = json.Unmarshal(c.Monitoring, &m)
			fmt.Fprintf(&b, "[monitoring]\nowner_plane = %s\nmanage_sending = %v\n", q(m.OwnerPlane), m.ManageSending)
		}
		fmt.Fprintf(&b, "[backup]\nsnapshot_helper = %s\nrestic_repo = %s\n[app]\nbundle_id = %s\nstarter_path = %s\npending_dir = %s\n",
			q(c.Backup.SnapshotHelper), q(c.Backup.ResticRepo), q(c.App.BundleID), q(c.App.StarterPath), q(c.App.PendingDir))
	}
	return b.String()
}
