package restore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

func TestConnectReadNeedsTheWholeLine(t *testing.T) {
	for out, want := range map[string]string{connectReadLine: StatusPass, "OK sha8=0a1b2c3d": StatusFail} {
		h, cfg := newHost(t)
		h.out["/bin/bash "+filepath.Join(h.repo, cfg.Secrets.OnePasswordConnect.VerifyCmd)] = out + "\n"
		if res, _ := h.run(t, cfg, true, "secrets", ""); status(res, "sec-connect-read") != want {
			t.Errorf("%q: got %s, want %s", out, status(res, "sec-connect-read"), want)
		}
	}
}

func TestThunderboltCheckNeedsExitZeroAndVerdict(t *testing.T) {
	for _, tc := range []struct {
		name, out string
		exit      int
		err       error
		want      string
		dry, code int
	}{
		{"on thunderbolt", "ok: Projects (disk6) is on Thunderbolt.", 0, nil, StatusPass, 0, 0},
		{"flag absent", "FLAG: Projects not found (no disk holds volume Projects).", 1, nil, StatusGate, 1, 5},
		{"flag usb", "FLAG: Projects (disk6) links over USB, about 1 GB/s.", 1, nil, StatusGate, 1, 5},
		{"probe error, no verdict", "disk-link-check: disk probe failed (exit 1)", 2, nil, StatusFail, 1, 4},
		{"verdict but non-zero", "ok: Projects (disk6) is on Thunderbolt.", 2, nil, StatusFail, 1, 4},
		{"exit 0, no verdict", "", 0, nil, StatusFail, 1, 4},
		{"runner error", "", 0, errors.New("timeout"), StatusFail, 1, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cfg := newHost(t)
			next := h.f.OnRun
			h.f.OnRun = func(name string, args []string) (probe.CmdResult, bool) {
				if strings.HasSuffix(strings.Join(args, " "), "disk-link-check") {
					return probe.CmdResult{Stdout: tc.out, ExitCode: tc.exit, Err: tc.err}, true
				}
				return next(name, args)
			}
			for dry, want := range map[bool]int{true: tc.dry, false: tc.code} {
				if res, code := h.run(t, cfg, dry, "disks", ""); status(res, "dsk-projects") != tc.want || code != want {
					t.Errorf("dry=%t status=%s exit=%d, want %s %d", dry, status(res, "dsk-projects"), code, tc.want, want)
				}
			}
		})
	}
}

// The verdict of the script is about one disk. Another one that needs Thunderbolt is judged by the table.
func TestASecondDiskOnThunderbolt(t *testing.T) {
	for bus, want := range map[string]string{"Thunderbolt": StatusPass, "USB": StatusGate, "": StatusGate} {
		h, cfg := newHost(t)
		second := cfg.Storage.External[0]
		second.ID, second.Volume, second.Mount, second.RequiredBus = "archive", "Archive", h.repo, "thunderbolt"
		cfg.Storage.External = append(cfg.Storage.External[:1:1], second)
		out := "ok: Projects (disk6) is on Thunderbolt.\n"
		if bus != "" {
			out = "disk7  USB SSD  " + bus + "  10G  Archive (/Volumes/Archive)\n" + out
		}
		h.disk(out)
		res, _ := h.run(t, cfg, true, "disks", "")
		if status(res, "dsk-projects") != StatusPass || status(res, "dsk-archive") != want {
			t.Errorf("%q: projects %s, archive %s, want %s", bus, status(res, "dsk-projects"), status(res, "dsk-archive"), want)
		}
	}
}

func TestBackupArgvAndHostileConfig(t *testing.T) {
	h, cfg := newHost(t)
	x := &run{cfg: cfg, r: h.f, opts: Options{TempDir: func() (string, error) { return os.MkdirTemp(h.root, "chk-") }}}
	next := h.f.OnMutate
	var argv []string
	h.f.OnMutate = func(name string, args []string) (probe.CmdResult, bool) {
		argv = append([]string{name}, args...)
		return next(name, args)
	}
	cfg.Backup.ResticRepo = "/Volumes/restic mini/repo" // a space is legal and stays in one argv item
	h.f.Files[cfg.Backup.SamplePath] = h.live
	if st, d, _ := x.backupCheck(context.Background()); st != StatusPass {
		t.Fatalf("%s: %s", st, d)
	}
	want := []string{cfg.Backup.ResticBin, "-r", "/Volumes/restic mini/repo", "--no-lock", "--password-command", "op read " + cfg.Backup.PasswordRef,
		"restore", "latest", "--target", argv[indexOf(argv, "--target")+1], "--include", cfg.Backup.SamplePath}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("argv %q, want %q", argv, want)
	}
	good := cfg.Backup
	fields := map[string]*string{"restic_repo": &cfg.Backup.ResticRepo, "restic_bin": &cfg.Backup.ResticBin,
		"password_ref": &cfg.Backup.PasswordRef, "sample_path": &cfg.Backup.SamplePath}
	for name, field := range fields {
		for _, evil := range []string{";id", "$(id)", "`id`", "|id", "&id", ">x", "'", "\"", "\\", "*", "\nid", "\rid", "\x00"} {
			cfg.Backup, argv = good, nil
			*field += evil
			if st, d, _ := x.backupCheck(context.Background()); st != StatusFail || argv != nil || !strings.Contains(d, name) {
				t.Errorf("%s + %q: status=%s detail=%q argv=%q", name, evil, st, d, argv)
			}
		}
	}
}

func TestExitTwoJSONCarriesDocumentedErrorCode(t *testing.T) {
	doc, err := os.ReadFile("../../docs/design/CLI-DESIGN.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, phase, want string
		breakIt           func(h *fakeHost)
	}{
		{"unknown phase", "nope", CodeUsageOrConfig, func(*fakeHost) {}},
		{"corrupt state", "system", CodeStateIO, func(h *fakeHost) {
			_ = os.MkdirAll(h.store().StateDir, 0o700)
			_ = os.WriteFile(StatePath(h.store()), []byte("{"), 0o600)
		}},
		{"state write fails", "system", CodeStateIO, func(h *fakeHost) {
			h.f.OnWrite = func(string, []byte) error { return errors.New("disk full") }
		}},
		{"journal write fails", "packages", CodeStateIO, func(h *fakeHost) {
			// Break the tx dir after the lock check has passed.
			h.f.OnMutate = func(string, []string) (probe.CmdResult, bool) {
				_ = os.RemoveAll(h.store().TxDir())
				_ = os.WriteFile(h.store().TxDir(), nil, 0o600)
				return probe.CmdResult{}, true
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cfg := newHost(t)
			tc.breakIt(h)
			got := exitTwoJSON(t, h, cfg, tc.phase)
			if got["error_code"] != tc.want || got["error"] == "" || got["schema_version"] != float64(1) || got["phase"] != tc.phase {
				t.Fatalf("json %v, want error_code %s", got, tc.want)
			}
			row := ""
			for _, l := range strings.Split(string(doc), "\n") {
				if strings.HasPrefix(l, "| `"+tc.want+"` |") {
					row = l
				}
			}
			if !strings.HasSuffix(row, "| `2` |") {
				t.Fatalf("CLI-DESIGN.md error table row for %s: %q, want exit 2", tc.want, row)
			}
		})
	}
}

func exitTwoJSON(t *testing.T, h *fakeHost, cfg *config.Config, phase string) map[string]any {
	t.Helper()
	res, code, _ := Run(context.Background(), cfg, Options{Runner: h.f, Store: h.store(), RepoRoot: h.repo, Home: h.root, Phase: phase})
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}
