// Package fleetkey fetches one SSH private key from local 1Password Connect and
// loads it via stdin into an ephemeral ssh-agent for a single fleet read.
package fleetkey

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
)

const (
	defaultConnectURL = "http://127.0.0.1:8090"
	defaultAgentBin   = "/usr/bin/ssh-agent"
	defaultAddBin     = "/usr/bin/ssh-add"
	tokenFileName     = "fleet-connect-token"
	tokenMaxBytes     = 4096
	keyLifetimeSec    = "30"
	maxUnixSockPath   = 103 // macOS sockaddr_un.sun_path is 104 bytes including NUL
)

// ErrConnectUnavailable reports a transient 1Password Connect outage or timeout,
// as distinct from an explicit refusal from Connect or SSH.
var ErrConnectUnavailable = errors.New("connect unreachable")

// ErrAgentTimeout reports a timeout waiting for the ephemeral ssh-agent socket
// or ssh-add key load, which is transient rather than an explicit refusal.
var ErrAgentTimeout = errors.New("ssh-agent timed out")

// Options configures one ephemeral ssh-agent loaded with a single Connect key.
type Options struct {
	ConnectURL, TokenPath, Home, KeyRef, AgentBin, AddBin, SocketDir string
	Timeout                                                          time.Duration
	MaxBytes                                                         int64
}

// Agent owns an ephemeral ssh-agent process and its private socket directory.
type Agent struct {
	sockPath, dir string
	cmd           *exec.Cmd
	done          chan struct{}
	once          sync.Once
	closeErr      error
}

func (a *Agent) SocketPath() string { return a.sockPath }

func (a *Agent) Close() error {
	if a == nil {
		return nil
	}
	a.once.Do(func() {
		if a.cmd != nil && a.cmd.Process != nil {
			select {
			case <-a.done:
			default:
				_ = syscall.Kill(-a.cmd.Process.Pid, syscall.SIGTERM)
				select {
				case <-a.done:
				case <-time.After(500 * time.Millisecond):
					_ = syscall.Kill(-a.cmd.Process.Pid, syscall.SIGKILL)
					select {
					case <-a.done:
					case <-time.After(500 * time.Millisecond):
					}
				}
			}
		}
		a.closeErr = os.RemoveAll(a.dir)
	})
	return a.closeErr
}

// Start fetches opts.KeyRef from local 1Password Connect, starts a private
// ssh-agent, and loads the key over ssh-add stdin.
func Start(ctx context.Context, opts Options) (*Agent, error) {
	if opts.ConnectURL == "" {
		opts.ConnectURL = defaultConnectURL
	}
	if opts.TokenPath == "" {
		if opts.Home == "" {
			return nil, errors.New("fleet connect token path unavailable")
		}
		opts.TokenPath = filepath.Join(opts.Home, ".config", "minihost", tokenFileName)
	}
	if opts.AgentBin == "" {
		opts.AgentBin = defaultAgentBin
	}
	if opts.AddBin == "" {
		opts.AddBin = defaultAddBin
	}
	if !filepath.IsAbs(opts.AgentBin) || !filepath.IsAbs(opts.AddBin) {
		return nil, errors.New("ssh-agent and ssh-add paths must be absolute")
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 3 * time.Second
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = 64 << 10
	}
	baseURL, err := validateLoopbackURL(opts.ConnectURL)
	if err != nil {
		return nil, err
	}
	vault, item, field, err := parseKeyRef(opts.KeyRef)
	if err != nil {
		return nil, err
	}
	tok, err := readTokenFile(opts.TokenPath)
	if err != nil {
		return nil, err
	}
	defer clear(tok)
	fetchCtx, cancel := context.WithTimeout(ctx, opts.Timeout)
	keyBytes, err := fetchKey(fetchCtx, baseURL, tok, vault, item, field, opts.MaxBytes)
	cancel()
	if err != nil {
		return nil, err
	}
	defer clear(keyBytes)
	prepared, err := prepareKeyForSSHAdd(keyBytes)
	if err != nil {
		return nil, err
	}
	defer clear(prepared)
	return startAgentAndLoad(ctx, opts.AgentBin, opts.AddBin, opts.SocketDir, prepared)
}

func validateLoopbackURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("invalid connect url")
	}
	addr, err := netip.ParseAddr(u.Hostname())
	if err != nil || !addr.IsLoopback() {
		return nil, errors.New("connect url must use a loopback address")
	}
	u.Path = ""
	return u, nil
}

func parseKeyRef(ref string) (vault, item, field string, err error) {
	rest, ok := strings.CutPrefix(ref, "op://")
	parts := strings.Split(rest, "/")
	if !ok || len(parts) != 3 {
		return "", "", "", errors.New("invalid fleet key ref")
	}
	for _, p := range parts {
		if p == "" || strings.ContainsAny(p, "\"\\") || strings.ContainsFunc(p, unicode.IsControl) {
			return "", "", "", errors.New("invalid fleet key ref")
		}
	}
	return parts[0], parts[1], parts[2], nil
}

func readTokenFile(path string) ([]byte, error) {
	lfi, err := os.Lstat(path)
	if err != nil || lfi.Mode()&os.ModeSymlink != 0 || !lfi.Mode().IsRegular() || lfi.Mode().Perm()&0o177 != 0 {
		return nil, errors.New("fleet connect token file missing, unsafe, or mode too wide")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("fleet connect token file missing or unreadable")
	}
	defer f.Close()
	ffi, err := f.Stat()
	if err != nil || !os.SameFile(lfi, ffi) || !ffi.Mode().IsRegular() || ffi.Mode().Perm()&0o177 != 0 {
		return nil, errors.New("fleet connect token file changed or mode too wide")
	}
	b, err := io.ReadAll(io.LimitReader(f, tokenMaxBytes+1))
	defer clear(b)
	if err != nil || len(b) > tokenMaxBytes {
		return nil, errors.New("fleet connect token file invalid size")
	}
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) == 0 || bytes.ContainsAny(trimmed, "\r\n") {
		return nil, errors.New("fleet connect token file empty or malformed")
	}
	return append([]byte(nil), trimmed...), nil
}

func uniqueID(body []byte, kind string, match func(id, name, title string) (string, bool)) (string, error) {
	var rows []struct{ ID, Name, Title string }
	if json.Unmarshal(body, &rows) != nil {
		return "", fmt.Errorf("connect %s list invalid", kind)
	}
	found := ""
	for _, r := range rows {
		if id, ok := match(r.ID, r.Name, r.Title); ok {
			if found != "" || id == "" {
				return "", fmt.Errorf("connect %s match ambiguous", kind)
			}
			found = id
		}
	}
	if found == "" {
		return "", fmt.Errorf("connect %s not found", kind)
	}
	return found, nil
}

func fetchKey(ctx context.Context, base *url.URL, tok []byte, vault, item, field string, maxBytes int64) ([]byte, error) {
	tr := &http.Transport{Proxy: nil, DisableKeepAlives: true, DialContext: gate.Dialer(config.InUse()).DialContext}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(pq string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String()+pq, nil)
		if err != nil {
			return nil, errors.New("connect request failed")
		}
		req.Header.Set("Authorization", "Bearer "+string(tok))
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%w", ErrConnectUnavailable)
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			return nil, fmt.Errorf("%w (HTTP %d)", ErrConnectUnavailable, resp.StatusCode)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("connect returned HTTP %d", resp.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		if err != nil {
			clear(b)
			return nil, fmt.Errorf("%w: read failed", ErrConnectUnavailable)
		}
		if int64(len(b)) > maxBytes {
			clear(b)
			return nil, errors.New("connect answer too large")
		}
		return b, nil
	}
	vb, err := get("/v1/vaults")
	if err != nil {
		return nil, err
	}
	defer clear(vb)
	vid, err := uniqueID(vb, "vault", func(id, name, _ string) (string, bool) { return id, name == vault })
	if err != nil {
		return nil, err
	}
	ib, err := get("/v1/vaults/" + url.PathEscape(vid) + "/items?filter=" + url.QueryEscape(fmt.Sprintf(`title eq "%s"`, item)))
	if err != nil {
		return nil, err
	}
	defer clear(ib)
	iid, err := uniqueID(ib, "item", func(id, _, title string) (string, bool) { return id, title == item })
	if err != nil {
		return nil, err
	}
	jb, err := get("/v1/vaults/" + url.PathEscape(vid) + "/items/" + url.PathEscape(iid))
	if err != nil {
		return nil, err
	}
	defer clear(jb)
	var doc struct {
		Fields []struct{ ID, Label, Value string }
	}
	if json.Unmarshal(jb, &doc) != nil {
		return nil, errors.New("connect item invalid")
	}
	matched, count := "", 0
	for _, f := range doc.Fields {
		if strings.EqualFold(f.Label, field) || strings.EqualFold(f.ID, field) {
			matched, count = f.Value, count+1
		}
	}
	if count != 1 || strings.TrimSpace(matched) == "" {
		return nil, errors.New("connect key field missing or ambiguous")
	}
	return []byte(matched), nil
}

// prepareKeyForSSHAdd converts PKCS#8 Ed25519 keys (returned by Connect) into
// OpenSSH v1 format in memory so ssh-add accepts them on stdin.
func prepareKeyForSSHAdd(raw []byte) ([]byte, error) {
	if blk, _ := pem.Decode(raw); blk != nil {
		defer clear(blk.Bytes)
		if blk.Type == "PRIVATE KEY" {
			parsed, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
			if err != nil {
				return nil, errors.New("connect key could not be parsed")
			}
			if priv, ok := parsed.(ed25519.PrivateKey); ok {
				defer clear(priv)
				return marshalOpenSSHEd25519(priv)
			}
		}
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("connect key is empty")
	}
	return append(append([]byte(nil), trimmed...), '\n'), nil
}

func appendSSHStr(dst, s []byte) []byte {
	return append(binary.BigEndian.AppendUint32(dst, uint32(len(s))), s...)
}

func marshalOpenSSHEd25519(priv ed25519.PrivateKey) ([]byte, error) {
	pub := priv.Public().(ed25519.PublicKey)
	var check [4]byte
	if _, err := rand.Read(check[:]); err != nil {
		return nil, errors.New("failed to generate key check bytes")
	}
	pubBlob := appendSSHStr(appendSSHStr(nil, []byte("ssh-ed25519")), pub)
	defer clear(pubBlob)
	privBlob := append(append([]byte(nil), check[:]...), check[:]...)
	privBlob = appendSSHStr(appendSSHStr(appendSSHStr(appendSSHStr(privBlob, []byte("ssh-ed25519")), pub), priv), nil)
	for pad := byte(1); len(privBlob)%8 != 0; pad++ {
		privBlob = append(privBlob, pad)
	}
	defer clear(privBlob)
	body := append([]byte(nil), "openssh-key-v1\x00"...)
	body = appendSSHStr(appendSSHStr(appendSSHStr(body, []byte("none")), []byte("none")), nil)
	body = appendSSHStr(appendSSHStr(binary.BigEndian.AppendUint32(body, 1), pubBlob), privBlob)
	defer clear(body)
	return pem.EncodeToMemory(&pem.Block{Type: "OPENSSH PRIVATE KEY", Bytes: body}), nil
}

func startAgentAndLoad(ctx context.Context, agentBin, addBin, sockBase string, keyBytes []byte) (*Agent, error) {
	if sockBase == "" {
		if fi, err := os.Stat("/tmp"); err == nil && fi.IsDir() {
			sockBase = "/tmp"
		}
	}
	dir, err := os.MkdirTemp(sockBase, "mh-a-*")
	if err != nil {
		return nil, errors.New("failed to create private agent directory")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return nil, errors.New("failed to secure private agent directory")
	}
	sockPath := filepath.Join(dir, "a.sock")
	if len(sockPath) > maxUnixSockPath {
		_ = os.RemoveAll(dir)
		return nil, errors.New("ssh-agent socket path exceeds 103-byte limit")
	}
	agentCmd := exec.Command(agentBin, "-D", "-t", keyLifetimeSec, "-a", sockPath)
	agentCmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	agentCmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir}
	agentCmd.Stdout, agentCmd.Stderr = io.Discard, io.Discard
	if err := agentCmd.Start(); err != nil {
		_ = os.RemoveAll(dir)
		return nil, errors.New("ssh-agent failed to start")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = agentCmd.Wait()
	}()
	ag := &Agent{sockPath: sockPath, dir: dir, cmd: agentCmd, done: done}
	if err := waitForSocket(ctx, sockPath, done); err != nil {
		_ = ag.Close()
		return nil, err
	}
	addCmd := exec.Command(addBin, "-t", keyLifetimeSec, "-")
	addCmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	addCmd.Env = []string{"SSH_AUTH_SOCK=" + sockPath, "SSH_ASKPASS_REQUIRE=never", "DISPLAY=", "PATH=/usr/bin:/bin"}
	addCmd.Stdin, addCmd.Stdout, addCmd.Stderr = bytes.NewReader(keyBytes), io.Discard, io.Discard
	if err := addCmd.Start(); err != nil {
		_ = ag.Close()
		return nil, errors.New("ssh-add failed to start")
	}
	addDone := make(chan error, 1)
	go func() { addDone <- addCmd.Wait() }()
	select {
	case err := <-addDone:
		if err != nil {
			_ = ag.Close()
			return nil, errors.New("ssh-add refused key")
		}
	case <-ctx.Done():
		_ = syscall.Kill(-addCmd.Process.Pid, syscall.SIGKILL)
		select {
		case <-addDone:
		case <-time.After(500 * time.Millisecond):
		}
		_ = ag.Close()
		return nil, fmt.Errorf("%w loading key", ErrAgentTimeout)
	}
	return ag, nil
}

func waitForSocket(ctx context.Context, sockPath string, agentDone <-chan struct{}) error {
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	for {
		if fi, err := os.Lstat(sockPath); err == nil && fi.Mode()&os.ModeSocket != 0 {
			return nil
		}
		select {
		case <-agentDone:
			return errors.New("ssh-agent exited before socket was ready")
		case <-ctx.Done():
			return fmt.Errorf("%w before socket was ready", ErrAgentTimeout)
		case <-t.C:
		}
	}
}
