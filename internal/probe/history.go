package probe

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"
)

const (
	maxRunsPerJob        = 5
	maxStageDayRuns      = 24 * 60 // runs of one step, one a minute for a day
	maxHomelabJSONLBytes = 32 << 20
	runnerLogTailStep    = 64 << 10
	// A Mac with 17 steps every 5 minutes writes about 700 KiB a day.
	maxRunnerLogTailBytes = 4 << 20
)

type JobRunRecord struct {
	Start       string `json:"start"`
	End         string `json:"end,omitempty"`
	Status      string `json:"status"`
	ExitCode    *int   `json:"exit_code"`
	DurationSec *int   `json:"duration_sec,omitempty"`
	Source      string `json:"source"`
}

func statusFromExit(rc *int) string {
	if rc == nil {
		return "unknown"
	}
	if *rc == 0 {
		return "ok"
	}
	return "failed"
}

type stageMeta struct {
	Name    string `json:"name"`
	Runner  string `json:"runner"`
	RC      *int   `json:"rc"`
	LastRun string `json:"last_run"`
	DurSec  *int   `json:"dur_sec"`
	NextDue string `json:"next_due"`
}

var runnerLogRe = regexp.MustCompile(`^\[(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})\] [^:]+: ([A-Za-z0-9_.-]+): (start|done \(rc=(-?\d+)\))$`)

func opaqueLaunchdJobID(stageName string) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(stageName)
	h := sha256.Sum256([]byte(fmt.Sprintf(`["launchd", "local", %s]`, bytes.TrimSpace(b.Bytes()))))
	s := hex.EncodeToString(h[:])
	return "job-" + s[0:8] + "-" + s[8:16] + "-" + s[16:24]
}

func parseFlexTime(raw string) (time.Time, bool) {
	for _, l := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05-0700"} {
		if t, err := time.Parse(l, raw); raw != "" && err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func nextCalendarRun(ivs []CalendarInterval, after time.Time, loc *time.Location) (time.Time, bool) {
	if loc == nil {
		loc = time.Local
	}
	base, best := after.In(loc).Truncate(time.Minute).Add(time.Minute), time.Time{}
	rng := func(p *int, lo, hi int) (int, int) {
		if p != nil {
			return *p, *p
		}
		return lo, hi
	}
	for _, iv := range ivs {
		h0, h1 := rng(iv.Hour, 0, 23)
		m0, m1 := rng(iv.Minute, 0, 59)
		for d := 0; d <= 366; d++ {
			day := time.Date(base.Year(), base.Month(), base.Day()+d, 0, 0, 0, 0, loc)
			dayHit, wdHit := iv.Day != nil && day.Day() == *iv.Day, iv.Weekday != nil && int(day.Weekday()) == (*iv.Weekday%7)
			if (iv.Month != nil && int(day.Month()) != *iv.Month) || ((iv.Day != nil || iv.Weekday != nil) && !dayHit && !wdHit) {
				continue
			}
			for h := h0; h <= h1; h++ {
				for m := m0; m <= m1; m++ {
					if c := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc); !c.Before(base) {
						if u := c.UTC(); best.IsZero() || u.Before(best) {
							best = u
						}
						goto next
					}
				}
			}
		}
	next:
	}
	return best, !best.IsZero()
}

func nextIntervalRun(sec int, anchor, now time.Time) (time.Time, bool) {
	if sec <= 0 || anchor.IsZero() || anchor.After(now.Add(time.Minute)) {
		return time.Time{}, false
	}
	next := anchor.UTC().Add(time.Duration(sec) * time.Second)
	return next, next.After(now)
}

func loadHomelabRunsHistory(r CmdRunner, home string, now time.Time, wanted map[string]string) map[string][]JobRunRecord {
	out := map[string][]JobRunRecord{}
	if home == "" || len(wanted) == 0 {
		return out
	}
	months := []string{now.UTC().Format("2006-01") + ".jsonl"}
	if now.UTC().Day() <= 5 {
		months = append(months, now.UTC().AddDate(0, -1, 0).Format("2006-01")+".jsonl")
	}
	for _, fn := range months {
		p := filepath.Join(home, ".local/state/homelab-runs", fn)
		if checkProtectedReadPath(p) != nil {
			continue
		}
		if _, isOS := r.(*OSRunner); isOS {
			if f, oerr := os.Open(p); oerr == nil {
				if fi, serr := f.Stat(); serr == nil && fi.Size() <= maxHomelabJSONLBytes {
					scanHomelabStream(f, wanted, out)
				}
				_ = f.Close()
			}
		} else if b, err := r.ReadFile(p); err == nil && len(b) <= maxHomelabJSONLBytes {
			scanHomelabStream(bytes.NewReader(b), wanted, out)
		}
	}
	return out
}

func scanHomelabStream(rd io.Reader, wanted map[string]string, out map[string][]JobRunRecord) {
	needle, sc := []byte(`"launchd"`), bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 16<<10), 256<<10)
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.Contains(line, needle) {
			continue
		}
		rc := struct {
			Engine, Job, Status string
			TSStart             string `json:"ts_start"`
			TSEnd               string `json:"ts_end"`
			WallMS              *int64 `json:"wall_ms"`
		}{}
		key, st := "", time.Time{}
		ok := json.Unmarshal(line, &rc) == nil && rc.Engine == "launchd"
		if ok {
			key, ok = wanted[rc.Job]
		}
		if ok {
			st, ok = parseFlexTime(rc.TSStart)
		}
		if !ok {
			continue
		}
		status := map[string]string{"ok": "ok", "fail": "failed"}[rc.Status]
		if status == "" {
			status = "unknown"
		}
		run := JobRunRecord{Start: st.Format(time.RFC3339), Status: status, Source: "homelab-runs"}
		if en, eok := parseFlexTime(rc.TSEnd); eok {
			run.End = en.Format(time.RFC3339)
		}
		if rc.WallMS != nil && *rc.WallMS >= 0 {
			d := int(*rc.WallMS / 1000)
			run.DurationSec = &d
		}
		out[key] = append(out[key], run)
	}
}

func readBoundedTail(r CmdRunner, path string, maxBytes int64) []byte {
	if path == "" || checkProtectedReadPath(path) != nil {
		return nil
	}
	if _, isOS := r.(*OSRunner); isOS {
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		if fi, serr := f.Stat(); serr == nil && fi.Size() > maxBytes {
			_, _ = f.Seek(-maxBytes, io.SeekEnd)
		}
		b, _ := io.ReadAll(io.LimitReader(f, maxBytes))
		return b
	}
	b, err := r.ReadFile(path)
	if err != nil {
		return nil
	}
	if int64(len(b)) > maxBytes {
		return b[int64(len(b))-maxBytes:]
	}
	return b
}

// runnerLogTail reads the end of a runner log back to from. It doubles what it reads until it gets there. first is the
// time of the oldest line it got, and capped says that maxRunnerLogTailBytes stopped it before from.
func runnerLogTail(r CmdRunner, path string, from time.Time, loc *time.Location) (data []byte, first time.Time, capped bool) {
	if loc == nil {
		loc = time.Local
	}
	for n := int64(runnerLogTailStep); ; n *= 2 {
		data = readBoundedTail(r, path, n)
		first = time.Time{}
		for rest := data; len(rest) > 0 && first.IsZero(); {
			var line []byte
			line, rest, _ = bytes.Cut(rest, []byte("\n"))
			if m := runnerLogRe.FindSubmatch(line); m != nil {
				first, _ = time.ParseInLocation("2006-01-02 15:04:05", string(m[1]), loc)
			}
		}
		short := int64(len(data)) >= n && (first.IsZero() || !first.Before(from))
		if !short || n >= maxRunnerLogTailBytes {
			return data, first, short
		}
	}
}

func parseRunnerLogHistory(data []byte, loc *time.Location) map[string][]JobRunRecord {
	if loc == nil {
		loc = time.Local
	}
	out, pending := map[string][]JobRunRecord{}, map[string]time.Time{}
	for _, line := range bytes.Split(data, []byte("\n")) {
		m := runnerLogRe.FindSubmatch(line)
		if m == nil {
			continue
		}
		ts, err := time.ParseInLocation("2006-01-02 15:04:05", string(m[1]), loc)
		if err != nil {
			continue
		}
		stage := string(m[2])
		if string(m[3]) == "start" {
			pending[stage] = ts.UTC()
		} else if st, ok := pending[stage]; ok {
			rc, _ := strconv.Atoi(string(m[4]))
			dur := max(0, int(ts.UTC().Sub(st).Seconds()))
			out[stage] = append(out[stage], JobRunRecord{st.Format(time.RFC3339), ts.UTC().Format(time.RFC3339), statusFromExit(&rc), &rc, &dur, "runner-log"})
			delete(pending, stage)
		}
	}
	return out
}

func mergeRunHistory(records []JobRunRecord, maxRuns int) []JobRunRecord {
	prio := map[string]int{"mini-jobs": 3, "runner-log": 2, "homelab-runs": 1}
	type item struct {
		t, end time.Time
		dur    time.Duration
		r      JobRunRecord
	}
	items := make([]item, 0, len(records))
	for _, rec := range records {
		t, ok := parseFlexTime(rec.Start)
		if !ok {
			continue
		}
		if rec.Status == "" {
			rec.Status = statusFromExit(rec.ExitCode)
		}
		var dur time.Duration
		if rec.DurationSec != nil && *rec.DurationSec > 0 {
			dur = time.Duration(*rec.DurationSec) * time.Second
		}
		end := t.Add(dur)
		if en, eok := parseFlexTime(rec.End); eok && en.After(t) {
			end = en
			if dur == 0 {
				dur = en.Sub(t)
			}
		}
		items = append(items, item{t, end, dur, rec})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].t.Equal(items[j].t) {
			return prio[items[i].r.Source] > prio[items[j].r.Source]
		}
		return items[i].t.Before(items[j].t)
	})
	dedup := make([]item, 0, len(items))
	for _, it := range items {
		if n := len(dedup); n > 0 {
			prev := dedup[n-1]
			overlap := prev.end.After(prev.t) && !it.t.After(prev.end)
			if overlap || it.t.Sub(prev.t) <= max(prev.dur, it.dur)+10*time.Second {
				if prio[it.r.Source] > prio[prev.r.Source] {
					dedup[n-1] = it
				}
				continue
			}
		}
		dedup = append(dedup, it)
	}
	if len(dedup) > maxRuns {
		dedup = dedup[len(dedup)-maxRuns:]
	}
	out := make([]JobRunRecord, len(dedup))
	for i, it := range dedup {
		out[i] = it.r
	}
	return out
}
