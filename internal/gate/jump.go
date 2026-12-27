package gate

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// sshStop is a machine that ssh may go over. A number such as 7 or 1.5 can be an alias, so it is asked, but it need not be a host.
type sshStop struct {
	name, user string
	isNumber   bool
}

var (
	// jumpRe is one jump as "ssh -G" prints it. It puts the last address in brackets, an IPv4 too: admin@[192.0.2.5]:22.
	jumpRe = regexp.MustCompile(`^(?:ssh://)?(?:([^@]*)@)?(?:\[([0-9A-Za-z._:-]+)\]|([0-9A-Za-z._-]+))(?::[0-9]+)?/?$`)
	// notHostRe is what stands right before a host in a command: /dev/tcp/ of bash, or the scheme of an address.
	notHostRe = regexp.MustCompile(`/dev/(tcp|udp)/|[A-Za-z][0-9A-Za-z+.-]*://`)
)

// sshStops gives the machines that these settings of ssh name on the way to an alias, and the whole text of the way, to look for barred ones in it.
// A ProxyCommand can be anything, so each word that can be a host counts as one. A jump that cannot be read is an error.
func sshStops(alias string, set map[string]string) (stops []sshStop, text string, err error) {
	jumps, command := set["proxyjump"], set["proxycommand"]
	if jumps != "" && jumps != "none" {
		for _, jump := range strings.Split(jumps, ",") {
			m := jumpRe.FindStringSubmatch(strings.TrimSpace(jump))
			if m == nil {
				return nil, jumps, fmt.Errorf("cannot tell which machine the ProxyJump %q means", jump)
			}
			stops = append(stops, sshStop{m[2] + m[3], m[1], false})
		}
	}
	if command == "none" {
		return stops, jumps, nil
	}
	// The shell takes quotes and backslashes away, and ssh fills in the rest.
	command = strings.NewReplacer(`"`, "", "'", "", `\`, "", "%%", "%", "%h", set["hostname"], "%n", alias, "%p", set["port"], "%r", set["user"]).Replace(command)
	words := strings.FieldsFunc(notHostRe.ReplaceAllString(command, " "), func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune("._:-@/", c)
	})
	logins := loginsIn(words)
	for _, word := range words {
		users := logins
		if at := strings.LastIndex(word, "@"); at >= 0 {
			users, word = []string{word[:at]}, word[at+1:]
		}
		if user := users[0]; strings.HasPrefix(user, "-") { // -Jnoa@host: where the option ends is not known, so each end counts
			users = slices.Clone(logins)
			for i := 2; i < len(user); i++ {
				users = append(users, strings.TrimLeft(user[i:], "-"))
			}
		}
		word, _, _ = strings.Cut(word, "/") // a path is no host
		hosts, numbers := hostsIn(word)
		for _, user := range users {
			for _, name := range hosts {
				stops = append(stops, sshStop{name, user, false})
			}
			for _, name := range numbers {
				stops = append(stops, sshStop{name, user, true})
			}
		}
	}
	return stops, jumps + " " + command, nil
}

// loginsIn gives the logins that options of ssh in a command name: -l noa, -lnoa, -Tl noa, -o User=noa or -oUser noa. Each can belong to each machine.
func loginsIn(words []string) []string {
	users := []string{""}
	for i, w := range words {
		next := ""
		if i+1 < len(words) {
			next = words[i+1]
		}
		lower := strings.ToLower(w)
		if lower == "user" || lower == "-ouser" {
			users = append(users, next)
		} else if at := strings.Index(w, "l"); at > 0 && strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "--") {
			if rest := w[at+1:]; rest != "" {
				users = append(users, rest)
			} else {
				users = append(users, next)
			}
		}
	}
	return users
}

// hostsIn gives each host that a word of a command can mean: HOST, HOST:PORT, PROXY:HOST:PORT, -JHOST or -4qTJHOST.
// A part that ends in a number is an address, or stands in numbers as well.
func hostsIn(word string) (hosts, numbers []string) {
	words := []string{word}
	if rest, ok := strings.CutPrefix(word, "--"); ok {
		words = []string{rest}
	} else if strings.HasPrefix(word, "-") {
		words = nil
		for i := 2; i < len(word); i++ {
			words = append(words, word[i:])
		}
	}
	for _, w := range words {
		if _, err := netip.ParseAddr(w); err == nil {
			hosts = append(hosts, w)
			continue
		}
		for _, part := range strings.Split(w, ":") {
			ips := oldAddresses(part)
			hosts = append(hosts, ips...)
			if last := part[strings.LastIndex(part, ".")+1:]; len(ips) > 0 || part != "" && strings.Trim(last, "0123456789") == "" {
				numbers = append(numbers, part)
			} else if part != "" {
				hosts = append(hosts, part)
			}
		}
	}
	return hosts, numbers
}

// oldAddresses reads a number the way inet_aton does: 192.517 is 192.0.2.5, 0xc0000205 too. A zero in front can mean base 8 or nothing.
func oldAddresses(text string) (ips []string) {
	parts := strings.Split(text, ".")
	for _, base := range []int{0, 10} {
		var ip uint64
		isAddress := len(parts) <= 4
		for i, p := range parts {
			n, err := strconv.ParseUint(p, base, 32)
			bits := 8
			if i == len(parts)-1 {
				bits = 8 * (5 - len(parts))
			}
			if err != nil || !isAddress || n>>bits != 0 {
				isAddress = false
				break
			}
			ip = ip<<bits | n
		}
		if a := netip.AddrFrom4([4]byte{byte(ip >> 24), byte(ip >> 16), byte(ip >> 8), byte(ip)}).String(); isAddress && !slices.Contains(ips, a) {
			ips = append(ips, a)
		}
	}
	return ips
}
