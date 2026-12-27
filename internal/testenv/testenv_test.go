package testenv

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestNothingOfThePersonIsLeft(t *testing.T) {
	if os.Getenv("HOME") != NoHome || os.Getenv("PATH") != Path || os.Getenv("SSH_AUTH_SOCK") != "" {
		t.Errorf("this test sees HOME %s, PATH %s", os.Getenv("HOME"), os.Getenv("PATH"))
	}
	person := []string{"HOME=/Users/noa", "PATH=/Users/noa/bin:/usr/bin", "SSH_AUTH_SOCK=/x", "OP_TOKEN=x", "XDG_CONFIG_HOME=/x", "MINIHOST_CONFIG_PATH=/x", "TZ=Asia/Kathmandu"}
	if got := cleaned(person); !slices.Equal(got, []string{"TZ=Asia/Kathmandu", "HOME=" + NoHome, "PATH=" + Path, "MINIHOST_TESTENV=1"}) {
		t.Errorf("left: %q", got)
	}
	for _, mark := range []string{"MINIHOST_TESTENV=1", "PUSH_TEST_HELPER_ROLE=ssh", "MINIHOST_LIVE=1"} {
		if chosen := append(slices.Clone(person), mark); !slices.Equal(cleaned(chosen), chosen) {
			t.Errorf("%s: the test before chose this environment, and it changed", mark)
		}
	}
}

// A shell reads no file of the person, and finds the programs of the system only.
func TestShell(t *testing.T) {
	home := t.TempDir()
	for _, file := range []string{".bashrc", ".bash_profile", ".profile", ".zshenv", ".zshrc", ".config/fish/config.fish"} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(home, file)), 0o700)
		if err := os.WriteFile(filepath.Join(home, file), []byte("echo settings of a person\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, shell := range []string{"sh", "bash", "zsh", "fish"} {
		cmd := Shell(shell, home, `echo $HOME; /usr/bin/env | /usr/bin/grep "^PATH="`)
		if cmd == nil && (shell == "zsh" || shell == "fish") {
			t.Log("no " + shell + " here")
			continue
		}
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != home+"\nPATH="+Path+"\n" {
			t.Errorf("%s: %v %s", shell, err, out)
		}
	}
}

// The rule holds for each test of Mini Host, also for the next one.
func TestEachPackageUsesIt(t *testing.T) {
	barred := map[string]*regexp.Regexp{
		"a program without its path":        regexp.MustCompile(`exec\.Command(\(|Context\(\w+, )"[^/"]+"`),
		"a shell that is not testenv.Shell": regexp.MustCompile(`exec\.Command(\(|Context\(\w+, )"[a-z/]*/(ba|z|fi)?sh"`),
		"the PATH of the person":            regexp.MustCompile(`Getenv\("PATH"\)`),
	}
	uses := map[string]bool{}
	for _, root := range []string{"../../cmd", ".."} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, "_test.go") || filepath.Dir(path) == "../testenv" {
				return err
			}
			b, err := os.ReadFile(path)
			dir := filepath.Dir(path)
			uses[dir] = uses[dir] || strings.Contains(string(b), `minihost/internal/testenv"`)
			for what, re := range barred {
				if found := re.Find(b); found != nil {
					t.Errorf("%s: %s: %s", path, what, found)
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(uses) < 20 {
		t.Errorf("only %d packages found", len(uses))
	}
	for dir, isUsed := range uses {
		if !isUsed {
			t.Errorf("%s: no test file imports internal/testenv, so its tests see the HOME and the PATH of the person", dir)
		}
	}
}

// The helper gives the same bytes as a real file, and no file of the repo holds the whole line.
func TestAMadeUpKeyLooksLikeARealOne(t *testing.T) {
	parts := []string{"-----", " OPENSSH ", "PRIVATE KEY", "-----\n"}
	if want := parts[0] + "BEGIN" + strings.Join(parts[1:], "") + "x\n" + parts[0] + "END" + strings.Join(parts[1:], ""); KeyFile("x") != want {
		t.Errorf("%q", KeyFile("x"))
	}
	whole := regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)
	for _, root := range []string{"../../internal", "../../cmd"} {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if text, _ := os.ReadFile(path); whole.Match(text) {
				t.Errorf("%s holds the first line of a private key, use KeyFile", path)
			}
			return nil
		})
	}
}
