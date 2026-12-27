package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/executor"
	"github.com/consolelabs/minihost/internal/restore"
	"github.com/consolelabs/minihost/internal/tx"
)

// The texts of a host on their way to a person: rollback shows its text, doctor warns about a bad one, and version leaves that one out.
func TestTheTextsOfAHostInTheCommands(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir, _ := withoutScript(t, "", true)
	f, err := os.OpenFile(filepath.Join(dir, "host-tools.toml"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("install_root_helper = \"noa-install\"\nrevert_caddy = \"Ask { user }\"\n\"word.noa\" = \"a\\u001b\"\n")
	_ = f.Close()
	tx := filepath.Join(home, ".local/state/minihost/tx")
	_ = os.MkdirAll(tx, 0o700)
	_ = os.WriteFile(filepath.Join(tx, "plan-noa.json"), []byte(`{"schema_version":1,"plan_id":"plan-noa","verb":"apply","host":"noa","state":"partial_failed","steps":[{"id":"s1","target":"rootwall","action":"install_sudoers","subject":"/etc/sudoers.d/noa","privilege":"human_gate","rollback_kind":"none","status":"applied"}]}`), 0o600)
	for line, want := range map[string][]string{
		"rollback plan-noa --dry-run": {"       run: noa-install\n"},
		"doctor --no-sudo --json":     {`"the text say.revert_caddy has`, `"the text say.word.noa has`},
		"version --json":              {`"install_root_helper": "noa-install"`},
	} {
		var out, errOut bytes.Buffer
		run(append(strings.Fields(line), "--config", dir), &out, &errOut, &seenRunner{})
		for _, w := range want {
			if !strings.Contains(out.String(), w) {
				t.Errorf("%s: no %q in %s%s", line, w, out.String(), errOut.String())
			}
		}
		if line == "version --json" && (strings.Contains(out.String(), "revert_caddy") || strings.Contains(out.String(), "word.noa")) {
			t.Errorf("version has a bad text: %s", out.String())
		}
	}
}

// Each text for Noa: "run:" stands before a command that bash can read, and never before a sentence.
func TestNoSentenceAfterRun(t *testing.T) {
	texts, err := os.ReadFile("../../internal/restore/testdata/texts-of-noa.txt")
	if err != nil {
		t.Fatal(err)
	}
	commands, sentences := 0, 0
	for _, m := range regexp.MustCompile(`(?m)^    (\S.*)$`).FindAllStringSubmatch(string(texts), -1) {
		var out bytes.Buffer
		printRestore(&out, &restore.Result{Checks: []restore.CheckResult{{Gate: "HG", Status: restore.StatusGate, Command: m[1]}}}, false)
		isRun := strings.Contains(out.String(), "run: "+m[1])
		first := strings.Fields(m[1])[0]
		if isCommand := first == strings.ToLower(first); isRun != isCommand || strings.Contains(m[1], ", then") && isRun {
			t.Errorf("%q: run=%v", m[1], isRun)
		}
		if isRun {
			commands++
		} else {
			sentences++
		}
	}
	for text, want := range map[string]string{"sudo true": "       run: sudo true\n", "Open the settings": "       Open the settings\n"} {
		var out bytes.Buffer
		gate := &tx.HumanGate{Command: text}
		printApply(&out, &executor.ApplyResult{HumanGate: gate}, false)
		printRollback(&out, &executor.RollbackResult{HumanGate: gate}, false)
		if strings.Count(out.String(), want) != 2 {
			t.Errorf("apply and rollback, %q: %s", text, out.String())
		}
	}
	if commands < 10 || sentences < 5 {
		t.Errorf("only %d commands and %d sentences", commands, sentences)
	}
}
