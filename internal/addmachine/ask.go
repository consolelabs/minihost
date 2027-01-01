package addmachine

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/gate"
)

// Asked is the answer of `minihost add ask`.
type Asked struct {
	SchemaVersion int    `json:"schema_version"`
	Host          string `json:"host"`
	State         string `json:"state"`
	Kind          string `json:"kind"`
	Text          string `json:"text"`
}

// Code is the exit code of `add ask`.
func (a Asked) Code() int { return code(a.State, "known") }

// Ask reads only what the SSH server of a machine tells everybody: its first line. No key and no login is used.
func (e *Env) Ask(ctx context.Context, text string) (Asked, error) {
	a, err := parseHost(text)
	if err != nil {
		return Asked{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res := Asked{SchemaVersion: schemaVersion, Host: text}
	greeting := ""
	ips, err := e.findAddresses(ctx, a.id(), a)
	for _, ip := range ips {
		if greeting, err = e.greeting(ctx, ip, a.Port); err == nil {
			break
		}
	}
	var no failure
	switch {
	case errors.As(err, &no) && no == Barred:
		res.State, res.Text = Barred, e.text(&saved{address: a}, Barred)
	case errors.As(err, &no) && no == NoName:
		res.State, res.Text = NoName, "No machine has the name "+a.Host+"."
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, errNoSSH):
		res.State, res.Text = "no_ssh", a.Host+" is there, but SSH does not answer. On a Mac it is Remote Login in System Settings, under Sharing."
	case err != nil:
		res.State, res.Text = NoAnswer, a.Host+" does not answer. It may sleep."
	default:
		res.State, res.Kind = whatIs(greeting)
		switch {
		case res.State == "other":
			res.Text = a.Host + " answers, but it is no system that Mini Host has a script for."
		case res.Kind == "linux":
			res.Text = a.Host + " is a Linux machine."
		default:
			res.Text = a.Host + " answers over SSH and does not say if it is a Mac or Linux. Adding it finds out."
		}
	}
	return res, nil
}

var errNoSSH = errors.New("no SSH there")

// greeting is the first line of an SSH server. Some lines may stand before it (RFC 4253, 4.2).
func (e *Env) greeting(ctx context.Context, ip netip.Addr, port int) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	conn, err := gate.Dialer(e.Cfg).DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	until, _ := ctx.Deadline()
	_ = conn.SetReadDeadline(until)
	lines := bufio.NewScanner(io.LimitReader(conn, 8<<10))
	for lines.Scan() {
		if strings.HasPrefix(lines.Text(), "SSH-") {
			return lines.Text(), nil
		}
	}
	return "", errNoSSH
}

// whatIs reads the greeting. A Mac and many Linux systems say only OpenSSH, so then the kind stays open.
func whatIs(greeting string) (state, kind string) {
	low := strings.ToLower(greeting)
	if !strings.Contains(low, "openssh") || strings.Contains(low, "windows") || strings.Contains(low, "bsd") {
		return "other", ""
	}
	for _, name := range []string{"ubuntu", "debian", "raspbian"} {
		if strings.Contains(low, name) {
			return "known", "linux"
		}
	}
	return "known", ""
}
