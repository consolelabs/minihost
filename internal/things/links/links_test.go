package links

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
	_ "github.com/consolelabs/minihost/internal/testenv"
	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/ports"
)

const none = "PID\tStatus\tLabel\n"

// mac holds the answers of lsof (LISTEN, then ESTABLISHED), arp, launchctl and ps, and the list of `found`.
// The last two are asked twice and can have a second answer.
type mac struct {
	listen, open, arp, found string
	mount                    string
	jobs, tree               []string
	loud                     int   // 1: lsof says why it has no answer
	err                      error // of the second lsof
}

func (m mac) env() things.Env {
	asked, one := map[string]int{}, sync.Mutex{} // a reader runs its commands at the same time
	return things.Env{Now: time.Now,
		File: func(string) ([]byte, error) { return []byte(m.found), nil }, // an empty file is no list
		Run: func(_ context.Context, name string, args ...string) probe.CmdResult {
			one.Lock()
			defer one.Unlock()
			if strings.HasPrefix(name, "/bin/") {
				asked[name]++
			}
			nth := func(list []string) string { return append([]string{""}, list...)[min(asked[name], len(list))] }
			res := probe.CmdResult{Err: probe.CheckReadOnlyCmd("", false, name, args), Stdout: map[string]string{
				"/usr/sbin/lsof -nP -iTCP -sTCP:LISTEN -FpcLnT": m.listen, "/usr/sbin/lsof -nP -iTCP -sTCP:ESTABLISHED -FpcLnT": m.open,
				"/bin/launchctl list": nth(m.jobs), "/bin/ps -axo pid=,ppid=": nth(m.tree), "/usr/sbin/arp -an": m.arp, "/sbin/mount ": m.mount,
			}[name+" "+strings.Join(args, " ")]}
			if res.Stdout == "" {
				res.ExitCode, res.Stderr = 1, strings.Repeat("canary", asked[name]+m.loud)
			} else if res.Stdout == m.open {
				res.Err = m.err
			}
			return res
		}}
}

// proc prints a program as lsof does. An address with "->" is a connection.
func proc(pid int, name string, addresses ...string) string {
	b := fmt.Sprintf("p%d\nc%s\nLnoa\n", pid, name)
	for _, a := range addresses {
		b += "f9\nn" + a + "\nTST=X\nTQR=0\nTQS=0\n"
	}
	return b
}

// both are the two ends of one connection on this Mac.
func both(pid int, client string, from, server int, name string, port int) string {
	return proc(pid, client, fmt.Sprintf("127.0.0.1:%d->127.0.0.1:%d", from, port)) + proc(server, name, fmt.Sprintf("127.0.0.1:%d->127.0.0.1:%d", port, from))
}

// look runs the reader and checks its facts and gaps, one line for each. A line with "!" must not be there.
func look(t *testing.T, dir string, m mac, lines ...string) {
	t.Helper()
	res, _ := Reader{dir}.Read(t.Context(), m.env())
	got := fmt.Sprintf("check: %v\nhistory: %s\n", res.Check(), file(dir))
	for _, th := range res.Things {
		got += fmt.Sprintf("%s | %s | %s %v\n", th.ID, th.Kind, th.Name, th.Needs)
		for _, f := range th.Facts {
			got += fmt.Sprintf("%s %s = %s (%s)\n", th.ID, f.Name, f.Value, f.Sure)
		}
	}
	for _, g := range res.Gaps {
		got += fmt.Sprintf("gap %s: %s\n", g.What, g.Why)
	}
	for _, l := range append(lines, "check: <nil>", "!canary", "gap links that leave no open connection") {
		if strings.Contains(got, strings.TrimPrefix(l, "!")) == strings.HasPrefix(l, "!") {
			t.Errorf("want %q in:\n%s", l, got)
		}
	}
}

func file(dir string) string {
	b, _ := os.ReadFile(filepath.Join(dir, fileName))
	return string(b)
}

// The block of FORMATS.md. The other end of the first connection is the laptop of Noa.
func TestOtherMachines(t *testing.T) {
	dir, m := t.TempDir(), mac{open: "p1753\ncrapportd\nLname\nf19\nn192.0.2.10:49338->192.0.2.20:57677\nTST=ESTABLISHED\nTQR=0\nTQS=0\nf23\nn[2001:db8::1]:49338->[2001:db8::2]:53637\nTST=ESTABLISHED\n" +
		proc(9, `Web\x20Browser`, "192.0.2.10:50000->198.51.100.7:443"),
		arp: "? (192.0.2.20) at 0:11:32:0:0:5 on en0 ifscope [ethernet]\n", found: `{"00:11:32:00:00:05":{"id":"machine:noa-laptop.local"}}`}
	look(t, dir, m, `machine:noa-laptop.local talks_to = ["program:rapportd"] (guess)`, "gap one or both ends of some connections", "!198.51", "!192.0", "!2001:", "!Browser", "history: [[]]\n") // only links on this Mac belong there
	m.found = ""
	look(t, dir, m, "gap which programs talk to other machines at home: no earlier run", "!machine:")
}

// Which end asked for the connection says who uses whom. A job over ssh is one more, and an end that nobody knows is told for its program.
func TestWhoAskedForTheConnection(t *testing.T) {
	m := mac{listen: proc(20, "photos", "*:8080"), arp: "? (192.0.2.12) at 90:9:d0:0:0:12 on en0 ifscope [ethernet]\n? (192.0.2.30) at 90:9:d0:0:0:30 on en0 ifscope [ethernet]\n",
		found: `{"90:09:d0:00:00:12":{"id":"machine:nas"}}`, jobs: []string{none + "30\t0\thome.noa.copy\n40\t0\tapplication.noa.1.2\n"}, tree: []string{"20 1\n30 1\n31 30\n40 1\n41 40\n50 1\n"},
		open: proc(20, "photos", "192.0.2.10:8080->192.0.2.12:50000") + proc(31, "ssh", "192.0.2.10:50001->192.0.2.12:22") + proc(41, "ssh", "192.0.2.10:50002->192.0.2.12:22") +
			proc(50, "web", "192.0.2.10:50003->192.0.2.12:5432") + proc(51, "far", "192.0.2.10:50004->198.51.100.7:443") + proc(52, "near", "192.0.2.10:50005->192.0.2.30:80") + proc(53, "local", "127.0.0.1:50006->127.0.0.1:5432")}
	look(t, t.TempDir(), m, `machine:nas talks_to = ["program:photos","program:ssh","program:web"] (guess)`, `machine:nas opened_by = ["program:ssh","program:web"] (guess)`,
		`machine:nas ssh_jobs = ["home.noa.copy"] (guess)`, "program:near uses_unread = true (read)", "program:local uses_unread = true (read)", "!program:far", "!program:web uses_unread", "!198.51")
	m.tree = []string{m.tree[0], "31 1\n"} // another parent after lsof
	look(t, t.TempDir(), m, "machine:nas opened_by", "!ssh_jobs")
	m.arp = ""
	look(t, t.TempDir(), m, "program:far uses_unread", "!opened_by")
}

// A program that uses a port here and two ends that nobody can name. Twice the same fact took the whole answer away.
func TestTwoUnknownEnds(t *testing.T) {
	m := mac{listen: proc(30, "postgres", "127.0.0.1:5432"), found: `{"90:09:d0:00:00:12":{"id":"machine:nas"}}`, arp: "\n",
		open: both(20, "photos", 50001, 30, "postgres", 5432) + proc(20, "photos", "[2001:db8::1]:50010->[2001:db8:9::1]:443", "[2001:db8::1]:50011->[2001:db8:9::2]:443", "127.0.0.1:50012->127.0.0.1:9000", "127.0.0.1:50013->127.0.0.1:9001")}
	look(t, t.TempDir(), m, `program:photos talks_to = ["port:5432:postgres"]`, "program:photos uses_unread = true (read)")
	m.open += proc(40, "", "[2001:db8::1]:50020->[2001:db8:9::1]:443", "127.0.0.1:50021->127.0.0.1:9000")
	look(t, t.TempDir(), m, `program:photos talks_to = ["port:5432:postgres"]`, "!program: ")
}

// The VPN and the other networks of a home are no internet. Only an address of the internet is no gap.
func TestAnAddressOfTheVPNOrOfAnotherNetwork(t *testing.T) {
	for there, isUnread := range map[string]bool{"100.64.0.12": true, "10.0.2.12": true, "172.16.9.1": true, "192.168.77.1": true, "169.254.1.1": true, "[fd7a:115c:a1e0::9]": true, "198.51.100.7": false, "100.128.0.1": false, "172.32.0.1": false} { // private-data: allow made-up addresses
		m := mac{open: proc(20, "photos", "192.0.2.10:50001->"+there+":5432"), arp: "\n", found: "{}"}
		look(t, t.TempDir(), m, map[bool]string{true: "", false: "!"}[isUnread]+"program:photos uses_unread", map[bool]string{true: "", false: "!"}[isUnread]+"gap one or both ends")
	}
}

// The service photos runs ssh. Nobody can place the other end, so the answer names the job, and not only the program ssh.
func TestAJobOverSSHToAnUnknownEnd(t *testing.T) {
	const word, gap = "job:home.noa.photos uses_unread = true (read)", "gap the job of a connection over SSH: launchctl or ps did not tell it"
	for from, to := range map[string]string{"192.0.2.10:50001": "100.64.0.12:22", "192.0.2.10:50002": "10.0.2.12:22", "[2001:db8::1]:50003": "[2001:db8:9::2]:22", "192.0.2.10:50004": "192.0.2.77:22"} { // private-data: allow made-up addresses
		m := mac{listen: proc(20, "photos", "*:2342"), open: proc(31, "ssh", from+"->"+to), jobs: []string{none + "20\t0\thome.noa.photos\n"}, tree: []string{"20 1\n31 20\n"},
			arp: "? (192.0.2.12) at 90:9:d0:0:0:12 on en0\n? (192.0.2.77) at 90:9:d0:0:0:77 on en0\n", found: `{"90:09:d0:00:00:12":{"id":"machine:nas"}}`}
		look(t, t.TempDir(), m, word, "job:home.noa.photos | job | home.noa.photos", "program:ssh uses_unread", "!ssh_jobs", "!"+gap)
		web := m
		web.open = strings.Replace(m.open, ":22\n", ":443\n", 1)
		look(t, t.TempDir(), web, "!job:home", "program:ssh uses_unread")
		// Nobody could read the job, for the end that nobody can place and for the NAS.
		for _, there := range []string{to, "192.0.2.12:22"} {
			for _, bad := range []mac{{tree: m.tree}, {jobs: m.jobs}, {jobs: m.jobs, tree: []string{"20 1\n31 20\n", "20 1\n31 1\n"}}, {jobs: m.jobs, tree: []string{"20 1\n", "20 1\n31 20\n"}}} {
				bad.listen, bad.arp, bad.found, bad.open = m.listen, m.arp, m.found, proc(31, "ssh", from+"->"+there)
				look(t, t.TempDir(), bad, gap, "!job:home", "!ssh_jobs")
			}
		}
		m.jobs = []string{none + "20\t0\tapplication.noa.1.2\n"} // an app that somebody opened is no job
		look(t, t.TempDir(), m, "!job:", "!"+gap)
	}
}

// Whatever the commands print, the answer holds: look gives each one to Result.Check.
func TestOddInputsKeepTheAnswer(t *testing.T) {
	names := []string{"", " ", `\x20`, ":", "port:80:x", "a:b", `\x00`, "photos"}
	ends := []string{"127.0.0.1:50001->127.0.0.1:8080", "127.0.0.1:50002->127.0.0.1:9", "192.0.2.10:50003->192.0.2.12:22", "192.0.2.10:50004->192.0.2.30:22", "192.0.2.10:50005->10.0.2.12:1", "[2001:db8::1]:50006->[2001:db8::2]:1", "127.0.0.1:8080->127.0.0.1:50001", "198.51.100.1:50007->198.51.100.7:443"} // private-data: allow made-up addresses
	mounts := "//a@b/c on / (smbfs)\n//a@b/c on /x (smbfs)\n//a@b/c on /y/x (smbfs)\n:/ on /x (nfs)\n///x on /x (smbfs)\n on  ()\n\n//@/ on /  (smbfs)\nb:/x on /\x01 (nfs)\n"
	for _, server := range names {
		m := mac{listen: proc(70, server, "*:8080", "127.0.0.1:8080", "[::1]:8080"), mount: mounts, jobs: []string{none + "70\t0\t\n71\t0\t \n"}, tree: []string{"70 1\n71 1\n"}, arp: "? (192.0.2.12) at 90:9:d0:0:0:12 on en0\n? (192.0.2.30) at 90:9:d0:0:0:30 on en0\n"}
		for i, name := range names {
			m.open += proc(70+i, name, append(ends, ends...)...)
		}
		for _, id := range []string{"", "machine:", "x", "machine:nas", "program:photos"} {
			m.found = fmt.Sprintf(`{"90:09:d0:00:00:12":{"id":%q},"90:09:d0:00:00:30":{"id":%q}}`, id, id)
			look(t, t.TempDir(), m)
		}
	}
}

// Only a plain host comes out, and never a part of a user name, a password or a private folder.
func TestAMountTellsNoSecret(t *testing.T) {
	const gap = "gap which disks of other machines are open here: "
	for _, from := range []string{"//noa:canary/ss@nas/photos", "//noa:12/canary@nas/photos", "//canary/ss@nas/photos", "//noa:a on /canary@nas/photos", "//nas:canary/photos", "//nas:0/photos", "//nas:70000/photos", "//canary!/photos", "//%zz/photos",
		"//fe80::1%25canary!/photos", "canary@nas:/photos", "noa:canary:/photos", "//-canary/x", "//canary%20x/x", "//canary%0Ax/x", "//noa@12/canary", "//nas.12/canary"} {
		look(t, t.TempDir(), mac{mount: from + " on /Volumes/photos (" + map[bool]string{true: "smbfs", false: "nfs"}[strings.HasPrefix(from, "//")] + ", nodev)\n"}, "!mount:", gap+"a part of the answer")
	}
	for _, folder := range []string{"/Users/noa", "/Users/noa/canary", "/System/Volumes/Data/Users/noa/canary", "/users/noa/canary/x"} {
		look(t, t.TempDir(), mac{mount: "//noa@192.0.2.12/x on " + folder + " (smbfs, nodev)\n"}, "mount:192.0.2.12:445/on 192.0.2.12:445 | mount | on 192.0.2.12:445 [port:192.0.2.12:445]", "!noa", "!"+gap)
	}
	look(t, t.TempDir(), mac{mount: "//HOME;Canary%20x:y@nas/x on /Volumes/canary x (smbfs, nodev)\n[2001:db8::7]:/x on /Volumes/films (nfs)\n"}, "mount:nas:445/on nas:445 |", "mount:[2001:db8::7]:2049/films |", "!"+gap)
	for _, line := range []string{"//canary@nas/canary on /Volumes/canary-1 (smbfs, nodev)", "nas:/canary on /Volumes/Canary (nfs, nodev, mounted by canary)", "//guest@nas/x on /Volumes/canary-12 (smbfs, nodev, mounted by canary, noowners)", "//canary%40corp@nas/x on /Volumes/canary (smbfs)"} {
		look(t, t.TempDir(), mac{mount: line + "\n"}, "/on nas:", "!"+gap)
	}
	look(t, t.TempDir(), mac{mount: "//noa@nas/films on /Volumes/films-1 (smbfs, nodev, mounted by noa)\n"}, "mount:nas:445/films-1 | mount | films-1")
	for _, kind := range []string{"macfuse", "osxfuse", "fuse-t"} {
		look(t, t.TempDir(), mac{mount: "canary@nas:/films on /Volumes/canary (" + kind + ", nodev)\n"}, "!mount:", gap+"a disk of macFUSE does not say")
	}
}

func TestDisksOfOtherMachines(t *testing.T) {
	const own = "/dev/disk3s1s1 on / (apfs, sealed, local, read-only, journaled)\nmap auto_home on /System/Volumes/Data/home (autofs, automounted, nobrowse)\n"
	look(t, t.TempDir(), mac{mount: own + "//canary;noa:canary@Attic%20NAS._smb._tcp.local/photos on /Volumes/photos (smbfs, nodev, nosuid, mounted by canary)\n" +
		"192.0.2.12:/volume1/media on /Volumes/canary/my media (nfs, nodev)\n//noa@192.0.2.12:4450/a on /Volumes/a (smbfs)\n//192.0.2.12/a on /Volumes/a on b (smbfs)\n"},
		"mount:attic-nas.local:445/photos | mount | photos [port:attic-nas.local:445]", `leads_to = ["attic-nas.local:445"] (read)`,
		"mount:192.0.2.12:2049/my media | mount | my media [port:192.0.2.12:2049]", "[port:192.0.2.12:4450]", "a on b [port:192.0.2.12:445]", "!apfs", "!gap which disks", "!auto_home")
	look(t, t.TempDir(), mac{mount: own}, "!mount:", "!gap which disks")
	look(t, t.TempDir(), mac{mount: own + "//noa@nas/x on /Volumes/x (afpfs, nodev)\n"}, "!mount:", "gap which disks of other machines are open here: a part of the answer")
	look(t, t.TempDir(), mac{}, "gap which disks of other machines are open here: it ended with an error")
}

func TestARingOfNeeds(t *testing.T) {
	dir, m := t.TempDir(), mac{jobs: []string{none + "10\t0\thome.noa.a\n-\t0\thome.noa.off\n30\t0\tapplication.noa.1.2\n"}, tree: []string{"10 1\n20 10\n30 1\n40 50\n50 40\n"}, // 40 and 50 are a ring too
		listen: proc(10, "a", "127.0.0.1:8001") + proc(20, "b", "*:8002") + proc(30, "c", "[::1]:8003") + proc(40, "d", "*:8004"),
		open:   both(10, "a", 50001, 20, "b", 8002) + both(20, "b", 50002, 30, "c", 8003) + both(30, "c", 50003, 10, "a", 8001)}
	for i := range 9 {
		look(t, dir, m, `program:a talks_to = ["port:8002:b"] (read)`, `program:b talks_to = ["port:8003:c"]`, `program:c talks_to = ["port:8001:a"]`, "port:8001:a | port | a []",
			`port:8001:a job = "home.noa.a" (read)`, `port:8002:b job = "home.noa.a"`, "!port:8003:c job", "!port:8004", "!guess", fmt.Sprintf("there are %d\n", i+1))
	}
	look(t, dir, m, `program:a needs_guess = {"port:8002:b":"seen 10 of 10 times"} (guess)`, `program:b needs_guess = {"port:8003:c"`, `program:c needs_guess = {"port:8001:a"`,
		`port:8001:a used_by = ["c seen 10 of 10 times"] (guess)`, "!gap which program uses")
}

// Two programs take port 8080 in turn, and each one is counted alone.
func TestAPortOfTwoPrograms(t *testing.T) {
	dir := t.TempDir()
	old := mac{listen: proc(20, "old", "*:8080"), open: both(10, "web", 50000, 20, "old", 8080)}
	new := mac{listen: proc(20, "new", "*:8080"), open: both(10, "web", 50000, 20, "new", 8080)}
	for i := range 13 {
		look(t, dir, []mac{old, new}[i/11], "gap the job of each port: it ended with an error", "!port:8080:new\":\"seen")
	}
	look(t, dir, new, `needs_guess = {"port:8080:new":"seen 3 of 10 times","port:8080:old":"seen 7 of 10 times"}`, `program:web talks_to = ["port:8080:new"]`)
	// The owner changes between the two calls of lsof: nobody knows who needs whom.
	look(t, t.TempDir(), mac{listen: old.listen, open: new.open},
		`program:web talks_to = ["program:new"]`, `program:new talks_to = ["program:web"]`, "!port:8080")
	// Both ends listen: the same. A helper that holds the connection of its server changes nothing.
	look(t, t.TempDir(), mac{listen: old.listen + proc(10, "web", "*:50000"), open: old.open}, `program:web talks_to = ["program:old"]`, "!port:8080")
	look(t, t.TempDir(), mac{listen: old.listen, open: old.open + proc(21, "helper", "127.0.0.1:8080->127.0.0.1:50000")}, `program:web talks_to = ["port:8080:old"]`)
}

func TestAProcessNumberUsedAgain(t *testing.T) {
	app := none + "20\t0\thome.noa.app\n"
	look(t, t.TempDir(), mac{jobs: []string{app}, tree: []string{"20 1\n"}, listen: proc(20, "app", "*:80")}, `port:80:app job = "home.noa.app"`)
	for _, m := range []mac{ // another job, no job, gone, another parent
		{jobs: []string{app, none + "20\t0\thome.noa.other\n"}, tree: []string{"20 1\n"}},
		{jobs: []string{app, none}, tree: []string{"20 1\n"}},
		{jobs: []string{app}, tree: []string{"20 1\n", "1 0\n"}},
		{jobs: []string{none + "7\t0\thome.noa.app\n"}, tree: []string{"7 1\n20 7\n", "7 1\n20 1\n"}},
	} {
		m.listen = proc(20, "app", "*:80")
		look(t, t.TempDir(), m, "gap the job of port:80:app: its process changed", "!job =")
	}
}

func TestAProgramWithNoName(t *testing.T) {
	look(t, t.TempDir(), mac{listen: proc(20, "", "*:8080"), open: both(10, "web", 50000, 20, "", 8080) + proc(10, "web", "127.0.0.1:50001->127.0.0.1:5432")},
		"gap who is at the other end of connections of 2 ports, such as [5432 8080]: it is a program of another user", "!port:8080", "!talks_to")
}

func Test5000Lines(t *testing.T) {
	list := ""
	for i := range 625 { // 8 lines each
		list += proc(9, "browser", fmt.Sprintf("192.0.2.10:%d->198.51.100.%d:443", 20000+i, i%250+1))
	}
	look(t, t.TempDir(), mac{listen: proc(20, "app", "*:8080"), open: list + both(10, "web", 50000, 20, "app", 8080), found: "{}", arp: "\n"},
		`program:web talks_to = ["port:8080:app"]`, "!browser", "!198.51", "!gap which programs", `history: [[["program:web","port:8080:app"]]]`+"\n")
}

// Half an answer shows what came, tells a gap, and does not count as a read.
func TestHalfAnAnswer(t *testing.T) {
	look(t, t.TempDir(), mac{loud: 1}, "gap which ports are open: it ended with an error", "gap which programs talk to each other: it ended", "this read is not whole")
	look(t, t.TempDir(), mac{}, "!gap which ports", "!gap which programs", "there are 1\n")
	m := mac{listen: proc(20, "app", "*:8080"), open: both(10, "web", 50000, 20, "app", 8080)}
	for more, why := range map[string]string{"n127.0.0.1:50009->127.0.0.1:80": "only a part of the answer came", "n127.0.0.1:50009\n": "a part of the answer could not", "": "it did not answer in time"} {
		half := m
		if half.open += more; more == "" {
			half.err = context.DeadlineExceeded
		}
		look(t, t.TempDir(), half, `program:web talks_to = ["port:8080:app"]`, "gap which programs talk to each other: "+why, "gap "+again+": this read is not whole", "history: \n")
	}
}

func TestTwoRunsAtOnce(t *testing.T) {
	dir, errs := filepath.Join(t.TempDir(), "new"), make(chan error)
	for i := range 8 {
		go func() {
			_, err := remember(t.Context(), dir, []use{{fmt.Sprintf("program:p%d", i), "port:80:app"}})
			errs <- err
		}()
	}
	var err error
	for range 8 {
		err = errors.Join(err, <-errs)
	}
	files, _ := os.ReadDir(dir)
	fi, bad := os.Stat(filepath.Join(dir, fileName))
	if n := strings.Count(file(dir), "program:p"); err != nil || bad != nil || n != 8 || len(files) != 1 || fi.Mode().Perm() != 0o600 {
		t.Errorf("%d reads, %d files, %v %v", n, len(files), err, bad)
	}
	for _, bad := range []string{"{", `[[["program:","port:80:app"]]]`, `[[["secret","port:80:app"]]]`} {
		os.WriteFile(filepath.Join(dir, fileName), []byte(bad), 0o600)
		if reads, err := remember(t.Context(), dir, nil); err != nil || len(reads) != 1 {
			t.Errorf("%s: %v %v", bad, reads, err)
		}
	}
}

// Both readers must give a port the same ID, or the facts do not meet.
func TestSamePortIDAsPorts(t *testing.T) {
	for _, name := range []string{"app", `Web\x20Server`, `Tr\xc3\xacnh`, strings.Repeat("x", 90), "a\u202eb"} {
		m := mac{listen: proc(20, name, "*:80"), open: both(10, "web", 50000, 20, name, 80)}
		res, _ := ports.Reader{}.Read(t.Context(), m.env())
		look(t, t.TempDir(), m, res.Things[0].ID+" | port | "+res.Things[0].Name+" []\n")
	}
}

func TestTheHistoryHasALimit(t *testing.T) {
	dir, many := t.TempDir(), []use{}
	for i := range 2 * maxUses {
		many = append(many, use{fmt.Sprintf("program:%s-%d", strings.Repeat("p", 64), i), "port:80:app"})
	}
	for range keep + 2 {
		if reads, err := remember(t.Context(), dir, many); err != nil || len(reads) > keep || len(reads[0]) != maxUses {
			t.Fatal(len(reads), err)
		}
	}
	if fi, err := os.Stat(filepath.Join(dir, fileName)); err != nil || fi.Size() > 2<<20 {
		t.Error("the history is too large", err)
	}
}
