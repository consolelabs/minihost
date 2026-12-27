package probe

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestTheStartOfAProcess(t *testing.T) {
	r := &OSRunner{}
	before := time.Now()
	cmd := exec.Command("/bin/cat") // it waits for its input
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	at := time.UnixMicro(r.StartOf(pid))
	if at.Before(before.Add(-time.Second)) || at.After(time.Now().Add(time.Second)) || r.StartOf(pid) != at.UnixMicro() {
		t.Errorf("it began at %s and says %s", before, at)
	}
	_ = in.Close()
	_ = cmd.Wait()
	if got := r.StartOf(pid); got != 0 {
		t.Errorf("a process that ended says %d", got)
	}
	// launchd belongs to root, and it was there before this test.
	if first := r.StartOf(1); first == 0 || first >= r.StartOf(os.Getpid()) {
		t.Errorf("launchd began at %d", first)
	}
	if r.StartOf(0) != 0 || r.StartOf(-1) != 0 {
		t.Error("no process has such a number")
	}
}
