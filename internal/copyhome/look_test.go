package copyhome

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/tx"
)

// newMacToFill is a new Mac: the Mac of the other tests, with a place of its own for the progress.
func newMacToFill(t *testing.T) (*tx.FakeRunner, map[string]string, Options) {
	r, out, o := newMac(t)
	o.Store = tx.NewStore(o.Home)
	out["df -P /"] = "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/disk3s1 1000 500 500 50% /\n"
	out["df -Pk /"] = "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/disk3s1 90000000 5 80000000 1% /\n"
	out["pmset -g"] = out["/usr/bin/pmset -g"]
	out["/Applications/Tailscale.app/Contents/MacOS/Tailscale status"] = "100.0.0.10 new-mini\n"
	return r, out, o
}

func TestLookSaysEightStepsAndChangesNothing(t *testing.T) {
	r, out, o := newMacToFill(t)
	out["/Applications/Tailscale.app/Contents/MacOS/Tailscale status"] = "Logged out.\n"
	r.Stats["/Applications/Tailscale.app"] = probe.PathStat{Exists: true}
	rep, code, err := Look(context.Background(), good, o)
	if err != nil || code != 0 || len(rep.Steps) != 8 {
		t.Fatalf("code %d err %v steps %d", code, err, len(rep.Steps))
	}
	stops := []string{}
	for _, s := range rep.Steps {
		if s.IsStop {
			stops = append(stops, s.Phase+" "+s.State)
		}
	}
	if want := []string{"network needs_you", "disks needs_you", "secrets needs_you"}; !slices.Equal(stops, want) || rep.Stops != 3 {
		t.Errorf("stops %v, want %v", stops, want)
	}
	if s := rep.Steps[2]; s.Text != "Sign in to Tailscale to go on" || s.Command != "open -a Tailscale" {
		t.Errorf("network: %+v", s)
	}
	if !slices.Equal(rep.ByHand, []string{"example/tap/packer"}) {
		t.Errorf("by hand: %v", rep.ByHand)
	}
	if len(r.MutateCalls)+len(r.WriteCalls)+len(r.EstateRootCalls) > 0 {
		t.Errorf("look changed something: %v %v", r.MutateCalls, r.WriteCalls)
	}
}

func TestCompareSaysFourWords(t *testing.T) {
	_, out, o := newMacToFill(t)
	text := strings.Replace(good, `"restic"`, `"restic", "stockfish"`, 1)
	text = strings.Replace(text, "sleep = 0\n\n", "sleep = 5\n\n", 1)
	text = strings.Replace(text, "[packages]", "not_read = [\"services\"]\n\n[packages]", 1)
	delete(out, "/opt/homebrew/opt/tailscale/bin/tailscale --socket /var/run/tailscaled.socket status --json")
	o.Own.Network.Tailscale.Tailnet = ""
	rep, code, err := Compare(context.Background(), text, o)
	if err != nil || code != 1 {
		t.Fatal(err)
	}
	got := map[string]Compared{}
	for _, p := range rep.Parts {
		got[p.Part] = p
	}
	if p := got["tools"]; p.State != "missing" || len(p.Missing) != 1 || p.Same != 5 {
		t.Errorf("tools: %+v", p)
	}
	if p := got["macos"]; p.State != "different" || len(p.Different) != 1 || p.Same != 3 {
		t.Errorf("macos: %+v", p)
	}
	if p := got["names"]; p.State != "not_read" || p.NotRead == "" || len(p.Missing)+len(p.Different) > 0 { // unread is no fault of this Mac
		t.Errorf("names: %+v", p)
	}
	if p := got["services"]; p.State != "not_read" || p.NotRead != "not read in full on noa-mini" || p.Same != 1 {
		t.Errorf("services: %+v", p)
	}
}

// A job without its files is on a list with the place of each file. An account of the other Mac is typed by a person.
func TestLookSaysWhatWaits(t *testing.T) {
	r, _, o := newMacToFill(t)
	text := good + "\n[[users]]\nname = \"runner\"\nuid = 502\nrole = \"tenant\"\n"
	rep, _, err := Look(context.Background(), text, o)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Waits{{"com.noa.photos", []string{"~/home/jobs/photos.sh from https://git.noa.example/noa/home, jobs/photos.sh"}}}; !reflect.DeepEqual(rep.WaitsForFiles, want) {
		t.Errorf("waits %+v", rep.WaitsForFiles)
	}
	if s := rep.Steps[6]; s.State != "waits_for_files" || !strings.Contains(s.Text, "1 of 1 wait for their files") {
		t.Errorf("jobs: %+v", s)
	}
	if s := rep.Steps[1]; s.State != "needs_you" || !strings.HasPrefix(s.Command, "sudo sysadminctl -addUser") {
		t.Errorf("users: %+v", s)
	}
	// Nothing of the other Mac's own host is asked for: its name, its root helper, its 1Password Connect.
	if s := rep.Steps[0]; s.State != "nothing_to_do" {
		t.Errorf("system: %+v", s)
	}
	r.Files[o.Home+"/home/jobs/photos.sh"] = []byte("x")
	if rep, _, _ = Look(context.Background(), text, o); len(rep.WaitsForFiles) != 0 || rep.Steps[6].State == "waits_for_files" {
		t.Errorf("the files are here: %+v", rep.WaitsForFiles)
	}
	// A file from outside that names no needs still waits for the plist.
	delete(r.Files, o.Home+"/Library/LaunchAgents/com.noa.photos.plist")
	i := strings.Index(text, "needs = ")
	if rep, _, _ = Look(context.Background(), text[:i]+text[i+strings.Index(text[i:], "\n"):], o); len(rep.WaitsForFiles) != 1 {
		t.Error("a job without its plist is not on the list")
	}
}

// Look and compare use one comparison: on the Mac of the file no step says that it would change something.
func TestLookOnTheSameMacHasNothingToChange(t *testing.T) {
	r, out, o := newMacToFill(t)
	states := func() (packages, jobs, check string) {
		rep, code, err := Look(context.Background(), good, o)
		if err != nil || code != 0 {
			t.Fatal(code, err)
		}
		return rep.Steps[5].State, rep.Steps[6].State, rep.Steps[7].State
	}
	if _, b, c := states(); b != "waits_for_files" || c != "would_change" {
		t.Errorf("a job without its script: %s, %s", b, c)
	}
	r.Files[o.Home+"/home/jobs/photos.sh"] = []byte("x")
	if a, b, c := states(); a != "nothing_to_do" || b != "nothing_to_do" || c != "nothing_to_do" {
		t.Errorf("the same Mac: %s, %s, %s", a, b, c)
	}
	dump := "/usr/bin/env HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ENV_HINTS=1 /opt/homebrew/bin/brew bundle dump --taps --brews --casks --file=- --force"
	was := out[dump]
	out[dump] = strings.Replace(was, "brew \"example/tap/packer\"\n", "", 1) // by hand, so no step sets it
	if a, _, c := states(); a != "nothing_to_do" || c != "nothing_to_do" {
		t.Errorf("only something by hand is missing: %s, %s", a, c)
	}
	out[dump] = strings.Replace(was, "brew \"helix\"\n", "", 1)
	if a, b, c := states(); a != "would_change" || b != "nothing_to_do" || c != "would_change" {
		t.Errorf("one tool is missing: %s, %s, %s", a, b, c)
	}
	out[dump] = was
	j := strings.Replace(good, "~/home/jobs/photos.sh from https://git.noa.example/noa/home, jobs/photos.sh", "/opt/homebrew/bin/photos from Homebrew", 1)
	j = strings.ReplaceAll(j, "com.noa.photos", "com.noa.album")
	r.Files[o.Home+"/Library/LaunchAgents/com.noa.album.plist"] = []byte("x")
	if rep, _, err := Look(context.Background(), j, o); err != nil || rep.Steps[6].State != "would_change" || rep.Steps[7].State != "would_change" {
		t.Errorf("a job that comes after its package is not set up yet: %+v, %v", rep.Steps[6:], err)
	}
	delete(r.Files, o.Home+"/Library/LaunchAgents/com.noa.album.plist")
	delete(out, dump) // what was not read is never the same
	if a, _, c := states(); a != "not_read" || c != "not_read" {
		t.Errorf("Homebrew was not read: %s, %s", a, c)
	}
	// Nor is a part that the first Mac could not read.
	out[dump] = was
	gap := strings.Replace(good, "[packages]", "not_read = [\"tools\"]\n\n[packages]", 1)
	rep, _, err := Look(context.Background(), gap, o)
	if err != nil || rep.Steps[5].State != "not_read" || rep.Steps[5].Detail != "not read in full on noa-mini" || rep.Steps[7].State != "not_read" || rep.Steps[6].State != "nothing_to_do" {
		t.Errorf("a gap in the file: %+v, %v", rep.Steps[5:], err)
	}
}

func TestByHandIsCountedAndShort(t *testing.T) {
	line := func(names ...string) string {
		var b strings.Builder
		(&Report{ByHand: names}).Print(&b)
		return b.String()
	}
	if got := line("a", "b"); got != "2 by hand: a, b\n" {
		t.Errorf("%q", got)
	}
	if got := line("a", "b", "c", "d", "e", "f", "g"); got != "7 by hand: a, b, c, d, e and 2 more, all with --json\n" {
		t.Errorf("%q", got)
	}
}
