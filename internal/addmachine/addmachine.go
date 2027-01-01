// Package addmachine lets this Mac read another Mac or Linux machine over SSH, with a key that can run one reading script and nothing else.
//
// On this Mac it keeps the key ~/.ssh/minihost_<id>, and in ~/.local/state/minihost/added the machine with its last answer (<id>.json)
// and its host key (<id>.hosts). On the other machine it puts ~/.minihost/look.sh and one line in ~/.ssh/authorized_keys.
// The design is app/docs/design/OTHER-MACHINES.md.
package addmachine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
)

const schemaVersion = 1

// What a check of a machine can say. All but Ready, NoKey and ScriptOld are also reasons in the answer of `added`.
const (
	Ready         = "ready"
	NoKey         = "no_key"
	NoName        = "no_name"
	NoAnswer      = "no_answer"
	Refused       = "refused"
	HostChanged   = "host_changed"
	ScriptGone    = "script_gone"
	ScriptChanged = "script_changed"
	ScriptOld     = "script_old"
	NotHeld       = "not_held"
	Barred        = "barred"
	BadAnswer     = "bad_answer"
)

// Env is where this package works. Tests give it a made-up home.
type Env struct {
	Cfg  *config.Config
	Run  gate.Runner
	Home string
	Now  func() time.Time

	// The rest is for tests. No flag and no variable of the environment sets it.
	lookup      func(ctx context.Context, host string) ([]netip.Addr, error)
	installArgs []string // more words for the ssh that installs, such as the key of a throwaway server
	readLimit   time.Duration
	barred      func() func(netip.Addr) bool
}

// New is an Env that reads the names of Tailscale when the first address is checked.
func New(cfg *config.Config, run gate.Runner, home string) *Env {
	e := &Env{Cfg: cfg, Run: run, Home: home, Now: time.Now, readLimit: 8 * time.Second}
	e.lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}
	e.barred = sync.OnceValue(func() func(netip.Addr) bool {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		facts, _ := gate.AskClients(ctx, run)
		return cfg.Barred(facts.Peers)
	})
	return e
}

// address is a login on a machine.
type address struct {
	User string `json:"user"`
	Host string `json:"host"`
	Port int    `json:"port"`
}

var (
	userRe = regexp.MustCompile(`^[0-9A-Za-z_][0-9A-Za-z._-]{0,63}$`)
	nameRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,252}$`)
	notID  = regexp.MustCompile(`[^a-z0-9]+`)
)

// parseHost reads host, host:port or [address]:port.
func parseHost(text string) (address, error) {
	a := address{Host: text, Port: 22}
	if host, port, err := net.SplitHostPort(text); err == nil {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return a, fmt.Errorf("%q is no port", port)
		}
		a.Host, a.Port = host, int(n)
	}
	ip, err := netip.ParseAddr(a.Host)
	if (err != nil || ip.Zone() != "") && !nameRe.MatchString(a.Host) {
		return a, fmt.Errorf("%q is no plain name and no address", a.Host)
	}
	return a, config.CheckHost(a.Host)
}

// parseTarget reads user@host or user@host:port.
func parseTarget(text string) (address, error) {
	user, host, ok := strings.Cut(text, "@")
	if !ok || !userRe.MatchString(user) {
		return address{}, fmt.Errorf("%q has to look like noa@kitchen-mac: the user there, then the name of the machine", text)
	}
	a, err := parseHost(host)
	a.User = user
	return a, err
}

func (a address) String() string {
	host := a.Host
	if a.Port != 22 {
		host = net.JoinHostPort(host, strconv.Itoa(a.Port))
	}
	return a.User + "@" + host
}

// label is the first part of the name, or the whole address.
func (a address) label() string {
	if _, err := netip.ParseAddr(a.Host); err == nil {
		return a.Host
	}
	first, _, _ := strings.Cut(a.Host, ".")
	return first
}

// id is a file name made from the host.
func (a address) id() string {
	id := strings.Trim(notID.ReplaceAllString(strings.ToLower(a.label()), "-"), "-")
	return cmp.Or(strings.Trim(id[:min(len(id), 28)], "-"), "machine")
}

// failure is one of the words above, as an error.
type failure string

func (f failure) Error() string { return string(f) }

// findAddresses asks the isolation rules about the name, looks it up, and asks them about each address. Nothing connects before it.
// One barred address is enough to refuse the name.
func (e *Env) findAddresses(ctx context.Context, id string, a address) ([]netip.Addr, error) {
	if e.Cfg == nil || e.Cfg.HostTools == nil && !e.Cfg.NoSettings {
		return nil, failure(Barred) // as `device add`: nobody knows which machines must never be called
	}
	if _, err := e.Cfg.CheckNewDevice(config.DeviceSpec{ID: id, SSHAlias: a.Host}); err != nil {
		return nil, failure(Barred)
	}
	found := []netip.Addr{}
	if ip, err := netip.ParseAddr(a.Host); err == nil {
		found = append(found, ip)
	} else if found, err = e.lookup(ctx, a.Host); err != nil {
		var dns *net.DNSError
		if errors.As(err, &dns) && dns.IsNotFound {
			return nil, failure(NoName)
		}
		return nil, failure(NoAnswer)
	}
	isBarred, good := e.barred(), []netip.Addr{}
	for _, ip := range found {
		ip = ip.Unmap()
		if isBarred(ip) || gate.Host(e.Cfg, ip.WithZone("").String()) != nil {
			return nil, failure(Barred)
		}
		if ip.Zone() == "" && !slices.Contains(good, ip) {
			good = append(good, ip)
		}
	}
	if len(good) == 0 {
		return nil, failure(NoAnswer)
	}
	// IPv4 first: at home it is the one that nearly always works. Two tries are what the time allows.
	slices.SortStableFunc(good, func(a, b netip.Addr) int { return a.BitLen() - b.BitLen() })
	return good[:min(2, len(good))], nil
}

func (e *Env) keyPath(id string) string   { return filepath.Join(e.Home, ".ssh", "minihost_"+id) }
func (e *Env) dir() string                { return filepath.Join(e.Home, ".local", "state", "minihost", "added") }
func (e *Env) hostsPath(id string) string { return filepath.Join(e.dir(), id+".hosts") }
func (e *Env) stamp() string              { return e.Now().UTC().Format(time.RFC3339) }
