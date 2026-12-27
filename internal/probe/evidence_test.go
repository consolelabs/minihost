package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"time"
)

const psHead = "  PID  PPID UCOMM            COMMAND\n"

func psLine(pid, parent int, name, command string) string {
	return fmt.Sprintf("%5d %5d %-16.16s %s\n", pid, parent, name, command)
}

// evidenceFake answers ps with the lines, and counts how often it is asked.
func evidenceFake(ps CmdResult) *fakeRunner {
	f := newFake()
	f.cmds = func(name string, _ []string) CmdResult {
		if name == "/bin/ps" {
			return ps
		}
		return CmdResult{}
	}
	return f
}

func plistOf(args ...string) PlistMeta { return PlistMeta{Label: "com.noa.x", ProgramArguments: args} }

func programs(ev *Evidence) []string {
	if ev == nil {
		return nil
	}
	return ev.Programs
}

func TestProgramsOfAProcessTree(t *testing.T) {
	for what, c := range map[string]struct {
		ps   string
		want []string
	}{
		"a module of Python":        {psLine(50, 1, "Python", "/opt/homebrew/Cellar/python@3.12/3.12.1/Frameworks/Python.framework/Versions/3.12/Resources/Python.app/Contents/MacOS/Python -m assistant_cli.main gateway run"), []string{"assistant_cli"}},
		"a server and its app":      {psLine(50, 1, "python3.12", "/x/.venv/bin/python /x/bin/uvicorn solar.app:app --port 8820"), []string{"solar"}},
		"a server as a module":      {psLine(50, 1, "python3", "python3 -u -m uvicorn solar.app:app"), []string{"solar"}},
		"past a shell and uv":       {psLine(50, 1, "bash", "/bin/bash /Users/noa/bin/run.sh") + psLine(51, 50, "uv", "uv run --frozen assistant") + psLine(52, 51, "python3.12", "/x/.venv/bin/python3 /x/.venv/bin/assistant"), []string{"assistant", "run.sh"}},
		"the program is not a path": {psLine(50, 1, "nginx", "nginx: master process /opt/homebrew/bin/nginx") + psLine(51, 50, "nginx", "nginx: worker process"), []string{"nginx"}},
		"a script of node":          {psLine(50, 1, "node", "/opt/homebrew/bin/node --enable-source-maps /Users/noa/hub/server.js --port 1"), []string{"server.js"}},
		"a package of node":         {psLine(50, 1, "node", "node /opt/homebrew/lib/node_modules/@noa/panel/dist/index.js"), []string{"@noa/panel"}},
		"npx":                       {psLine(50, 1, "node", "npm exec @noa/panel") + psLine(51, 50, "node", "node /Users/noa/.npm/_npx/1a/node_modules/.bin/panel"), []string{"panel"}},
		"bun, ruby and java":        {psLine(50, 1, "sh", "sh -c x") + psLine(51, 50, "bun", "bun run /x/bot.ts") + psLine(52, 50, "ruby", "ruby /x/bin/puma") + psLine(53, 50, "java", "java -Xmx1g -jar /x/wiki.jar"), []string{"bot.ts", "puma", "wiki.jar"}},
		"a folder with a space":     {psLine(50, 1, "python3.12", "/Users/noa/Library/Application Support/assistant/venv/bin/python3 -m assistant_cli"), []string{"assistant_cli"}},
		"a long name":               {psLine(50, 1, "1password-connect-api", "/opt/x/1password-connect-api --data /y"), []string{"1password-connect-api"}},
		"a value with a space":      {psLine(50, 1, "python3", "/x/bin/python3 -W hush /y/bin/hush /x/run.py"), nil},
		"a value with a module":     {psLine(50, 1, "python3", "/x/bin/python3 -W a -m hush"), nil},
		"a long name in a folder":   {psLine(50, 1, "1password-connect-api", "/opt/1password-connect/1password-connect-api --log /y/1password-connect-hush"), []string{"1password-connect-api"}},
		"a long name, no path":      {psLine(50, 1, "notification-cli", "notification-cli --log /y/notification-cli-hush"), []string{"notification-cli"}},
		"a title of its own":        {psLine(50, 1, "python3", "app title python -m hush"), nil},
		"past op and timeout":       {psLine(50, 1, "op", "op run -- timeout 5 caddy") + psLine(51, 50, "timeout", "timeout 5 caddy") + psLine(52, 51, "caddy", "caddy run"), []string{"caddy"}},
		"a server of its own":       {psLine(50, 1, "gunicorn", "/x/bin/gunicorn solar_pull:app"), []string{"solar_pull"}},
		"a server, no app":          {psLine(50, 1, "python3", "/x/bin/python3 /x/bin/gunicorn --config /x/hush.py"), nil},
		"python as an argument":     {psLine(50, 1, "python3", "/x/app python -m hush"), nil},
		"python, a later path":      {psLine(50, 1, "python3", "/x/app /y/bin/python3 -m hush"), nil},
		"past gtimeout, perl, deno": {psLine(50, 1, "gtimeout", "gtimeout 5 x") + psLine(51, 50, "perl5.34", "/usr/bin/perl5.34 -w /x/tidy.pl") + psLine(52, 50, "deno", "deno run -A /x/bot.ts") + psLine(53, 50, "osascript", "/usr/bin/osascript /x/mail.scpt"), []string{"tidy.pl", "bot.ts", "mail.scpt"}},
		"past perl with code":       {psLine(50, 1, "perl", "perl -e exec hush") + psLine(51, 50, "caddy", "caddy run"), []string{"caddy"}},
		"a starter that waits":      {psLine(50, 1, "com.noa.x", "/opt/x/com.noa.x /opt/bin/caddy") + psLine(51, 50, "backup-runner", "/usr/local/libexec/mini-root/backup/backup-runner status") + psLine(52, 51, "restic", "restic backup"), []string{"restic"}},
		"past fish":                 {psLine(50, 1, "fish", "fish -c x") + psLine(51, 50, "caddy", "caddy run"), []string{"caddy"}},
		"node with a number":        {psLine(50, 1, "node22", "/x/node22 /x/server.js"), []string{"server.js"}},
		"the shape of a token":      {psLine(50, 1, "sk_live_abcDEF12345", "sk_live_abcDEF12345"), nil},
		"ssh only starts":           {psLine(50, 1, "ssh", "ssh -N mini") + psLine(51, 50, "sleep", "sleep 60"), nil},
		"at most five, once each":   {psLine(50, 1, "a", "a") + psLine(51, 50, "b", "b") + psLine(52, 50, "b", "b") + psLine(53, 50, "c", "c") + psLine(54, 53, "d", "d") + psLine(55, 53, "e", "e") + psLine(56, 53, "f", "f"), []string{"a", "b", "c", "d", "e"}},
		"not of another job":        {psLine(50, 1, "caddy", "caddy run") + psLine(60, 1, "restic", "restic backup"), []string{"caddy"}},
	} {
		t.Run(what, func(t *testing.T) {
			got := NewEvidenceReader(context.Background(), evidenceFake(CmdResult{Stdout: psHead + c.ps}), "/Users/noa").Job(plistOf(), true, 50)
			if !reflect.DeepEqual(programs(got), c.want) {
				t.Errorf("programs %q, want %q", programs(got), c.want)
			}
		})
	}
}

func TestProgramsOfAJobThatDoesNotRun(t *testing.T) {
	const slot = "/usr/local/libexec/jobs/com.noa.x"
	for _, c := range []struct {
		args, want []string
	}{
		{[]string{"/opt/homebrew/bin/restic", "backup"}, []string{"restic"}},
		{[]string{slot, "/opt/homebrew/bin/caddy", "run"}, []string{"caddy"}},
		{[]string{slot, "/bin/bash", "-eu", "/Users/noa/My Scripts/home-backup.sh", "--all"}, []string{"home-backup.sh"}},
		{[]string{slot, "backup"}, nil},
		{[]string{"/usr/local/libexec/mini-root/caddy/com.noa.x", "/opt/homebrew/bin/caddy", "run"}, []string{"caddy"}},
		{[]string{"/usr/local/libexec/mini-root/caddy/so.console.minihost.caddy", "/opt/homebrew/bin/caddy", "run"}, []string{"caddy"}},
		{[]string{"/x/deno", "eval", "x.ts"}, nil},
		{[]string{"/x/deno", "task", "x"}, nil},
		{[]string{"/x/bun", "run", "start"}, nil},
		{[]string{"/opt/x/com.noa.x", "/opt/homebrew/bin/caddy", "run"}, []string{"caddy"}},
		{[]string{"/x/op", "run", "--env-file", "/x/.env", "--", "/x/gtimeout", "-k", "5", "10m", "/opt/homebrew/bin/caddy"}, []string{"caddy"}},
		{[]string{"/x/op", "read", "x"}, nil},
		{[]string{"/x/deno", "run", "--allow-net=example.com", "/x/bot.ts"}, []string{"bot.ts"}},
		{[]string{"/usr/bin/perl", "/x/tidy.pl"}, []string{"tidy.pl"}},
		{[]string{"/usr/bin/osascript", "-e", "tell application"}, nil},
		{[]string{"/usr/local/libexec/mini-root/caddy/com.noa.x", "run"}, nil},
		{[]string{"/x/uv", "tool", "run", "ruff"}, []string{"ruff"}},
		{[]string{"/usr/bin/env", "A=b", "-u", "C", "zsh", "/Users/noa/bin/tidy"}, []string{"tidy"}},
		{[]string{"/x/uv", "run", "--project", "/x/assistant", "python", "-m", "assistant_cli.main"}, []string{"assistant_cli"}},
		{[]string{"/x/npx", "-y", "@noa/panel@1.2.3", "serve"}, []string{"@noa/panel"}},
		{[]string{"/x/bin/uvicorn", "solar.app:app"}, []string{"solar"}},
		{[]string{"/bin/bash", "-lc", "exec caddy run"}, nil},
		{[]string{"/usr/bin/ssh", "mini", "caddy"}, nil},
		{nil, nil},
	} {
		// The list is fine and has only another job.
		got := NewEvidenceReader(context.Background(), evidenceFake(CmdResult{Stdout: psHead + psLine(9, 1, "other", "other")}), "/Users/noa").Job(plistOf(c.args...), false, 0)
		if !reflect.DeepEqual(programs(got), c.want) {
			t.Errorf("%q: programs %q, want %q", c.args, programs(got), c.want)
		}
	}
}

// Two processes can stand below each other when a number was used again while ps ran.
func TestACircleEnds(t *testing.T) {
	f := evidenceFake(CmdResult{Stdout: psHead + psLine(50, 51, "bash", "bash") + psLine(51, 50, "caddy", "caddy")})
	done := make(chan []string, 1)
	go func() { done <- programs(NewEvidenceReader(context.Background(), f, "").Service(PlistMeta{}, 50)) }()
	select {
	case got := <-done:
		if !reflect.DeepEqual(got, []string{"caddy"}) {
			t.Errorf("%q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the walk does not end")
	}
}

// A list that failed says nothing about a job that runs. A number that now belongs to another process does not either.
func TestAListThatFailedGivesNoPrograms(t *testing.T) {
	m := plistOf("/opt/homebrew/bin/caddy")
	m.AssociatedBundleIdentifiers = []string{"com.example.thing"}
	for what, ps := range map[string]CmdResult{"error": {Err: errors.New("x"), Stdout: psHead + psLine(50, 1, "caddy", "caddy")}, "exit": {ExitCode: 1}, "empty": {}, "no head": {Stdout: psLine(50, 1, "caddy", "caddy")}} {
		got := NewEvidenceReader(context.Background(), evidenceFake(ps), "").Job(m, true, 50)
		if got == nil || got.App != "com.example.thing" || got.Programs != nil {
			t.Errorf("%s: %+v", what, got)
		}
	}
	for what, line := range map[string]string{"a number used again": psLine(50, 7, "Mail", "Mail"), "not in the list": psLine(9, 1, "Mail", "Mail")} {
		f := evidenceFake(CmdResult{Stdout: psHead + line})
		if got := NewEvidenceReader(context.Background(), f, "").Job(m, true, 50); got == nil || got.Programs != nil {
			t.Errorf("%s: %+v", what, got)
		}
	}
}

func TestTheAppOfAJob(t *testing.T) {
	info := func(id string) []byte {
		return []byte("<plist><dict><key>CFBundleIdentifier</key>\n<string>" + id + "</string></dict></plist>")
	}
	f := evidenceFake(CmdResult{Stdout: psHead})
	f.dirs["/Applications"] = []fs.DirEntry{fakeDir{"Thing.app"}, fakeDir{"Two Words.app"}, fakeDir{"Notes.txt"}}
	f.files["/Applications/Thing.app/Contents/Info.plist"] = info("com.example.thing")
	f.files["/Applications/Two Words.app/Contents/Info.plist"] = info("com.example.two")
	for _, c := range []struct {
		ids       []string
		program   string
		app, name string
	}{
		{[]string{"com.example.thing"}, "/x/run", "com.example.thing", "Thing"},
		{[]string{"com.example.away"}, "/x/run", "com.example.away", ""},
		{[]string{"com.example.two"}, "/x/run", "com.example.two", ""}, // a space is no sign of a name here
		{nil, "/Applications/Thing.app/Contents/Resources/bin/run", "com.example.thing", "Thing"},
		{[]string{"so.console.minihost"}, "/Applications/Thing.app/Contents/MacOS/Thing", "com.example.thing", "Thing"}, // only the starter
		{[]string{"so.console.minihost"}, "/x/run", "so.console.minihost", ""},
		{nil, "/opt/Python.framework/Resources/Python.app/Contents/MacOS/Python", "", ""},
		{nil, "/x/run", "", ""},
	} {
		m := plistOf(c.program)
		m.AssociatedBundleIdentifiers = c.ids
		got := NewEvidenceReader(context.Background(), f, "/Users/noa").Job(m, false, 0)
		if got == nil {
			got = &Evidence{}
		}
		if got.App != c.app || got.AppName != c.name {
			t.Errorf("%v %s: %q %q, want %q %q", c.ids, c.program, got.App, got.AppName, c.app, c.name)
		}
	}
}

// A token stands in every place of a command line, once in ps and once in the plist. None may come out.
func TestNoSecretGetsOut(t *testing.T) {
	tokens := []string{"sk-proj-Zq81mmPLoX", "ghp_0a1B2c3D4e5F6g7H8i9J", "hunter2", "correct horse battery", "noa@example.com", "9f86d081884c7d659a2feaa0c55ad015", "a/b+c==", "Zq81mmPLoXab12cd34", "7b1f0c1e-3c58-4f0e-9d5c-1c2d3e4f5a6b", "https://noa:hunter2@example.com/x"}
	// %s is the token. A plain word such as hunter2 in the place of a program or a script is that name, so it is not fed there.
	lines := []string{
		"/opt/bin/caddy %s", "/opt/bin/caddy --token %s run", "/opt/bin/caddy --token=%s", "/opt/%s/caddy run",
		"/x/bin/python3 -m assistant_cli %s", "/x/bin/python3 -m assistant_cli --key=%s", "/x/bin/python3 --key %s /x/run.py", "/x/bin/python3 --key=%s x.y", "/x/bin/python3 -W %s -m assistant_cli",
		"/x/bin/python3 -c %s", "/x/bin/python3 /x/bin/uvicorn %s", "/x/bin/python3 /x/bin/uvicorn --ssl-keyfile-password %s:x solar.app:app", "/x/bin/python3 /x/%s/run.py", "/x/%s/bin/python3 /x/run.py",
		"/x/node --title=%s server.js", "/x/node --title %s server.js", "/x/node -e %s", "/x/node /x/server.js %s", "/x/node /x/node_modules/panel/index.js %s",
		"/bin/bash -c %s", "/bin/bash -lc %s", "/bin/bash /x/run.sh %s", "/bin/zsh -o %s /x/run.sh",
		"/usr/bin/env TOKEN=%s /opt/bin/caddy", "/usr/bin/env --what %s /opt/bin/caddy", "/usr/bin/ssh %s", "/x/uv run --with %s assistant", "/x/uv run --what %s assistant", "/x/npx -y panel %s", "/x/npx --what %s panel",
		"/x/java -Dkey=%s -jar /x/a.jar", "/x/java --key %s Main", "/x/ruby /x/a.rb %s", "/x/bun run /x/a.ts %s", "/usr/local/libexec/jobs/com.noa.x /opt/bin/caddy %s", "/usr/local/libexec/jobs/com.noa.x %s",
		"/x/op read %s", "/x/op run --what %s -- /opt/bin/caddy", "/x/timeout --what %s caddy", "/x/perl -e %s", "/x/perl /x/a.pl %s", "/x/osascript -e %s", "/x/deno run --what %s /x/a.ts", "/x/gunicorn --what %s solar:app",
		"/bin/bash -c %s.sh", "/bin/bash -lc curl /x/%s.sh", "/x/node -e %s.js", "/x/perl -e %s.pl", "/x/python3 -c %s.py", "/x/python3 --key -m %s", "/x/python3 --tok %s.py", "/usr/local/libexec/mini-root/check/check /Volumes/%s", "/x/fish -C %s /x/a.fish", "/bin/bash -cl /x/%s.sh", "/x/node --tok %s.js", "/x/npx %s@example.com", "/x/npx -y https://%s@example.com/x", "/x/deno run https://example.com/%s.ts", "/bin/bash -o pipefail -c curl https://example.com/%s.sh",
	}
	bare := []string{"/x/bin/python3 -m %s", "/x/bin/python3 %s", "/x/node %s", "%s run", "/opt/bin/%s", "/x/npx %s", "/bin/bash /x/%s"}
	check := func(line, token string) {
		argv := strings.Fields(line)
		name := argv[0][strings.LastIndexByte(argv[0], '/')+1:]
		for i := range argv {
			argv[i] = strings.ReplaceAll(argv[i], "%s", token)
		}
		name = strings.ReplaceAll(name, "%s", token)
		m := plistOf(argv...)
		m.AssociatedBundleIdentifiers = []string{"com.example.thing"}
		f := evidenceFake(CmdResult{Stdout: psHead + psLine(50, 1, name, strings.Join(argv, " ")) + psLine(51, 50, name, "TOKEN="+token+" "+strings.Join(argv, " "))})
		e := NewEvidenceReader(context.Background(), f, "/Users/noa")
		for how, ev := range map[string]*Evidence{"runs": e.Job(m, true, 50), "stands": e.Job(m, false, 0), "holds a port": e.Service(m, 51)} {
			raw, _ := json.Marshal(ev)
			for _, part := range append(strings.FieldsFunc(token, func(r rune) bool { return strings.ContainsRune(" /:@+=", r) }), token) {
				if len(part) > 3 && !strings.Contains("https example.com", part) && strings.Contains(string(raw), part) {
					t.Errorf("%s, %s: %q got out in %s", line, how, part, raw)
				}
			}
			if strings.Contains(string(raw), `"/`) || strings.Contains(string(raw), "Users") {
				t.Errorf("%s, %s: a path in %s", line, how, raw)
			}
		}
	}
	for _, token := range tokens {
		for _, line := range lines {
			check(line, token)
		}
		if token != "hunter2" && token != "correct horse battery" {
			for _, line := range bare {
				check(line, token)
			}
		}
	}
}

// evidenceHost is a home with n jobs that run. Each has a shell and a Python below it.
func evidenceHost(t testing.TB, n int, ps func() CmdResult) (*fakeRunner, StatusOptions) {
	f := newFake()
	var list, sys, table strings.Builder
	list.WriteString("PID\tStatus\tLabel\n")
	sys.WriteString("Workload clusters / House notes\n")
	table.WriteString(psHead)
	for i := range n {
		label, pid := fmt.Sprintf("com.noa.job%d", i), 1000+10*i
		fmt.Fprintf(&list, "%d\t0\t%s\n", pid, label)
		fmt.Fprintf(&sys, "  job    %s  owner: noa\n", label)
		f.dirs["/home/user/Library/LaunchAgents"] = append(f.dirs["/home/user/Library/LaunchAgents"], fakeDir{label + ".plist"})
		f.files["/home/user/Library/LaunchAgents/"+label+".plist"] = []byte(`<plist><dict><key>Label</key><string>` + label + `</string><key>ProgramArguments</key><array><string>/bin/bash</string><string>/x/run.sh</string></array></dict></plist>`)
		table.WriteString(psLine(pid, 1, "bash", "/bin/bash /x/run.sh") + psLine(pid+1, pid, "python3", "/x/bin/python3 -m assistant_cli.main") + psLine(pid+2, pid+1, "rg", "rg x"))
	}
	for i := range 700 {
		table.WriteString(psLine(20000+i, 1, "other", "/System/Library/other --with some words"))
	}
	f.cmds = func(name string, args []string) CmdResult {
		switch j := name + " " + strings.Join(args, " "); {
		case name == "/bin/ps":
			if ps != nil {
				return ps()
			}
			return CmdResult{Stdout: table.String()}
		case strings.Contains(j, "launchctl list"):
			return CmdResult{Stdout: list.String()}
		case strings.HasSuffix(j, " list"):
			return CmdResult{Stdout: sys.String()}
		}
		return CmdResult{}
	}
	return f, StatusOptions{Runner: f, RepoRoot: "/repo", Home: "/home/user", CoreCount: 14, Now: time.Date(2026, 12, 21, 8, 45, 0, 0, time.UTC)}
}

// One read of the process list serves all jobs, and one that fails is no error.
func TestStatusHasEvidence(t *testing.T) {
	f, opts := evidenceHost(t, 150, nil)
	snap, _ := CollectStatus(context.Background(), testCfg(t), opts)
	rows, asked := 0, 0
	for _, g := range snap.Groups {
		for _, r := range g.Rows {
			if rows++; !reflect.DeepEqual(programs(r.Evidence), []string{"assistant_cli", "rg", "run.sh"}) {
				t.Fatalf("%s: %+v", r.ID, r.Evidence)
			}
		}
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "/bin/ps") {
			asked++
		}
	}
	if rows != 150 || asked != 1 {
		t.Fatalf("%d rows, ps asked %d times", rows, asked)
	}
	fine := snap.Errors
	_, opts = evidenceHost(t, 2, func() CmdResult { return CmdResult{Err: errors.New("x"), ExitCode: 2} })
	if snap, _ = CollectStatus(context.Background(), testCfg(t), opts); len(snap.Groups) != 1 || snap.Groups[0].Rows[0].Evidence != nil || snap.Groups[0].Rows[0].State != "running" || !reflect.DeepEqual(snap.Errors, fine) {
		t.Fatalf("ps failed: %+v, errors %v, before %v", snap.Groups, snap.Errors, fine)
	}
}

func BenchmarkStatusOf150Jobs(b *testing.B) {
	cfg := testCfg(b)
	_, opts := evidenceHost(b, 150, nil)
	for b.Loop() {
		CollectStatus(context.Background(), cfg, opts)
	}
}
