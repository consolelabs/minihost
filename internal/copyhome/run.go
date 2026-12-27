package copyhome

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/consolelabs/minihost/internal/restore"
	"github.com/consolelabs/minihost/internal/tx"
)

// CodeNotOpen says that --apply does not run on a real Mac.
const CodeNotOpen = "copy_not_open"

// Run makes this Mac like the one of the file, through restore. Without Apply it reads only.
func Run(ctx context.Context, src string, o Options) (*Report, int, error) {
	p, err := open(ctx, src, o)
	if err != nil {
		return nil, 2, err
	}
	if p.rep.DryRun = !o.Apply; o.Apply && p.target == "" {
		p.rep.ErrorCode, p.rep.Error = CodeNotOpen, "not opened yet: --apply works only inside a virtual Mac, and nothing was changed on this one"
		return p.rep, 3, nil
	}
	if o.Undo {
		code, err := p.undo(ctx, o)
		return p.rep, code, err
	}
	// With a held lock or a cut change restore refuses, so nothing is written before it.
	busy, _ := o.Store.CheckLockTxAndChild(ctx, o.Runner)
	mayWrite := o.Apply && busy == ""
	list := filepath.Join(o.Store.StateDir, "copy", "waits-for-files")
	if mayWrite {
		if err := prepare(o, p.st, p.id, p.cfg.Packages.BrewfileSource, p.brew); err != nil {
			return nil, 2, err
		}
		if err := p.openForNewFiles(o, list); err != nil {
			return nil, 2, err
		}
	}
	code, err := p.walk(ctx, o)
	if err != nil || !mayWrite {
		return p.rep, code, err
	}
	labels := ""
	for _, w := range p.rep.WaitsForFiles {
		labels += w.Job + "\n"
	}
	if err := o.Runner.WriteFileAtomic(list, []byte(labels), 0o600); err != nil {
		return nil, 2, err
	}
	if code == 0 && labels != "" {
		code = 5 // a person brings the files
	}
	return p.rep, code, nil
}

// openForNewFiles opens the step of the jobs again when the files of a job came after it was done.
func (p *plan) openForNewFiles(o Options, list string) error {
	was, err := os.ReadFile(list)
	if err != nil || p.st.CopyOf != p.id {
		return nil // no list yet, or the list of another file
	}
	now := p.doc.waits(o, true)
	if !slices.ContainsFunc(strings.Fields(string(was)), func(label string) bool { return !isWaiting(now, label) }) {
		return nil
	}
	for _, phase := range []string{"daemons", "verify"} {
		if err := restore.Reopen(o.Runner, o.Store, phase, o.Now); err != nil {
			return err
		}
	}
	return nil
}

// prepare writes the list for Homebrew and keeps the place of another file or of a restore under a name of its own.
func prepare(o Options, st *restore.State, id, path, brew string) error {
	if st.UpdatedAt != "" && st.CopyOf != id {
		was := restore.StatePath(o.Store)
		b, err := os.ReadFile(was)
		if err != nil {
			return err
		}
		to := was + ".before-copy"
		for n := 2; ; n++ {
			if _, err := os.Lstat(to); os.IsNotExist(err) {
				break
			}
			to = fmt.Sprintf("%s.before-copy-%d", was, n)
		}
		if err := o.Runner.WriteFileAtomic(to, b, 0o600); err != nil {
			return err
		}
	}
	if err := o.Runner.MkdirAll(filepath.Join(o.Store.StateDir, "copy"), 0o700); err != nil || brew == "" {
		return err
	}
	return o.Runner.WriteFileAtomic(path, []byte(brew), 0o600)
}

// undo opens the last finished step again. It never says that something was taken back when it was not.
func (p *plan) undo(ctx context.Context, o Options) (int, error) {
	rep, st := p.rep, p.st
	if st.CopyOf != p.id || len(st.CompletedPhases) == 0 {
		rep.Notice = "no step of this file is done on this Mac, so there is nothing to undo"
		return 0, nil
	}
	if busy, detail := o.Store.CheckLockTxAndChild(ctx, o.Runner); busy != "" && busy != tx.CodeUnfinishedTxExists {
		rep.ErrorCode, rep.Error = busy, detail
		return 3, nil
	}
	cut, err := o.Store.UnfinishedJournals()
	if err != nil {
		return 2, err
	}
	if len(cut) > 0 { // rollback wants the ID that a person has reviewed, and this command does not go around that
		rep.ErrorCode, rep.Error = tx.CodeUnfinishedTxExists, fmt.Sprintf("a change was cut, so take it back first: minihost rollback %[1]s --apply --plan-id %[1]s", cut[0].PlanID)
		return 3, nil
	}
	rep.Undone = st.CompletedPhases[len(st.CompletedPhases)-1]
	switch rep.Undone {
	case "packages":
		if p.brew != "" {
			rep.Stays = append(rep.Stays, "the packages of Homebrew")
		}
	case "daemons":
		waits := p.doc.waits(o, true)
		for _, j := range p.doc.jobs() {
			if !isWaiting(waits, str(j["label"])) {
				rep.Stays = append(rep.Stays, str(j["label"]))
			}
		}
	case "system", "users", "network", "disks", "secrets":
		rep.Notice = "a person did this step by hand, so what was set stays as it is"
	}
	rep.Done = len(st.CompletedPhases)
	if !o.Apply {
		return 0, nil
	}
	rep.Done--
	return 0, restore.Reopen(o.Runner, o.Store, rep.Undone, o.Now)
}
