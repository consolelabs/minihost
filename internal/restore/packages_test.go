package restore

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const guest = "lume-clean"

func dfFree(gb int64) string {
	return fmt.Sprintf("Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/disk3s1 999999999 500 %d 50%% /\n", gb*1e9/1024+1)
}

func brewCalls(h *fakeHost) int {
	return strings.Count(strings.Join(h.f.MutateCalls, "\n"), "brew bundle install")
}

func TestVMTargetStopsBeforePackagesWithoutSpace(t *testing.T) {
	h, cfg := newHost(t)
	h.out["df -Pk /"] = dfFree(9)
	for _, dry := range []bool{true, false} {
		res, code := h.run(t, cfg, dry, "packages", guest)
		if want := map[bool]int{true: 1, false: 5}[dry]; code != want || len(res.Gates) != 1 || res.Gates[0].ID != "HG-16" {
			t.Fatalf("dry=%v code=%d gates=%+v", dry, code, res.Gates)
		}
		if g := res.Gates[0]; g.Reason != "/ has 9 GB free; the small list needs about 10 GB" || !strings.Contains(g.Command, "10 GB free") {
			t.Fatalf("the gate has to name the space: %+v", g)
		}
	}
	if brewCalls(h) != 0 {
		t.Fatalf("brew ran without space: %v", h.f.MutateCalls)
	}

	h.out["df -Pk /"] = "no table\n"
	if res, code := h.run(t, cfg, false, "packages", guest); code != 4 || status(res, "pkg-free-space") != StatusFail {
		t.Fatalf("a df that says nothing is a failure, not a gate: code=%d %+v", code, res.Checks)
	}

	// The packages of a run that was cut off take space. The next run does not stop for that.
	h.out["df -Pk /"] = dfFree(11)
	h.exit["brew bundle install --file "+filepath.Join(h.repo, "tools/home/Brewfile.vm")] = 1
	h.run(t, cfg, false, "packages", guest)
	h.out["df -Pk /"] = dfFree(2)
	h.run(t, cfg, false, "packages", guest)
	if brewCalls(h) != 2 {
		t.Fatalf("want brew in both runs, got %v", h.f.MutateCalls)
	}
}

func TestRealHostHasNoSpaceGate(t *testing.T) {
	h, cfg := newHost(t)
	h.out["df -Pk /"] = dfFree(1)
	if res, code := h.run(t, cfg, false, "packages", ""); status(res, "pkg-free-space") != "" || brewCalls(h) != 1 {
		t.Fatalf("code=%d checks=%+v", code, res.Checks)
	}
}

type lines struct {
	sync.Mutex
	got []string
	at  []time.Time
}

func (l *lines) Write(b []byte) (int, error) {
	l.Lock()
	defer l.Unlock()
	l.got, l.at = append(l.got, string(b)), append(l.at, time.Now())
	return len(b), nil
}

func TestPackagesShowsEachItemAndKeepsTheLog(t *testing.T) {
	h, cfg := newHost(t)
	realBrew(t, h)
	script := "#!/bin/sh\necho Using fish\nprintf 'Installing '; sleep 0.1; echo mosh; sleep 0.1\necho '==> a long build line' >&2\nsleep 0.5\necho 'Installing zoom has failed!'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(h.root, "bin", "brew"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := beatEvery
	beatEvery = 200 * time.Millisecond
	defer func() { beatEvery = old }()
	var out lines
	res, code, _ := Run(context.Background(), cfg, Options{Runner: procRunner{h.f, h.root}, Store: h.store(), RepoRoot: h.repo, Home: "/Users/noa", Phase: "packages", Progress: &out})
	if code != 4 {
		t.Fatalf("code=%d %+v", code, res)
	}
	all := strings.Join(out.got, "")
	for _, want := range []string{"pkg-brew-bundle: Using fish\n", "pkg-brew-bundle: Installing mosh\n", "still running after ", "last: ==> a long build line", "Installing zoom has failed!"} {
		if !strings.Contains(all, want) {
			t.Fatalf("no %q in:\n%s", want, all)
		}
	}
	for i := 1; i < len(out.at); i++ {
		if gap := out.at[i].Sub(out.at[i-1]); gap > 2*beatEvery {
			t.Fatalf("silent for %v before %q", gap, out.got[i])
		}
	}
	log, err := os.ReadFile(filepath.Join(h.store().StateDir, "pkg-brew-bundle.log"))
	if err != nil || !strings.HasPrefix(string(log), "Using fish\nInstalling ") || strings.Count(string(log), "\n") != 4 || !strings.HasSuffix(string(log), "\nInstalling zoom has failed!\n") {
		t.Fatalf("log=%q err=%v", log, err)
	}
	if beatEvery = old; beatEvery > 30*time.Second {
		t.Fatalf("a packages step may be silent for %v", beatEvery)
	}
}

func TestPackagesOutputIsSafeToShow(t *testing.T) {
	h, cfg := newHost(t)
	realBrew(t, h)
	script := "#!/bin/sh\nprintf 'Installing \\033[2Jfish\\007\\n'\nhead -c 200000 /dev/zero | tr '\\0' a\nprintf '\\nUsing mosh\\n'\nprintf 'bad \\033]0;title\\007 end\\nsecond' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(h.root, "bin", "brew"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(h.store().StateDir, "pkg-brew-bundle.log")
	_ = os.MkdirAll(filepath.Dir(log), 0o700)
	if err := os.WriteFile(log, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out lines
	res, _, _ := Run(context.Background(), cfg, Options{Runner: procRunner{h.f, h.root}, Store: h.store(), RepoRoot: h.repo, Home: "/Users/noa", Phase: "packages", Progress: &out})
	shown := strings.Join(out.got, "")
	if strings.ContainsAny(shown+res.Error, "\033\007") || !strings.Contains(shown, "Installing [2Jfish\n") || !strings.Contains(shown, "Using mosh\n") {
		t.Fatalf("shown=%q", shown)
	}
	if !strings.Contains(res.Error, "bad ]0;title end\nsecond") {
		t.Fatalf("error=%q", res.Error)
	}
	st, err := os.Stat(log)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("an old log keeps its rights: %v %v", st.Mode(), err)
	}
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), "\033[2J") || len(b) < 200000 {
		t.Fatal("the log has to keep the full output")
	}
}

func TestLongLineIsCapped(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p := &progress{log: f}
	s := &progressStream{p: p}
	chunk := []byte(strings.Repeat("a", 32<<10))
	for range 1024 { // 32 MB with no line end
		_, _ = s.Write(chunk)
	}
	if len(s.part) != maxLine || maxLine != 64<<10 {
		t.Fatalf("a line of 32 MB keeps %d bytes", len(s.part))
	}
	_, _ = s.Write([]byte("\nnext\n"))
	if p.last != "next" {
		t.Fatalf("last=%.80q", p.last)
	}
}

func TestLogIsNeverALink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "x.log")); err != nil {
		t.Fatal(err)
	}
	if p, err := newProgress(&lines{}, dir, "x", nil, nil); err == nil {
		p.close()
		t.Fatal("the log follows a link")
	}
	if st, _ := os.Stat(target); st.Mode().Perm() != 0o755 || st.Size() != 5 {
		t.Fatalf("the target changed: %v", st.Mode())
	}
}

// A guest has no room for the full list. The result has to say which list it was, and a real Mac keeps the full one.
func TestVMTargetInstallsTheSmallList(t *testing.T) {
	for vm, want := range map[string]string{guest: "tools/home/Brewfile.vm", "": "tools/home/Brewfile"} {
		h, cfg := newHost(t)
		h.out["df -Pk /"] = dfFree(46)
		list := filepath.Join(h.repo, want)
		for _, dry := range []bool{true, false} {
			res, code := h.run(t, cfg, dry, "packages", vm)
			if code != 0 || strings.Contains(res.Notice, "the small list for a guest, not the full Brewfile: "+list) != (vm != "") {
				t.Fatalf("vm=%q dry=%v code=%d notice=%q checks=%+v", vm, dry, code, res.Notice, res.Checks)
			}
		}
		if got := h.f.MutateCalls[0]; got != "brew bundle install --file "+list {
			t.Fatalf("vm=%q ran %q", vm, got)
		}
		if res, _ := h.run(t, cfg, true, "disks", vm); strings.Contains(res.Notice, "small list") {
			t.Fatalf("a run without packages speaks of the list: %q", res.Notice)
		}
	}
}

func TestMissingPackageIsNamed(t *testing.T) {
	const missing = "Some Brewfile dependencies are not met.\n→ Cask consolelabs/tap/handout needs to be installed.\n→ Tap a/b needs to be tapped.\n→ App Xcode needs to be installed or updated.\n→ Service tailscale needs to be started.\nRun `brew bundle install` to install missing dependencies.\n"
	const named = "not installed: Cask consolelabs/tap/handout, Tap a/b, App Xcode; "
	for name, tc := range map[string]struct {
		bundle, check int
		stderr        string
		code          int
		detail        string
	}{
		"all there":                       {0, 0, "", 0, ""},
		"passed over in silence":          {0, 1, missing, 4, named},
		"brew failed too":                 {1, 1, missing, 4, named},
		"brew failed and nothing missing": {1, 0, "", 4, "brew bundle install"},
		"only a service is not started":   {0, 1, "→ Service tailscale needs to be started.\n", 0, ""},
		"a failed check with no item":     {0, 1, "Some Brewfile dependencies are not met.\n", 4, "it is not known what is missing: Some Brewfile"},
		"an update of the tools is due":   {0, 1, "Error: your Command Line Tools needs to be updated\n", 4, "Error: your Command Line Tools needs to be updated"},
		"a formula is not linked":         {0, 1, "→ Formula node needs to be linked.\n→ Service tailscale needs to be started.\n", 4, "not installed: Formula node (has to be linked); "},
		"no answer is not a good answer":  {0, 1, "Error: no Brewfile\n", 4, "it is not known what is missing: Error: no Brewfile"},
	} {
		t.Run(name, func(t *testing.T) {
			h, cfg := newHost(t)
			list := filepath.Join(h.repo, "tools/home/Brewfile")
			h.exit["brew bundle install --file "+list] = tc.bundle
			h.answer("/opt/homebrew/bin/brew bundle check --verbose --no-upgrade --file "+list, func() (string, string, int) { return "", tc.stderr, tc.check })
			res, code := h.run(t, cfg, false, "packages", "")
			if code != tc.code || !strings.Contains(res.Error, tc.detail) || strings.Contains(strings.ReplaceAll(res.Error, h.root, ""), "tailscale") {
				t.Fatalf("code=%d error=%q", code, res.Error)
			}
		})
	}
}

func shortBeat(beat, stall time.Duration) func() {
	oldBeat, oldStall := beatEvery, stallAfter
	beatEvery, stallAfter = beat, stall
	return func() { beatEvery, stallAfter = oldBeat, oldStall }
}

// Homebrew can take minutes to answer, and the user is promised a line every 30 seconds.
func TestCheckAfterBrewIsNotSilent(t *testing.T) {
	h, cfg := newHost(t)
	defer shortBeat(10*time.Millisecond, time.Hour)()
	var out lines
	said := func() int {
		out.Lock()
		defer out.Unlock()
		return strings.Count(strings.Join(out.got, ""), "still asking Homebrew")
	}
	h.answer("/opt/homebrew/bin/brew bundle check", func() (string, string, int) {
		waitFor(t, "two lines", func() bool { return said() > 1 })
		return "", "", 0
	})
	if _, code, err := Run(context.Background(), cfg, Options{Runner: h.f, Store: h.store(), RepoRoot: h.repo, Home: h.root, Phase: "packages", Progress: &out}); code != 0 || err != nil {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

// With a small beat, each look is one step of the script. The last look stays.
func watch(t *testing.T, looks []brewDisk, enough func(string) bool) string {
	t.Helper()
	defer shortBeat(20*time.Millisecond, 100*time.Millisecond)()
	var out lines
	n := 0
	p, err := newProgress(&out, t.TempDir(), "pkg", func() (brewDisk, bool) {
		d := looks[min(n, len(looks)-1)]
		n++
		return d, d != brewDisk{}
	}, func(root int) string { return fmt.Sprintf("tar under %d", root) })
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	p.root.Store(700)
	all := func() string { out.Lock(); defer out.Unlock(); return strings.Join(out.got, "") }
	waitFor(t, "the lines", func() bool { return enough(all()) })
	return all()
}

func TestProgressSaysWhatLandedAndWhenItStalls(t *testing.T) {
	const gb = 1_000_000_000/1024 + 1
	stalled := func(s string) bool { return strings.Contains(s, "no new item") }
	got := watch(t, []brewDisk{{100, 2, 50 * gb}, {151, 3, 11 * gb}}, func(s string) bool { return stalled(s) && strings.Count(s, "still running") > 8 })
	for _, want := range []string{"landed: 151 in Cellar, 3 in Caskroom; 11 GB free; nothing new since ", "oldest process at work: tar under 700; the cause is not known, and nothing was stopped"} {
		if !strings.Contains(got, want) {
			t.Fatalf("no %q in:\n%s", want, got)
		}
	}
	if strings.Count(got, "no new item") != 1 {
		t.Fatalf("one stall is said once:\n%s", got)
	}
	// Nothing lands, but a large download fills the disk.
	var grows []brewDisk
	for i := range int64(400) {
		grows = append(grows, brewDisk{100, 2, 50*gb - i*moveKB})
	}
	if got := watch(t, grows, func(s string) bool { return strings.Count(s, "still running") >= 20 }); stalled(got) {
		t.Fatalf("a growing disk is no stall:\n%s", got)
	}
	// Small writes of the machine are not work, and a disk with no answer is no sign of work.
	small := []brewDisk{{1, 1, 50 * gb}, {1, 1, 50*gb - moveKB/4}, {1, 1, 50*gb - moveKB/2}}
	watch(t, small, stalled)
	if got := watch(t, []brewDisk{{1, 1, 50 * gb}, {}}, stalled); !strings.Contains(got, "the disk gave no answer; nothing new since ") || !strings.Contains(got, "no new item seen, and the disk gave no answer, for ") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestOldestProcessAtWork(t *testing.T) {
	ps := `    1     0 Ss   Wed Dec 23 04:00:00 2026 /sbin/launchd
  600     1 S    Wed Dec 23 04:00:01 2026 /usr/bin/tar
  700   500 S    Wed Dec 23 21:44:59 2026 /opt/homebrew/Library/ruby
  701   700 S    Wed Dec 23 21:45:01 2026 /opt/homebrew/Library/ruby
  702   701 Z    Wed Dec 23 21:45:02 2026 (curl)
  800   701 U    Wed Dec 23 21:50:09 2026 /usr/bin/tar
  801   701 S    Wed Dec 23 21:50:03 2026 /Library/App Support/unpack
`
	if got := oldestLeaf(ps, 700); got != "unpack (pid 801, state S, started Wed Dec 23 21:50:03 2026 UTC)" {
		t.Fatalf("got %q", got)
	}
	if got := oldestLeaf(ps, 600); !strings.HasPrefix(got, "tar (pid 600") {
		t.Fatalf("a command with no child is itself at work: %q", got)
	}
	if got := oldestLeaf(ps, 0) + oldestLeaf("", 700); got != "" {
		t.Fatalf("got %q", got)
	}
}

// The real ps and a real tree of processes: brew is a shell that waits for a sleep. A Mac can be slow to start it.
func TestStallNamesARealProcess(t *testing.T) {
	h, cfg := newHost(t)
	realBrew(t, h)
	pid := filepath.Join(h.root, "child")
	slow := "#!/bin/sh\ni=0; while [ $i -lt 400000 ]; do i=$((i+1)); done\nsleep 60 &\necho $! > " + pid + "\nwait\n"
	if err := os.WriteFile(filepath.Join(h.root, "bin", "brew"), []byte(slow), 0o755); err != nil {
		t.Fatal(err)
	}
	// The free space moves until the child runs, so the limit starts only then.
	free, seen := int64(900), false
	h.answer("df ", func() (string, string, int) {
		if n, _ := os.ReadFile(pid); !seen && len(n) > 0 {
			name, _ := exec.Command("/bin/ps", "-o", "comm=", "-p", strings.TrimSpace(string(n))).Output()
			seen = filepath.Base(strings.TrimSpace(string(name))) == "sleep"
		}
		if !seen {
			free--
		}
		return dfFree(free), "", 0
	})
	defer shortBeat(50*time.Millisecond, 200*time.Millisecond)()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out lines
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_, _, _ = Run(ctx, cfg, Options{Runner: procRunner{h.f, h.root}, Store: h.store(), RepoRoot: h.repo, Home: h.root, Phase: "packages", Progress: &out})
	}()
	all := func() string { out.Lock(); defer out.Unlock(); return strings.Join(out.got, "") }
	waitFor(t, "the name of the process", func() bool { return strings.Contains(all(), "oldest process at work: ") })
	if !strings.Contains(all(), "oldest process at work: sleep (pid ") {
		t.Errorf("got:\n%s", all())
	}
	cancel()
	<-ended
}

// A line can come between Ctrl-C and the end of brew. It must not say that the disk or ps gave no answer.
func TestProgressStillAnswersAfterCtrlC(t *testing.T) {
	h, cfg := newHost(t)
	h.out["df -Pk /"] = dfFree(11)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	x := &run{ctx: ctx, cfg: cfg, r: liveRunner{h.f}}
	d, ok := x.landed()
	if ps := x.oldestAtWork(os.Getppid()); !ok || d.freeKB == 0 || ps == "" {
		t.Fatalf("landed=%+v ok=%v ps=%q", d, ok, ps)
	}
}
