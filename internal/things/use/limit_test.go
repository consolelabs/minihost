package use

import (
	"testing"
	"time"
)

// What a test reads must not depend on how busy the machine is. The limit of the program stays as it is.
var shippedLimit = readLimit

func init() { readLimit = 5 * time.Minute }

func TestTheProgramKeepsItsLimit(t *testing.T) {
	if shippedLimit != 15*time.Second {
		t.Errorf("the limit of a read is %s, the app waits for 15 s", shippedLimit)
	}
}

// A limit that is over gives a gap and no half answer.
func TestALimitThatIsOverLeavesAGap(t *testing.T) {
	was := readLimit
	t.Cleanup(func() { readLimit = was })
	m := newMac(t)
	m.fill(t, 3, 1)
	if facts, _ := m.read(t); len(facts) == 0 {
		t.Fatal("with time enough: no fact")
	}
	readLimit = time.Nanosecond
	if facts, res := m.read(t); len(facts) != 0 || len(res.Gaps) == 0 {
		t.Errorf("with no time: %d facts, gaps %+v", len(facts), res.Gaps)
	}
}
