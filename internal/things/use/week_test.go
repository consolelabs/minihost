package use

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// work runs the Mac between two times. It takes a sample every 4 minutes, and 1000 bytes come in and 100 go out between two.
func (m *mac) work(t *testing.T, from, to time.Time) {
	in := from.Unix() * 1000 / 240
	for m.now = from; !m.now.After(to); m.now = m.now.Add(4 * time.Minute) {
		m.one(0, in, in/10, from.Add(-time.Hour))
		if _, err := Sample(t.Context(), m.env, m.dir); err != nil && m.now != from {
			t.Fatal(err)
		}
		in += 1000
	}
	m.now = to
}

func TestTheFirstWeek(t *testing.T) {
	m, day := newMac(t), func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, cet) }
	m.work(t, day(22, 9), day(23, 8))
	facts, res := m.read(t)
	// 24 hours are measured on no day: the first began at 9, and today is not over.
	want := map[string]string{
		"use:week first_sample": `"2026-12-22T09:00:00+01:00"`, "use:2026-12-22 network_in": "225000", "use:2026-12-22 network_out": "22500", "use:2026-12-22 network_in_measured": "100",
		"use:2026-12-23 network_in": "120000", "use:2026-12-23 network_in_measured": "100", "program:tool network_in_week": "345000", "program:tool network_out_week": "34500",
	}
	for name, v := range want {
		if got := string(facts[name].Value); got != v {
			t.Errorf("%s is %s and not %s", name, got, v)
		}
	}
	days := 0
	for _, th := range res.Things {
		if _, err := time.Parse("use:"+time.DateOnly, th.ID); err == nil {
			days++
		}
	}
	if days != 2 {
		t.Errorf("%d days, a day without a sample is not there and is no 0", days)
	}

	// A gap: half of the day before is not measured. A file of an older day says that the first week is over.
	m.work(t, day(24, 12), day(25, 0))
	m.now = day(25, 0).Add(time.Minute)
	if err := os.WriteFile(filepath.Join(m.dir, "2026-12-10"+oldExt), fmt.Appendf(nil, `{"from":%d,"at":%d,"use":{"network_in":{"s":[[%[1]d,%[2]d]],"by":{"old":7}}}}`, day(10, 1).Unix(), day(10, 2).Unix()), 0o600); err != nil {
		t.Fatal(err)
	}
	// Only the processor was measured on this day.
	if err := os.WriteFile(filepath.Join(m.dir, "2026-12-20"+oldExt), fmt.Appendf(nil, `{"from":%d,"at":%d,"use":{"%s":{"s":[[%[1]d,%[2]d]],"by":{"old":7}}}}`, day(20, 1).Unix(), day(20, 2).Unix(), CPU), 0o600); err != nil {
		t.Fatal(err)
	}
	facts, _ = m.read(t)
	for name, v := range map[string]string{"use:2026-12-20 network_in": "", "use:2026-12-24 network_in_measured": "50", "use:week first_sample": `"2026-12-10T00:00:00+01:00"`, "program:old network_in_week": "", "use:2026-12-22 network_in_measured": "62.5"} {
		if got := string(facts[name].Value); got != v {
			t.Errorf("%s is %s and not %s", name, got, v)
		}
	}
}

func TestNoWeekWithoutASample(t *testing.T) {
	m := newMac(t)
	if facts, _ := m.read(t); len(facts) != 0 {
		t.Errorf("facts of nothing: %v", facts)
	}
}
