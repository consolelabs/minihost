package devices

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/testenv"
)

// answers changes what the two clients and the routing table say. nil keeps the good answer.
func answers(t *testing.T, service, app, routes *probe.CmdResult) *fakeRunner {
	f := baseFake(t, "/repo")
	good := f.cmds
	f.cmds = func(n string, a []string) probe.CmdResult {
		j := n + " " + strings.Join(a, " ")
		for part, res := range map[string]*probe.CmdResult{"tailscaled.socket status": service, "Tailscale status": app, "netstat -rn": routes} {
			if res != nil && strings.Contains(j, part) {
				return *res
			}
		}
		return good(n, a)
	}
	return f
}

func live(t *testing.T, f *fakeRunner) (rep *DeviceListReport, online map[string]string, table string, code int) {
	t.Helper()
	rep, code, err := ListDevices(context.Background(), fleetCfg(t), ListOptions{Runner: f, RepoRoot: "/repo", Live: true})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var told struct{ Devices []map[string]any }
	if err := json.Unmarshal(raw, &told); err != nil {
		t.Fatal(err)
	}
	online = map[string]string{}
	for _, d := range told.Devices {
		word := "not read"
		if on, ok := d["online"].(bool); ok {
			word = map[bool]string{true: "online", false: "offline"}[on]
		}
		online[d["id"].(string)] = word
	}
	var buf bytes.Buffer
	RenderTable(&buf, rep, false)
	for _, line := range strings.Split(buf.String(), "\n") {
		if f := strings.Fields(line); len(f) > 0 && online[f[0]] != "" && !strings.HasSuffix(line, online[f[0]]) {
			t.Errorf("the JSON says %s, the list says %q", online[f[0]], line)
		}
	}
	return rep, online, buf.String(), code
}

// A client that gave no answer says nothing about a machine. In the made-up fleet only the app knows build-mini, and there it is offline.
func TestAMachineThatWasNotReadIsNotOffline(t *testing.T) {
	gone := probe.CmdResult{ExitCode: 2, Err: fs.ErrNotExist}
	for what, c := range map[string]struct {
		service, app *probe.CmdResult
		want, err    string
	}{
		"both answer, and it is offline":   {nil, nil, "offline", ""},
		"the app answers as an app":        {nil, &probe.CmdResult{Stdout: testenv.GUILine}, "not read", "tailscale app status failed: no JSON in its answer"},
		"the app says nothing":             {nil, &probe.CmdResult{}, "not read", "tailscale app status failed: no JSON in its answer"},
		"the app has empty JSON":           {nil, &probe.CmdResult{Stdout: "{}"}, "not read", "tailscale app status failed: no status in its answer"},
		"the app ends with an error":       {nil, &probe.CmdResult{ExitCode: 1, Stderr: "failed to connect"}, "not read", "tailscale app status failed: exit code 1"},
		"the app is late":                  {nil, &probe.CmdResult{ExitCode: 2, Err: errors.New("timed out")}, "not read", "tailscale app status failed: timed out"},
		"the app is signed out":            {nil, &probe.CmdResult{Stdout: `{"BackendState":"NeedsLogin","Self":{}}`}, "not read", ""},
		"the app is stopped, its list old": {nil, &probe.CmdResult{Stdout: strings.Replace(fix(t, "tailscale-status-app.json"), `{"Self"`, `{"BackendState":"Stopped","Self"`, 1)}, "not read", ""},
		"the service is silent":            {&probe.CmdResult{Stdout: testenv.GUILine}, nil, "offline", "tailscale brew status failed: no JSON in its answer"},
		"nobody installed the service":     {&gone, nil, "offline", "tailscale brew status failed: file does not exist"},
		"nobody installed Tailscale":       {&gone, &gone, "not read", "tailscale brew status failed: file does not exist"},
	} {
		t.Run(what, func(t *testing.T) {
			rep, online, table, code := live(t, answers(t, c.service, c.app, nil))
			if online["build-mini"] != c.want {
				t.Errorf("build-mini is %s, want %s\n%s", online["build-mini"], c.want, table)
			}
			if all := strings.Join(rep.Errors, "\n"); !strings.Contains(all, c.err) || c.err == "" && all != "" {
				t.Errorf("errors %q, want %q", all, c.err)
			}
			if want := map[bool]int{true: 1, false: 2}[c.err == ""]; code != want {
				t.Errorf("exit %d, want %d", code, want)
			}
		})
	}
}

// What one client saw stays true when the other one is silent.
func TestWhatOneClientSawStays(t *testing.T) {
	_, online, table, _ := live(t, answers(t, nil, &probe.CmdResult{Stdout: testenv.GUILine}, nil))
	if online["mini"] != "online" || online["air"] != "online" {
		t.Errorf("the service saw both\n%s", table)
	}
}

// A rule is kept only when all that could break it was read.
func TestARuleThatWasNotCheckedIsNotKept(t *testing.T) {
	gui, silent := &probe.CmdResult{Stdout: testenv.GUILine}, &probe.CmdResult{ExitCode: 1}
	lists := &probe.CmdResult{Stdout: strings.Replace(fix(t, "tailscale-status-brew.json"), `"p3":`, `"p4":{"HostName":"work-gateway","Tags":["tag:egress"]},"p3":`, 1)}
	// Half an answer: nobody can trust what it leaves out, and a peer that it names is still there.
	failed, late := &probe.CmdResult{ExitCode: 1, Stdout: lists.Stdout}, &probe.CmdResult{ExitCode: 2, Err: errors.New("timed out"), Stdout: lists.Stdout}
	odd := &probe.CmdResult{Stdout: strings.Replace(lists.Stdout, `"p3":{`, `"p3":{"Tags":7,`, 1)}
	for what, c := range map[string]struct {
		service, app, routes *probe.CmdResult
		fleet, want, reason  string
	}{
		"all was read":                         {nil, nil, nil, "", "ok", ""},
		"the app does not count":               {nil, gui, nil, "", "ok", ""},
		"the service answers no JSON":          {gui, nil, nil, "", "not_read", "the Tailscale service was not read"},
		"the service ends with an error":       {silent, nil, nil, "", "not_read", "the Tailscale service was not read"},
		"the service is stopped":               {&probe.CmdResult{Stdout: `{"BackendState":"Stopped","Self":{"DNSName":"noa-mini.noa-home.ts.net."}}`}, nil, nil, "", "not_read", "the Tailscale service was not read"},
		"netstat ends with an error":           {nil, nil, silent, "", "not_read", "the routing table was not read"},
		"netstat says nothing":                 {nil, nil, &probe.CmdResult{}, "", "not_read", "the routing table was not read"},
		"a broken fleet.json":                  {nil, nil, nil, `{"links":`, "not_read", "fleet.json was not read"},
		"a break that was seen, and a silent":  {lists, nil, silent, "", "violated", "brew tailscaled peers with work-gateway"},
		"a break, and exit code 1":             {failed, nil, nil, "", "violated", "brew tailscaled peers with work-gateway"},
		"a break, and too late":                {late, nil, nil, "", "violated", "brew tailscaled peers with work-gateway"},
		"a break, and a field of another type": {odd, nil, nil, "", "violated", "brew tailscaled peers with work-gateway"},
	} {
		t.Run(what, func(t *testing.T) {
			f := answers(t, c.service, c.app, c.routes)
			if c.fleet != "" {
				f.files[filepath.Join("/repo", "docs/infra/fleet.json")] = []byte(c.fleet)
			}
			rep, _, table, code := live(t, f)
			if got := rep.IsolationRules[0]; got.Status != c.want || !strings.Contains(got.Reason, c.reason) {
				t.Errorf("got %s (%s), want %s (%s)", got.Status, got.Reason, c.want, c.reason)
			}
			if c.want == "not_read" && (!strings.Contains(table, "-/- work-gateway: not read (") || code == 0) {
				t.Errorf("exit %d, the list says\n%s", code, table)
			}
		})
	}
}

// Half an answer counts against a rule only. It is still an error, and nobody is online or offline by it.
func TestHalfAnAnswerIsStillUnread(t *testing.T) {
	all := strings.Replace(fix(t, "tailscale-status-brew.json"), `"Self":{`, `"Self":{"Online":true,`, 1)
	for what, c := range map[string]struct {
		res probe.CmdResult
		err string
	}{
		"exit code 1":             {probe.CmdResult{ExitCode: 1, Stdout: all}, "tailscale brew status failed: exit code 1"},
		"a field of another type": {probe.CmdResult{Stdout: strings.Replace(all, `"p3":{`, `"p3":{"Tags":7,`, 1)}, "tailscale brew status failed: no JSON in its answer"},
	} {
		rep, online, table, code := live(t, answers(t, &c.res, &probe.CmdResult{Stdout: testenv.GUILine}, nil))
		if online["mini"] != "not read" || online["air"] != "not read" || rep.IsolationRules[0].Status != "not_read" {
			t.Errorf("%s: %v, %+v\n%s", what, online, rep.IsolationRules, table)
		}
		if code != 2 || !strings.Contains(strings.Join(rep.Errors, "\n"), c.err) {
			t.Errorf("%s: exit %d, errors %q", what, code, rep.Errors)
		}
	}
}

// Without --live nobody asks the network, so nobody can say that it connects nothing.
func TestARuleWithoutLiveIsNotRead(t *testing.T) {
	rep, code, err := ListDevices(context.Background(), fleetCfg(t), ListOptions{Runner: baseFake(t, "/repo"), RepoRoot: "/repo"})
	if err != nil || code != 0 || rep.IsolationRules[0].Status != "not_read" {
		t.Errorf("err %v, exit %d, %+v", err, code, rep.IsolationRules)
	}
}

// A machine that joined again leaves its old entry behind, with a key that ended.
func TestALiveEntryWinsOverAnExpiredOne(t *testing.T) {
	const (
		old    = `{"HostName":"build-mini","DNSName":"build-mini.noa-other.ts.net.","TailscaleIPs":["198.51.100.90"],"Online":false,"Expired":true}`
		oldNow = `{"HostName":"build-mini","DNSName":"build-mini.work-team.ts.net.","TailscaleIPs":["198.51.100.20"],"Online":false,"Expired":true}`
		up     = `{"HostName":"build-mini","DNSName":"build-mini.noa-home.ts.net.","TailscaleIPs":["198.51.100.91"],"Online":true}`
		down   = `{"HostName":"build-mini","DNSName":"build-mini.noa-home.ts.net.","TailscaleIPs":["198.51.100.91"],"Online":false}`
		self   = `{"BackendState":"Running","Self":{"DNSName":"mac-mini.noa-home.ts.net.","Online":true},"Peer":{`
	)
	for what, c := range map[string]struct{ app, want string }{
		"the same name":                 {`"a":` + old + `,"b":` + up, "online"},
		"the settings have the old one": {`"a":` + oldNow + `,"b":` + up, "online"},
		"the live one is offline":       {`"a":` + oldNow + `,"b":` + down, "offline"},
		"only the old one":              {`"a":` + oldNow, "offline"},
		"only one, and it is offline":   {`"b":` + down, "offline"},
	} {
		// The order of a Go map is not fixed, so one try proves nothing.
		for range 20 {
			_, online, _, _ := live(t, answers(t, nil, &probe.CmdResult{Stdout: self + c.app + `}}`}, nil))
			if online["build-mini"] != c.want {
				t.Errorf("%s: build-mini is %s, want %s", what, online["build-mini"], c.want)
				break
			}
		}
	}
	// The old entry is in the client that answered, the live one can be in the other.
	expired := &probe.CmdResult{Stdout: self + `"a":` + oldNow + `}}`}
	if _, online, _, _ := live(t, answers(t, expired, &probe.CmdResult{Stdout: testenv.GUILine}, nil)); online["build-mini"] != "not read" {
		t.Errorf("only an expired entry was read: build-mini is %s", online["build-mini"])
	}
}
