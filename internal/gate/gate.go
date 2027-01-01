// Package gate is the one way out of this Mac. Each command and each connection that can reach another machine is shown to it first,
// and it refuses a machine of never_connect. What it cannot read it refuses too.
package gate

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
)

type CmdResult struct {
	Stdout, Stderr string
	ExitCode       int
	Err            error
}

// Runner asks programs of this Mac, such as "ssh -G" and "tailscale status". Neither connects to another machine.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) CmdResult
}

// ErrBarred is in each refusal of the gate.
var ErrBarred = errors.New("refused by never_connect")

// FindProgram is the one text that Mini Host gives to a shell: it looks for the program $1, also in the folders of the home $2.
const FindProgram = `PATH="$PATH:/opt/homebrew/bin:/usr/local/bin:$2/.local/bin:$2/.orbstack/bin"; command -v "$1"`

// sshOptions are the words after "ssh -o" that Mini Host uses. One with "=" at its end takes a value.
var sshOptions = []string{
	"BatchMode=yes", "IdentitiesOnly=yes", "IdentityFile=", "IdentityAgent=", "PreferredAuthentications=publickey", "StrictHostKeyChecking=yes", "HostKeyAlias=",
	"UserKnownHostsFile=", "GlobalKnownHostsFile=/dev/null", "UpdateHostKeys=no", "ForwardAgent=no", "ForwardX11=no", "ClearAllForwardings=yes", "PermitLocalCommand=no",
	"StrictHostKeyChecking=ask", "LogLevel=ERROR", "RemoteCommand=none", "ProxyCommand=none", "ControlMaster=no", "ControlPath=none", "ConnectTimeout=", "ConnectionAttempts=", "ServerAliveInterval=", "ServerAliveCountMax=",
}

var (
	hostRe  = regexp.MustCompile(`^[0-9A-Za-z:][0-9A-Za-z._:-]*$`)
	loginRe = regexp.MustCompile(`^[0-9A-Za-z_][0-9A-Za-z._-]*$`)
	portRe  = regexp.MustCompile(`^Port=[1-9][0-9]{0,4}$`)
	envRe   = regexp.MustCompile(`^[A-Za-z_][0-9A-Za-z_]*=`)
)

// Host refuses one host as a command or an address has it: a plain name or address, with or without a login, a port and brackets.
func Host(cfg *config.Config, text string) error {
	login, host, ok := strings.Cut(text, "@")
	if !ok {
		login, host = "me", text
	}
	port := "22"
	if h, p, err := net.SplitHostPort(host); err == nil {
		host, port = h, p
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 || !loginRe.MatchString(login) || !hostRe.MatchString(host) {
		return fmt.Errorf("%w: %q is no plain host", ErrBarred, text)
	}
	if err := config.CheckHost(host); err != nil {
		return fmt.Errorf("%w: %w", ErrBarred, err)
	}
	if cfg == nil {
		if ip, err := netip.ParseAddr(host); err == nil && ip.Unmap().IsLoopback() {
			return nil
		}
		return fmt.Errorf("%w: the settings are not read, so nobody knows if %q is one of its machines", ErrBarred, host)
	}
	if to := cfg.BarredIn(host); to != "" {
		return fmt.Errorf("%w: %q stands for %s", ErrBarred, text, to)
	}
	return nil
}

// URL is Host for the host of an address.
func URL(cfg *config.Config, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("%w: the address cannot be read", ErrBarred)
	}
	return Host(cfg, u.Hostname())
}

// Dialer looks at the address once more after the name was resolved and before the connection starts.
func Dialer(cfg *config.Config) *net.Dialer {
	return Guarded(func(ip netip.Addr) bool { return Host(cfg, ip.WithZone("").String()) != nil })
}

// Guarded is Dialer for a caller that knows more addresses than the settings have.
func Guarded(barred func(netip.Addr) bool) *net.Dialer {
	return &net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		if ap, err := netip.ParseAddrPort(address); err != nil || barred(ap.Addr()) {
			return errors.New("refused to connect to an isolated host")
		}
		return nil
	}}
}

// Get is a GET that asks the gate, follows no redirect and gives up after 5 seconds. The caller closes the body.
func Get(cfg *config.Config, req *http.Request) (*http.Response, error) {
	if err := URL(cfg, req.URL.String()); err != nil {
		return nil, err
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext, tr.DisableKeepAlives = Dialer(cfg).DialContext, true
	c := &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return c.Do(req)
}

// Cmd refuses a command that reaches a machine of never_connect. Of env, a shell, ssh and runnerpool it takes only the forms that Mini Host uses itself.
func Cmd(ctx context.Context, cfg *config.Config, ask Runner, name string, args ...string) error {
	name, args, err := inner(name, args)
	if err != nil {
		return err
	}
	each := func(hosts []string) error {
		if cfg == nil {
			return fmt.Errorf("%w: the settings are not read", ErrBarred)
		}
		for _, h := range hosts {
			if err := Host(cfg, h); err != nil {
				return err
			}
		}
		return nil
	}
	is := func(script string) bool { return cfg != nil && cfg.Tool(script) != "" && name == cfg.Tool(script) }
	switch base := strings.ToLower(filepath.Base(name)); {
	case is("tailnet"):
		return each(args)
	case base == "tailscale-admin" || is("tailscale_admin"):
		if len(args) > 0 && (args[0] == "set-ip" || args[0] == "delete-device") {
			return each(args[1:])
		}
	case base == "ssh":
		return sshCall(ctx, cfg, ask, args)
	case base == "ping" || base == "tailscale" && slices.Contains(args, "ping"):
		return each(args[max(0, len(args)-1):])
	case base == "runnerpool":
		return runnerpool(ctx, cfg, ask, args)
	case strings.HasPrefix(base, "python") && len(args) > 2 && args[0] == "-c":
		return each(args[2:]) // the reader of the router
	case slices.Contains([]string{"scp", "sftp", "rsync", "mosh", "telnet", "nc", "curl", "wget", "dig", "host", "nslookup", "traceroute"}, base):
		return fmt.Errorf("%w: nobody taught the gate to read the hosts of %s", ErrBarred, base)
	default: // a program that nobody told the gate about still gets no barred address
		for _, a := range args {
			if _, value, ok := strings.Cut(a, "="); ok && strings.HasPrefix(a, "-") {
				a = value
			}
			at := a
			if u, err := url.Parse(a); err == nil && u.Host != "" {
				at = u.Hostname()
			} else {
				if h, _, err := net.SplitHostPort(a); err == nil {
					at = h
				}
				if _, err := netip.ParseAddr(at); err != nil {
					continue
				}
			}
			if Host(cfg, at) != nil {
				return fmt.Errorf("%w: %s gets the address of a barred machine", ErrBarred, base)
			}
		}
	}
	return nil
}

// inner is the command behind "env NAME=value" and the script behind a shell.
func inner(name string, args []string) (string, []string, error) {
	switch base := strings.ToLower(filepath.Base(name)); base {
	case "env":
		for len(args) > 0 && envRe.MatchString(args[0]) {
			args = args[1:]
		}
		if len(args) > 0 && !strings.HasPrefix(args[0], "-") && !strings.Contains(args[0], "=") {
			return inner(args[0], args[1:])
		}
		return "", nil, form(base, args)
	case "sh", "bash", "zsh":
		if len(args) > 1 && args[0] == "-c" && args[1] == FindProgram {
			return name, args[2:], nil
		}
		if len(args) == 0 || strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[0], "+") {
			return "", nil, form(base, args)
		}
		return args[0], args[1:], nil
	}
	return name, args, nil
}

func form(name string, args []string) error {
	return fmt.Errorf("%w: Mini Host does not use %s with %q", ErrBarred, name, args)
}

// sshCall reads the machine and the login of a call of ssh. "ssh -G" only prints.
func sshCall(ctx context.Context, cfg *config.Config, ask Runner, args []string) error {
	if len(args) > 0 && args[0] == "-G" {
		return nil
	}
	user, noFile, rest := "", false, args
	for len(rest) > 1 && strings.HasPrefix(rest[0], "-") {
		switch flag, value := rest[0], rest[1]; {
		case flag == "--":
			return sshTo(ctx, cfg, ask, value, user, noFile)
		case flag == "-T":
			rest = rest[1:]
			continue
		case flag == "-l" && loginRe.MatchString(value):
			user = value
		case flag == "-F" && value == "none":
			noFile = true
		case flag == "-o" && portRe.MatchString(value):
		case flag == "-o" && slices.ContainsFunc(sshOptions, func(o string) bool { return value == o || strings.HasSuffix(o, "=") && strings.HasPrefix(value, o) }):
		default:
			return form("ssh", rest[:2])
		}
		rest = rest[2:]
	}
	if len(rest) == 0 {
		return form("ssh", args)
	}
	return sshTo(ctx, cfg, ask, rest[0], user, noFile)
}

// sshTo follows the ssh config to the machine, and over each one on the way.
func sshTo(ctx context.Context, cfg *config.Config, ask Runner, to, user string, noFile bool) error {
	if cfg == nil || ask == nil {
		return fmt.Errorf("%w: without the settings nobody knows where ssh goes", ErrBarred)
	}
	if err := Host(cfg, to); err != nil || noFile {
		return err
	}
	if login, host, ok := strings.Cut(to, "@"); ok {
		if user != "" {
			return form("ssh", []string{"-l", user, to})
		}
		user, to = login, host
	}
	if _, err := CheckNew(ctx, ask, cfg, config.DeviceSpec{ID: to, SSHAlias: to, SSHUser: user}); err != nil {
		return fmt.Errorf("%w: %w", ErrBarred, err)
	}
	return nil
}

// runnerpool goes to its hub, and with "node add" over ssh to the new machine. The verb and the machine come first, then the options.
func runnerpool(ctx context.Context, cfg *config.Config, ask Runner, args []string) error {
	if cfg == nil {
		return fmt.Errorf("%w: the settings are not read", ErrBarred)
	}
	var err error
	rest := args
	switch {
	case len(args) > 0 && args[0] == "nodes":
		rest = args[1:]
	case len(args) > 1 && args[0] == "node" && args[1] == "ls":
		rest = args[2:]
	case len(args) > 2 && args[0] == "node" && args[1] == "add":
		rest, err = args[3:], sshTo(ctx, cfg, ask, args[2], "", false)
	case len(args) > 2 && args[0] == "node" && slices.Contains([]string{"drain", "resume", "rm"}, args[1]):
		rest, err = args[3:], Host(cfg, args[2])
	default:
		return form("runnerpool", args)
	}
	for err == nil && len(rest) > 0 {
		switch {
		case rest[0] == "--json":
			rest = rest[1:]
			continue
		case len(rest) > 1 && (rest[0] == "--hub" || rest[0] == "--hub-url"):
			err = URL(cfg, rest[1])
		case len(rest) < 2 || rest[0] != "--tags":
			return form("runnerpool", rest)
		}
		rest = rest[2:]
	}
	return err
}
