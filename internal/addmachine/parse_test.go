package addmachine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/consolelabs/minihost/internal/testenv"
)

const macBody = `== machine
os macOS 27.2
cores 8
memory 17179869184
boot { sec = 1798000000, usec = 1 } Wed Dec 23 04:26:40 2026
now 1798003600
== memory
Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                               100000.
Pages speculative:                         50000.
Pages purgeable:                           10000.
File-backed pages:                        400000.
== cpu
CPU usage: 50.0% user, 20.0% sys, 30.0% idle
CPU usage: 5.20% user, 3.80% sys, 91.0% idle
== disks
 1000 100 480 18% /
 2000 500 1500 25% /Volumes/Photos of Noa
== jobs
-- com.noa.web
	state = running
	runs = 3
	pid = 50
	last exit code = 1
-- com.noa.backup
<key>StartCalendarInterval</key>
	state = not running
	runs = 4
	last exit code = 78: EX_CONFIG
-- com.noa.sync
	runs = 1
	last exit code = 0
-- com.noa.weekly
<key>StartCalendarInterval</key>
	runs = 0
	last exit code = (never exited)
-- com.noa.helper
== processes
    1     0   0.1  20000 /sbin/launchd
   50     1   1.5  30000 /opt/homebrew/bin/caddy
   51    50   0.5  10000 /opt/homebrew/bin/caddy
   60     1   2.0  90000 /Applications/Notes Plus.app/Contents/MacOS/Notes Plus
   61    60   3.0  40000 /Applications/Notes Plus.app/Contents/Frameworks/Helper.app/Contents/MacOS/Helper
   70    60   0.0   2000 -zsh
   71    70   4.0 600000 node
   72    71   1.0 100000 /usr/bin/esbuild
   80     1   0.0   5000 postgres: noa shop [local] idle
   90     1   0.0   5000 /usr/libexec/rapportd
garbage
== ports
p50
f5
n*:443
p71
f20
n127.0.0.1:3000
f21
n[::1]:3000
p90
n*:49152
p999
n*:5000
== end
`

func shown(t *testing.T, kind, body string) (*Answer, string) {
	t.Helper()
	a := parse(kind, body)
	if a == nil {
		t.Fatal("nothing was read")
	}
	b, err := json.Marshal((&saved{Answer: a}).shown())
	if err != nil {
		t.Fatal(err)
	}
	return a, string(b)
}

func hold(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, want := range parts {
		if !strings.Contains(text, want) {
			t.Errorf("missing: %s\nin %s", want, text)
		}
	}
}

func TestTheAnswerOfAMac(t *testing.T) {
	_, text := shown(t, "mac", macBody)
	hold(t, text,
		`"os":"macOS 27.2","machine":{"cpu_pct":9,"memory_used_bytes":8824029184,"memory_total_bytes":17179869184,"uptime_s":3600,"disk_used_pct":52,"cores":8}`,
		`"disks":[{"mount":"/","used_pct":52},{"mount":"/Volumes/Photos of Noa","used_pct":25}]`,
		`{"id":"user:com.noa.web","name":"com.noa.web","state":"running","last_exit_code":1}`,
		`{"id":"user:com.noa.backup","name":"com.noa.backup","state":"failed","last_exit_code":78}`,
		`{"id":"user:com.noa.sync","name":"com.noa.sync","state":"ok","last_exit_code":0}`,
		`{"id":"user:com.noa.weekly","name":"com.noa.weekly","state":"scheduled"}`,
		`{"id":"user:com.noa.helper","name":"com.noa.helper","state":"waiting"}`,
		// a job with its child
		`{"id":"app:com.noa.web","name":"com.noa.web","kind":"service","cpu_pct":2,"memory_bytes":40960000,`, `"ports":[{"port":443,"scope":"home","address":"0.0.0.0"}],"jobs":["user:com.noa.web"]`,
		// an app with its helper and a shell in it, but without the server that was started there
		`{"id":"app:Notes Plus","name":"Notes Plus","kind":"app","cpu_pct":5,"memory_bytes":135168000,`,
		`{"id":"app:node:3000","name":"node","kind":"dev","cpu_pct":5,"memory_bytes":716800000,`, `"ports":[{"port":3000,"scope":"local","address":"127.0.0.1"}],"jobs":[],"sites":[],"guesses":["name"]`,
		`{"port":5000,"scope":"home","address":"0.0.0.0"},{"port":49152,`,
	)
	if strings.Contains(text, "shop") {
		t.Error("what a program writes into its name is in the answer")
	}
}

// A part that is missing leaves its numbers out. None becomes 0.
func TestWhatWasNotReadIsLeftOut(t *testing.T) {
	for kind, text := range map[string]string{"mac": "== machine\nos macOS 27.2\ncores x\nmemory\nboot\n== cpu\nCPU usage: 1% user, 1% sys, 98% idle\n== disks\n0 0 0 0% /\n== end\n", "linux": "== machine\ncores 0\n== memory\nMemTotal: 0 kB\n== cpu\ncpu 1 2\n-- later\ncpu 1 2\n== disks\n== end\n"} {
		_, got := shown(t, kind, text)
		hold(t, got, `"machine":{}`, `"disks":[]`, `"jobs":[]`, `"apps":[]`, `"what":"Programs"`)
	}
	if parse("mac", "== cpu\n== end\n") != nil {
		t.Error("an answer without a machine counts as one")
	}
}

const units = `Type=simple
Result=success
MainPID=640
ExecMainStatus=0
ExecMainStartTimestamp=Sat 2026-12-26 03:00:01 CET
Id=backup-receiver.service
ActiveState=active
SubState=running
FragmentPath=OWN/backup-receiver.service

Type=oneshot
Result=success
MainPID=0
ExecMainStatus=0
ExecMainStartTimestamp=Sat 2026-12-26 03:00:01 CET
Id=report.service
ActiveState=inactive
SubState=dead
FragmentPath=OWN/report.service
TriggeredBy=report.timer

Type=oneshot
Result=success
MainPID=0
ExecMainStatus=0
ExecMainStartTimestamp=
Id=monthly.service
ActiveState=inactive
SubState=dead
FragmentPath=OWN/monthly.service
TriggeredBy=monthly.timer

Type=simple
Result=exit-code
MainPID=0
ExecMainStatus=203
ExecMainStartTimestamp=Sat 2026-12-26 03:00:01 CET
Id=distro-thing.service
ActiveState=failed
SubState=failed
FragmentPath=DISTRO/distro-thing.service

Type=notify
Result=success
MainPID=700
ExecMainStatus=0
ExecMainStartTimestamp=Sat 2026-12-26 03:00:01 CET
Id=ssh.service
ActiveState=active
SubState=running
FragmentPath=DISTRO/ssh.service

Type=notify
Id=dead.timer
ActiveState=active
`

// The script for Linux runs here in sh and dash, with made-up programs and a made-up /proc. It proves the form of the script and the way it is
// read. It does not prove that a real Linux answers like this.
func TestTheScriptForLinuxWithMadeUpPrograms(t *testing.T) {
	dir := t.TempDir()
	proc, bin := filepath.Join(dir, "proc"), filepath.Join(dir, "bin")
	stat := func(pid, name, ticks string) string {
		return pid + " (" + name + ") S 1 1 1 0 -1 4194560 100 0 0 0 " + ticks + " 0 0 20 0 1 0 100 1000 50 0\n"
	}
	for path, text := range map[string]string{
		"proc/stat":     "cpu  100 0 100 700 100 0 0 0 5 0\ncpu0 50 0 50 350 50 0 0 0 0 0\ncpu1 50 0 50 350 50 0 0 0 0 0\nintr 1\n",
		"proc/640/stat": stat("640", "backup) (x", "10 5"), "proc/900/stat": stat("900", "node", "20 10"),
		"proc/meminfo": "MemTotal:        4000000 kB\nMemFree:          100 kB\nMemAvailable:    2800000 kB\n", "proc/uptime": "3600.55 7000.1\n",
		"os-release":    "NAME=Debian\nPRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\n",
		"units":         strings.NewReplacer("OWN", "/etc/systemd/system", "DISTRO", "/usr/lib/systemd/system").Replace(units),
		"bin/systemctl": "#!/bin/sh\n[ \"$1\" = show ] && cat " + dir + "/units\n",
		"bin/ps":        "#!/bin/sh\necho '    2     0     0 kthreadd'\necho '  640     1 128000 backup-receiver'\necho '  700     1   9000 sshd'\necho '  900     1 200000 node'\n",
		"bin/ss":        "#!/bin/sh\necho 'LISTEN 0 128 0.0.0.0:22 0.0.0.0:*'\necho 'LISTEN 0 511 127.0.0.1:3000 0.0.0.0:* users:((\"node\",pid=900,fd=20))'\necho 'LISTEN 0 5 [::]:8022 [::]:* users:((\"backup-receiver\",pid=640,fd=3))'\necho 'LISTEN 0 5 127.0.0.53%lo:53 0.0.0.0:*'\n",
		// The time goes on while the script waits: 200 more ticks, 150 of them with nothing to do.
		"bin/sleep":  "#!/bin/sh\ncp " + dir + "/later/stat " + proc + "/stat\ncp " + dir + "/later/900 " + proc + "/900/stat\n",
		"later/stat": "cpu  130 0 120 830 120 0 0 0 5 0\ncpu0 1\ncpu1 1\n", "later/900": stat("900", "node", "40 15"),
		"bin/df": "#!/bin/sh\necho 'Filesystem 1024-blocks Used Available Capacity Mounted on'\necho '/dev/sda1 1000 361 589 38% /'\necho 'tmpfs 10 0 10 0% /run'\necho '/dev/loop1 10 10 0 100% /snap/core/1'\necho '//noa@nas/secret 10 5 5 50% /mnt/nas'\n",
	} {
		write(t, filepath.Join(dir, path), text)
		if strings.HasPrefix(path, "bin/") {
			_ = os.Chmod(filepath.Join(dir, path), 0o700)
		}
	}
	before := read(t, filepath.Join(proc, "stat"))
	script := strings.NewReplacer("/proc/", proc+"/", "/etc/os-release", dir+"/os-release", "PATH=/usr/bin", "PATH="+bin+":/usr/bin").Replace(lookLinux)
	file := filepath.Join(dir, "look.sh")
	write(t, file, script)
	for _, shell := range []string{"sh", "/bin/dash"} {
		if _, err := os.Stat("/bin/dash"); err != nil && shell != "sh" {
			t.Log("no dash here")
			continue
		}
		write(t, filepath.Join(proc, "stat"), before)
		write(t, filepath.Join(proc, "900/stat"), stat("900", "node", "20 10"))
		out, err := testenv.Shell("sh", dir, "exec "+shell+" "+file).CombinedOutput()
		head, body, _ := strings.Cut(string(out), "\n")
		if err != nil || head != "look.sh 1 "+sum(script) || !strings.HasSuffix(body, "\n== end\n") {
			t.Fatalf("%s: %v\n%s", shell, err, out)
		}
		if strings.Contains(body, "nas") {
			t.Error("a disk of the network is in the answer")
		}
		_, text := shown(t, "linux", body)
		hold(t, text,
			`"os":"Debian GNU/Linux 13 (trixie)","machine":{"cpu_pct":25,"memory_used_bytes":1228800000,"memory_total_bytes":4096000000,"uptime_s":3600,"disk_used_pct":38,"cores":2}`,
			`"disks":[{"mount":"/","used_pct":38}]`,
			`"jobs":[{"id":"system:backup-receiver.service","name":"backup-receiver.service","state":"running"},{"id":"system:report.service","name":"report.service","state":"ok","last_exit_code":0},{"id":"system:monthly.service","name":"monthly.service","state":"scheduled"},{"id":"system:distro-thing.service","name":"distro-thing.service","state":"failed","last_exit_code":203}]`,
			`{"id":"app:node:3000","name":"node","kind":"dev","cpu_pct":25,"memory_bytes":204800000,"processes":[{"pid":900,"name":"node","cpu_pct":25,"memory_bytes":204800000}],"ports":[{"port":3000,"scope":"local","address":"127.0.0.1"}]`,
			`{"id":"app:backup-receiver.service","name":"backup-receiver","kind":"service","cpu_pct":0,`, `{"port":8022,"scope":"home","address":"::"}`,
			`{"id":"app:ssh.service","name":"ssh","kind":"system"`, `{"port":53,"scope":"local","address":"127.0.0.53"}`, `"what":"Programs behind some ports"`,
		)
	}
}
