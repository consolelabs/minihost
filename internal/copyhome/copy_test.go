package copyhome

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/tx"
)

const good = `[copy]
format = 1
from = "noa-mini"
date = "2026-12-25"
parts = ["tools", "services", "jobs", "macos", "names"]
backup_disks = ["Backup"]

[packages]
brew_taps = ["example/tap"]
brew_formulae = ["example/tap/packer", "helix", "restic"]
brew_casks = ["1password"]

[system_settings.power]
autorestart = 1
disksleep = 0
powernap = 0
sleep = 0

[network.tailscale]
tailnet = "noa-home.ts.net"

[[services]]
domain = "gui/501"
label = "com.noa.photos"
ownership = "managed"
packaging = "direct"
needs = ["~/Library/LaunchAgents/com.noa.photos.plist from your backup", "~/home/jobs/photos.sh from https://git.noa.example/noa/home, jobs/photos.sh"]
plist_source = "~/Library/LaunchAgents/com.noa.photos.plist"
system_id = "photos"
user = "noa"
`

func plist(label, more string, words ...string) []byte {
	return []byte(`<plist><dict><key>Label</key><string>` + label + `</string><key>ProgramArguments</key><array><string>` + strings.Join(words, "</string><string>") + `</string></array>` + more + `</dict></plist>`)
}

func here(r *tx.FakeRunner, files ...string) {
	for _, f := range files {
		r.Stats[f] = probe.PathStat{Exists: true}
	}
}

// newMac is the made-up Mac of Noa. A test changes one fact at a time, and no real command runs.
func newMac(t *testing.T) (*tx.FakeRunner, map[string]string, Options) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "noa")
	r := tx.NewFakeRunner(home)
	out := map[string]string{
		"/usr/bin/pmset -g": " autorestart 1\n sleep 0\n disksleep 0\n powernap 0\n",
		"/usr/bin/env HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ENV_HINTS=1 /opt/homebrew/bin/brew bundle dump --taps --brews --casks --file=- --force": "tap \"example/tap\"\nbrew \"example/tap/packer\"\nbrew \"helix\"\nbrew \"restic\"\ncask \"1password\"\n",
		"/usr/bin/dscl . -list /Users UniqueID":                                                        "noa 501\n",
		"/usr/bin/dscl . -list /Groups PrimaryGroupID":                                                 "staff 20\n",
		"/usr/bin/dscl . -read /Users/noa UniqueID PrimaryGroupID UserShell NFSHomeDirectory IsHidden": "PrimaryGroupID: 20\nUniqueID: 501\nUserShell: /bin/zsh\n",
		"/sbin/route -n get default":                                                                   "  interface: en0\n",
		"/usr/sbin/ipconfig getsummary en0":                                                            "  0 : 192.0.2.10\n",
		"/usr/sbin/scutil --get LocalHostName":                                                         "Studio-mini\n",
		"/opt/homebrew/opt/tailscale/bin/tailscale --socket /var/run/tailscaled.socket status --json":  `{"Self":{"HostName":"noa-mini","DNSName":"noa-mini.noa-home.ts.net.","TailscaleIPs":["198.51.100.10"]}}`,
	}
	r.OnRun = func(name string, args []string) (probe.CmdResult, bool) {
		return probe.CmdResult{Stdout: out[strings.TrimSpace(name+" "+strings.Join(args, " "))]}, true
	}
	agents := filepath.Join(home, "Library/LaunchAgents")
	jobs := map[string][]byte{
		"com.noa.photos":  plist("com.noa.photos", "<key>KeepAlive</key><true/>", "/usr/local/bin/photos"),
		"com.noa.notes":   plist("com.noa.notes", "", "/usr/local/bin/notes", "--from", "192.0.2.100"),
		"com.noa.disk":    plist("com.noa.disk", "", "/bin/cp", "/Volumes/Projects/a"),
		"com.noa.address": plist("com.noa.address", "", "/bin/x", "http://192.0.2.10:80"),
		"com.noa.name":    plist("com.noa.name", "", "/bin/x", "studio-mini.local"),
		// The label has the name of the Mac in it, its work does not.
		"com.noa.studio-mini": plist("com.noa.studio-mini", "", "/bin/x"),
		"com.noa.torn":        []byte("bplist00"),
		"so.console.other":    plist("so.console.other", "", "/bin/x"),
	}
	dir := fstest.MapFS{}
	for label, text := range jobs {
		r.Files[filepath.Join(agents, label+".plist")] = text
		dir[label+".plist"] = &fstest.MapFile{}
	}
	here(r, "/usr/local/bin/photos", "/usr/local/bin/notes")
	r.Dirs[agents], _ = dir.ReadDir(".")
	cfg, err := config.Load(noa.Dir(t) + "/minihost.toml")
	if err != nil {
		t.Fatal(err)
	}
	cfg.HostTools.Root, cfg.HostTools.Gone = home, nil
	return r, out, Options{Runner: r, Home: home, Own: cfg, Parts: DefaultParts, Now: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)}
}

func TestMakeHoldsTheHomeWithoutWhatBelongsToThisMac(t *testing.T) {
	_, _, o := newMac(t)
	made, err := Make(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Read(made.Text)
	if err != nil {
		t.Fatalf("%v\n%s", err, made.Text)
	}
	if doc.From != "Studio-mini" || doc.Date != "2026-12-25" || !slices.Equal(doc.Parts, DefaultParts) || !slices.Equal(doc.BackupDisks, []string{"Backup"}) {
		t.Errorf("head: %+v", doc.Head)
	}
	if made.Stops != 3 {
		t.Errorf("stops %d, want Tailscale, the disk and 1Password", made.Stops)
	}
	o.Parts = []string{"tool"}
	if _, err := Make(context.Background(), o); err == nil {
		t.Error("an unknown part is passed over")
	}
	for _, want := range []string{`label = "com.noa.photos"`, `label = "com.noa.notes"`, `label = "com.noa.studio-mini"`, `"helix"`, `tailnet = "noa-home.ts.net"`} {
		if !strings.Contains(made.Text, want) {
			t.Errorf("%s is missing in\n%s", want, made.Text)
		}
	}
	for _, never := range []string{"op://", "192.0.2.10", "198.51.100.10", "/Volumes/", "_ref", "ProgramArguments", "[[network.caddy.sites]]", "estate_root", "com.noa.disk"} {
		if strings.Contains(made.Text, never) {
			t.Errorf("%s is in the file", never)
		}
	}
	if i := strings.Index(made.Text, "\n[[services]]"); i < 0 || !strings.Contains(made.Text[i:], "com.noa.photos") || strings.Contains(made.Text[i:], "com.noa.notes") {
		t.Error("a job that always runs is a service")
	}
	// The rule is a list. Each reason has one job, and 192.0.2.100 or a label is no hit.
	want := []LeftOut{{notOurs, []string{"so.console.other"}}, {ownDisk, []string{"com.noa.disk"}}, {ownAddress, []string{"com.noa.address"}}, {ownName, []string{"com.noa.name"}}, {noPlist, []string{"com.noa.torn"}}}
	if !reflect.DeepEqual(made.LeftOut, want) {
		t.Errorf("left out %v, want %v", made.LeftOut, want)
	}
}

func TestMakeStopsAtASecret(t *testing.T) {
	r, _, o := newMac(t)
	path := filepath.Join(o.Home, "Library/LaunchAgents")
	label := "ghp_" + strings.Repeat("a1", 18)
	r.Files[filepath.Join(path, label+".plist")] = plist(label, "", "/bin/x")
	r.Dirs[path], _ = fstest.MapFS{label + ".plist": {}}.ReadDir(".")
	if made, err := Make(context.Background(), o); err == nil || !strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), label) {
		t.Fatalf("made %v, err %v", made, err)
	}
}

func TestWhatWasNotReadIsSaid(t *testing.T) {
	_, out, o := newMac(t)
	for k := range out {
		if strings.Contains(k, "pmset") || strings.Contains(k, "brew bundle") {
			delete(out, k)
		}
	}
	made, err := Make(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range made.Parts {
		if want := p.Part == "tools" || p.Part == "macos" || p.Part == "web"; want != (p.NotRead != "") {
			t.Errorf("%s: %q", p.Part, p.NotRead)
		}
	}
	if doc, err := Read(made.Text); err != nil || !slices.Equal(doc.NotRead, []string{"tools", "macos"}) {
		t.Errorf("the file does not say what was not read: %v %v", doc, err)
	}
	if strings.Contains(made.Text, "[system_settings.power]") {
		t.Error("a sleep time that nobody read is in the file")
	}
}

// A file from somebody else is data from outside. Each row tries something.
func TestAFileThatTriesIsRefused(t *testing.T) {
	if _, err := Read(good); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string][2]string{
		"another format":           {"format = 1", "format = 2"},
		"no head":                  {"[copy]", "[other]"},
		"unknown table":            {"[packages]", "[run]\njobs = \"x\"\n[packages]"},
		"unknown field":            {"sleep = 0", "sleep = 0\nhook = \"x\""},
		"a program of root":        {"[packages]", "[root_wall]\nestate_root_bin = \"/tmp/x\"\n[packages]"},
		"a verb of root":           {`user = "noa"`, "user = \"noa\"\nestate_root_verb = \"job\""},
		"a check with a command":   {"[packages]", "[[checks]]\nname = \"x\"\nkind = \"command\"\ncmd = \"x\"\n[packages]"},
		"ruby in a formula":        {`"helix"`, `"helix\"; system(\"x\") #"`},
		"an option for brew":       {`"helix"`, `"--force"`},
		"a URL as a formula":       {`"helix"`, `"https://noa.example/x.rb"`},
		"a path out of the repo":   {`= "~/Library/LaunchAgents/com.noa.photos.plist`, `= "tools/../../x.plist`},
		"the plist of another job": {`= "~/Library/LaunchAgents/com.noa.photos.plist`, `= "~/Library/LaunchAgents/com.noa.other.plist`},
		"a folder of its own":      {`= "~/Library/LaunchAgents/com.noa.photos.plist`, `= "/tmp/com.noa.photos.plist`},
		"a need out of the repo":   {"noa/home, jobs", "noa/home, ../jobs"},
		"a need with a command":    {"~/home/jobs/photos.sh from", "~/home/$(x) from"},
		"a need from a place":      {"from your backup", "from http://noa.example/x"},
		"a shell in a label":       {`label = "com.noa.photos"`, `label = "com.noa.$(x)"`},
		"a shell in a user":        {`user = "noa"`, `user = "noa;x"`},
		"a disk that is a path":    {`["Backup"]`, `["../etc"]`},
		"an address in the names":  {"noa-home.ts.net", "http://noa.example/x"},
		"a control character":      {`from = "noa-mini"`, `from = "noa\u001b[2J"`},
		"a reference to a vault":   {"[packages]", "# op://example/a/b\n[packages]"},
		"a secret":                 {"[packages]", "# ghp_" + strings.Repeat("a1", 18) + "\n[packages]"},
		"a text for a number":      {"sleep = 0", `sleep = "0"`},
		"a part that is not named": {`"macos", `, ""},
		"an unknown part":          {`"macos"`, `"macos", "all"`},
		"two jobs with one label":  {"[[services]]", "[[jobs]]\nlabel = \"com.noa.photos\"\ndomain = \"gui/501\"\nuser = \"noa\"\nsystem_id = \"a\"\npackaging = \"direct\"\n[[services]]"},
		"a table below the jobs":   {"[[services]]", "[jobs.unmanaged_allowlist]\nlabels = [\"x\"]\n[[services]]"},
		"a file without an end":    {"[packages]", strings.Repeat("# x\n", MaxFile/4) + "[packages]"},
	} {
		text := strings.Replace(good, change[0], change[1], 1)
		if text == good {
			t.Fatalf("%s: the row changes nothing", name)
		}
		if _, err := Read(text); err == nil {
			t.Errorf("%s: the file was taken", name)
		} else if strings.ContainsRune(err.Error(), 0x1b) || strings.Contains(err.Error(), "ghp_a1") || name == "another format" && !strings.Contains(err.Error(), "format = 1") {
			t.Errorf("%s: a wrong error: %q", name, err)
		}
	}
}

// addJobs puts more jobs on the Mac of Noa.
func addJobs(r *tx.FakeRunner, o Options, jobs map[string][]byte) {
	agents := filepath.Join(o.Home, "Library/LaunchAgents")
	dir := fstest.MapFS{}
	for _, e := range r.Dirs[agents] {
		dir[e.Name()] = &fstest.MapFile{}
	}
	for label, text := range jobs {
		r.Files[filepath.Join(agents, label+".plist")] = text
		dir[label+".plist"] = &fstest.MapFile{}
	}
	r.Dirs[agents], _ = dir.ReadDir(".")
}

// What an app or a package manager brings by itself stays. A script of the person goes along, whatever starts it.
func TestAJobOfAnAppStaysAndAnOwnScriptGoesAlong(t *testing.T) {
	r, out, o := newMac(t)
	for k, v := range out {
		if strings.Contains(k, "brew bundle") {
			out[k] = v + "cask \"stablyai-app\"\n"
		}
	}
	script, starter := o.Home+"/home/jobs/a.sh", o.Own.App.StarterPath
	stay := map[string][]byte{
		"com.example.sync":     plist("com.example.sync", "", "/Applications/Other Sync.app/Contents/MacOS/helper"),
		"com.example.support":  plist("com.example.support", "", "/Library/Application Support/Other/helper"),
		"com.example.library":  plist("com.example.library", "", "/Library/Other/helper"),
		"com.example.nix":      plist("com.example.nix", "", "/bin/sh", "-c", "/bin/wait4path /nix/store/daemon && exec /nix/store/daemon"),
		"com.example.store":    plist("com.example.store", "", "/usr/sbin/diskutil", "mount", "-mountPoint", "/nix"),
		"com.stablyai.updater": plist("com.stablyai.updater", "", o.Home+"/Library/Stablyai/updater"),
		"com.stablyai.input":   plist("com.stablyai.input", "", "/usr/local/bin/stablyai"),
	}
	along := map[string][]byte{
		"com.noa.started":   plist("com.noa.started", "", starter, script),
		"com.noa.python":    plist("com.noa.python", "", "/Library/Frameworks/Python.framework/python3", script),
		"com.noa.nixed":     plist("com.noa.nixed", "", "/bin/zsh", "-lc", "/nix/store/python3 $HOME/home/jobs/b.py"),
		"com.stablyai.mine": plist("com.stablyai.mine", "", "/bin/sh", script),
		"com.noa.minihost":  plist("com.noa.minihost", "", starter, "status"),
		// A file that a program reads is not the program.
		"com.noa.open": plist("com.noa.open", "", "/usr/bin/open", "/Applications/Other Sync.app/"),
	}
	here(r, script, o.Home+"/home/jobs/b.py", "/Applications/Other Sync.app/Contents/MacOS/helper", "/Library/Application Support/Other/helper", "/Library/Other/helper", "/nix/store/daemon", "/nix/store/python3",
		o.Home+"/Library/Stablyai/updater", "/usr/local/bin/stablyai", "/Library/Frameworks/Python.framework/python3")
	addJobs(r, o, stay)
	addJobs(r, o, along)
	made, err := Make(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	for label := range stay {
		if i := slices.IndexFunc(made.LeftOut, func(l LeftOut) bool { return l.Reason == notOurs }); i < 0 || !slices.Contains(made.LeftOut[i].Names, label) || strings.Contains(made.Text, `"`+label+`"`) {
			t.Errorf("%s goes along, or nobody says that it stays", label)
		}
	}
	for label := range along {
		if !strings.Contains(made.Text, `"`+label+`"`) {
			t.Errorf("%s stays: %v", label, made.LeftOut)
		}
	}
}

// The new Mac cannot make a job from its name alone. The file says what each job waits for and where that is, and holds none of it.
func TestEachJobSaysWhichFilesItNeeds(t *testing.T) {
	r, out, o := newMac(t)
	jobs, git := o.Home+"/home/jobs", "/usr/bin/git -C "+o.Home+"/home/jobs "
	r.Stats[o.Home+"/home/.git"] = probe.PathStat{Exists: true, IsDir: true}
	out[git+"ls-remote --get-url origin"] = "ssh://noa:hidden@git.noa.example:22/noa/home.git\n"
	out[git+"ls-tree --name-only --full-name origin/HEAD -- sent.sh"] = "jobs/sent.sh\n"
	out[git+"ls-tree --name-only --full-name origin/HEAD -- com.noa.sent.plist"] = "jobs/com.noa.sent.plist\n"
	agents := o.Home + "/Library/LaunchAgents/"
	here(r, jobs+"/sent.sh", jobs+"/local.sh", "/opt/homebrew/bin/python3")
	addJobs(r, o, map[string][]byte{
		"com.noa.sent":  plist("com.noa.sent", "", "/opt/homebrew/bin/python3", jobs+"/sent.sh", "--word", "example-word"),
		"com.noa.local": plist("com.noa.local", "", "/bin/zsh", jobs+"/local.sh"),
	})
	r.Symlinks = map[string]string{agents + "com.noa.sent.plist": jobs + "/com.noa.sent.plist"}
	made, err := Make(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`needs = ["~/Library/LaunchAgents/com.noa.sent.plist from https://git.noa.example/noa/home.git, jobs/com.noa.sent.plist", "/opt/homebrew/bin/python3 from Homebrew", "~/home/jobs/sent.sh from https://git.noa.example/noa/home.git, jobs/sent.sh"]`,
		`needs = ["~/Library/LaunchAgents/com.noa.local.plist from your backup", "~/home/jobs/local.sh from your backup"]`, // the repo has it only here
	} {
		if !strings.Contains(made.Text, want) {
			t.Errorf("missing: %s\nin %s", want, made.Text)
		}
	}
	if strings.Contains(made.Text, "hidden") || strings.Contains(made.Text, "example-word") {
		t.Error("a word of a job file or a sign-in is in the file")
	}
	var screen strings.Builder
	made.Print(&screen)
	if made.Files != (Files{1, 4}) || !strings.Contains(screen.String(), "1 come from a git repo, 4 from your backup") {
		t.Errorf("%+v\n%s", made.Files, screen.String())
	}
}

func TestTheWebAddressesComeFromTheFileOfThePageNetwork(t *testing.T) {
	r, _, o := newMac(t)
	o.Parts, o.Own.Things.Cloudflared = AllParts, ""
	made, err := Make(context.Background(), o)
	if err != nil || made.Parts[5].NotRead == "" {
		t.Fatalf("a Caddyfile that nobody could read is not said: %v %+v", err, made)
	}
	r.Files[o.Own.Things.Caddyfile] = []byte("photos.noa.example {\n\treverse_proxy localhost:2342\n}\n")
	made, err = Make(context.Background(), o)
	if err != nil || made.Parts[5].NotRead != "" || made.Parts[5].Count != 1 || !strings.Contains(made.Text, `host = "photos.noa.example"`) {
		t.Fatalf("%v %+v\n%s", err, made.Parts[5], made.Text)
	}
	for _, part := range AllParts {
		if !strings.Contains(made.Text, "\n# "+about[part]+"\n") {
			t.Errorf("no line says what %s is", part)
		}
	}
}

// An argument can be a secret, and one can start with a slash. Only a file that is on this Mac gets into the file, never a word next to it.
func TestNoArgumentOfAJobGetsIntoTheFile(t *testing.T) {
	r, _, o := newMac(t)
	const secret = "S3cr3tHunter2zz"
	bot, python, node := "/usr/local/bin/bot", "/opt/homebrew/bin/python3", "/opt/homebrew/bin/node"
	script, spaced := o.Home+"/home/jobs/a.sh", o.Home+"/home/my jobs/a.sh"
	here(r, bot, python, node, script, spaced)
	rows := map[string]struct {
		args []string
		need string // a file that has to be there, or empty
	}{
		"login":  {[]string{"/bin/bash", "-cl", bot + " --token " + secret}, bot},
		"apart":  {[]string{"/bin/zsh", "-c", "-l", bot + " --token " + secret}, bot},
		"env":    {[]string{"/usr/bin/env", "-S", bot + " --token " + secret}, bot},
		"module": {[]string{python, "-m", "bot", "--webhook-path", "/hook/" + secret}, python},
		"node":   {[]string{node, "server.js", "--key", "/" + secret}, node},
		"tool":   {[]string{"/bin/sh", "-c", "mytool --key /" + secret}, ""},
		"quoted": {[]string{"/bin/sh", "-c", `exec "` + bot + `" --key '/` + secret + `'`}, bot},
		"value":  {[]string{"/usr/bin/env", "KEY=/" + secret, "python3", script, "/" + secret}, "~/home/jobs/a.sh"},
		"option": {[]string{"/bin/bash", "-o", "pipefail", script, "/" + secret}, "~/home/jobs/a.sh"},
		"nice":   {[]string{"/usr/bin/nice", "-n", "10", script}, "~/home/jobs/a.sh"},
		"spaced": {[]string{"/bin/bash", spaced, "/" + secret}, "~/home/my jobs/a.sh"},
		"direct": {[]string{bot, "/" + secret}, bot},
	}
	jobs := map[string][]byte{"com.noa.gone": plist("com.noa.gone", "", "/bin/bash", "/"+secret)}
	for name, row := range rows {
		jobs["com.noa."+name] = plist("com.noa."+name, "", row.args...)
	}
	addJobs(r, o, jobs)
	made, err := Make(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	var screen strings.Builder
	made.Print(&screen)
	if strings.Contains(made.Text, secret) || strings.Contains(screen.String(), secret) || strings.Contains(made.Text, "--token") {
		t.Errorf("a secret of a job is in the file or on the screen:\n%s\n%s", made.Text, screen.String())
	}
	doc, err := Read(made.Text)
	if err != nil {
		t.Fatal(err)
	}
	for name, row := range rows {
		i := slices.IndexFunc(doc.jobs(), func(j map[string]any) bool { return j["label"] == "com.noa."+name })
		if i < 0 {
			t.Errorf("%s stays: %v", name, made.LeftOut)
		} else if needs := strings.Join(texts(doc.jobs()[i]["needs"]), "\n"); row.need != "" && !strings.Contains(needs, "\n"+row.need+" from ") {
			t.Errorf("%s does not say that it needs %s: %s", name, row.need, needs)
		}
	}
	// What a job starts and is not here is said by the name of the job alone.
	if !slices.ContainsFunc(made.LeftOut, func(l LeftOut) bool {
		return l.Reason == "a file that it starts is not on this Mac" && slices.Equal(l.Names, []string{"com.noa.gone"})
	}) {
		t.Errorf("left out %v", made.LeftOut)
	}
}

// A sign-in can stand in the path of an address too.
func TestNoTokenInTheAddressOfARepo(t *testing.T) {
	r, out, o := newMac(t)
	jobs := o.Home + "/home/jobs"
	git := "/usr/bin/git -C " + jobs + " "
	here(r, jobs+"/a.sh", o.Home+"/home/.git")
	out[git+"ls-remote --get-url origin"] = "https://git.noa.example/oauth/a1B2c3D4e5F6a7B8c9D0e1/noa/home\n"
	out[git+"ls-tree --name-only --full-name origin/HEAD -- a.sh"] = "jobs/a.sh\n"
	addJobs(r, o, map[string][]byte{"com.noa.a": plist("com.noa.a", "", "/bin/sh", jobs+"/a.sh")})
	made, err := Make(context.Background(), o)
	if err != nil || strings.Contains(made.Text, "a1B2c3") || !strings.Contains(made.Text, "~/home/jobs/a.sh from your backup") {
		t.Errorf("%v\n%s", err, made.Text)
	}
}
