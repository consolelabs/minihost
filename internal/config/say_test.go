package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/noa"
	"github.com/consolelabs/minihost/internal/testenv"
)

func TestSay(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"run {root}/x --key {key}", "run /base/x --key '/k{user}'"}, // a value is not read again for words in braces
		{"awk '{print $1}' ${HOME}", "awk '{print $1}' ${HOME}"},
		{"tiếng Việt", "tiếng Việt"},
		{"", "other"},
		{"run {kye}", "other"},
		{"run as {user}", "other"}, // no value
		{"run as {User}", "other"},
		{"run as {user1}", "other"},
		{"run as { user }", "other"},
		{"run as ${root}", "other"},
		{`run "{root}/x"`, "other"}, // the value brings its own quote marks
		{"run '{root}/x'", "other"},
		{`run \{root}/x`, "other"},
		{`run "a \" {root}"`, "other"},
		{`run "a" 'b' {root}/x`, `run "a" 'b' /base/x`},
		{"red \x1b[31m", "other"},
		{"title \x1b]0;x\x07", "other"},
		{"two\nlines", "other"},
		{"back\rover", "other"},
		{"c1 \u009b31m", "other"},
		{"turned \u202etxt", "other"},
		{"no room \u200b", "other"},
		{"not text \xff", "other"},
	} {
		c := &Config{HostTools: &HostTools{Root: "/base", Say: map[string]string{"sshd_keys_only": tc.text}}}
		if got := c.Say("sshd_keys_only", "other", "{key}", "/k{user}", "{user}", ""); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.text, got, tc.want)
		}
	}
	c := &Config{HostTools: &HostTools{Root: "/base", Say: map[string]string{"sshd_keys_only": "run {key}"}}}
	if got := c.Say("sshd_keys_only", "other", "{key}", "\x1b[2J", "{user}", "u"); got != "other" {
		t.Errorf("a value with a control character came through: %q", got)
	}
	if got := (*Config)(nil).Say("x", "other"); got != "other" {
		t.Errorf("no settings: %q", got)
	}
	tools, err := parseHostTools("format = 1\n" + sayNone + "revert_cady = \"x\"\nrevert_caddy = \"a\\u001b[2J\"\nservice_account = \"{who}\"\n\"page.home\" = \"{x}\"\n\"word.noa\" = \"a\\u001b\"\n\"note.disk\" = \"a\\u001b\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := tools.Unknown(); !slices.Equal(got, []string{"say.revert_cady"}) {
		t.Errorf("unknown: %q", got)
	}
	if got := tools.BadSay(); !slices.Equal(got, []string{"say.note.disk", "say.revert_caddy", "say.service_account", "say.word.noa"}) {
		t.Errorf("bad: %q", got)
	}
}

// A person pastes the text, so bash has to see each value as the one word that it is.
func TestAValueIsOneWordInBash(t *testing.T) {
	for _, v := range []string{"9.0.0", "9$(id)", "/Users/noa/My Files", "/it's/$(id)", "`id`; id", "a\"b", "~noa", "*", "x&&id", "$HOME", "\\"} {
		c := &Config{HostTools: &HostTools{Root: v, Say: map[string]string{"agent_upgrade": "printf '%s|' v{version} {root}/x"}}}
		for _, text := range []string{c.Say("agent_upgrade", "other", "{version}", v), Command("other", "printf '%%s|' v%s %s/x", v, v)} {
			if out, err := testenv.Shell("bash", "/tmp", text).CombinedOutput(); err != nil || string(out) != "v"+v+"|"+v+"/x|" {
				t.Errorf("%s: bash got %q %v", text, out, err)
			}
		}
	}
	if got := Command("a sentence", "rm %s", "a\x15b"); got != "a sentence" {
		t.Errorf("a control character in a command: %q", got)
	}
}

// The made-up home has a text for each name, and each can be shown. test-minihost-settings.sh wants the same names of the real host.
func TestNoaHasAllTexts(t *testing.T) {
	tools, err := ReadHostTools(noa.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	for name := range sayNames {
		if tools.Say[name] == "" {
			t.Errorf("no text for %s", name)
		}
	}
	if bad := append(tools.BadSay(), tools.Unknown()...); len(bad) > 0 {
		t.Errorf("cannot be used: %q", bad)
	}
}

// A text is data. Only Say may look at the table, and nothing that starts a program gets what Say gives.
func TestTheTextsAreReadInOnePlace(t *testing.T) {
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, err := os.ReadFile(path)
		for i, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, "HostTools.Say") && !strings.HasSuffix(path, "internal/config/say.go") {
				t.Errorf("%s:%d reads the table itself", path, i+1)
			}
			if strings.Contains(line, ".Say(") && (strings.Contains(line, "Run") || strings.Contains(line, "exec.") || strings.Contains(line, "user:")) {
				t.Errorf("%s:%d may run a text", path, i+1)
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
