package tx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
)

// psArgs lists pid, group, state and start time of every process. The zone is fixed because restore sets the timezone itself.
// BSD ps reads "pgid=,stat=" as one header, so each column has its own -o.
var psArgs = []string{"LC_ALL=C", "TZ=UTC0", "/bin/ps", "-A", "-o", "pid=", "-o", "pgid=", "-o", "stat=", "-o", "lstart="}

// psLimit bounds one ps. A test makes it shorter.
var psLimit = 5 * time.Second

// holdScript waits for one line on fd 3, then becomes the program with the same pid, group and start time.
// When minihost dies before it writes that line, the read ends and the program never starts.
const holdScript = `read -r _ <&3 || exit 125; exec "$@" 3<&-`

type childStartKey struct{}

type outputKey struct{}

// TeeOutput makes RunWithProcessGroup also write the output to these two while the command runs, each from its own goroutine.
func TeeOutput(ctx context.Context, stdout, stderr io.Writer) context.Context {
	return context.WithValue(ctx, outputKey{}, [2]io.Writer{stdout, stderr})
}

// OnChildStart makes RunWithProcessGroup call fn with the process group and start time of the child before the program
// starts. An error from fn means that the program does not start.
func OnChildStart(ctx context.Context, fn func(pgid int, start string) error) context.Context {
	return context.WithValue(ctx, childStartKey{}, fn)
}

// startCmd starts cmd. With an OnChildStart hook the program waits until the hook has returned.
func startCmd(ctx context.Context, cmd *exec.Cmd) error {
	fn, _ := ctx.Value(childStartKey{}).(func(int, string) error)
	if fn == nil || cmd.Err != nil {
		return cmd.Start()
	}
	hold, release, err := os.Pipe()
	if err != nil {
		return err
	}
	defer release.Close()
	cmd.Args = append([]string{"/bin/sh", "-c", holdScript, "sh", cmd.Path}, cmd.Args[1:]...)
	cmd.Path, cmd.ExtraFiles = "/bin/sh", []*os.File{hold}
	err = cmd.Start()
	_ = hold.Close()
	if err != nil {
		return err
	}
	pgid := cmd.Process.Pid
	psCtx, cancel := context.WithTimeout(ctx, psLimit)
	defer cancel()
	out, err := exec.CommandContext(psCtx, "/usr/bin/env", psArgs...).Output()
	if psCtx.Err() != nil {
		err = fmt.Errorf("ps: %w", psCtx.Err())
	}
	start, _ := groupMembers(string(out), pgid)
	if err == nil && start == "" {
		err = errors.New("ps does not list it")
	}
	if err == nil {
		err = fn(pgid, start)
	}
	if err != nil {
		_ = release.Close()
		_ = cmd.Wait()
		return fmt.Errorf("could not record process group %d, so nothing was started: %w", pgid, err)
	}
	_, _ = release.WriteString("\n")
	return nil
}

// groupMembers returns the start time of the first process of a group, empty when that one is gone, and every live pid in it.
func groupMembers(ps string, pgid int) (leaderStart string, pids []string) {
	group := strconv.Itoa(pgid)
	for _, line := range strings.Split(ps, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[1] != group || strings.HasPrefix(f[2], "Z") {
			continue
		}
		pids = append(pids, f[0])
		if f[0] == group {
			leaderStart = strings.Join(f[3:], " ")
		}
	}
	return leaderStart, pids
}

// LeftoverChild says which program of an unfinished run still lives, and how to end it. Empty when none does.
// A first process with another start time is another program: a group number is free again only when the whole old group is gone.
// Without a first process nothing proves whose group it is, so the text has the pids and no command that ends them.
func LeftoverChild(ctx context.Context, r probe.CmdRunner, j *Journal) string {
	for _, s := range j.Steps {
		if s.ChildPGID <= 1 || s.Status != StepInProgress {
			continue
		}
		psCtx, cancel := context.WithTimeout(ctx, psLimit)
		res := r.Run(psCtx, "/usr/bin/env", psArgs...)
		cancel()
		if res.Err != nil || res.ExitCode != 0 || strings.TrimSpace(res.Stdout) == "" {
			return fmt.Sprintf("run %s was cut off, and ps gave no answer, so it is not known if %q still runs. Look with: ps -A -o pid,pgid,lstart,command", j.EffectiveRunID(), s.Subject)
		}
		start, pids := groupMembers(res.Stdout, s.ChildPGID)
		switch {
		case len(pids) == 0 || (start != "" && start != s.ChildStart):
			continue
		case start == "":
			return fmt.Sprintf("run %s was cut off, and the first process of its command has ended: %s. Its process group %d still has live processes: %s. They can belong to another program, so look first: ps -o pid,user,lstart,command -p %s. Go on when they have ended", j.EffectiveRunID(), s.Subject, s.ChildPGID, strings.Join(pids, ", "), strings.Join(pids, ","))
		}
		sudo := ""
		if s.Privilege == "estate-root" {
			sudo = "sudo "
		}
		return fmt.Sprintf("run %s was cut off, but its command still runs: %s (process group %d, started %s UTC). End it with: %skill -TERM -%d", j.EffectiveRunID(), s.Subject, s.ChildPGID, s.ChildStart, sudo, s.ChildPGID)
	}
	return ""
}

// CheckLockTxAndChild is CheckLockAndTx, and names a live child of an unfinished run first. A held lock comes before that:
// then the run is not cut off, and its child has to go on.
func (s *Store) CheckLockTxAndChild(ctx context.Context, r probe.CmdRunner) (string, string) {
	code, detail := s.CheckLockAndTx()
	if code != CodeUnfinishedTxExists {
		return code, detail
	}
	open, err := s.UnfinishedJournals()
	if err != nil {
		return code, detail
	}
	for _, j := range open {
		if msg := LeftoverChild(ctx, r, j); msg != "" {
			return CodeChildStillRunning, "nothing was changed: " + msg
		}
	}
	return code, detail
}
