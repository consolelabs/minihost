package topology

import (
	"context"
	"errors"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
)

type jobRunner struct {
	*fakeRunner
	asked *int
}

func (r jobRunner) ReadJob(_ context.Context, target string) (probe.JobFacts, error) {
	*r.asked++
	if target != "system/com.noa.caddy" {
		return probe.JobFacts{}, errors.New(target)
	}
	return probe.JobFacts{Runs: 1, PID: 70}, nil
}

// launchd knows the process of a job of root, which lsof does not name. Its plist can hold only a launcher.
func TestAServiceOfRootIsAskedByItsJob(t *testing.T) {
	cfg, f := testCfg(t), newFake()
	f.dirs["/daemons"] = []fs.DirEntry{fakeDir{"com.noa.caddy.plist"}}
	f.files["/daemons/com.noa.caddy.plist"] = []byte(`<plist><dict><key>Label</key><string>com.noa.caddy</string><key>ProgramArguments</key><array><string>/x/start-caddy</string></array></dict></plist>`)
	f.cmds = func(name string, _ []string) probe.CmdResult {
		if name == "/bin/ps" {
			return probe.CmdResult{Stdout: "  PID  PPID UCOMM            COMMAND\n   70     1 caddy            /opt/homebrew/bin/caddy run\n"}
		}
		return probe.CmdResult{}
	}
	all := []Service{{Name: "caddy", Bind: "127.0.0.1", Port: 443, OwnerJob: "com.noa.caddy"}, {Name: "wiki", Bind: "127.0.0.1", Port: 80, OwnerJob: "com.noa.caddy"}}
	asked := 0
	addEvidence(context.Background(), jobRunner{f, &asked}, cfg, "/home/user", all, "/agents", "/daemons")
	if all[0].Evidence == nil || !slices.Equal(all[0].Evidence.Programs, []string{"caddy"}) {
		t.Errorf("%+v", all[0].Evidence)
	}
	if asked != 1 || !reflect.DeepEqual(all[0].Evidence, all[1].Evidence) {
		t.Errorf("launchd was asked %d times for one job, %+v", asked, all[1].Evidence)
	}
}

// The process that holds the port says what a service is. Where lsof names none, the job does.
func TestAServiceHasEvidence(t *testing.T) {
	const ps = "  PID  PPID UCOMM            COMMAND\n" +
		"    1     0 launchd          /sbin/launchd\n" +
		"   50     1 python3.12       /x/bin/python3 /x/bin/uvicorn solar.app:app --key verysecret\n" +
		"   60     7 ollama           /opt/homebrew/bin/ollama serve\n"
	cfg, f := testCfg(t), newFake()
	f.dirs["/daemons"] = []fs.DirEntry{fakeDir{"com.noa.caddy.plist"}}
	f.files["/daemons/com.noa.caddy.plist"] = []byte(`<plist><dict><key>Label</key><string>com.noa.caddy</string><key>ProgramArguments</key><array><string>/opt/homebrew/bin/caddy</string><string>verysecret</string></array></dict></plist>`)
	hasPS := true
	f.cmds = func(name string, _ []string) probe.CmdResult {
		switch {
		case name == "/bin/ps" && hasPS:
			return probe.CmdResult{Stdout: ps}
		case name == "/bin/ps":
			return probe.CmdResult{Err: errors.New("x")}
		case strings.HasSuffix(name, "lsof"):
			return probe.CmdResult{ExitCode: 1, Stdout: "p1\nf3\nn*:22\np50\nf4\nn127.0.0.1:8820\np60\nf4\nn*:11436\n"}
		}
		return probe.CmdResult{}
	}
	read := func() (got [][]string) {
		all := []Service{
			{Name: "solar", Bind: "127.0.0.1", Port: 8820}, {Name: "models", Bind: cfg.Host.LANIP, Port: 11436}, {Name: "caddy", Bind: "127.0.0.1", Port: 443, OwnerJob: "com.noa.caddy"},
			{Name: "sshd", Bind: "127.0.0.1", Port: 22}, {Name: "of another machine", Bind: "192.0.2.99", Port: 11436, OwnerJob: "com.noa.caddy"},
		}
		addEvidence(context.Background(), f, cfg, "/home/user", all, "/agents", "/daemons")
		for _, s := range all {
			if s.Evidence == nil {
				got = append(got, nil)
			} else {
				got = append(got, s.Evidence.Programs)
			}
		}
		return got
	}
	if got, want := read(), [][]string{{"solar"}, {"ollama"}, {"caddy"}, nil, nil}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	for _, name := range []string{"/bin/ps", "/usr/sbin/lsof"} {
		if n := len(slices.DeleteFunc(slices.Clone(f.calls), func(c string) bool { return !strings.HasPrefix(c, name) })); n != 1 {
			t.Errorf("%s was asked %d times", name, n)
		}
	}
	hasPS = false
	if got, want := read(), [][]string{nil, nil, {"caddy"}, nil, nil}; !reflect.DeepEqual(got, want) {
		t.Errorf("without ps: %q, want %q", got, want)
	}
}
