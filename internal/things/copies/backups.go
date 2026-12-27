package copies

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/things"
)

// oneCopy is one backup tool in one place. A zero time was not read.
type oneCopy struct {
	machine, place, tool            string
	source, placeSource, testSource string
	placeSure                       things.Sure
	limit                           time.Duration
	good, failed, tested            time.Time
	partial, passed                 bool // the newest good one left something out; the last test passed
}

var (
	diskKind  = regexp.MustCompile(`(?m)^Kind\s*: (Local|Network)\s*$`)
	diskMount = regexp.MustCompile(`(?m)^Mount Point\s*: (.+?)\s*$`)
	backupDir = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}-\d{6})(\.backup)?$`)
)

func (r Reader) timeMachine(l look) (f found) {
	res, why := l.run(5*time.Second, "/usr/bin/tmutil", "destinationinfo")
	places := map[string]bool{}
	for _, m := range diskKind.FindAllStringSubmatch(res.Stdout, -1) {
		places[map[string]string{"Local": Itself, "Network": Home}[m[1]]] = true
	}
	if len(places) == 0 {
		if strings.Contains(res.Stdout+res.Stderr, "No destinations configured") {
			return f
		}
		why = cmp.Or(why, broken)
	}
	if why != "" {
		f.gap(gapTM, why, "")
		return f
	}
	for _, p := range []string{Itself, Home} {
		if places[p] {
			f.copies = append(f.copies, oneCopy{machine: r.this(), place: p, placeSure: things.Guess,
				placeSource: "tmutil destinationinfo", tool: "Time Machine", source: "tmutil latestbackup", limit: r.TMLimit})
		}
	}
	at, why, right := l.lastBackup(len(places))
	if why != "" {
		f.gap("Time of the last Time Machine backup", why, right)
	} else {
		f.copies[0].good = at
	}
	return f
}

// LastTimeMachine is the time of the last Time Machine backup of this Mac, or why it could not be read.
// `minihost node status` tells it to the main Mac of the home.
func LastTimeMachine(ctx context.Context, env things.Env) (at time.Time, why string) {
	f := Reader{}.timeMachine(look{ctx: ctx, env: env, now: env.Now()})
	if len(f.gaps) > 0 {
		return at, f.gaps[0].Why
	} else if len(f.copies) == 0 {
		return at, "Time Machine has no disk to save to"
	}
	return f.copies[0].good, ""
}

// TimeMachineDisks gives the folder of each connected disk that Time Machine writes to, and a sentence when the last backup is too old.
// No sentence also when macOS does not tell its time. ok is false when macOS did not name the disks.
// shortcut: macOS tells no reader that a backup failed, so a failed one shows when it is too old. Read it when macOS has a way.
func TimeMachineDisks(ctx context.Context, env things.Env) (mounts []string, late string, ok bool) {
	l := look{ctx: ctx, env: env, now: env.Now()}
	res, why := l.run(5*time.Second, "/usr/bin/tmutil", "destinationinfo")
	for _, m := range diskMount.FindAllStringSubmatch(res.Stdout, -1) {
		mounts = append(mounts, m[1])
	}
	if len(mounts) == 0 {
		return nil, "", why == "" || strings.Contains(res.Stdout+res.Stderr, "No destinations configured")
	}
	if at, why, _ := l.lastBackup(len(diskKind.FindAllString(res.Stdout, -1))); why == "" && l.now.Sub(at) > defaultLimit {
		late = "The last backup is " + age(l.now.Sub(at)) + " old"
	}
	return mounts, late, true
}

func (l look) lastBackup(places int) (at time.Time, why, right string) {
	if places > 1 {
		return at, "It has more than one place, and macOS does not say which one the last backup went to", ""
	}
	res, why := l.run(15*time.Second, "/usr/bin/tmutil", "latestbackup")
	m := backupDir.FindStringSubmatch(path.Base(strings.TrimSpace(res.Stdout)))
	switch {
	case strings.Contains(res.Stdout+res.Stderr, "Full Disk Access"):
		return at, "macOS shows it only to a program with Full Disk Access", "Full Disk Access"
	case why == slow:
		return at, why, ""
	case why != "" || m == nil:
		return at, "macOS named no backup. The disk can be away, or there is no backup yet", ""
	}
	// shortcut: right for the zone of this Mac now, wrong by the difference when it moved since.
	at, err := time.ParseInLocation("2006-01-02-150405", m[1], time.Local)
	if err != nil || at.After(l.now) {
		return at, "The time in its name cannot be right", ""
	}
	return at, "", ""
}

// restic reads the log of one backup job. A log that cannot be read leaves the
// copy there without a time: the caller told us that it exists.
func (r Reader) restic(l look, c Copy) (f found) {
	tool := cmp.Or(clean(c.Name), "restic")
	if c.Place != Itself && c.Place != Home && c.Place != Far {
		f.gap("Backup "+tool, "Its place is not itself, home or far", "")
		return f
	}
	one := oneCopy{machine: cmp.Or(c.Machine, r.this()), place: c.Place, placeSure: things.Told,
		placeSource: "told to Mini Host", tool: tool, source: "log " + short(c.Log, l.env.Home), limit: c.Limit}
	if text, why, right := l.file(c.Log); why != "" {
		f.gap("Log of the backup "+tool, why, right)
	} else if why := one.readLog(text, l.now); why != "" {
		f.gap("Log of the backup "+tool, why, "")
	}
	if c.Test != "" {
		one.testSource = "test file " + short(c.Test, l.env.Home)
		if text, why, right := l.file(c.Test); why != "" {
			f.gap("Test of the backup "+tool, why, right)
		} else if why := one.readTest(text, l.now); why != "" {
			f.gap("Test of the backup "+tool, why, "")
		}
	}
	f.copies = []oneCopy{one}
	return f
}

var (
	stamped = regexp.MustCompile(`^\[(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}[+-]\d{4})\] (.*)$`)
	jobOK   = regexp.MustCompile(`^OK(?:-with-forget-fail)? snapshot=\S+ .*\bbackup_rc=(\d+) pre_failed=(\d+)`)
)

// readLog finds the last good and the last failed backup in the log of
// tools/mac-backup or in the output of `restic backup --json`.
// shortcut: a failure in `restic --json` has no time, so only the age of the last
// good one shows it, until the job writes a line with a time.
func (o *oneCopy) readLog(text string, now time.Time) (why string) {
	ahead, errorsBefore := false, false
	for _, line := range strings.Split(text, "\n") {
		var at time.Time
		good, partial, failed := false, false, false
		if m := stamped.FindStringSubmatch(line); m != nil {
			at, _ = time.Parse("2006-01-02T15:04:05-0700", m[1])
			if ok := jobOK.FindStringSubmatch(m[2]); ok != nil {
				good, partial = true, ok[1] != "0" || ok[2] != "0"
			}
			failed = strings.HasPrefix(m[2], "FAIL:") || strings.HasPrefix(m[2], "restic backup FAILED")
		} else if strings.HasPrefix(line, "{") {
			var m struct {
				Type     string    `json:"message_type"`
				End      time.Time `json:"backup_end"`
				Snapshot string    `json:"snapshot_id"`
				DryRun   bool      `json:"dry_run"`
			}
			if json.Unmarshal([]byte(line), &m) != nil || m.Type != "summary" {
				errorsBefore = errorsBefore || m.Type == "error"
				continue
			}
			at, good, partial = m.End, m.Snapshot != "" && !m.DryRun, errorsBefore
			errorsBefore = false
		}
		switch {
		case at.IsZero() || !good && !failed:
		case at.After(now):
			ahead = true
		case failed:
			o.failed = at
		case !at.Before(o.good):
			o.good, o.partial = at, partial
		}
	}
	if ahead {
		return "Some of its times are ahead of the clock of this Mac and were left out"
	}
	if o.good.IsZero() && o.failed.IsZero() {
		return "No line in it says that a backup ended"
	}
	return ""
}

// readTest takes the newest line with a date first and PASS or FAIL, in a table or
// not. A person writes this file, so a newer line that is not clear is a gap: the
// older result is not the last one. On the same day a FAIL counts more.
func (o *oneCopy) readTest(text string, now time.Time) (why string) {
	var unclear time.Time
	noDate := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimLeft(line, " \t-+*>#")
		cells := strings.Fields(line)
		row, table := strings.CutPrefix(line, "|")
		if table {
			cells = strings.Split(row, "|")
		}
		if len(cells) == 0 {
			continue
		}
		pass, fail := false, false
		for _, c := range cells[1:] {
			c = strings.Trim(c, " \t\r*_`")
			pass, fail = pass || c == "PASS", fail || strings.HasPrefix(c, "FAIL")
		}
		first := strings.Trim(cells[0], " \t*_`")
		at, err := time.ParseInLocation("2006-01-02", first[:min(len(first), 10)], time.Local)
		switch {
		case err != nil || at.After(now): // without a result it is a title, a text or a plan
			noDate = noDate || (pass || fail) && (table || first != "" && first[0] >= '0' && first[0] <= '9')
		case pass == fail:
			if at.After(unclear) {
				unclear = at
			}
		case !at.Before(o.tested):
			o.passed = pass && (o.passed || !at.Equal(o.tested))
			o.tested = at
		}
	}
	switch {
	case noDate:
		why = "A line with PASS or FAIL has no date that can be right, so the last test is not known"
	case unclear.After(o.tested) || o.passed && unclear.Equal(o.tested):
		why = "The newest line does not say clearly PASS or FAIL"
	case o.tested.IsZero():
		why = "No line has a date and PASS or FAIL"
	default:
		return ""
	}
	o.tested = time.Time{}
	return why
}

// copyThings makes one thing for each machine and place. When two tools save to
// the same place the newest good one speaks. The facts of the others stay there
// under their own names, for example restic_last_good, so an old one is not hidden.
func copyThings(all []oneCopy, now time.Time) (out []things.Thing) {
	sort.SliceStable(all, func(i, j int) bool { return all[i].good.After(all[j].good) })
	l, at, used := look{now: now}, map[string]int{}, map[string]bool{}
	for _, c := range all {
		id := copyID(c.machine, c.place)
		i, there := at[id]
		if !there {
			at[id] = len(out)
			out = append(out, things.Thing{ID: id, Kind: "copy", Name: c.tool, Facts: append(c.timeFacts(l),
				l.fact("machine", c.machine, things.Told, "told to Mini Host"),
				l.fact("place", c.place, c.placeSure, c.placeSource))})
			continue
		}
		tool := strings.ReplaceAll(strings.ToLower(c.tool), " ", "_")
		for n, name := 2, tool; used[id+tool]; n++ {
			tool = fmt.Sprintf("%s_%d", name, n)
		}
		used[id+tool] = true
		for _, f := range c.timeFacts(l) {
			f.Name = tool + "_" + f.Name
			out[i].Facts = append(out[i].Facts, f)
		}
	}
	return out
}

func copyID(machine, place string) string { return "copy:" + machine + ":" + place }

// timeFacts has only what was read.
func (o oneCopy) timeFacts(l look) (facts []things.Fact) {
	add := func(name string, value any, sentence string) {
		f := l.fact(name, value, things.Read, o.source)
		f.Look = sentence
		facts = append(facts, f)
	}
	if !o.good.IsZero() {
		sentence := ""
		if old := l.now.Sub(o.good); old > cmp.Or(o.limit, defaultLimit) {
			sentence = "The last good copy is " + age(old) + " old. Check that its disk is there, then run the backup once."
		}
		add("last_good", o.good.Format(time.RFC3339), sentence)
	}
	if o.partial {
		add("complete", false, "The last copy left something out. Open its log to see what is missing.")
	}
	if o.failed.After(o.good) {
		add("last_failed", o.failed.Format(time.RFC3339), "The last backup failed "+age(l.now.Sub(o.failed))+" ago. Open its log to see why.")
	}
	if !o.tested.IsZero() {
		sentence := ""
		if !o.passed {
			sentence = "The last test of this copy failed, " + age(l.now.Sub(o.tested)) + " ago. Run the test again before you trust it."
		}
		add("tested", o.passed, sentence)
		f := &facts[len(facts)-1]
		f.Source, f.At, f.MaxAge = o.testSource, o.tested, testedAge
	}
	return facts
}

func age(d time.Duration) string {
	switch {
	case d >= 2*day:
		return fmt.Sprintf("%d days", d/day)
	case d >= 2*time.Hour:
		return fmt.Sprintf("%d hours", d/time.Hour)
	}
	return "less than 2 hours"
}

// Empty is a place where a machine has no copy that Mini Host knows.
type Empty struct {
	Machine string      // ID of the machine thing
	Place   string      // Itself, Home or Far
	Sure    things.Sure // Told: counted from what the caller gave, "None". Guess: not all was read, "Not read"
}

// Empty counts the places without a copy. A copy whose log could not be read, or
// that never worked, is there and speaks for itself, so its place is not empty.
func (r Reader) Empty(res things.Result, machines []things.Thing) (out []Empty) {
	have, unread, unnamed := map[string]bool{}, false, false
	for _, t := range res.Things {
		have[t.ID] = true
	}
	for _, g := range res.Gaps {
		unread, unnamed = unread || g.What == gapTM, unnamed || g.What == gapJobs
	}
	for _, m := range machines {
		for _, p := range []string{Itself, Home, Far} {
			sure := things.Told
			if m.ID != r.this() || unread && p != Far || unnamed && p != Itself { // another machine may make copies that nobody here sees
				sure = things.Guess
			}
			if !have[copyID(m.ID, p)] {
				out = append(out, Empty{m.ID, p, sure})
			}
		}
	}
	return out
}
