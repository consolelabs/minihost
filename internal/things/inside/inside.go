// Package inside reads what lives in this machine and what keeps it on: virtual
// machines, memory, GPU and UPS. It only looks, and wakes no program to do so.
// `lume ls` and `limactl list` also tidy up files, so their files are read instead.
package inside

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/things"
)

const (
	readLimit = 20 * time.Second
	cmdLimit  = 4 * time.Second // OrbStack needs 4 in a row; lume one for each folder and program, there readLimit can end it
	maxText   = 120
	maxFile   = 1 << 20 // a longer file or answer is not what we asked for
	maxAnswer = 8 << 20

	// From KINDS.md: state and power 1 minute, memory 5. It has no row for a GPU, 1 minute is our choice.
	ageNow    = time.Minute
	ageMemory = 5 * time.Minute

	unclear = "a part of the answer could not be understood"
)

// machineID names the machine all these things stand on.
const machineID = "machine:this"

// Reader fulfils things.Reader. The zero value works.
type Reader struct {
	UPS string // name for upsc of Network UPS Tools, "ups@host"; empty: not asked

	limit time.Duration // of one command, cmdLimit when 0; tests make it short
}

var _ things.Reader = Reader{}

// Name of the reader in a result.
func (Reader) Name() string { return "inside" }

// Read asks every source at the same time and returns what answered.
func (r Reader) Read(ctx context.Context, env things.Env) (things.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, readLimit)
	defer cancel()
	if r.limit == 0 {
		r.limit = cmdLimit
	}
	res := things.Result{Reader: r.Name(), At: env.Now()}
	_, err := env.File("/proc/meminfo")
	linux := err == nil
	machine := things.Thing{ID: machineID, Kind: "machine", Name: "This machine"}
	var mem memory

	reads := []func(*source){readLume, readLima, readOrb, readUTM, readNUT}
	if linux {
		reads = append(reads, readNVIDIA)
	} else {
		reads = append(reads, func(s *source) { mem = readMemory(s) }, readAppleGPU, readUSB)
	}
	found := make([]source, len(reads))
	var wg sync.WaitGroup
	for i, read := range reads {
		found[i] = source{ctx: ctx, env: env, limit: r.limit, ups: r.UPS}
		wg.Go(func() { read(&found[i]) }) // with a deferred Done a panic wakes Wait first, and the end can look good
	}
	wg.Wait()

	seen := map[string]bool{machineID: true}
	for _, s := range found {
		machine.Facts = append(machine.Facts, s.facts...)
		res.Gaps = append(res.Gaps, s.gaps...)
		for _, t := range s.things {
			id := t.ID
			for n := 2; seen[t.ID]; n++ {
				t.ID = fmt.Sprintf("%s#%d", id, n)
			}
			seen[t.ID] = true
			t.On = machineID
			res.Things = append(res.Things, t)
		}
	}
	if linux {
		res.Gaps = append(res.Gaps, things.Gap{What: "memory of this machine", Why: "it is read only on a Mac for now"})
	} else if f, ok := room(mem, res); ok {
		machine.Facts = append(machine.Facts, f)
	} else {
		for i := range machine.Facts {
			if machine.Facts[i].Name == "memory_free" && mem.isShort {
				machine.Facts[i].Look = "macOS says that memory is short, so close something that you do not need."
			}
		}
	}
	res.Things = append(res.Things, machine)
	res.Sort()
	return res, nil
}

// source runs commands, each with its own time limit, and keeps what one reader found.
type source struct {
	ctx   context.Context
	env   things.Env
	limit time.Duration
	ups   string

	things []things.Thing
	facts  []things.Fact // of the machine itself
	gaps   []things.Gap
}

type answer struct {
	out  string
	at   time.Time
	why  string // empty when it worked; never holds text of the command
	code int    // only when it ran to its end
}

func (s *source) gap(what, why, right string) {
	s.gaps = append(s.gaps, things.Gap{What: what, Why: why, Right: right})
}

func (s *source) run(name string, args ...string) answer {
	ctx, cancel := context.WithTimeout(s.ctx, s.limit)
	defer cancel()
	res := s.env.Run(ctx, name, args...)
	a := answer{out: res.Stdout, at: s.env.Now()}
	switch {
	case errors.Is(res.Err, exec.ErrNotFound), errors.Is(res.Err, fs.ErrNotExist):
		a.why = "the program is not there"
	case ctx.Err() != nil:
		a.why = "it did not answer in time"
	case res.Err != nil:
		a.why = "it could not be started"
	case res.ExitCode != 0:
		a.code, a.why = res.ExitCode, fmt.Sprintf("it ended with code %d", res.ExitCode)
	case len(a.out) > maxAnswer:
		a.why, a.out = "its answer is too long", ""
	}
	return a
}

// get runs a command that must be there and tells a gap when it fails.
func (s *source) get(what, right, name string, args ...string) (answer, bool) {
	a := s.run(name, args...)
	if a.why != "" {
		s.gap(what, a.why, right)
	}
	return a, a.why == ""
}

// find returns the path of a program that may be missing. An app started from
// the Dock has a short PATH, so it looks in the usual folders too.
func (s *source) find(what, name string) (path string, ok bool) {
	a := s.run("/bin/sh", "-c", gate.FindProgram, "sh", name, s.env.Home)
	if a.code == 1 || a.code == 127 {
		return "", true // not there, which is no gap
	}
	if a.why != "" {
		s.gap(what, a.why, "")
		return "", false
	}
	return strings.TrimSpace(a.out), true
}

// open reads a file with a time limit: a disk that is gone can block for ever,
// and then only this one read stays behind.
func (s *source) open(path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(s.ctx, s.limit)
	defer cancel()
	type result struct {
		b   []byte
		err error
	}
	done := make(chan result, 1)
	go func() { b, err := s.env.File(path); done <- result{b, err} }()
	select {
	case r := <-done:
		return r.b, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// file reads a small file and says if it is there. Trouble is a gap, and then the text is empty.
func (s *source) file(what, path string) (text string, there bool) {
	b, err := s.open(path)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return "", false
	case err != nil:
		s.gap(what, "a file could not be read", "Allow Mini Host to read the files of this program")
		return "", true
	case len(b) > maxFile:
		s.gap(what, "a file is too long", "")
		return "", true
	}
	return string(b), true
}

func fact(name string, v any, unit string, sure things.Sure, source string, at time.Time, age time.Duration) things.Fact {
	return things.Fact{Name: name, Value: things.Val(v), Unit: unit, Sure: sure, Source: source, At: at, MaxAge: age}
}

// put adds the fact to the list when it was read, and tells a gap when not.
func (s *source) put(list *[]things.Fact, ok bool, what, why string, f things.Fact) {
	if ok {
		*list = append(*list, f)
	} else {
		s.gap(what, why, "")
	}
}

// number returns the first group of the pattern.
func number(pattern, s string) (int64, bool) {
	m := regexp.MustCompile(pattern).FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	return n, err == nil
}

var mailAddress = regexp.MustCompile(`[^\s@/:]+@[^\s@/:]+\.[^\s@/:]+`)

// clean makes a name from outside safe to show: one line, not endless, no mail
// address, and no invisible signs that turn the text around or hide a part of it.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Z) {
			return ' '
		}
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
	s = strings.Join(strings.Fields(s), " ")
	s = mailAddress.ReplaceAllString(s, "(address)")
	if r := []rune(s); len(r) > maxText {
		s = string(r[:maxText]) + "..."
	}
	return s
}
