package copyhome

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/restore"
	"github.com/consolelabs/minihost/internal/tx"
)

func TestARealMacIsNotOpenedYet(t *testing.T) {
	r, out, o := newMacToFill(t)
	o.Apply = true
	rep, code, err := Run(context.Background(), good, o)
	if err != nil || code != 3 || rep.ErrorCode != CodeNotOpen || !strings.Contains(rep.Error, "not opened yet") {
		t.Fatalf("code %d, %+v, %v", code, rep, err)
	}
	o.VMTarget = "guest" // a name opens nothing: only the kernel says that this is a virtual Mac
	for _, kernel := range []string{"", "0\n"} {
		out["/usr/sbin/sysctl -n kern.hv_vmm_present"] = kernel
		if rep, code, err = Run(context.Background(), good, o); err != nil || code != 3 || rep.ErrorCode != CodeNotOpen {
			t.Errorf("--vm-target on a real Mac, kernel %q: code %d, %+v, %v", kernel, code, rep, err)
		}
	}
	if len(r.MutateCalls)+len(r.WriteCalls) > 0 {
		t.Error("it changed something")
	}
	out["/usr/sbin/sysctl -n kern.hv_vmm_present"] = "1\n"
	if rep, code, err = Run(context.Background(), good, o); err != nil || code == 3 || rep.ErrorCode == CodeNotOpen {
		t.Errorf("a virtual Mac stays closed: code %d, %+v, %v", code, rep, err)
	}
}

func readyVM(t *testing.T) (*tx.FakeRunner, map[string]string, Options) {
	r, out, o := newMacToFill(t)
	out["/usr/sbin/sysctl -n kern.hv_vmm_present"] = "1\n"
	r.Stats["/Applications/Tailscale.app"] = probe.PathStat{Exists: true}
	o.Apply = true
	o.ApplyJobs = func(context.Context) (int, *tx.HumanGate, string) { return 0, nil, "ok" }
	return r, out, o
}

func TestRunStopsForThePersonAndGoesOn(t *testing.T) {
	r, _, o := readyVM(t)
	rep, code, err := Run(context.Background(), good, o)
	if err != nil || code != 5 || rep.Done != 4 || rep.Steps[4].State != "needs_you" {
		t.Fatalf("code %d done %d err %v %+v", code, rep.Done, err, rep)
	}
	if len(r.MutateCalls) != 0 {
		t.Errorf("packages came before the stop: %v", r.MutateCalls)
	}
	o.SignedIn = true
	jobs := 0
	o.ApplyJobs = func(context.Context) (int, *tx.HumanGate, string) { jobs++; return 0, nil, "ok" }
	rep, code, err = Run(context.Background(), good, o)
	if err != nil || code != 5 || rep.Done != 7 || rep.Steps[6].State != "waits_for_files" || jobs != 0 {
		t.Fatalf("a job without its script was set up: code %d done %d err %v %+v", code, rep.Done, err, rep.Steps)
	}
	if want := []Waits{{"com.noa.photos", []string{"~/home/jobs/photos.sh from https://git.noa.example/noa/home, jobs/photos.sh"}}}; !reflect.DeepEqual(rep.WaitsForFiles, want) {
		t.Errorf("waits %+v", rep.WaitsForFiles)
	}
	r.Files[o.Home+"/home/jobs/photos.sh"] = []byte("x") // the files come, and the step opens again by itself
	rep, code, err = Run(context.Background(), good, o)
	if jobs != 1 || len(rep.WaitsForFiles) != 0 {
		t.Errorf("jobs set up %d times, waits %v", jobs, rep.WaitsForFiles)
	}
	if err != nil || code != 0 || rep.Done != 8 {
		t.Fatalf("code %d done %d err %v %+v", code, rep.Done, err, rep.Steps)
	}
	text, err := os.ReadFile(filepath.Join(o.Store.StateDir, "copy", "Brewfile"))
	if want := "cask \"1password\"\nbrew \"helix\"\nbrew \"restic\"\n"; err != nil || string(text) != want {
		t.Errorf("Brewfile %q %v", text, err)
	}
	if len(r.MutateCalls) != 1 || !strings.HasPrefix(r.MutateCalls[0], "brew bundle install --file ") {
		t.Errorf("only brew may run: %v", r.MutateCalls)
	}

	// The last step is open again, and what cannot be taken back is said.
	o.SignedIn, o.Undo = false, true
	rep, code, err = Run(context.Background(), good, o)
	if err != nil || code != 0 || rep.Done != 7 || rep.Undone != "verify" {
		t.Fatalf("undo: code %d done %d undone %q err %v", code, rep.Done, rep.Undone, err)
	}
	for range 2 {
		rep, _, _ = Run(context.Background(), good, o)
	}
	if rep.Undone != "packages" || !slices.Contains(rep.Stays, "the packages of Homebrew") {
		t.Errorf("undo of the packages: %q stays %v", rep.Undone, rep.Stays)
	}
}

// The place of one file never counts for another one, and the place that was there is kept.
func TestAnotherFileStartsAtItsOwnBeginning(t *testing.T) {
	_, _, o := readyVM(t)
	if _, code, _ := Run(context.Background(), good, o); code != 5 {
		t.Fatal(code)
	}
	other := strings.Replace(good, "sleep = 0\n\n", "sleep = 5\n\n", 1)
	if rep, _, err := Look(context.Background(), other, o); err != nil || rep.Done != 0 {
		t.Errorf("look: %d done, %v", rep.Done, err)
	}
	rep, code, err := Run(context.Background(), other, o)
	if err != nil || code != 5 || rep.Done != 0 {
		t.Errorf("run: code %d, %d done, %v", code, rep.Done, err)
	}
	if _, err := os.Stat(restore.StatePath(o.Store) + ".before-copy"); err != nil {
		t.Error(err)
	}
}

// While another run holds the lock nothing is written, by run or by undo.
func TestRunAndUndoWaitForTheLock(t *testing.T) {
	r, _, o := readyVM(t)
	if _, code, _ := Run(context.Background(), good, o); code != 5 {
		t.Fatal(code)
	}
	lock, err := o.Store.AcquireLock("other", "other", "apply")
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	r.WriteCalls = nil
	for _, o.Undo = range []bool{false, true} {
		if rep, code, err := Run(context.Background(), good, o); err != nil || code != 3 || rep.ErrorCode == "" {
			t.Errorf("undo %v: code %d, %+v, %v", o.Undo, code, rep, err)
		}
	}
	if len(r.WriteCalls) > 0 {
		t.Errorf("written under the lock of another run: %v", r.WriteCalls)
	}
}

// A change that was cut is not gone over. The answer names the command that takes it back.
func TestUndoStopsAtACutChange(t *testing.T) {
	r, _, o := readyVM(t)
	if _, code, _ := Run(context.Background(), good, o); code != 5 {
		t.Fatal(code)
	}
	if err := o.Store.SaveJournal(&tx.Journal{SchemaVersion: 1, PlanID: "plan-cut", Verb: "apply", Host: "noa-mini", State: tx.StateApplying}); err != nil {
		t.Fatal(err)
	}
	r.WriteCalls = nil
	if _, code, _ := Run(context.Background(), good, o); code != 3 || len(r.WriteCalls) > 0 {
		t.Errorf("run went over a cut change: code %d, %v", code, r.WriteCalls)
	}
	o.Undo = true
	rep, code, err := Run(context.Background(), good, o)
	if err != nil || code != 3 || rep.Undone != "" || !strings.Contains(rep.Error, "minihost rollback plan-cut ") || len(r.WriteCalls) > 0 {
		t.Errorf("code %d, %+v, %v, %v", code, rep, r.WriteCalls, err)
	}
}
