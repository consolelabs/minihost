package probe

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	jobReadLimit   = 8 * time.Second // for all jobs together: the whole status has 25 seconds on a busy Mac
	jobReadWorkers = 4
)

// JobFacts is all that is kept of what launchd says about a job. Exit is nil when no run has ended yet,
// and a negative number for a run that a signal ended, as `launchctl list` writes it.
type JobFacts struct {
	Runs, PID int
	Exit      *int
	KeepAlive bool // launchd keeps it running
	Timed     bool // a time starts it
}

func (f JobFacts) running() bool { return f.PID > 0 }

// neverRan is false for a job that launchd could not start: that is a failure and no waiting job.
func (f JobFacts) neverRan() bool {
	return f.Runs == 0 && !f.running() && (f.Exit == nil || *f.Exit == 0)
}

// startMode is for a job whose plist nobody could read, such as one inside an app. Only for a job that waits for its first run it matters.
func (l jobRead) startMode(m PlistMeta) string {
	mode := m.StartMode()
	switch f := l.facts; {
	case mode != "" || !l.ok || !f.neverRan():
		return mode
	case f.KeepAlive:
		return "always_on"
	case f.Timed:
		return "scheduled"
	}
	return "on_demand"
}

// status is the part a row shows. The 0 of a job that never ran is no result.
func (f JobFacts) status() miniJobStatus {
	if f.Exit == nil || f.neverRan() {
		return miniJobStatus{Running: f.running(), LastExitText: "never exited"}
	}
	return miniJobStatus{Running: f.running(), LastExitCode: f.Exit, LastExitText: strconv.Itoa(*f.Exit)}
}

// JobReader is an optional read-only extension implemented by OSRunner.
type JobReader interface {
	ReadJob(ctx context.Context, target string) (JobFacts, error)
}

// OwnReader is an optional read-only extension implemented by OSRunner: what this process sees itself, so no program starts for it.
type OwnReader interface {
	// StartOf is when a process began, and 0 when it is not there. `launchctl list` names no root job, and a number is given again to
	// another program, so only both together say that a job still has its process.
	StartOf(pid int) int64
	// OwnAddresses is the interface of each address of this Mac.
	OwnAddresses() map[string]string
}

func (r *OSRunner) StartOf(pid int) int64 {
	if pid <= 0 {
		return 0
	}
	return startOf(pid)
}

func (r *OSRunner) OwnAddresses() map[string]string {
	out := map[string]string{}
	list, _ := net.Interfaces()
	for _, i := range list {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			ip, _, _ := strings.Cut(a.String(), "/")
			out[ip] = i.Name
		}
	}
	return out
}

var (
	errNoJobAnswer = errors.New("launchd gave no run counter for a job")
	// ErrJobNotLoaded reports that launchd returned exit code 113 for the target job.
	ErrJobNotLoaded = errors.New("launchd does not have the job")
	errJobNotLoaded = ErrJobNotLoaded
)

const launchdNoSuchJob = 113 // the exit code of launchctl for a job that is not loaded

// ReadJob asks launchd about one job. The answer holds the environment of the job, secrets included, so it is
// read line by line, only numbers are taken out, and neither the text nor the error output goes anywhere.
func (r *OSRunner) ReadJob(ctx context.Context, target string) (JobFacts, error) {
	cmd := exec.CommandContext(ctx, "/bin/launchctl", "print", target)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return JobFacts{}, errNoJobAnswer
	}
	if err := cmd.Start(); err != nil {
		return JobFacts{}, errNoJobAnswer
	}
	facts, ok := parseJobFacts(out)
	err = cmd.Wait()
	if ee := (*exec.ExitError)(nil); errors.As(err, &ee) && ee.ExitCode() == launchdNoSuchJob {
		return JobFacts{}, ErrJobNotLoaded
	}
	if err != nil || !ok {
		return JobFacts{}, errNoJobAnswer
	}
	return facts, nil
}

// Every pattern takes at most a number, so no text of a job can get through.
var (
	jobRunsRe   = regexp.MustCompile(`^\truns = (\d{1,9})$`)
	jobPIDRe    = regexp.MustCompile(`^\tpid = (\d{1,9})$`)
	jobExitRe   = regexp.MustCompile(`^\tlast exit code = (-?\d{1,9})(?::|$)`)
	jobSignalRe = regexp.MustCompile(`^\tlast terminating signal = [^:]*: (\d{1,3})$`)
	// A job that the system killed has a reason in place of a code. `launchctl list` calls it -9.
	jobReasonRe = regexp.MustCompile(`^\tlast exit reason = `)
)

// parseJobFacts reads the fields of the job itself. A block, such as an environment, is skipped whole.
func parseJobFacts(rd io.Reader) (JobFacts, bool) {
	var f JobFacts
	br := bufio.NewReaderSize(rd, 4<<10) // a longer line is no number
	number := func(re *regexp.Regexp, line []byte) *int {
		if m := re.FindSubmatch(line); m != nil {
			n, _ := strconv.Atoi(string(m[1]))
			return &n
		}
		return nil
	}
	seen, inBlock, longLine := false, false, false
	for {
		line, more, err := br.ReadLine()
		if err != nil {
			return f, seen && err == io.EOF
		}
		wasLong := longLine
		longLine = more
		if wasLong || more {
			continue
		}
		f.Timed = f.Timed || bytes.HasPrefix(line, []byte("\trun interval = ")) || bytes.HasSuffix(line, []byte("stream = com.apple.launchd.calendarinterval"))
		if inBlock {
			inBlock = string(line) != "\t}"
			continue
		}
		if len(line) < 2 || line[0] != '\t' || line[1] == '\t' {
			continue
		}
		if bytes.HasSuffix(line, []byte("= {")) {
			inBlock = true
		} else if bytes.HasPrefix(line, []byte("\tproperties = ")) {
			f.KeepAlive = bytes.Contains(line, []byte("keepalive"))
		} else if n := number(jobRunsRe, line); n != nil && !seen {
			f.Runs, seen = *n, true
		} else if n := number(jobPIDRe, line); n != nil {
			f.PID = *n
		} else if n := number(jobSignalRe, line); n != nil {
			*n = -*n
			f.Exit = n
		} else if n := number(jobExitRe, line); n != nil && f.Exit == nil {
			f.Exit = n
		} else if f.Exit == nil && jobReasonRe.Match(line) {
			killed := -int(syscall.SIGKILL)
			f.Exit = &killed
		}
	}
}

// jobRead is the answer for one job and the moment it came.
type jobRead struct {
	facts     JobFacts
	at        time.Time
	ok        bool
	notLoaded bool
}

// readJobs asks launchd about every job, by row ID, a few at a time. A job without an answer in time has ok false.
func readJobs(ctx context.Context, jr JobReader, targets map[string]string, clock func() time.Time) map[string]jobRead {
	ctx, cancel := context.WithTimeout(ctx, jobReadLimit)
	defer cancel()
	out, todo := map[string]jobRead{}, make(chan string, len(targets))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range jobReadWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range todo {
				var got jobRead
				if ctx.Err() == nil {
					f, err := jr.ReadJob(ctx, targets[id])
					got = jobRead{f, clock(), err == nil, errors.Is(err, ErrJobNotLoaded)}
				}
				mu.Lock()
				out[id] = got
				mu.Unlock()
			}
		}()
	}
	for id := range targets {
		todo <- id
	}
	close(todo)
	wg.Wait()
	return out
}
