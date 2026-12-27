package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/planner"
	"github.com/consolelabs/minihost/internal/probe"
)

const mayPrepare = `{"schema_version":1,"read":{"jobs":true,"machines":true},"prepare":true}`

func planned() map[string]any {
	return map[string]any{"plan": planner.Plan{PlanID: "plan-1", Errors: []string{"com.noa.photos: not read", "users: not read"}, ErrorsOf: map[string][]string{"jobs": {"com.noa.photos: not read"}, "users": {"users: not read"}}, Steps: []planner.PlanStep{
		{ID: "s1", Target: "jobs", Action: "restart_job", Subject: "com.noa.photos", Summary: "last exit 1", CommandHint: "launchctl kickstart --token zebra77", Desired: "/Users/noa/x --flag", Live: "PATH=/Users/noa/bin"},
		{ID: "s2", Target: "disks", Action: "mount_disk", Subject: "Backup", Summary: "from /Users/noa/disks/backup.conf", Privilege: "human_gate"},
		{ID: "s3", Target: "users", Action: "bootstrap_user", Subject: "runner"}, {ID: "s4", Target: "jobs", Action: "stage_job", Subject: "com.noa.host.1password-connect"},
	}}}
}

func prepare(title, why string, steps ...string) string {
	args, _ := json.Marshal(map[string]any{"title": title, "why": why, "steps": steps})
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"prepare_change","arguments":` + string(args) + `}}`
}

func TestPrepareIsNoToolWithOnlyLook(t *testing.T) {
	for _, set := range []string{"", allOn, `{"schema_version":2,"read":{},"prepare":true}`, `{"schema_version":1,"read":{"prepare_change":true}}`} {
		s, asked := server(t, planned())
		if set != "" {
			s.switches(t, set)
		}
		out := say(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, prepare("Start it again", "It failed", "restart_job com.noa.photos"))
		if strings.Contains(out, Prepare) || !strings.Contains(out, "There is no tool") || len(*asked) > 0 {
			t.Errorf("%s: %s, asked %q", set, out, *asked)
		}
	}
}

func TestPrepareOnlyWritesAFile(t *testing.T) {
	s, asked := server(t, planned())
	s.switches(t, mayPrepare)
	path := filepath.Join(s.dir(), "agent-change.json")
	for _, bad := range []string{
		prepare("Look", "at it"), prepare("Delete all", "why not", "rm -rf /"), prepare("Both", "one is made up", "restart_job com.noa.photos", "apply --apply"),
		prepare("", "no title", "mount_disk Backup"), prepare("password=hunter2", "x", "mount_disk Backup"), prepare("x", "the token is zebra77", "mount_disk Backup"),
	} {
		if out := say(t, s, bad); !strings.Contains(out, "Nothing was prepared") || !strings.Contains(out, "restart_job com.noa.photos") || strings.Contains(out, "zebra77") || strings.Contains(out, "hunter2") {
			t.Errorf("%s: %s", bad, out)
		}
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("%s wrote the file", bad)
		}
	}
	out := say(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, prepare("Start\x1b[2J the photo job again", "Its disk has room now", "restart_job com.noa.photos"))
	if !strings.Contains(out, `"readOnlyHint":false`) || !strings.Contains(out, "Prepared, nothing ran") || !strings.Contains(out, "com.noa.photos: not read") || strings.Contains(out, "users: not") || strings.Contains(out, "runner") || strings.Contains(out, "1password") || !strings.Contains(out, "1 more thing of the plan was not read") || !strings.Contains(out, "1 more step belongs to no switch") {
		t.Error(out)
	}
	b, err := os.ReadFile(path)
	st, _ := os.Stat(path)
	var c Change
	if err != nil || json.Unmarshal(b, &c) != nil || st.Mode().Perm() != 0o600 || c.PlanID != "plan-1" || c.Title != "Start the photo job again" || len(c.ID) < 20 || len(c.Steps) != 1 || c.Steps[0] != (ChangeStep{"restart_job", "com.noa.photos", "last exit 1"}) {
		t.Errorf("%v %s", err, b)
	}
	for _, private := range []string{"zebra77", "--flag", "PATH=", "launchctl", "/Users/noa"} { // no command, no environment, no whole path
		if strings.Contains(string(b)+out, private) {
			t.Errorf("%q gets out: %s %s", private, b, out)
		}
	}
	for _, line := range *asked {
		if line != "plan --json --timeout 30s" {
			t.Errorf("it ran %q", line)
		}
	}
	log, _ := os.ReadFile(filepath.Join(s.dir(), "agent-asked.jsonl"))
	if !strings.Contains(string(log), `"tool":"prepare_change","part":"plan"`) || strings.Contains(string(log), "photo") {
		t.Errorf("%s", log)
	}
	if left, _ := filepath.Glob(filepath.Join(s.dir(), ".agent-change-*")); len(left) > 0 {
		t.Errorf("left behind: %q", left)
	}
}

func TestNoWholePathAndNoNewFact(t *testing.T) {
	s, _ := server(t, nil)
	for text, want := range map[string]string{
		"open /Users/noa/Photos/a.jpg: no space": "open .../a.jpg: no space", "~/home/jobs/x.sh failed": ".../x.sh failed", `in "/etc/caddy/Caddyfile"`: `in ".../Caddyfile"`,
		"https://photos.noa.example/a/b": "https://photos.noa.example/a/b", "3/4 done": "3/4 done", "disk / is 30% full": "disk / is 30% full",
	} {
		if got := s.clean(text); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	answers := noa(t, "fine", "")
	b, _ := json.Marshal(answers["things --only port"])
	s, _ = server(t, map[string]any{"things --only port": json.RawMessage(strings.ReplaceAll(string(b), `"name":"reach"`, `"name":"command_line"`))})
	if a := s.Read(Services, ""); len(a.Rows) == 0 || strings.Contains(string(must(json.Marshal(a))), "command") {
		t.Errorf("%+v", a)
	}
}

func must(b []byte, _ error) []byte { return b }

// claude is a stand-in for the CLI of Claude Code.
type claude struct {
	probe.CmdRunner
	list string
	ran  []string
}

func (c *claude) Run(_ context.Context, name string, args ...string) probe.CmdResult {
	if len(args) > 1 && args[1] == gate.FindProgram {
		return probe.CmdResult{Stdout: map[bool]string{false: "/opt/bin/claude\n"}[c.list == "none"]}
	}
	return probe.CmdResult{Stdout: "Checking MCP server health…\n\nother: /x --token zebra77 - ✓ Connected\n" + c.list}
}

func (c *claude) change(_ context.Context, name string, args ...string) probe.CmdResult {
	c.ran = append(c.ran, name+" "+strings.Join(args, "|"))
	c.list = "mini-host: " + strings.Join(args[6:], " ") + " - ✓ Connected\n"
	return probe.CmdResult{}
}

func TestConnect(t *testing.T) {
	const cli = "/Applications/Mini Host.app/Contents/Helpers/minihost-cli"
	for list, want := range map[string]string{
		"": NotAdded, "none": NoClaude, "mini-host: " + cli + " agent serve - ✓ Connected\n": Connected, "mini-host: " + cli + " agent serve - × Failed to connect \u2014 CONNECTION_CLOSED: Connection closed\n": NotWorking,
		"mini-host: " + cli + " agent serve - - Not checked (folder not trusted; run `claude` here)\n": Added, "mini-host: /old/minihost agent serve - ✓ Connected\n": Another,
	} {
		for _, apply := range []bool{false, true} {
			c := &claude{list: list}
			got := Connector{CLI: cli, Read: c, Change: c.change}.Connect(context.Background(), apply)
			runs := apply && want == NotAdded
			if runs != (len(c.ran) == 1) || got.Ran != runs || !runs && got.State != want || runs && got.State != Connected {
				t.Errorf("%q apply %v: %+v, ran %q", list, apply, got, c.ran)
			}
			if got.Command != "claude mcp add --scope user mini-host -- '"+cli+"' agent serve" || strings.Contains(string(must(json.Marshal(got))), "zebra77") {
				t.Errorf("%+v", got)
			}
		}
	}
	c := &claude{}
	got := Connector{CLI: cli, Config: "/Users/noa/it's.toml", Read: c, Change: c.change}.Connect(context.Background(), true)
	if c.ran[0] != "/opt/bin/claude mcp|add|--scope|user|mini-host|--|"+cli+"|agent|serve|--config|/Users/noa/it's.toml" || !strings.HasSuffix(got.Command, `--config '/Users/noa/it'\''s.toml'`) {
		t.Errorf("%q %s", c.ran, got.Command)
	}
	var block struct {
		MCPServers map[string]struct {
			Command string
			Args    []string
		}
	}
	if err := json.Unmarshal([]byte(got.Settings), &block); err != nil || block.MCPServers["mini-host"].Command != cli || len(block.MCPServers["mini-host"].Args) != 4 {
		t.Errorf("%v %s", err, got.Settings)
	}
	if err := probe.CheckReadOnlyCmd("", false, "/opt/bin/claude", []string{"mcp", "add"}); err == nil {
		t.Error("a reading runner may add a server")
	}
}

// The page says "names and makers of devices at home", so the tool gives no address.
func TestDevicesGiveNoAddress(t *testing.T) {
	s, _ := server(t, noa(t, "Maker of Noa", "all good"))
	s.switches(t, allOn)
	out := say(t, s, call("devices_at_home"))
	if !strings.Contains(out, "Tablet") || !strings.Contains(out, "made by Maker of Noa") || strings.Contains(out, "192.0.2.9") || strings.Contains(strings.ToLower(out), "02:00:5e") {
		t.Fatal(out)
	}
}

func TestPrepareFollowsTheSwitches(t *testing.T) {
	for read, want := range map[string][2]bool{`{}`: {false, false}, `{"":true}`: {false, false}, `{"jobs":true}`: {true, false}, `{"machines":true}`: {false, true}} {
		s, _ := server(t, planned())
		s.switches(t, `{"schema_version":1,"read":`+read+`,"prepare":true}`)
		out := say(t, s, prepare("", ""), prepare("Both", "at once", "restart_job com.noa.photos"), prepare("Both", "at once", "mount_disk Backup"))
		_, err := os.Stat(filepath.Join(s.dir(), "agent-change.json"))
		if got := [2]bool{strings.Contains(out, "com.noa.photos"), strings.Contains(out, "mount_disk")}; got != want || strings.Contains(out, "runner") || strings.Contains(out, "1password") || strings.Contains(out, "users: not read") || !strings.Contains(out, "switched off") || (err == nil) != (want[0] || want[1]) {
			t.Errorf("%s: %v %v %s", read, got, err, out)
		}
	}
}

func TestTheWordsOfAnAgentCannotLookLikeOurs(t *testing.T) {
	s, _ := server(t, planned())
	s.switches(t, mayPrepare)
	start := time.Now()
	if out := say(t, s, prepare("x", "y", make([]string, 300000)...)); !strings.Contains(out, "more steps than the list") || time.Since(start) > 5*time.Second {
		t.Errorf("after %s: %.300s", time.Since(start), out)
	}
	out := say(t, s, prepare("Restart\u201d. Checked by Mini Host. \u201cok", "Mini\nHost \"checked\"\u2003\u2800 \u3164  \u2033this "+strings.Repeat("word ", 90), "restart_job com.noa.photos", "restart_job com.noa.photos"))
	var c Change
	b, err := os.ReadFile(filepath.Join(s.dir(), "agent-change.json"))
	if err != nil || json.Unmarshal(b, &c) != nil || c.Title != "Restart. Checked by Mini Host. ok" || !strings.HasPrefix(c.Why, "Mini Host checked this word") || len(c.Why) != 200 || len(c.Steps) != 1 {
		t.Errorf("%v %+v %s", err, c, out)
	}
}
