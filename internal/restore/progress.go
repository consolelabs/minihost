package restore

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
)

// beatEvery is the time between two progress lines of a packages step. With two waits of askLimit it stays under the promised 30 seconds.
var beatEvery = 25 * time.Second

// askLimit bounds each question that a progress line asks the machine.
const askLimit = 2 * time.Second

// stallAfter is how long nothing may land or move on the disk before a line says so. A test makes it shorter.
var stallAfter = 4 * time.Minute

// moveKB is the change of the free space that counts as work. Logs and other small writes of the machine stay under it.
const moveKB = 50_000_000 / 1024

// maxLine is the longest line that is shown. The log keeps all of it.
const maxLine = 64 << 10

// brewItem matches the line that brew bundle prints for one formula, cask or app.
var brewItem = regexp.MustCompile(`^(Using|Installing|Upgrading|Reinstalling|Skipping|Tapping|Fetching) |has failed!`)

// progress keeps the full output of one command in a log and shows short lines while it runs.
type progress struct {
	mu    sync.Mutex
	log   *os.File
	out   io.Writer
	name  string
	last  string
	start time.Time
	beat  *time.Timer // nil after close

	root     atomic.Int64 // first process of the command, 0 until it has started
	landed   func() (brewDisk, bool)
	oldest   func(root int) string
	seen     brewDisk  // only for tick, as all below: counts of the last look, and the free space at movedAt
	landedAt time.Time // when the counts last changed
	movedAt  time.Time // when the counts or the free space last changed
	warned   bool
	patience time.Duration // stallAfter at the start
}

// brewDisk is what grows while brew works.
type brewDisk struct {
	cellar, casks int
	freeKB        int64
}

// atWorkArgs lists every process with its parent, state, start time and program.
var atWorkArgs = []string{"LC_ALL=C", "TZ=UTC0", "/bin/ps", "-A", "-o", "pid=", "-o", "ppid=", "-o", "stat=", "-o", "lstart=", "-o", "comm="}

func (x *run) oldestAtWork(root int) string {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(x.ctx), askLimit)
	defer cancel()
	return oldestLeaf(x.r.Run(ctx, "/usr/bin/env", atWorkArgs...).Stdout, root)
}

// oldestLeaf names the oldest process under root that has no child of its own. The ones above it only wait for it.
func oldestLeaf(ps string, root int) string {
	children := map[string][][]string{}
	var first []string
	for _, line := range strings.Split(ps, "\n") {
		if f := strings.Fields(line); len(f) >= 9 && !strings.HasPrefix(f[2], "Z") {
			children[f[1]] = append(children[f[1]], f)
			if f[0] == strconv.Itoa(root) {
				first = f
			}
		}
	}
	best, bestAt := "", time.Time{}
	var walk func(f []string)
	walk = func(f []string) {
		for _, c := range children[f[0]] {
			walk(c)
		}
		at, err := time.Parse("Jan 2 15:04:05 2006", strings.Join(f[4:8], " "))
		if len(children[f[0]]) == 0 && err == nil && (best == "" || at.Before(bestAt)) {
			best = fmt.Sprintf("%s (pid %s, state %s, started %s UTC)", printable(filepath.Base(strings.Join(f[8:], " "))), f[0], f[2], strings.Join(f[3:8], " "))
			bestAt = at
		}
	}
	if first != nil {
		walk(first)
	}
	return best
}

func newProgress(out io.Writer, dir, name string, landed func() (brewDisk, bool), oldest func(int) string) (*progress, error) {
	log, err := os.OpenFile(filepath.Join(dir, name+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	// The mode above is only for a new file.
	if err := log.Chmod(0o600); err != nil {
		_ = log.Close()
		return nil, err
	}
	p := &progress{log: log, out: out, name: name, start: time.Now(), landed: landed, oldest: oldest, patience: stallAfter}
	p.seen, _ = p.landed()
	p.landedAt, p.movedAt = p.start, p.start
	p.mu.Lock()
	defer p.mu.Unlock()
	p.beat = time.AfterFunc(beatEvery, p.tick)
	p.say("started, full output: " + log.Name())
	return p, nil
}

// beatWhile writes line at each beat until the returned func is called. No line comes after that.
func beatWhile(out io.Writer, line string) func() {
	beat, end, ended := time.NewTicker(beatEvery), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		for {
			select {
			case <-beat.C:
				fmt.Fprintln(out, line)
			case <-end:
				return
			}
		}
	}()
	return func() { beat.Stop(); close(end); <-ended }
}

func (p *progress) say(msg string) {
	fmt.Fprintf(p.out, "  %s: %s\n", p.name, msg)
}

// tick asks the machine without the lock, so a slow answer never holds up the output of the command.
func (p *progress) tick() {
	now, disk, stall, still := time.Now(), "the disk gave no answer", "", "no new item seen, and the disk gave no answer,"
	if d, ok := p.landed(); ok {
		if d.cellar != p.seen.cellar || d.casks != p.seen.casks {
			p.landedAt, p.movedAt = now, now
		}
		if diff := d.freeKB - p.seen.freeKB; diff >= moveKB || diff <= -moveKB {
			p.movedAt, p.seen.freeKB = now, d.freeKB
		}
		p.seen.cellar, p.seen.casks = d.cellar, d.casks
		still = "no new item and under 50 MB of change in the free space"
		disk = fmt.Sprintf("landed: %d in Cellar, %d in Caskroom; %d GB free", d.cellar, d.casks, d.freeKB*1024/1e9)
	}
	quiet := now.Sub(p.movedAt)
	if quiet < p.patience {
		p.warned = false
	} else if !p.warned {
		p.warned = true
		oldest := p.oldest(int(p.root.Load()))
		if oldest == "" {
			oldest = "not known, ps gave no answer"
		}
		stall = fmt.Sprintf("%s for %s; oldest process at work: %s; the cause is not known, and nothing was stopped", still, quiet.Round(time.Second), oldest)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.beat != nil {
		p.say(fmt.Sprintf("still running after %s; %s; nothing new since %s (%s); last: %s", now.Sub(p.start).Round(time.Second), disk,
			p.landedAt.Format("15:04:05"), now.Sub(p.landedAt).Round(time.Second), p.last))
		if stall != "" {
			p.say(stall)
		}
		p.beat.Reset(beatEvery)
	}
}

// progressStream is stdout or stderr of the command.
type progressStream struct {
	p    *progress
	part []byte // start of a line that has no end yet, at most maxLine
}

// Write never fails: an error here would end the command, and a full log disk is no reason for that.
func (s *progressStream) Write(b []byte) (int, error) {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	_, _ = s.p.log.Write(b)
	for rest, found := b, true; found; {
		var text []byte
		text, rest, found = bytes.Cut(rest, []byte("\n"))
		s.part = append(s.part, text[:min(len(text), maxLine-len(s.part))]...)
		if found {
			s.p.line(strings.TrimSpace(printable(string(s.part))))
			s.part = s.part[:0]
		}
	}
	return len(b), nil
}

func (p *progress) line(line string) {
	if line == "" {
		return
	}
	p.last = line
	if brewItem.MatchString(line) {
		p.say(line)
	}
}

// printable drops control bytes, so the output of a package cannot steer the terminal. Line ends and tabs stay.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, s)
}

func (p *progress) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.beat.Stop()
	p.beat = nil
	_ = p.log.Close()
}
