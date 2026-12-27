package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/upgrade"
)

type fakeUpgradeCLI struct {
	brewOutdated string
	softwareOut  string
	snapErr      error
	failBrew     bool
	txStore      *upgrade.FileTxStore
	calls        []string
}

func (f *fakeUpgradeCLI) Run(context.Context, string, ...string) probe.CmdResult {
	return probe.CmdResult{ExitCode: 2, Err: errors.New("unexpected OS Run")}
}
func (f *fakeUpgradeCLI) HTTPGetStatus(context.Context, string) (int, error) { return 200, nil }
func (f *fakeUpgradeCLI) ReadFile(p string) ([]byte, error) {
	if strings.HasSuffix(p, "agent-pins.txt") || strings.HasSuffix(p, "ollama-models.txt") {
		return []byte("# empty\n"), nil
	}
	return nil, os.ErrNotExist
}
func (f *fakeUpgradeCLI) ReadDir(string) ([]fs.DirEntry, error) { return nil, os.ErrNotExist }
func (f *fakeUpgradeCLI) Stat(p string) (probe.PathStat, error) {
	if strings.HasPrefix(p, "/opt/homebrew/opt/") || strings.HasPrefix(p, "/opt/homebrew/Caskroom/") {
		return probe.PathStat{Exists: true, IsDir: true}, nil
	}
	return probe.PathStat{}, nil
}
func (f *fakeUpgradeCLI) RunRead(_ context.Context, _ []string, name string, args ...string) probe.CmdResult {
	j := name + " " + strings.Join(args, " ")
	switch {
	case strings.Contains(j, "brew tap"):
		c, err := config.Load("../../examples/noa/minihost.toml")
		if err != nil {
			return probe.CmdResult{Err: err}
		}
		return probe.CmdResult{Stdout: strings.Join(c.Packages.BrewTaps, "\n") + "\nexample/tools\n"}
	case strings.Contains(j, "brew outdated"):
		return probe.CmdResult{Stdout: f.brewOutdated}
	case strings.Contains(j, "disk-link-check"):
		return probe.CmdResult{Stdout: diskTable()}
	case strings.Contains(j, "diskutil info"):
		return probe.CmdResult{Stdout: "Owners: Enabled\n"}
	case strings.Contains(j, "mini-tailnet-doctor"):
		return probe.CmdResult{Stdout: tailnetOK()}
	case strings.Contains(j, "softwareupdate"):
		return probe.CmdResult{Stdout: f.softwareOut}
	case strings.Contains(j, "defaults read"):
		return probe.CmdResult{Stdout: "0\n"}
	}
	return probe.CmdResult{ExitCode: 1}
}
func (f *fakeUpgradeCLI) HTTPGet(context.Context, string) (int, []byte, error) {
	return 404, nil, nil
}
func (f *fakeUpgradeCLI) RunSnapshot(context.Context, string) (string, string, error) {
	f.calls = append(f.calls, "snapshot")
	if f.snapErr != nil {
		return "", "fail", f.snapErr
	}
	return "com.apple.TimeMachine.2026-12-21-195500.local", "ok", nil
}
func (f *fakeUpgradeCLI) RunBrew(_ context.Context, args ...string) probe.CmdResult {
	f.calls = append(f.calls, "brew:"+strings.Join(args, " "))
	if f.failBrew {
		return probe.CmdResult{ExitCode: 1, Stderr: "boom"}
	}
	return probe.CmdResult{}
}
func (f *fakeUpgradeCLI) RunOllamaPull(_ context.Context, ref string) probe.CmdResult {
	f.calls = append(f.calls, "ollama:"+ref)
	return probe.CmdResult{}
}
func (f *fakeUpgradeCLI) RunAgentUpgrade(_ context.Context, tool string, args ...string) probe.CmdResult {
	f.calls = append(f.calls, "agent:"+tool+":"+strings.Join(args, " "))
	return probe.CmdResult{}
}
func (f *fakeUpgradeCLI) RunEstateRoot(_ context.Context, _, verb string, args ...string) probe.CmdResult {
	f.calls = append(f.calls, "estate-root:"+verb)
	return probe.CmdResult{}
}
func (f *fakeUpgradeCLI) RollbackStep(context.Context, string, string, upgrade.TxStep) error {
	f.calls = append(f.calls, "rollback")
	return nil
}
func (f *fakeUpgradeCLI) HasLock() (bool, int, string, error) { return f.txStore.HasLock() }
func (f *fakeUpgradeCLI) FindUnfinishedTx() (string, string, error) {
	return f.txStore.FindUnfinishedTx()
}
func (f *fakeUpgradeCLI) AcquireLock(planID string) error        { return f.txStore.AcquireLock(planID) }
func (f *fakeUpgradeCLI) ReleaseLock(planID string) error        { return f.txStore.ReleaseLock(planID) }
func (f *fakeUpgradeCLI) SaveJournal(j *upgrade.TxJournal) error { return f.txStore.SaveJournal(j) }
func (f *fakeUpgradeCLI) LoadJournal(planID string) (*upgrade.TxJournal, error) {
	return f.txStore.LoadJournal(planID)
}

func TestCLIUpgradeExitCodes(t *testing.T) {
	manifest := noaCheckout(t)
	outdated := `{"formulae":[{"name":"lilypond","installed_versions":["1.3.2"],"current_version":"1.4.0","pinned":false}],"casks":[]}`
	cases := []struct {
		name     string
		args     []string
		fake     *fakeUpgradeCLI
		wantCode int
		wantSub  string
	}{
		{"dry-run json ok", []string{"upgrade", "--layer", "brew", "--json", "--config", manifest}, &fakeUpgradeCLI{brewOutdated: outdated, txStore: upgrade.NewFileTxStore(t.TempDir())}, 0, `"mode": "dry-run"`},
		{"bad layer exit 2", []string{"upgrade", "--layer", "bogus", "--config", manifest}, &fakeUpgradeCLI{txStore: upgrade.NewFileTxStore(t.TempDir())}, 2, "unknown upgrade layer"},
		{"skip snapshot refused exit 3", []string{"upgrade", "--layer", "brew", "--skip-snapshot", "--config", manifest}, &fakeUpgradeCLI{brewOutdated: outdated, txStore: upgrade.NewFileTxStore(t.TempDir())}, 3, "snapshot_failed"},
		{"apply partial_failed exit 4", []string{"upgrade", "--layer", "brew", "--apply", "--json", "--config", manifest}, &fakeUpgradeCLI{brewOutdated: outdated, failBrew: true, txStore: upgrade.NewFileTxStore(t.TempDir())}, 4, `"tx_state": "partial_failed"`},
		{"macos human gate exit 5", []string{"upgrade", "--layer", "macos", "--json", "--config", manifest}, &fakeUpgradeCLI{softwareOut: "* Label: macOS Update\n", txStore: upgrade.NewFileTxStore(t.TempDir())}, 5, `"human_gate_required"`},
		{"dry-run text output", []string{"upgrade", "--layer", "ollama", "--config", manifest}, &fakeUpgradeCLI{txStore: upgrade.NewFileTxStore(t.TempDir())}, 0, "minihost upgrade"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errB bytes.Buffer
			if code := run(tc.args, &out, &errB, tc.fake); code != tc.wantCode {
				t.Fatalf("exit=%d want=%d out=%q err=%q", code, tc.wantCode, out.String(), errB.String())
			}
			if !strings.Contains(out.String()+errB.String(), tc.wantSub) {
				t.Fatalf("missing %q in out=%q err=%q", tc.wantSub, out.String(), errB.String())
			}
			if strings.Contains(strings.Join(tc.args, " "), "--json") && tc.wantCode != 2 {
				var v map[string]any
				if err := json.Unmarshal(out.Bytes(), &v); err != nil {
					t.Fatalf("invalid json: %v", err)
				}
				if tc.wantCode == 4 {
					if v["host_state"] != "degraded" || v["human_gate"] == nil || v["error_code"] != "manual_rollback_required" {
						t.Fatalf("expected degraded + human_gate + manual_rollback_required, got %v", v)
					}
				}
			}
		})
	}
}
