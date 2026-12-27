package use

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fill writes one line an hour for each day before today, or with last 0 for today too: 400 programs that are always there and 200 that only this day knows.
func (m *mac) fill(t *testing.T, days, last int) {
	t.Helper()
	s, err := open(m.env, m.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.lock.Close()
	for back := days; back >= last; back-- {
		start := dayOf(m.now).AddDate(0, 0, -back)
		names, all := newNames(), []byte{}
		for h := range int64(24) {
			from := start.Unix() + h*3600
			if from+3600 > m.now.Unix() {
				break
			}
			names.forget()
			by := map[string]int64{}
			for i := range 600 {
				name := fmt.Sprintf("a-program-%d", i)
				if i >= 400 {
					name = fmt.Sprintf("one-day-%d-%d", back, i)
				}
				by[name] = int64(i + 1)
			}
			spans := [][2]int64{{from, from + 3600}}
			l := &line{From: from, At: from + 3600, Use: map[string]sum{CPU: {spans, by}, In: {spans, by}, Out: {spans, by}, GPU: {spans, by}}, Disk: map[string][5]int64{dataVolume: {from + 3600, 1 << 40, int64(1000-back) << 20, int64(back) << 20, 0}}}
			all = append(append(all, names.pack(l)...), '\n')
		}
		if err := s.replace(start.Format(time.DateOnly)+ext, all); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAMonthNeedsOnlyDailySums(t *testing.T) {
	m := newMac(t)
	m.fill(t, 70, 1)
	if err := Fold(m.env, m.dir); err != nil {
		t.Fatal(err)
	}
	s := &store{env: m.env, dir: m.dir}
	days, size, _ := s.files()
	if len(days) != 70 || size > 9<<20 {
		t.Errorf("%d days in %d bytes", len(days), size)
	}
	for i, day := range days {
		b, _ := os.ReadFile(filepath.Join(m.dir, day))
		if lines, broken := parse(b); broken > 0 || (len(lines) == 1) != (i <= 70-dayAfter) {
			t.Errorf("%s has %d lines, %d broken", day, len(lines), broken)
		}
	}
	// 62 days ago each program still has its own sum.
	then := dayOf(m.now).AddDate(0, 0, -62)
	for _, k := range []string{CPU, In, Out} {
		u := m.history(t, then, then.AddDate(0, 0, 1)).Use[k]
		if len(u.Programs) != 600 || u.Programs[0] != (Program{"one-day-62-599", 24 * 600}) || u.Percent != 100 {
			t.Errorf("%s of 62 days ago: %d programs, %v %%", k, len(u.Programs), u.Percent)
		}
	}
	m.now = m.now.Add(-9 * time.Hour) // one hour of today, without a sample
	facts, res := m.read(t)
	if all, _ := json.Marshal(res); len(all) > 1<<20 {
		t.Errorf("the answer has %d bytes", len(all))
	}
	var sums []Sum
	if err := json.Unmarshal(facts["use:month network_in_days"].Value, &sums); err != nil || len(sums) != 29 || sums[0] != (Sum{"2026-11-25", 24 * 600 * 601 / 2, 100}) || sums[28].Day != "2026-12-23" {
		t.Errorf("days of the month: %v %v", err, sums)
	}
	var levels []Level
	if err := json.Unmarshal(facts["volume:"+dataVolume+" disk_days"].Value, &levels); err != nil || len(levels) != 29 || levels[28] != (Level{"2026-12-23", 999 << 20, 1 << 20}) {
		t.Errorf("levels of the disk: %v %v", err, levels)
	}
	shown := 0
	for name := range facts {
		if strings.HasSuffix(name, " cpu_time_month") {
			shown++
		}
	}
	if shown != monthMost || string(facts["use:month cpu_time_programs"].Value) != "6200" {
		t.Errorf("%d programs of %s", shown, facts["use:month cpu_time_programs"].Value)
	}
}

// What the page needs to call a month usual: how much was measured, who used the most on a day, and the month before.
func TestAMonthIsComparedWithTheOneBefore(t *testing.T) {
	for _, days := range []int{70, 20} {
		m := newMac(t)
		m.fill(t, days, 1)
		facts, _ := m.read(t)
		var tops []Top
		if err := json.Unmarshal(facts["use:month network_out_top"].Value, &tops); err != nil || len(tops) == 0 || tops[len(tops)-1] != (Top{"2026-12-23", "one-day-1-599", 24 * 600}) {
			t.Errorf("%d days: %v %v", days, err, tops)
		}
		var all []Change
		if err := json.Unmarshal(facts["use:month network_programs"].Value, &all); err != nil || len(all) < monthMost || all[0].Program != "a-program-399" {
			t.Fatalf("%d days: %v %v", days, err, all)
		}
		before, has := facts["use:month network_before_measured"]
		if was := all[0].Before; has != (days == 70) || (was != nil) != has || has && (string(before.Value) != "100" || *was != 2*30*24*400) {
			t.Errorf("%d days: the month before is %s %v", days, before.Value, was)
		}
		if want := map[int]int64{70: 29, 20: 20}[days] * 2 * 24 * 400; all[0].Used != want {
			t.Errorf("%d days: used %d, want %d", days, all[0].Used, want)
		}
	}
}

// The line that brought the names is cut. The next one brings its names again, and one that nobody can read is told.
func TestACutLineTakesNoNameOfALaterOne(t *testing.T) {
	m := newMac(t)
	file := filepath.Join(m.dir, "2026-12-24"+ext)
	start := m.now.Add(-9 * time.Hour)
	for i := range int64(3) {
		m.one(100+i*10, i, i, start)
		m.sample(t)
		if fi, _ := os.Stat(file); i == 1 {
			if err := os.Truncate(file, fi.Size()-20); err != nil {
				t.Fatal(err)
			}
		}
		m.now = m.now.Add(time.Minute)
	}
	if r := m.history(t, m.now.Add(-time.Hour), m.now); r.Broken != 1 || r.Use[CPU].Sum != 10000 || r.Use[CPU].Programs[0].Name != "tool" {
		t.Errorf("%d broken, %+v", r.Broken, r.Use[CPU])
	}
	b, _ := os.ReadFile(file)
	if lines, broken := parse([]byte(strings.ReplaceAll(string(b), `"n":["tool"]`, `"n":[]`))); broken == 0 {
		t.Errorf("a number without a name was read: %d lines", len(lines))
	}
}

// A store of the version before has names in each line. On the day of the update there are two files.
func TestLinesOfTheVersionBefore(t *testing.T) {
	m := newMac(t)
	from := m.now.Add(-10 * time.Minute).Unix()
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := fmt.Sprintf(`{"from":%d,"at":%d,"use":{"cpu_time":{"s":[[%[1]d,%[2]d]],"by":{"tool":7000}}},"disk":{"/":[%[2]d,4096,2048,1024,1]}}`+"\n", from, from+300)
	if err := os.WriteFile(filepath.Join(m.dir, "2026-12-24"+oldExt), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	m.out[4] = "" // the disk of the old line is the only one
	m.one(1, 0, 0, m.now.Add(-9*time.Hour))
	m.sample(t)
	m.now = m.now.Add(time.Minute)
	m.one(3, 0, 0, m.now.Add(-9*time.Hour-time.Minute))
	m.sample(t)
	for range 2 {
		r := m.history(t, m.now.Add(-time.Hour), m.now)
		if r.Broken != 0 || r.Use[CPU].Sum != 9000 || len(r.Use[CPU].Programs) != 1 || r.Disk["/"] != [5]int64{from + 300, 4096, 2048, 1024, 1} {
			t.Errorf("%d broken, %+v, disk %v", r.Broken, r.Use[CPU], r.Disk["/"])
		}
		for _, name := range []string{"2026-12-24" + oldExt, "2026-12-24" + ext} {
			if err := (&store{env: m.env, dir: m.dir}).fold(name, false); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// The sum of a whole day comes from another time zone. It counts for the day that holds most of it.
func TestADayFromAnotherTimeZone(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, cet)
	l := &line{From: start.Unix(), At: start.AddDate(0, 0, 1).Unix()}
	for _, hours := range []int{-9, 1, 9} {
		if got := l.localDay(time.FixedZone("", hours*3600)).Format(time.DateOnly); got != "2026-12-01" {
			t.Errorf("%d hours: %s", hours, got)
		}
	}
}

// 600 programs a day, 200 of them new, and each uses all four counters until now. Nothing is left out for it.
func TestTheAnswerStaysUnder1MB(t *testing.T) {
	m := newMac(t)
	m.fill(t, 40, 0)
	facts, res := m.read(t)
	all, _ := json.Marshal(res)
	if len(all) > 1<<20 {
		t.Errorf("the answer has %d bytes", len(all))
	}
	for r, want := range map[string]int{"hour": 600, "day": 800} {
		for _, counter := range []string{CPU, In, Out, GPU} {
			var total, sum float64
			var others [][2]any
			_ = json.Unmarshal(facts["use:"+r+" "+counter].Value, &total)
			if err := json.Unmarshal(facts["use:"+r+" "+counter+"_others"].Value, &others); err != nil {
				t.Fatal(err)
			}
			own := 0
			for name, f := range facts {
				if strings.HasPrefix(name, "program:") && strings.HasSuffix(name, " "+counter+"_"+r) {
					var v float64
					_ = json.Unmarshal(f.Value, &v)
					own, sum = own+1, sum+v
				}
			}
			for _, o := range others {
				sum += o[1].(float64)
			}
			if own != ownFacts || own+len(others) != want || sum < total*0.999999 || sum > total*1.000001 || total == 0 {
				t.Errorf("%s %s: %d programs with a box and %d without, sum %v of %v", r, counter, own, len(others), sum, total)
			}
		}
	}
}

// A step back: the version before lists <day>.jsonl and makes these days small. It must not find a file that it cannot read.
func TestTheVersionBeforeFindsNoNewFile(t *testing.T) {
	m := newMac(t)
	old := filepath.Join(m.dir, "2026-12-24"+oldExt)
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf(`{"from":%d,"at":%[1]d,"disk":{"/":[%[1]d,4096,2048,1024,1]}}`+"\n", m.now.Unix()-60)
	if err := os.WriteFile(old, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	m.sample(t)
	m.now = m.now.AddDate(0, 0, 3)
	m.sample(t)
	if err := Fold(m.env, m.dir); err != nil {
		t.Fatal(err)
	}
	es, _ := os.ReadDir(m.dir)
	found := 0
	for _, e := range es {
		_, isNoOld := time.Parse(time.DateOnly+".jsonl", e.Name())
		if isNoOld == nil && e.Name() != filepath.Base(old) {
			t.Errorf("the version before finds %s", e.Name())
		}
		if strings.HasSuffix(e.Name(), ext) {
			found++
		}
	}
	if b, _ := os.ReadFile(old); string(b) != line || found != 2 {
		t.Errorf("%d new files, the old one is %q", found, b)
	}
}

// The version before could write a day of more than all of the store has now. It is read and made small, and no older day goes for it.
func TestALargeOldDayIsKept(t *testing.T) {
	m := newMac(t)
	m.one(1, 1, 1, m.now.Add(-time.Hour))
	m.sample(t)
	total := int64(0)
	for back := 3; back <= 8; back++ {
		at, n := dayOf(m.now).AddDate(0, 0, -back).Unix(), int64(1)
		if back == 5 {
			n = 288
		}
		by, b := map[string]int64{}, strings.Builder{}
		for i := range 900 {
			by[fmt.Sprintf("%s-%d", strings.Repeat("n", 55), i)] = 1
		}
		raw, _ := json.Marshal(by)
		for i := range n {
			fmt.Fprintf(&b, `{"from":%d,"at":%d,"use":{"cpu_time":{"s":[[%[1]d,%[2]d]],"by":%s}}}`+"\n", at+i*60, at+i*60+60, raw)
			total += 900
		}
		if back == 5 && b.Len() <= maxStore {
			t.Fatalf("the large day has only %d bytes", b.Len())
		}
		if err := os.WriteFile(filepath.Join(m.dir, time.Unix(at, 0).In(cet).Format(time.DateOnly)+oldExt), []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m.now = m.now.Add(time.Minute)
	m.sample(t)
	s := &store{env: m.env, dir: m.dir}
	files, size, _ := s.files()
	if got := m.history(t, m.now.AddDate(0, 0, -20), m.now).Use[CPU].Sum; got != total || len(files) != 7 || size > maxStore {
		t.Errorf("the sum was %d and is %d, %d files, %d bytes", total, got, len(files), size)
	}
}

// Damage from outside, in the line that brought the names, costs at most the hour of that line.
func TestADamagedLineCostsItsHour(t *testing.T) {
	m := newMac(t)
	start := m.now
	for i := int64(0); m.now.Before(start.Add(5 * time.Hour)); i++ {
		m.one(100+i, i, i, start.Add(-9*time.Hour))
		m.sample(t)
		m.now = m.now.Add(5 * time.Minute)
	}
	file := filepath.Join(m.dir, FileOf(start))
	b, _ := os.ReadFile(file)
	before := m.history(t, start.Add(-time.Hour), m.now).Use[CPU].Sum
	lines, hit := strings.SplitAfter(string(b), "\n"), 0
	for i, l := range lines {
		if strings.Contains(l, `"tool"`) {
			if hit++; hit == 2 {
				lines[i] = "x" + l
			}
		}
	}
	if err := os.WriteFile(file, []byte(strings.Join(lines, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	r := m.history(t, start.Add(-time.Hour), m.now)
	if lost := before - r.Use[CPU].Sum; hit != 5 || lost <= 0 || lost > 12000 || r.Broken == 0 {
		t.Errorf("the name stands %d times, %d of %d ms are lost, %d broken", hit, lost, before, r.Broken)
	}
	// The next sample goes on after the damage.
	m.one(1000, 0, 0, start.Add(-9*time.Hour))
	m.sample(t)
	if again := m.history(t, start.Add(-time.Hour), m.now); again.Broken != r.Broken || again.Use[CPU].Programs[0].Name != "tool" {
		t.Errorf("%d broken, then %d", r.Broken, again.Broken)
	}
}
