package restore

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/testenv"
)

// brokenHosts are the states in which restore has something to say to a person.
var brokenHosts = []struct {
	name   string
	breaks func(h *fakeHost)
}{
	{"nothing is there", func(h *fakeHost) {
		h.f.Stats, h.out = map[string]probe.PathStat{}, map[string]string{}
	}},
	{"password file and sshd are missing", func(h *fakeHost) {
		delete(h.f.Stats, "/etc/kcpassword")
		h.removeDropIn()
	}},
	{"password file is open to all, a run of sshd did not end, the disk is on USB", func(h *fakeHost) {
		h.f.Stats["/etc/kcpassword"] = probe.PathStat{Exists: true, Mode: 0o644}
		h.f.Stats[sshdKeysOnlyPending] = probe.PathStat{Exists: true, Mode: 0o600}
		h.disk("FLAG: Projects (disk6) links over USB, about 1 GB/s.\n")
	}},
	{"password file is a link, the disk is gone, the numbers are wrong", func(h *fakeHost) {
		h.f.Stats["/etc/kcpassword"] = probe.PathStat{Exists: true, Mode: 0o600, IsSymlink: true}
		h.disk("FLAG: Projects not found\n")
		for k, v := range h.out {
			if strings.HasPrefix(k, "dscl ") {
				h.out[k] = strings.ReplaceAll(v, "502", "503")
			}
		}
	}},
	{"the disk script gives no verdict", func(h *fakeHost) { h.disk("hello\n") }},
}

func (h *fakeHost) disk(says string) {
	for k := range h.out {
		if strings.HasSuffix(k, "disk-link-check") {
			h.out[k] = says
		}
	}
}

// allTexts is what a dry run says in each of these states, with the made-up folder of the test taken out.
func allTexts(t *testing.T, change func(*fakeHost, *config.Config)) string {
	t.Helper()
	var b strings.Builder
	for _, s := range brokenHosts {
		h, cfg := newHost(t)
		change(h, cfg)
		s.breaks(h)
		res, _ := h.run(t, cfg, true, "", "")
		fmt.Fprintf(&b, "== %s\n", s.name)
		for _, c := range res.Checks {
			if c.Status == StatusGate || c.Status == StatusFail {
				fmt.Fprintf(&b, "%s: %s\n    %s\n", c.ID, strings.ReplaceAll(c.Detail, h.repo, "BASE"), strings.ReplaceAll(c.Command, h.repo, "BASE"))
			}
		}
		if res.Error != "" {
			fmt.Fprintf(&b, "error: %s\n", res.Error)
		}
	}
	return b.String()
}

// asRecorded compares line by line. RECORD_TEXTS=1 writes the file again.
func asRecorded(t *testing.T, got, file string) {
	t.Helper()
	if os.Getenv("RECORD_TEXTS") != "" {
		if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	g, w := strings.Split(got+"\nEND", "\n"), strings.Split(string(want)+"\nEND", "\n")
	for i := range min(len(g), len(w)) {
		if g[i] != w[i] {
			t.Fatalf("line %d differs:\n got %q\nwant %q", i+1, g[i], w[i])
		}
	}
}

func TestTextsOfAHostAreAsRecorded(t *testing.T) {
	asRecorded(t, allTexts(t, func(*fakeHost, *config.Config) {}), "testdata/texts-of-noa-with-file.txt")
}

// noTexts is the home of the tests without a text or a file in host-tools.toml.
func noTexts(_ *fakeHost, cfg *config.Config) {
	cfg.HostTools.Say, cfg.HostTools.Read = nil, nil
}

func TestTextsWithoutTheFileNameNothingOfAHost(t *testing.T) {
	got := allTexts(t, noTexts)
	asRecorded(t, got, "testdata/texts-of-noa.txt")
	for _, w := range []string{"tools/", "BASE", ".py", "keys-only ", "runbook", "harden", "consolelabs", "toolkit"} {
		for _, line := range strings.Split(strings.ToLower(got), "\n") {
			if regexp.MustCompile(`(^|[^a-z0-9])` + regexp.QuoteMeta(strings.ToLower(w))).MatchString(line) {
				t.Errorf("%q is in: %s", w, line)
			}
		}
	}
}

// Each text is a command that would leave a mark. A run with --apply that meets every gate starts none of them.
func TestNoTextIsEverRun(t *testing.T) {
	for _, phase := range Phases {
		for _, s := range brokenHosts {
			h, cfg := newHost(t)
			s.breaks(h)
			tools := *cfg.HostTools
			tools.Say = map[string]string{}
			for name := range cfg.HostTools.Say {
				tools.Say[name] = "touch /MARK-" + name
			}
			cfg.HostTools = &tools
			h.run(t, cfg, false, phase, "")
			for _, c := range slices.Concat(h.f.ReadCalls, h.f.MutateCalls, h.f.EstateRootCalls, h.f.WriteCalls) {
				if strings.Contains(c, "MARK-") {
					t.Errorf("%s, %s: %s", phase, s.name, c)
				}
			}
		}
	}
}

// sshdText is what the step for sshd says to Noa, with only these texts of a host.
func sshdText(t *testing.T, say map[string]string, breaks func(*fakeHost, *config.Config)) CheckResult {
	t.Helper()
	h, cfg := newHost(t)
	noTexts(h, cfg)
	cfg.HostTools.Say, cfg.HostTools.Root = say, "/base"
	breaks(h, cfg)
	res, _ := h.run(t, cfg, true, "users", "")
	return res.Checks[slices.IndexFunc(res.Checks, func(c CheckResult) bool { return c.ID == "usr-sshd-keys-only" })]
}

func TestTheUserInTheTextForSSHD(t *testing.T) {
	say := map[string]string{"sshd_keys_only": "close --key {key} --operator {user}"}
	for want, change := range map[string]func(*config.Config){
		"mia": func(c *config.Config) { c.SystemSettings.Security.AutologinUser = "mia" },
		"noa": func(c *config.Config) { c.SystemSettings.Security.AutologinUser, c.Host.AutologinUser = "", "" }, // the name of the home folder
	} {
		c := sshdText(t, say, func(h *fakeHost, cfg *config.Config) { h.removeDropIn(); change(cfg) })
		if c.Command != "close --key /Users/noa/.ssh/id_rsa --operator "+want || !strings.Contains(c.Detail, " "+want+"@Noa-Mini.local ") {
			t.Errorf("%s: %q %q", want, c.Command, c.Detail)
		}
	}
}

// The text of the host says to run its command again. Without that command only the move takes the marker away.
func TestAnUnfinishedRunDoesNotComeBack(t *testing.T) {
	marker := func(h *fakeHost, _ *config.Config) { h.f.Stats[sshdKeysOnlyPending] = probe.PathStat{Exists: true} }
	say := map[string]string{"sshd_unfinished": "run it again, {file}"}
	if c := sshdText(t, say, marker); !strings.HasPrefix(c.Command, "sudo mv "+sshdKeysOnlyPending) || strings.Contains(c.Detail, "again") {
		t.Errorf("without its command: %+v", c)
	}
	say["sshd_keys_only"] = "close"
	if c := sshdText(t, say, marker); c.Command != "close" || c.Detail != "run it again, "+sshdKeysOnlyPending {
		t.Errorf("with both: %+v", c)
	}
}

// The general command runs in each shell of a person with a stand-in for sudo and sshd, in a folder of its own.
func TestTheGeneralCommandForSSHDTakesTheFileBack(t *testing.T) {
	const good, old = "PasswordAuthentication no\nKbdInteractiveAuthentication no\n", "# of Noa\n"
	for _, tc := range []struct{ name, before, sshd, after, cp string }{
		{"new, sshd takes it", "", "true", good, ""},
		{"new, sshd refuses", "", "false", "", ""},
		{"there, sshd takes it", old, "true", good, ""},
		{"there, sshd refuses", old, "false", old, ""},
		{"there, no copy can be made", old, "true", old, "false"},
		{"new, Ctrl-C", "", "kill -INT $PPID", "", ""},
		{"there, Ctrl-C", old, "kill -INT $PPID", old, ""},
		{"there, the terminal closes", old, "kill -HUP $PPID", old, ""},
		{"there, a stop from outside", old, "kill -TERM $PPID", old, ""},
	} {
		c := sshdText(t, nil, func(h *fakeHost, _ *config.Config) {
			if h.f.Files[keysOnlyFile] = []byte(tc.before); tc.before == "" {
				h.removeDropIn()
			}
		})
		if !strings.Contains(c.Detail, "confirm a key from another machine logs in (ssh ") {
			t.Errorf("%s: no word about the key: %s", tc.name, c.Detail)
		}
		if strings.Contains(c.Detail, "verify") {
			t.Errorf("%s: the command looks at no key: %s", tc.name, c.Detail)
		}
		for _, shell := range []string{"bash", "zsh", "fish"} {
			dir := t.TempDir()
			file := dir + "/sshd_config.d/000-keys-only.conf"
			_ = os.Mkdir(dir+"/sshd_config.d", 0o700)
			_ = os.WriteFile(dir+"/sudo", []byte("#!/bin/sh\nexec \"$@\"\n"), 0o700)
			_ = os.WriteFile(dir+"/sshd", []byte("#!/bin/sh\n"+tc.sshd+"\n"), 0o700)
			paths := []string{"/etc/ssh", dir, "sudo ", dir + "/sudo ", "sshd -t", dir + "/sshd -t"}
			if tc.cp != "" {
				paths = append(paths, "cp -p", dir+"/cp -p")
				_ = os.WriteFile(dir+"/cp", []byte("#!/bin/sh\n"+tc.cp+"\n"), 0o700)
			}
			if tc.before != "" {
				_ = os.WriteFile(file, []byte(tc.before), 0o600)
			}
			cmd := testenv.Shell(shell, dir, strings.NewReplacer(paths...).Replace(c.Command))
			if cmd == nil {
				continue // no such shell here
			}
			out, err := cmd.CombinedOutput()
			says := map[string]string{good: "", "": "the new file is gone again", old: "the old file is back"}[tc.after]
			if tc.cp != "" {
				says = "" // nothing was changed
			}
			if got, _ := os.ReadFile(file); !strings.Contains(c.Command, "/etc/ssh/") || string(got) != tc.after || (err == nil) != (tc.after == good) || !strings.Contains(string(out), says) {
				t.Errorf("%s, %s: %s\nleft %q, %v, %s", tc.name, shell, c.Command, got, err, out)
			}
		}
	}
}

// Each value of minihost.toml is one word of its command, also in "Noa's Mac mini". With a control character no command is shown.
func TestValuesOfTheSettingsInTheCommands(t *testing.T) {
	const name, q = "Noa's $(id) mini", `'Noa'\''s $(id) mini'`
	commands := func(value string, breaks func(*fakeHost)) (map[string]string, string) {
		h, cfg := newHost(t)
		noTexts(h, cfg)
		h.f.Stats, h.out = map[string]probe.PathStat{}, map[string]string{}
		cfg.Host.Name, cfg.Host.LocalHostname, cfg.Host.Timezone, cfg.SystemSettings.Security.AutologinUser = value, value, value, value
		cfg.Network.Tailscale.Nodes[0].Socket, cfg.Network.Tailscale.Nodes[0].Tags = value, []string{"tag:home", value}
		disk := &cfg.Storage.External[0]
		disk.ID, disk.Volume, disk.Mount, disk.RequiredBus = "plain", value, "", ""
		cfg.RootWall.LibexecDir = "/opt/" + value
		breaks(h)
		res, _ := h.run(t, cfg, true, "", "")
		got, sshd := map[string]string{}, ""
		for _, c := range res.Checks {
			if got[c.ID] = c.Command; c.ID == "usr-sshd-keys-only" {
				sshd = c.Detail
			}
		}
		return got, sshd
	}
	got, detail := commands(name, (*fakeHost).removeDropIn)
	for id, want := range map[string]string{
		"sys-computer-name":  "sudo scutil --set ComputerName " + q,
		"sys-local-hostname": "sudo scutil --set LocalHostName " + q,
		"sys-timezone":       "sudo systemsetup -settimezone " + q,
		"sys-autologin":      "sudo sysadminctl -autologin set -userName " + q + " -password -",
		"net-node-noa-mini":  "sudo /opt/homebrew/bin/tailscale --socket " + q + ` up --ssh --advertise-tags='tag:home,` + q[1:],
		"dsk-plain":          "diskutil mount " + q,
		"dmn-root-wall":      `sudo install -d -o root -g wheel -m 755 '/opt/` + q[1:],
	} {
		if got[id] != want {
			t.Errorf("%s:\n got %q\nwant %q", id, got[id], want)
		}
	}
	if login := " " + q + `@'Noa'\''s $(id) mini.local' true`; !strings.Contains(detail, login) { // private-data: allow a made-up name with a space
		t.Errorf("no %q in the test of the key: %s", login, detail)
	}
	bad := "x\x15id"
	got, _ = commands(bad, func(*fakeHost) {})
	for _, id := range []string{"sys-computer-name", "sys-local-hostname", "sys-timezone", "sys-autologin", "net-node-noa-mini", "dmn-root-wall"} {
		if c := got[id]; c == "" || strings.Contains(c, bad) || !strings.Contains(c, "control character") && id != "dmn-root-wall" {
			t.Errorf("%s with a control character: %q", id, c)
		}
	}
}

// A Match block in a file with a space in its name: the path is one word, and Noa hears to test the keys of those logins first.
func TestTheTextForAMatchBlock(t *testing.T) {
	const file = "/etc/ssh/sshd_config.d/100 noa.conf"
	block := func(say map[string]string) CheckResult {
		return sshdText(t, say, func(h *fakeHost, _ *config.Config) {
			h.f.Files[file] = []byte("Match User mia\n PasswordAuthentication yes\n")
			h.f.Dirs["/etc/ssh/sshd_config.d"], _ = fstest.MapFS{"000-keys-only.conf": {}, "100 noa.conf": {}}.ReadDir(".")
		})
	}
	const first = "remove that line; before that, confirm for each of these logins that its key works from another machine"
	if c := block(nil); c.Command != "sudo vi '"+file+"'" || !strings.Contains(c.Detail, first) {
		t.Errorf("without texts: %+v", c)
	}
	if c := block(map[string]string{"sshd_keys_only": "close"}); !strings.HasSuffix(c.Detail, "; remove that line") {
		t.Errorf("a host with its own command has another text now: %+v", c)
	}
}

// Without the name of the account only its own steps stop, and never as "all is well". Without a home restore does not start.
func TestTheAccountOfTheServices(t *testing.T) {
	h, cfg := newHost(t)
	delete(cfg.HostTools.Set, "service_user")
	res, code := h.run(t, cfg, true, "users", "")
	got := ""
	for _, c := range res.Checks {
		got += c.ID + " " + c.Status + "\n"
	}
	if code != 1 || !strings.Contains(got, "usr-service gate\n") || !strings.Contains(got, "usr-sshd-keys-only ") || strings.Contains(got, "usr-runner") {
		t.Errorf("code %d\n%s", code, got)
	}
	if res, code, _ := Run(context.Background(), cfg, Options{Runner: h.f, Store: h.store(), RepoRoot: h.repo, DryRun: true}); code != 2 || res.ErrorCode != CodeUsageOrConfig {
		t.Errorf("without a home: code %d %+v", code, res)
	}
}

func TestNoticeForTheStepsLeftOut(t *testing.T) {
	const want = "the account for services is not set up on this host, so its steps are left out (server_user)"
	for _, tc := range []struct {
		phase        string
		isSet, tells bool
	}{{"", false, true}, {"users", false, true}, {"system", false, false}, {"users", true, false}} {
		h, cfg := newHost(t)
		if !tc.isSet {
			delete(cfg.HostTools.Read, "server_user")
		}
		if res, _ := h.run(t, cfg, true, tc.phase, ""); strings.Contains(res.Notice, want) != tc.tells {
			t.Errorf("%+v: notice %q", tc, res.Notice)
		}
	}
}
