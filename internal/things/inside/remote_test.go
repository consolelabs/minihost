package inside

import (
	"context"
	"slices"
	"testing"
	"time"
)

// The laptop may tell the names of its virtual machines, and not which programs for them are on it.
func TestNoReasonNamesAProgram(t *testing.T) {
	broken := map[string]func(fake){
		"lume, no list":      func(f fake) { f.cmds[lume] = "fail" },
		"lume, bad settings": func(f fake) { f.files[f.env().Home+"/.lume/ci-golden/config.json"] = "{" },
		"lume, disk is away": func(f fake) { delete(f.files, "/Volumes/T 7/lume") },
		"lima, no list":      func(f fake) { f.cmds[lima] = "refused" },
		"lima, slow":         func(f fake) { f.cmds[lima] = "hang" },
		"orbstack, stopped":  func(f fake) { f.cmds[orbStatus] = "Stopped\n" },
		"orbstack, no list":  func(f fake) { f.cmds[orbList] = "fail" },
		"UTM, closed":        func(f fake) { f.cmds[ps] = "/sbin/launchd\n" },
		"UTM, no right":      func(f fake) { f.cmds[utm] = "fail" },
	}
	if names, why := VMs(t.Context(), mac(t).env()); why != "" || !slices.Contains(names, "ci-golden") {
		t.Fatalf("all can be asked: %q, %q", names, why)
	}
	for name, change := range broken {
		f := mac(t)
		change(f)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		names, why := VMs(ctx, f.env())
		cancel()
		if why != "A program for virtual machines could not be asked" || len(names) == 0 {
			t.Errorf("%s: %q, and the others gave %q", name, why, names)
		}
	}
	// A new program for virtual machines needs its own rows above.
	if len(vmReaders) != 4 {
		t.Errorf("%d programs are asked, and the rows above know 4", len(vmReaders))
	}
}
