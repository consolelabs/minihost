package copies

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
)

// Homebrew is asked again only when something that it reads was written, when the answer is a day old, or when the last one was bad.
func TestHomebrewIsAskedOnlyAfterAChange(t *testing.T) {
	dir := t.TempDir()
	prefix, cache, kept := filepath.Join(dir, "brew"), filepath.Join(dir, "cache"), filepath.Join(dir, "brew.json")
	put := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(time.Now().String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(prefix + "/Cellar/jq/1.7/bin/jq")
	put(prefix + "/Library/Taps/noa/homebrew-tap/.git/HEAD")
	put(cache + "/api/formula.json")
	const good = `{"formulae":[{"name":"jq","installed_versions":["1.7"],"current_version":"1.8"}],"casks":[]}`
	now, asked, answer := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC), 0, probe.CmdResult{Stdout: good}
	told := now // when Homebrew was asked last
	env := things.Env{Home: "/Users/noa", Now: func() time.Time { return now }, File: os.ReadFile, Run: func(_ context.Context, name string, _ ...string) probe.CmdResult {
		if strings.HasSuffix(name, "/brew") {
			asked++
			return answer
		}
		return probe.CmdResult{ExitCode: 1}
	}}
	r := Reader{Prefix: prefix, Cache: cache, Kept: kept}
	for _, c := range []struct {
		name   string
		change func()
		asks   bool
	}{
		{"the first time", func() {}, true},
		{"nothing changed", func() {}, false},
		{"another version of a program", func() { put(prefix + "/Cellar/jq/1.8/bin/jq") }, true},
		{"a new program", func() { put(prefix + "/Cellar/yq/4/bin/yq") }, true},
		{"a new app", func() { put(prefix + "/Caskroom/orca/1/app") }, true},
		{"a pinned program", func() { put(prefix + "/var/homebrew/pinned/jq") }, true},
		{"a tap was updated", func() { put(prefix + "/Library/Taps/noa/homebrew-tap/.git/FETCH_HEAD") }, true},
		{"new lists", func() { put(cache + "/api/internal/formula.json") }, true},
		{"still the same", func() { now = now.Add(23 * time.Hour) }, false},
		{"a day later", func() { now = now.Add(time.Hour) }, true},
		{"the clock went back", func() { now = now.Add(-time.Hour) }, true},
		{"a broken file", func() { _ = os.WriteFile(kept, []byte("{"), 0o600) }, true},
		{"a kept answer that nobody can read", func() {
			saveBrew(kept, keptBrew{brewKey(prefix, cache), now, `{"formulae":[`})
		}, true},
		{"which was replaced", func() {}, false},
		{"an answer over the limit", func() {
			_ = os.Remove(kept)
			answer.Stdout = good + strings.Repeat(" ", maxBrewFile)
		}, true},
		{"which was not kept", func() { answer.Stdout = good }, true},
	} {
		c.change()
		asked = 0
		res, err := r.Read(context.Background(), env)
		if err != nil {
			t.Fatal(err)
		}
		for _, th := range res.Things {
			if at := th.Facts[0].At; th.ID == "update:brew:jq" && !at.Equal(told) && !c.asks {
				t.Errorf("%s: the answer is from %s and says %s", c.name, told, at)
			}
		}
		if asked == 1 {
			told = now
		}
		there := slices.ContainsFunc(res.Things, func(th things.Thing) bool { return th.ID == "update:brew:jq" })
		if (asked == 1) != c.asks || !there {
			t.Errorf("%s: asked %d times, jq is there: %v", c.name, asked, there)
		}
	}
	if fi, _ := os.Stat(kept); fi.Mode().Perm() != 0o600 {
		t.Errorf("the file has the mode %v", fi.Mode())
	}
	// A failure is no answer to keep, and a Mac without Homebrew keeps nothing.
	put(prefix + "/Cellar/new/1/x")
	answer.ExitCode = 1
	if _, err := r.Read(context.Background(), env); err != nil {
		t.Fatal(err)
	}
	if out, _ := loadBrew(kept, brewKey(prefix, cache), now); out != "" || brewKey(dir, cache) != "" {
		t.Error("a failed answer was kept, or a Mac without Homebrew has a key")
	}
}
