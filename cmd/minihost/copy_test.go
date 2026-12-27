package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/consolelabs/minihost/internal/tx"
)

// Only a file that `copy make` wrote is replaced. Without --out nothing is written, and an unread part gives no number alone.
func TestCopyMakeWritesOnlyItsOwnFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	mine, notes, link := filepath.Join(dir, "a.minihost"), filepath.Join(dir, "b.minihost"), filepath.Join(dir, "c.minihost")
	if os.WriteFile(notes, []byte("notes"), 0o600) != nil || os.Symlink(mine, link) != nil {
		t.Fatal("no files")
	}
	for _, row := range []struct {
		out  string
		code int
	}{{mine, 0}, {mine, 0}, {notes, 2}, {link, 2}, {filepath.Join(dir, "d.txt"), 2}, {"", 0}} {
		var stdout, stderr bytes.Buffer
		r := tx.NewFakeRunner(dir)
		if code := run([]string{"copy", "make", "--out", row.out}, &stdout, &stderr, r); code != row.code {
			t.Errorf("%q: exit %d, want %d: %s", row.out, code, row.code, stderr.String())
		} else if row.code == 0 && !bytes.Contains(stdout.Bytes(), []byte("Not read in full")) {
			t.Errorf("a Mac that gave no answer is not said: %s", stdout.String())
		}
	}
	st, err := os.Stat(mine)
	if b, _ := os.ReadFile(notes); err != nil || st.Mode().Perm() != 0o600 || string(b) != "notes" {
		t.Errorf("%v %v %q", st, err, b)
	}
}

// A flag of another verb is refused, and so is anything that is no plain file of `copy make`.
func TestCopyOfTheNewMacTakesOnePlainFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	mine, link := filepath.Join(dir, "a.minihost"), filepath.Join(dir, "c.minihost")
	text := "[copy]\nformat = 1\nfrom = \"noa-mini\"\ndate = \"2026-12-25\"\nparts = [\"tools\"]\n\n[packages]\nbrew_formulae = [\"helix\"]\n"
	if os.WriteFile(mine, []byte(text), 0o600) != nil || os.Symlink(mine, link) != nil {
		t.Fatal("no files")
	}
	for _, row := range []struct {
		args []string
		code int
	}{
		{[]string{"look", mine}, 0}, {[]string{"look", mine, "--json"}, 0}, {[]string{"compare", mine}, 1}, {[]string{"look", link}, 2}, {[]string{"look", dir}, 2},
		{[]string{"look"}, 2}, {[]string{"look", mine, mine}, 2}, {[]string{"look", mine, "--out", mine}, 2}, {[]string{"look", mine, "--apply"}, 2}, {[]string{"make", mine}, 2}, {[]string{"other", mine}, 2},
		{[]string{"run", mine, "--apply"}, 3}, {[]string{"run", mine, "--apply", "--undo"}, 3}, {[]string{"run", mine, "--apply", "--vm-target", "guest"}, 3}, {[]string{"look", mine, "--vm-target", "guest"}, 2}, {[]string{"run", mine, "--apply", "--dry-run"}, 2}, {[]string{"run", mine, "--undo"}, 0},
	} {
		var stdout, stderr bytes.Buffer
		r := tx.NewFakeRunner(dir)
		if code := run(append([]string{"copy"}, row.args...), &stdout, &stderr, r); code != row.code {
			t.Errorf("%q: exit %d, want %d: %s %s", row.args, code, row.code, stdout.String(), stderr.String())
		}
		if len(r.WriteCalls)+len(r.MutateCalls) > 0 {
			t.Errorf("%q changed something: %v %v", row.args, r.WriteCalls, r.MutateCalls)
		}
	}
}
