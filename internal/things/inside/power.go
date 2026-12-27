package inside

import (
	"fmt"
	"math"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/consolelabs/minihost/internal/things"
)

var (
	powerLine = regexp.MustCompile(`(?m)^ -(.*?) ?(?:\(id=(\d+)\))?\t(?:(\d+)%; )?(.*)$`)
	remaining = regexp.MustCompile(`; (\d{1,3}):(\d\d) remaining`)
	haltFacts = [][3]string{{"haltlevel", "mac_off_at_charge", "percent"}, {"haltafter", "mac_off_after", "minutes"},
		{"haltremain", "mac_off_at_minutes_left", "minutes"}}
	nutName = regexp.MustCompile(`^\w[\w.-]*(@[\w\[][\w.:\[\]-]*)?$`)
)

func onBattery(yes bool, source string, a answer) things.Fact {
	f := fact("on_battery", yes, "", things.Read, source, a.at, ageNow)
	if yes {
		f.Look = "The power is out, so look at the minutes left and turn off what can wait."
	}
	return f
}

// readUSB finds a UPS on USB. The battery of a laptop is no UPS and is left out.
func readUSB(s *source) {
	const source = "pmset -g batt"
	a, ok := s.get("UPS on USB", "", "/usr/bin/pmset", "-g", "batt")
	if !ok {
		return
	}
	if !strings.Contains(a.out, "Now drawing from '") {
		s.gap("UPS on USB", unclear, "")
	}
	rows := powerLine.FindAllStringSubmatch(a.out, -1)
	if len(rows) != len(regexp.MustCompile(`(?m)^ -`).FindAllString(a.out, -1)) {
		s.gap("UPS on USB", unclear, "")
	}
	upsPower, acPower := strings.Contains(a.out, "from 'UPS Power'"), strings.Contains(a.out, "from 'AC Power'")
	names := map[string]int{}
	for _, m := range rows {
		names[clean(m[1])]++
	}
	for _, m := range rows {
		name := clean(m[1])
		if strings.HasPrefix(name, "InternalBattery") {
			continue
		}
		twin := "" // two with one name: only the number of macOS tells them apart
		if names[name] > 1 {
			twin = "/" + m[2]
		}
		if name == "" {
			name = "UPS"
		}
		t := things.Thing{ID: "ups:usb/" + name + twin, Kind: "ups", Name: name}
		n, err := strconv.Atoi(m[3])
		// 0 is also what stands there for a battery that is not present.
		ok := err == nil && n <= 100 && !strings.Contains(m[4], "present: false") && (n > 0 || strings.Contains(m[4], "present: true"))
		s.put(&t.Facts, ok, "charge of "+name, "macOS does not say it", fact("charge", n, "percent", things.Read, source, a.at, ageNow))
		empties := strings.HasPrefix(m[4], "discharging")
		known := empties || regexp.MustCompile(`^(charg|finishing|AC attached)`).MatchString(m[4])
		why := "macOS does not say it"
		if upsPower && !empties || acPower && empties {
			known, why = false, "macOS says two different things"
		}
		s.put(&t.Facts, known, "if "+name+" is on battery", why, onBattery(empties, source, a))
		// When it charges, the same words mean the time until it is full. 0:00 stands for "not known".
		if r := remaining.FindStringSubmatch(m[4]); r != nil && empties && known {
			h, _ := strconv.Atoi(r[1])
			min, _ := strconv.Atoi(r[2])
			if min += h * 60; min > 0 {
				t.Facts = append(t.Facts, fact("minutes_left", min, "minutes", things.Guess, source, a.at, ageNow))
			}
		}
		s.things = append(s.things, t)
	}
	if len(s.things) == 0 {
		return
	}
	// `-g ups` only says when this Mac turns itself off.
	a, _ = s.get("when this Mac turns itself off", "", "/usr/bin/pmset", "-g", "ups")
	for _, h := range haltFacts {
		if n, ok := number(`(?m)^\s*`+h[0]+`\s+on\s+(\d+)\s*$`, a.out); ok && a.why == "" {
			for i := range s.things {
				s.things[i].Facts = append(s.things[i].Facts, fact(h[1], n, h[2], things.Read, "pmset -g ups", a.at, ageNow))
			}
		}
	}
}

// readNUT asks Network UPS Tools, only when the person gave a name.
func readNUT(s *source) {
	if s.ups == "" {
		return
	}
	if !nutName.MatchString(s.ups) { // it goes to a command line
		s.gap("UPS of Network UPS Tools", "the name is not of the form ups@host", "Write the name again")
		return
	}
	short, _, _ := strings.Cut(s.ups, "@")
	upsc, ok := s.find("UPS "+short, "upsc")
	if upsc == "" && ok {
		s.gap("UPS "+short, "the program upsc is not found", "Install Network UPS Tools")
	}
	if upsc == "" {
		return
	}
	a, ok := s.get("UPS "+short, "Look if Network UPS Tools runs and if the name is right", upsc, s.ups)
	if !ok {
		return
	}
	v := map[string]string{}
	for _, l := range strings.Split(a.out, "\n") {
		if k, val, ok := strings.Cut(l, ": "); ok {
			v[k] = strings.TrimSpace(val)
		}
	}
	t := things.Thing{ID: "ups:nut/" + s.ups, Kind: "ups", Name: short}
	if m := clean(v["ups.model"]); m != "" {
		t.Name = m
	}
	add := func(key, name, unit string, sure things.Sure, per, most float64) {
		n, err := strconv.ParseFloat(v[key], 64)
		if !(n >= 0 && n/per <= most) { // UPS drivers do print such values, NaN too
			err = strconv.ErrRange
			n = 0
		}
		s.put(&t.Facts, err == nil, name+" of "+t.Name, "the UPS does not say it", fact(name, math.Floor(n/per), unit, sure, "upsc "+key, a.at, ageNow))
	}
	add("battery.charge", "charge", "percent", things.Read, 1, 100)
	add("battery.runtime", "minutes_left", "minutes", things.Guess, 60, 30*24*60)
	add("ups.load", "load", "percent", things.Read, 1, 200) // more than 100 is too much load, and real
	status := " " + v["ups.status"] + " "
	ob := strings.Contains(status, " OB ")
	s.put(&t.Facts, ob || strings.Contains(status, " OL "), "if "+t.Name+" is on battery", "the UPS does not say it", onBattery(ob, "upsc ups.status", a))
	readListeners(s, &t, upsc)
	if len(t.Facts) > 0 {
		s.things = append(s.things, t)
	}
}

// readListeners asks which computers listen to the UPS. A computer can listen and hang on the
// wall, so this never says what hangs on it. A loopback address is the computer that runs upsd.
func readListeners(s *source, t *things.Thing, upsc string) {
	what := "which computers listen to " + t.Name
	a, ok := s.get(what, "", upsc, "-c", s.ups)
	if !ok {
		return
	}
	list, far, bad := []string{}, 0, 0
	for _, l := range strings.Split(a.out, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		ip, err := netip.ParseAddr(l)
		ip = ip.Unmap().WithZone("")
		switch {
		case err != nil:
			bad++
		case ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast():
			list = append(list, ip.String())
		default:
			far++
		}
	}
	if bad > 0 {
		s.gap(what, unclear, "")
	}
	if far > 0 {
		s.gap(what, fmt.Sprintf("%d of them have an address outside the home, and Mini Host keeps none of those", far), "")
	}
	if len(list) > 0 || bad+far == 0 { // an empty list means that nobody listens
		slices.Sort(list)
		t.Facts = append(t.Facts, fact("listeners", slices.Compact(list), "", things.Said, "upsc -c", a.at, ageNow))
	}
}
