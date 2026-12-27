package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/jobnames"
)

func put(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Each step starts with all later ones set too, so a step only wins when it is asked first.
func deadLink(t *testing.T, path string) {
	t.Helper()
	if err := os.Symlink("/nowhere/x", path); err != nil {
		t.Fatal(err)
	}
}

func TestLookupOrder(t *testing.T) {
	const builtIn = "work/lab/minihost.toml" // build.sh --config-path
	setup := func(t *testing.T, from int) (home, flag string) {
		t.Setenv("MINIHOST_CONFIG_PATH", "")
		home = t.TempDir()
		for _, f := range []struct {
			step       int
			path, text string
		}{
			{3, filepath.Join(home, ".config/minihost/config.toml"), "manifest_path = \"~/pointed.toml\"\n"},
			{4, filepath.Join(home, ".config/minihost/minihost.toml"), ""},
			{5, filepath.Join(home, builtIn), ""},
		} {
			if from <= f.step {
				put(t, f.path, f.text)
			}
		}
		if from <= 2 {
			t.Setenv("MINIHOST_CONFIG_PATH", "/env.toml")
		}
		if from == 1 {
			flag = "/flag.toml"
		}
		return home, flag
	}
	want := func(t *testing.T, home, flag, path string, set bool) {
		t.Helper()
		if got, isSet, err := ResolvePath(flag, home); err != nil || got != path || isSet != set {
			t.Errorf("got %q set=%v err=%v, want %q set=%v", got, isSet, err, path, set)
		}
	}
	t.Run("1 flag", func(t *testing.T) {
		home, flag := setup(t, 1)
		want(t, home, flag, "/flag.toml", true)
		put(t, filepath.Join(home, "folder/minihost.toml"), "")
		want(t, home, "~/folder", filepath.Join(home, "folder/minihost.toml"), true)
	})
	t.Run("2 environment", func(t *testing.T) {
		home, flag := setup(t, 2)
		want(t, home, flag, "/env.toml", true)
		t.Setenv("MINIHOST_CONFIG_PATH", home)
		want(t, home, flag, filepath.Join(home, "minihost.toml"), true)
	})
	t.Run("3 pointer", func(t *testing.T) {
		home, flag := setup(t, 3)
		want(t, home, flag, filepath.Join(home, "pointed.toml"), true) // the file is not there, and no later step is asked
		ptr := filepath.Join(home, ".config/minihost/config.toml")
		for _, bad := range []string{"manifest_path = 1\n", "manifest_path = [\n", "other = 1\n"} {
			put(t, ptr, bad)
			if got, _, err := ResolvePath("", home); err == nil {
				t.Errorf("%q was skipped: %q", bad, got)
			}
		}
		put(t, ptr, "state_dir = \"/s\"\n")
		want(t, home, flag, filepath.Join(home, ".config/minihost/minihost.toml"), true)
		_ = os.Remove(ptr)
		if err := os.Mkdir(ptr, 0o700); err != nil {
			t.Fatal(err)
		}
		if got, _, err := ResolvePath("", home); err == nil {
			t.Errorf("a pointer that cannot be read was skipped: %q", got)
		}
		_ = os.Remove(ptr)
		deadLink(t, ptr)
		if got, _, err := ResolvePath("", home); err == nil {
			t.Errorf("a pointer that is a dead link was skipped: %q", got)
		}
	})
	t.Run("4 own folder", func(t *testing.T) {
		home, flag := setup(t, 4)
		own := filepath.Join(home, ".config/minihost/minihost.toml")
		want(t, home, flag, own, true)
		_ = os.Remove(own)
		deadLink(t, own)
		want(t, home, flag, own, true) // broken, not skipped
	})
	t.Run("5 the built-in path", func(t *testing.T) {
		home, flag := setup(t, 5)
		want(t, home, flag, filepath.Join(home, ".config/minihost/minihost.toml"), false)
		builtInPath = builtIn
		defer func() { builtInPath = "" }()
		want(t, home, flag, filepath.Join(home, builtIn), false)
	})
	t.Run("6 nothing", func(t *testing.T) {
		home := t.TempDir()
		path, isSet, err := ResolvePath("", home)
		if _, lerr := Load(path); err != nil || isSet || !os.IsNotExist(lerr) {
			t.Errorf("path=%q set=%v err=%v load=%v", path, isSet, err, lerr)
		}
	})
}

// sayNone is what a host writes that has no machine to stay away from.
const sayNone = "[say]\nnever_connect = \"none\"\n"

// The app gives the id to Orca as a word of its own, so it can not be an option.
func TestWatchAutomationIsAnID(t *testing.T) {
	for id, good := range map[string]bool{"watch-1": true, "--all": false, "a b": false, "a\\nb": false} {
		tools, err := parseHostTools("format = 1\n" + sayNone + "watch_automation = \"" + id + "\"\n")
		if (err == nil) != good || good && (tools.Set["watch_automation"] != id || len(tools.Say) != 0) {
			t.Errorf("%q: %v %v", id, tools, err)
		}
	}
}

func TestProtects(t *testing.T) {
	cfg := &Config{Devices: []DeviceSpec{{ID: "lab", TailscaleName: "lab-net", SSHAlias: "lab-ssh"}}, HostTools: &HostTools{}}
	cfg.Host.Name = "noa-mini"
	for name, want := range map[string]bool{"lab": true, "LAB-net": true, "lab-ssh": true, "noa-mini": true, "": true, "other": false} {
		if cfg.Protects(name) != want {
			t.Errorf("without the line, %q: want %v", name, want)
		}
	}
	tools, err := parseHostTools("format = 1\n[say]\nnever_connect = \"none\"\nprotected_devices = \"Air attic\"\nstep_log = \"steps.log\"\n")
	if err != nil || len(tools.Say) != 0 || tools.Set["step_log"] != "steps.log" {
		t.Fatal(err, tools)
	}
	cfg.HostTools = tools
	for name, want := range map[string]bool{"air": true, "attic": true, "noa-mini": true, "lab": false} {
		if cfg.Protects(name) != want {
			t.Errorf("with the line, %q: want %v", name, want)
		}
	}
	// One name of a device protects each of its names.
	for _, d := range []string{"LAB", "lab-net", "lab-2", "lab-ssh"} {
		one := &Config{Devices: []DeviceSpec{{ID: "lab", TailscaleName: "lab-net", SecondaryTS: "lab-2", SSHAlias: "lab-ssh"}, {ID: "free"}}, HostTools: &HostTools{Set: map[string]string{"protected_devices": d}}}
		for name, want := range map[string]bool{"lab": true, "lab-net": true, "lab-2": true, "lab-ssh": true, "": true, "free": false} {
			if one.Protects(name) != want {
				t.Errorf("%s is protected, %q: want %v", d, name, want)
			}
		}
	}
	if got := cfg.ProtectedFaults(); len(got) != 2 {
		t.Errorf("air and attic are no devices: %q", got)
	}
	cfg.HostTools.Set["protected_devices"] = "lab lab-net lab-ssh noa-mini"
	if got := cfg.ProtectedFaults(); got != nil {
		t.Errorf("each name is known: %q", got)
	}
	cfg.HostTools.Set["protected_devices"] = "lab,lab-net"
	if got := cfg.ProtectedFaults(); len(got) != 1 || !strings.Contains(got[0], "comma") {
		t.Errorf("a comma: %q", got)
	}
	if !(*Config)(nil).Protects("other") {
		t.Error("without settings each device is protected")
	}
}

func TestGUIDomain(t *testing.T) {
	cfg := &Config{UserList: []UserSpec{{Name: "runner", UID: 502}, {Name: "noa", UID: 777}}}
	cfg.Host.AutologinUser = "noa"
	if got := cfg.GUIDomain(); got != "gui/777" {
		t.Errorf("the number of noa: %s", got)
	}
	cfg.Host.AutologinUser = "someone"
	if got, want := cfg.GUIDomain(), fmt.Sprintf("gui/%d", os.Getuid()); got != want {
		t.Errorf("a user without a number: %s, want %s", got, want)
	}
}

func TestServiceUser(t *testing.T) {
	noa := UserSpec{Name: "photos", UID: 510, Group: "family", GID: 511}
	for _, tc := range []struct {
		setting string
		user    UserSpec
		isGood  bool
	}{
		{"photos", noa, true}, {"", noa, false}, {"music", noa, false}, {"", UserSpec{}, false}, {"photos", UserSpec{Name: "photos", UID: 510}, false},
		{"a;reboot", UserSpec{Name: "a;reboot", UID: 510, Group: "family", GID: 511}, false}, {"photos", UserSpec{Name: "photos", UID: 510, Group: "$(x)", GID: 511}, false},
	} {
		c := &Config{UserList: []UserSpec{tc.user}, HostTools: &HostTools{Set: map[string]string{"service_user": tc.setting}}}
		if u, err := c.ServiceUser(); (err == nil) != tc.isGood || tc.isGood && u.GID != 511 {
			t.Errorf("%+v: got %+v, %v", tc, u, err)
		}
	}
}

func TestHostTools(t *testing.T) {
	for _, tc := range []struct{ name, src, wantErr string }{
		{"small", "format = 1\n" + sayNone, ""},
		{"free names", "format = 1\n[run]\nnew_name = \"x\"\n" + sayNone, ""},
		{"no format", "base = \".\"\n", "format"},
		{"root_jobs", "format = 1\n[say]\nnever_connect = \"none\"\nroot_jobs = \"com.noa. noa.\"\n", ""},
		{"root_jobs with a whole name", "format = 1\n[say]\nnever_connect = \"none\"\nroot_jobs = \"com.noa\"\n", "root_jobs"},
		{"newer format first", "format = 2\nnew_field = 1\n", "format"},
		{"unknown field", "format = 1\nbsae = \".\"\n", "unknown"},
		{"empty name", "format = 1\n[run]\njobs = \" \"\n", "run.jobs"},
		{"number for a path", "format = 1\n[read]\nsystems = 1\n", "read"},
		{"min_cli", "format = 1\nmin_cli = \"new\"\n", "min_cli"},
		{"base two up", "format = 1\nbase = \"../..\"\n[run]\nx = \"a/b\"\n" + sayNone, ""},
		{"base three up", "format = 1\nbase = \"../../..\"\n", "base"},
		{"base hides it", "format = 1\nbase = \"a/../../../..\"\n", "base"},
		{"system base", "format = 1\nbase = \"/etc\"\n", "base"},
		{"system path", "format = 1\n[run]\njobs = \"/bin/sh\"\n", "run.jobs"},
		{"colon", "format = 1\n[run]\nrouter = \"x:/outside\"\n", "run.router"},
		{"outside", "format = 1\n[read]\nsystems = \"a/../../x\"\n", "read.systems"},
		{"twice", "format = 1\n[run]\nx = \"a\"\n[read]\nx = \"b\"\n", "x is in run and in read"},
		{"secret", "format = 1\n[say]\nx = \"ghp" + "_a\"\n", "secret"},
	} {
		_, err := parseHostTools(tc.src)
		if (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.wantErr)
		}
	}
	dir := t.TempDir()
	path := put(t, filepath.Join(dir, "minihost.toml"), minimalValidTOML)
	_, without := Load(path)
	put(t, filepath.Join(dir, HostToolsFile), "format = 1\nbroken")
	if _, broken := Load(path); without != nil || broken == nil {
		t.Errorf("no host-tools.toml: %v, a broken one: %v", without, broken)
	}
	tools := filepath.Join(dir, HostToolsFile)
	put(t, tools, "format = 1\n[run]\njobs = \"bin/jobs\"\n[read]\nsystems = \"gone.json\"\n"+sayNone)
	var bad *HostToolsError
	if cfg, err := Load(path); err != nil || cfg.Tool("jobs") != "" || len(cfg.NotSetUp("jobs")) > 0 || strings.Join(cfg.Gone("jobs", "tailnet"), "") != "jobs failed: the script bin/jobs is not there" {
		t.Errorf("a script that is gone: %+v %v", cfg, err)
	}
	_ = os.MkdirAll(filepath.Join(dir, "bin/jobs"), 0o700)
	if cfg, err := Load(path); err != nil || cfg.Tool("jobs") != "" {
		t.Errorf("a folder in place of a script: %+v %v", cfg, err)
	}
	_ = os.Remove(filepath.Join(dir, "bin/jobs"))
	script := put(t, filepath.Join(dir, "bin/jobs"), "")
	cfg, err := Load(path)
	if err != nil || cfg.Tool("jobs") != script || cfg.Tool("systems") == "" || cfg.Tool("tailnet") != "" || strings.Join(cfg.NotSetUp("tailnet", "jobs"), " ") != "tailnet" {
		t.Errorf("tools %+v: %v", cfg, err)
	}
	// A script counts only in [run], where it is checked, and a file only in [read].
	put(t, tools, "format = 1\n[run]\nsystems = \"bin/jobs\"\n[read]\njobs = \"bin/jobs\"\nrouter = \"x:/outside\"\n"+sayNone)
	if cfg, err := Load(path); err != nil || cfg.Tool("jobs")+cfg.Tool("router")+cfg.Tool("systems") != "" || strings.Join(cfg.HostTools.Unknown(), " ") != "read.jobs read.router run.systems" {
		t.Errorf("names in the wrong table: %+v %v", cfg, err)
	}
	_ = os.Remove(tools)
	deadLink(t, tools)
	if _, err := Load(path); !errors.As(err, &bad) {
		t.Errorf("host-tools.toml is a dead link: %v", err)
	}
}

func TestFit(t *testing.T) {
	for _, tc := range []struct{ schema, tools, cli, want string }{
		{"schema_version = 1", "", "0.1.0", "ok"},
		{"schema_version = 2", "format = 1\nmin_cli = \"0.1.0\"", "20261222.075824-9a694d1dc", "ok"},
		{"schema_version = 2", "format = 1\nmin_cli = \"0.10\"", "0.9.1", "cli_too_old"},
		{"schema_version = 2", "format = 1\nmin_cli = \"0.1\"", "0.1.0", "ok"},
		{"schema_version = 2", "format = 1\nmin_cli = \"9\"", "unknown", "ok"},
		{"schema_version = 3", "", "0.1.0", "cli_too_old"},
		{"schema_version = 2", "format = 2", "0.1.0", "cli_too_old"},
		{"schema_version = 0", "", "0.1.0", "config_too_old"},
		{"schema_version = 0", "format = 2", "0.1.0", "cli_too_old"},
		{"schema_version = 2", "format = 0", "0.1.0", "config_too_old"},
		{"x = 1", "", "0.1.0", ""},
		{"schema_version = 2", "format = [", "0.1.0", ""},
	} {
		dir := t.TempDir()
		path := put(t, filepath.Join(dir, ManifestFile), tc.schema+"\n")
		if tc.tools != "" {
			put(t, filepath.Join(dir, HostToolsFile), tc.tools+"\n")
		}
		if got := Fit(path, tc.cli); got != tc.want {
			t.Errorf("%q with %q and CLI %s: got %q, want %q", tc.schema, tc.tools, tc.cli, got, tc.want)
		}
	}
}

func TestLoadGivesTheNamesOfTheHost(t *testing.T) {
	defer jobnames.SetHost(jobnames.Host{})
	if _, err := Load("../../examples/noa/minihost.toml"); err != nil {
		t.Fatal(err)
	}
	if !jobnames.SameApp("com.noa.minihost", "so.console.minihost") || !jobnames.RootMay("com.noa.work.assistant") || !jobnames.RootMaySubjob("com.noa.work.assistant") {
		t.Error("the names of host-tools.toml are not used")
	}
}
