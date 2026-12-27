package found

import (
	"context"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// masked is what macOS gives to a program that may not see hardware addresses.
const masked = "02:00:00:00:00:00"

const mostHost = 63 + len(".local") // a label of DNS

var (
	browseLine = regexp.MustCompile(`^ ?\d?\d:\d\d:\d\d\.\d+ +(Add|Rmv) +[0-9A-Fa-f]+ +(-?\d+) .{20} .{20} (.*\S.*)$`)
	lookupLine = regexp.MustCompile(`^\s*[\d:.]+\s+.+ can be reached at ([^\s-]\S*?\.local)\.?:\d+ \(interface`)
	arpLine    = regexp.MustCompile(`(?m)^\S+ \(([\d.]+)\) at ([0-9A-Fa-f:]+) on (\S+)(.*)$`)
	textWord   = regexp.MustCompile(`(?:\\.|[^ \\])+`)
	escaped    = regexp.MustCompile(`\\(.)`)
	hexByte    = regexp.MustCompile(`\\\\x[0-9A-F]{2}`)
	// unseen signs hide or turn text: control, direction, no width, line ends, empty letters.
	unseen = regexp.MustCompile(`[\p{C}\p{Zl}\p{Zp}\x{34f}\x{115f}\x{1160}\x{2800}\x{3164}\x{ffa0}]`)
	// personal is a mail address, a hardware address in brackets, or a long id.
	personal = regexp.MustCompile(`[^\s@<(]+@[^\s@>)]+\.[^\s@>)]+|\[[0-9A-Fa-f:]{11,17}\]|[-_ ]?[0-9A-Fa-f]{32,}`)
)

// lines leaves out a last line that was cut, and lines that no tool here prints.
func lines(out string) []string {
	all := strings.Split(out, "\n")
	return slices.DeleteFunc(all[:len(all)-1], func(l string) bool { return len(l) > 16<<10 })
}

// parseBrowse gives the names that are still there, each once. It stops when ctx ends.
func parseBrowse(ctx context.Context, out string) []string {
	there, names := map[[2]string]bool{}, map[string]bool{}
	for _, l := range lines(out) {
		if ctx.Err() != nil {
			break
		}
		if m := browseLine.FindStringSubmatch(l); m != nil {
			there[[2]string{m[2], m[3]}] = m[1] == "Add" // by network card and name
		}
	}
	for k, is := range there {
		if is {
			names[k[1]] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// parseLookup gives the host and the few text values that are of use here. Only a
// host under .local passes, so that no question leaves the home.
func parseLookup(out string) (host string, txt map[string]string) {
	txt = map[string]string{}
	for _, l := range lines(out) {
		if m := lookupLine.FindStringSubmatch(l); m != nil {
			// The host becomes an ID: a strange one is refused, for two that look the same.
			if utf8.ValidString(m[1]) && !unseen.MatchString(m[1]) && len(m[1]) <= mostHost {
				host = strings.ToLower(m[1])
			}
			continue
		}
		for _, w := range textWord.FindAllString(hexByte.ReplaceAllString(l, ""), -1) {
			k, v, _ := strings.Cut(escaped.ReplaceAllString(w, "$1"), "=")
			switch k = strings.ToLower(k); k {
			case "model", "manufacturer", "vendor", "md", "fn", "ty", "ca", "ci":
				txt[k] = clean(v)
			}
		}
	}
	return host, txt
}

func parseAddresses(out string) (ips []string) {
	for _, l := range lines(out) {
		for _, w := range strings.Fields(l) {
			if a, err := netip.ParseAddr(w); err == nil && a.Is4() && !a.IsUnspecified() && !a.IsLoopback() && strings.Contains(l, " Add ") {
				ips = add(ips, w)
			}
		}
	}
	return ips
}

func parseARP(out string) (all []*box) {
	// A line with "(incomplete)" is left out: that one did not answer.
	for _, m := range arpLine.FindAllStringSubmatch(strings.Join(lines(out), "\n"), -1) {
		var hw [6]byte
		n, _ := fmt.Sscanf(m[2]+" ", "%x:%x:%x:%x:%x:%x ", &hw[0], &hw[1], &hw[2], &hw[3], &hw[4], &hw[5])
		if _, err := netip.ParseAddr(m[1]); err == nil && n == 6 && hw[0]&1 == 0 { // odd is a group address
			b := &box{ips: []string{m[1]}, table: []string{m[1]}, macs: []string{net.HardwareAddr(hw[:]).String()}, own: strings.Contains(m[4], " permanent")}
			if b.macs[0] == masked {
				b.macs = nil
			}
			if b.own && strings.HasPrefix(m[3], "bridge1") {
				b.ips, b.table = nil, nil // inside this Mac, for virtual machines: another Mac has the same one
			}
			all = append(all, b)
		}
	}
	return all
}

// clean makes a text from the network fit to show, without what names a person.
func clean(v string) string {
	v = unseen.ReplaceAllString(strings.ToValidUTF8(v, ""), "")
	r := []rune(strings.TrimSpace(personal.ReplaceAllString(v, "")))
	return string(r[:min(len(r), 80)])
}

func add(list []string, more ...string) []string {
	for _, v := range more {
		if !slices.Contains(list, v) {
			list = append(list, v)
		}
	}
	return list
}
