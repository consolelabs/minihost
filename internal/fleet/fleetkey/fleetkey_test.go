package fleetkey

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"go/parser"
	"go/token"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/testenv"
)

const (
	testTokenSentinel = "connect-tok-sentinel-7733"
	testKeySentinel   = "OPENSSH-FAKE-KEY-SENTINEL-8844"
)

func init() {
	switch os.Getenv("FLEETKEY_HELPER_ROLE") {
	case "agent":
		os.Exit(runFakeAgent())
	case "add":
		os.Exit(runFakeAdd())
	}
}

func runFakeAgent() int {
	if rec := os.Getenv("FLEETKEY_AGENT_SEEN_ARGS"); rec != "" {
		_ = os.WriteFile(rec, []byte(strings.Join(os.Args[1:], "\x00")), 0o600)
	}
	var sock, life string
	var hasD bool
	for i := 1; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "-D":
			hasD = true
		case "-t":
			if i+1 < len(os.Args) {
				life = os.Args[i+1]
				i++
			}
		case "-a":
			if i+1 < len(os.Args) {
				sock = os.Args[i+1]
				i++
			}
		}
	}
	if !hasD || life != "30" || sock == "" {
		return 2
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return 3
	}
	defer ln.Close()
	var mu sync.Mutex
	var stored [][]byte
	for {
		c, err := ln.Accept()
		if err != nil {
			return 0
		}
		go func(conn net.Conn) {
			defer conn.Close()
			cmd, err := io.ReadAll(io.LimitReader(conn, 128<<10))
			if err != nil {
				return
			}
			switch {
			case bytes.HasPrefix(cmd, []byte("ADD:")):
				mu.Lock()
				stored = append(stored, bytes.TrimPrefix(cmd, []byte("ADD:")))
				mu.Unlock()
				_, _ = conn.Write([]byte("OK\n"))
			case bytes.Equal(cmd, []byte("COUNT")):
				mu.Lock()
				n := len(stored)
				mu.Unlock()
				_, _ = conn.Write([]byte{byte('0' + n)})
			case bytes.Equal(cmd, []byte("CLEAR")):
				mu.Lock()
				for _, s := range stored {
					clear(s)
				}
				stored = nil
				mu.Unlock()
				_, _ = conn.Write([]byte("OK\n"))
			}
		}(c)
	}
}

func runFakeAdd() int {
	if !slices.Equal(os.Args[1:], []string{"-t", "30", "-"}) {
		return 2
	}
	if msStr := os.Getenv("FLEETKEY_ADD_SLEEP_MS"); msStr != "" {
		if ms, err := strconv.Atoi(msStr); err == nil && ms > 0 {
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
	}
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return 3
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 128<<10))
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return 4
	}
	c, err := net.Dial("unix", sock)
	if err != nil {
		return 5
	}
	defer c.Close()
	_, _ = c.Write(append([]byte("ADD:"), data...))
	if uc, ok := c.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	resp, _ := io.ReadAll(c)
	if strings.TrimSpace(string(resp)) != "OK" {
		return 6
	}
	if rec := os.Getenv("FLEETKEY_ADD_SEEN_ARGS"); rec != "" {
		_ = os.WriteFile(rec, []byte(strings.Join(os.Args[1:], "\x00")), 0o600)
	}
	return 0
}

func writeWrapper(t *testing.T, dir, name, role string, extraEnv ...string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	sb.WriteString("#!/bin/sh\nFLEETKEY_HELPER_ROLE=" + role + " ")
	for _, kv := range extraEnv {
		sb.WriteString(kv + " ")
	}
	sb.WriteString("exec \"" + exe + "\" \"$@\"\n")
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(sb.String()), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

func shortSockDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "mh-t-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

func newMockConnect(t *testing.T, tok, vault, item, field, keyVal string, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != 0 && status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte("denied " + tok + " " + keyVal))
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+tok {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("bad token " + r.Header.Get("Authorization") + " " + keyVal))
			return
		}
		switch r.URL.Path {
		case "/v1/vaults":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"id": "v1", "name": vault}, {"id": "v2", "name": "Other"}})
		case "/v1/vaults/v1/items":
			if !strings.Contains(r.URL.Query().Get("filter"), item) {
				_ = json.NewEncoder(w).Encode([]map[string]string{})
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]string{{"id": "i1", "title": item}})
		case "/v1/vaults/v1/items/i1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "i1",
				"fields": []map[string]string{
					{"id": "f1", "label": field, "value": keyVal},
					{"id": "f2", "label": "public key", "value": "ssh-ed25519 AAAA"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func writeTok(t *testing.T, home string, data []byte, mode os.FileMode) string {
	t.Helper()
	dir := filepath.Join(home, ".config", "minihost")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, tokenFileName)
	if err := os.WriteFile(p, data, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStartFetchesKeyIntoMemoryAgentPathIndependent(t *testing.T) {
	t.Setenv("PATH", "")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	home := t.TempDir()
	binDir := t.TempDir()
	agentBin := writeWrapper(t, binDir, "fake-agent", "agent")
	addBin := writeWrapper(t, binDir, "fake-add", "add")
	fakeKey := testenv.KeyFile(testKeySentinel)
	srv := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, 200)
	writeTok(t, home, []byte(testTokenSentinel+"\n"), 0o600)

	ag, err := Start(context.Background(), Options{
		ConnectURL: srv.URL, Home: home, KeyRef: "op://example/air-reader/private key",
		AgentBin: agentBin, AddBin: addBin, SocketDir: shortSockDir(t), Timeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	sock := ag.SocketPath()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial socket: %v", err)
	}
	_, _ = c.Write([]byte("COUNT"))
	_ = c.(*net.UnixConn).CloseWrite()
	got, _ := io.ReadAll(c)
	_ = c.Close()
	if string(got) != "1" {
		t.Fatalf("agent key count = %q, want 1", got)
	}
	// Ensure neither secret nor token touched any file in home.
	assertNoSecretInDir(t, home, testTokenSentinel, testKeySentinel)
	if err := ag.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(sock)); !os.IsNotExist(err) {
		t.Fatalf("agent dir still exists after Close: %v", err)
	}
}

func TestPKCS8Ed25519ConvertedForRealSSHAdd(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8PEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	converted, err := prepareKeyForSSHAdd(pkcs8PEM)
	if err != nil {
		t.Fatalf("prepareKeyForSSHAdd: %v", err)
	}
	if !bytes.HasPrefix(converted, []byte(testenv.KeyHeader)) {
		t.Fatalf("unexpected header: %q", converted)
	}
	if _, err := os.Stat("/usr/bin/ssh-agent"); err != nil {
		t.Skipf("real /usr/bin/ssh-agent not found: %v", err)
	}
	if _, err := os.Stat("/usr/bin/ssh-add"); err != nil {
		t.Skipf("real /usr/bin/ssh-add not found: %v", err)
	}
	home := t.TempDir()
	srv := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", string(pkcs8PEM), 200)
	writeTok(t, home, []byte(testTokenSentinel), 0o400)
	ag, err := Start(context.Background(), Options{
		ConnectURL: srv.URL, Home: home, KeyRef: "op://example/air-reader/private key",
		SocketDir: shortSockDir(t), Timeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("Start with real ssh-agent/ssh-add failed: %v", err)
	}
	defer ag.Close()
	cmd := exec.Command("/usr/bin/ssh-add", "-l")
	cmd.Env = []string{"SSH_AUTH_SOCK=" + ag.SocketPath(), "PATH=/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ED25519") {
		t.Fatalf("real ssh-add -l failed: err=%v out=%s", err, out)
	}
}

func TestGuardsNoSecretLeak(t *testing.T) {
	binDir := t.TempDir()
	agentBin := writeWrapper(t, binDir, "fake-agent", "agent")
	addBin := writeWrapper(t, binDir, "fake-add", "add")
	fakeKey := testenv.KeyFile(testKeySentinel)
	srv := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, 200)

	// Token file mode/symlink/size/multiline checks.
	for name, setup := range map[string]func(home string){
		"missing":   func(string) {},
		"mode_0644": func(h string) { writeTok(t, h, []byte(testTokenSentinel), 0o644) },
		"mode_0640": func(h string) { writeTok(t, h, []byte(testTokenSentinel), 0o640) },
		"mode_0604": func(h string) { writeTok(t, h, []byte(testTokenSentinel), 0o604) },
		"mode_0660": func(h string) { writeTok(t, h, []byte(testTokenSentinel), 0o660) },
		"mode_0700": func(h string) { writeTok(t, h, []byte(testTokenSentinel), 0o700) },
		"empty":     func(h string) { writeTok(t, h, []byte("  \n"), 0o600) },
		"multiline": func(h string) { writeTok(t, h, []byte("line1\nline2"), 0o600) },
		"oversized": func(h string) { writeTok(t, h, bytes.Repeat([]byte("a"), tokenMaxBytes+1), 0o600) },
		"symlink": func(h string) {
			real := filepath.Join(h, "real-tok")
			_ = os.WriteFile(real, []byte(testTokenSentinel), 0o600)
			dir := filepath.Join(h, ".config", "minihost")
			_ = os.MkdirAll(dir, 0o700)
			_ = os.Symlink(real, filepath.Join(dir, tokenFileName))
		},
	} {
		t.Run("token/"+name, func(t *testing.T) {
			home := t.TempDir()
			setup(home)
			_, err := Start(context.Background(), Options{ConnectURL: srv.URL, Home: home, KeyRef: "op://example/air-reader/private key", AgentBin: agentBin, AddBin: addBin})
			if err == nil || strings.Contains(err.Error(), testTokenSentinel) || strings.Contains(err.Error(), testKeySentinel) {
				t.Fatalf("unexpected err=%v", err)
			}
		})
	}

	// Non-loopback URL, redirect, Connect 401/403/404, and bad refs.
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/v1/vaults", http.StatusFound)
	}))
	t.Cleanup(redir.Close)
	srv401 := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, http.StatusUnauthorized)
	srv403 := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, http.StatusForbidden)
	srv404 := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, http.StatusNotFound)
	for name, tc := range map[string]struct{ url, ref string }{
		"remote_ip":    {"http://198.51.100.11:8090", "op://example/air-reader/private key"},
		"hostname":     {"http://localhost:8090", "op://example/air-reader/private key"},
		"redirect":     {redir.URL, "op://example/air-reader/private key"},
		"http_401":     {srv401.URL, "op://example/air-reader/private key"},
		"http_403":     {srv403.URL, "op://example/air-reader/private key"},
		"http_404":     {srv404.URL, "op://example/air-reader/private key"},
		"bad_vault":    {newMockConnect(t, testTokenSentinel, "Another", "air-reader", "private key", fakeKey, 200).URL, "op://example/air-reader/private key"},
		"bad_item":     {srv.URL, "op://example/missing/private key"},
		"bad_field":    {srv.URL, "op://example/air-reader/missing"},
		"bad_ref_form": {srv.URL, "op://example/air-reader"},
	} {
		t.Run("connect/"+name, func(t *testing.T) {
			home := t.TempDir()
			writeTok(t, home, []byte(testTokenSentinel), 0o600)
			_, err := Start(context.Background(), Options{ConnectURL: tc.url, Home: home, KeyRef: tc.ref, AgentBin: agentBin, AddBin: addBin})
			if err == nil || strings.Contains(err.Error(), testTokenSentinel) || strings.Contains(err.Error(), testKeySentinel) {
				t.Fatalf("unexpected err=%v", err)
			}
		})
	}
}

// Only internal/fleet/air.go may import internal/fleet/fleetkey.
func TestFleetKeyImportBoundary(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, perr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if perr != nil {
			return perr
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		for _, imp := range f.Imports {
			if strings.Contains(imp.Path.Value, "internal/fleet/fleetkey") && rel != "internal/fleet/air.go" {
				t.Errorf("%s imports internal/fleet/fleetkey; only internal/fleet/air.go may", rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStartAgentExitsBeforeSocketNoDeadlock(t *testing.T) {
	home := t.TempDir()
	binDir := t.TempDir()
	sockBase := shortSockDir(t)
	exitAgent := filepath.Join(binDir, "exit-agent")
	if err := os.WriteFile(exitAgent, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	addBin := writeWrapper(t, binDir, "fake-add", "add")
	fakeKey := testenv.KeyFile(testKeySentinel)
	srv := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, 200)
	writeTok(t, home, []byte(testTokenSentinel), 0o600)

	start := time.Now()
	_, err := Start(context.Background(), Options{
		ConnectURL: srv.URL, Home: home, KeyRef: "op://example/air-reader/private key",
		AgentBin: exitAgent, AddBin: addBin, SocketDir: sockBase, Timeout: 3 * time.Second,
	})
	elapsed := time.Since(start)
	if err == nil || errors.Is(err, ErrConnectUnavailable) || elapsed > time.Second {
		t.Fatalf("err=%v elapsed=%s", err, elapsed)
	}
	entries, rerr := os.ReadDir(sockBase)
	if rerr != nil || len(entries) != 0 {
		t.Fatalf("agent temp dir leaked: entries=%v err=%v", entries, rerr)
	}
	// Verify Agent.Close() is bounded even if done channel never closes.
	stuckDir := shortSockDir(t)
	stuckCmd := exec.Command("/bin/sleep", "60")
	stuckCmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if serr := stuckCmd.Start(); serr != nil {
		t.Fatal(serr)
	}
	defer func() { _ = stuckCmd.Wait() }()
	ag := &Agent{dir: stuckDir, cmd: stuckCmd, done: make(chan struct{})}
	closeStart := time.Now()
	if cerr := ag.Close(); cerr != nil {
		t.Fatalf("Close returned err: %v", cerr)
	}
	if time.Since(closeStart) > 2*time.Second {
		t.Fatalf("Close waited too long: %s", time.Since(closeStart))
	}
	if _, serr := os.Stat(stuckDir); !os.IsNotExist(serr) {
		t.Fatalf("stuck agent dir still exists after Close: %v", serr)
	}
}

func TestFleetKeyLifetimeFlags(t *testing.T) {
	home := t.TempDir()
	binDir := t.TempDir()
	agentArgsFile := filepath.Join(t.TempDir(), "agent.args")
	addArgsFile := filepath.Join(t.TempDir(), "add.args")
	agentBin := writeWrapper(t, binDir, "fake-agent", "agent", "FLEETKEY_AGENT_SEEN_ARGS="+agentArgsFile)
	addBin := writeWrapper(t, binDir, "fake-add", "add", "FLEETKEY_ADD_SEEN_ARGS="+addArgsFile)
	fakeKey := testenv.KeyFile(testKeySentinel)
	srv := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, 200)
	writeTok(t, home, []byte(testTokenSentinel), 0o600)

	ag, err := Start(context.Background(), Options{
		ConnectURL: srv.URL, Home: home, KeyRef: "op://example/air-reader/private key",
		AgentBin: agentBin, AddBin: addBin, SocketDir: shortSockDir(t), Timeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer ag.Close()

	gotAgent, err := os.ReadFile(agentArgsFile)
	if err != nil {
		t.Fatal(err)
	}
	wantAgent := []string{"-D", "-t", "30", "-a", ag.SocketPath()}
	if !slices.Equal(strings.Split(string(gotAgent), "\x00"), wantAgent) {
		t.Fatalf("ssh-agent args = %q, want %q", strings.Split(string(gotAgent), "\x00"), wantAgent)
	}
	gotAdd, err := os.ReadFile(addArgsFile)
	if err != nil {
		t.Fatal(err)
	}
	wantAdd := []string{"-t", "30", "-"}
	if !slices.Equal(strings.Split(string(gotAdd), "\x00"), wantAdd) {
		t.Fatalf("ssh-add args = %q, want %q", strings.Split(string(gotAdd), "\x00"), wantAdd)
	}
}

func TestSocketPathLimitRefusedAndShortDefault(t *testing.T) {
	home := t.TempDir()
	binDir := t.TempDir()
	agentBin := writeWrapper(t, binDir, "fake-agent", "agent")
	addBin := writeWrapper(t, binDir, "fake-add", "add")
	fakeKey := testenv.KeyFile(testKeySentinel)
	srv := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, 200)
	writeTok(t, home, []byte(testTokenSentinel), 0o600)

	t.Run("over_103_bytes_refused", func(t *testing.T) {
		longDir := filepath.Join(t.TempDir(), strings.Repeat("a", 95))
		if err := os.MkdirAll(longDir, 0o700); err != nil {
			t.Fatal(err)
		}
		_, err := Start(context.Background(), Options{
			ConnectURL: srv.URL, Home: home, KeyRef: "op://example/air-reader/private key",
			AgentBin: agentBin, AddBin: addBin, SocketDir: longDir, Timeout: 3 * time.Second,
		})
		if err == nil || !strings.Contains(err.Error(), "103") {
			t.Fatalf("expected 103-byte limit error, got %v", err)
		}
		entries, rerr := os.ReadDir(longDir)
		if rerr != nil || len(entries) != 0 {
			t.Fatalf("temp agent dir leaked in longDir: entries=%v err=%v", entries, rerr)
		}
	})

	t.Run("default_picks_short_tmp", func(t *testing.T) {
		longTmp := filepath.Join(t.TempDir(), strings.Repeat("x", 95))
		if err := os.MkdirAll(longTmp, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TMPDIR", longTmp)
		ag, err := Start(context.Background(), Options{
			ConnectURL: srv.URL, Home: home, KeyRef: "op://example/air-reader/private key",
			AgentBin: agentBin, AddBin: addBin, Timeout: 3 * time.Second,
		})
		if err != nil {
			t.Fatalf("Start with empty SocketDir failed: %v", err)
		}
		sock := ag.SocketPath()
		if len(sock) > maxUnixSockPath || !strings.HasPrefix(sock, "/tmp/") {
			_ = ag.Close()
			t.Fatalf("unexpected socket path %q (len=%d)", sock, len(sock))
		}
		if err := ag.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if _, err := os.Stat(filepath.Dir(sock)); !os.IsNotExist(err) {
			t.Fatalf("default agent dir still exists after Close: %v", err)
		}
	})
}

func TestConnectUnavailableVsRefused(t *testing.T) {
	binDir := t.TempDir()
	agentBin := writeWrapper(t, binDir, "fake-agent", "agent")
	addBin := writeWrapper(t, binDir, "fake-add", "add")
	fakeKey := testenv.KeyFile(testKeySentinel)

	// Closed loopback port.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedURL := "http://" + ln.Addr().String()
	_ = ln.Close()

	srv503 := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, http.StatusServiceUnavailable)
	srv429 := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, http.StatusTooManyRequests)
	srvSlow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srvSlow.Close)

	srv401 := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, http.StatusUnauthorized)
	srv403 := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, http.StatusForbidden)
	srv404 := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, http.StatusNotFound)
	srvOK := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, http.StatusOK)
	srvRedir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srvOK.URL+"/v1/vaults", http.StatusFound)
	}))
	t.Cleanup(srvRedir.Close)

	cases := []struct {
		name    string
		url     string
		ref     string
		tok     string
		timeout time.Duration
		unavail bool
	}{
		{"closed_port", closedURL, "op://example/air-reader/private key", testTokenSentinel, time.Second, true},
		{"http_503", srv503.URL, "op://example/air-reader/private key", testTokenSentinel, time.Second, true},
		{"http_429", srv429.URL, "op://example/air-reader/private key", testTokenSentinel, time.Second, true},
		{"timeout", srvSlow.URL, "op://example/air-reader/private key", testTokenSentinel, 100 * time.Millisecond, true},
		{"http_401", srv401.URL, "op://example/air-reader/private key", testTokenSentinel, time.Second, false},
		{"http_403", srv403.URL, "op://example/air-reader/private key", testTokenSentinel, time.Second, false},
		{"http_404", srv404.URL, "op://example/air-reader/private key", testTokenSentinel, time.Second, false},
		{"bad_vault", newMockConnect(t, testTokenSentinel, "Another", "air-reader", "private key", fakeKey, 200).URL, "op://example/air-reader/private key", testTokenSentinel, time.Second, false},
		{"bad_item", srvOK.URL, "op://example/missing/private key", testTokenSentinel, time.Second, false},
		{"bad_field", srvOK.URL, "op://example/air-reader/missing", testTokenSentinel, time.Second, false},
		{"redirect", srvRedir.URL, "op://example/air-reader/private key", testTokenSentinel, time.Second, false},
		{"missing_token", srvOK.URL, "op://example/air-reader/private key", "", time.Second, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			if tc.tok != "" {
				writeTok(t, home, []byte(tc.tok), 0o600)
			}
			_, err := Start(context.Background(), Options{
				ConnectURL: tc.url, Home: home, KeyRef: tc.ref,
				AgentBin: agentBin, AddBin: addBin, SocketDir: shortSockDir(t), Timeout: tc.timeout,
			})
			if err == nil {
				t.Fatalf("expected error")
			}
			if got := errors.Is(err, ErrConnectUnavailable); got != tc.unavail {
				t.Fatalf("errors.Is(err, ErrConnectUnavailable) = %v, want %v (err=%v)", got, tc.unavail, err)
			}
		})
	}
}

func TestSlowHealthyConnectDoesNotStarveAgent(t *testing.T) {
	home := t.TempDir()
	binDir := t.TempDir()
	agentBin := writeWrapper(t, binDir, "fake-agent", "agent")
	addBin := writeWrapper(t, binDir, "fake-add", "add", "FLEETKEY_ADD_SLEEP_MS=400")
	fakeKey := testenv.KeyFile(testKeySentinel)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/vaults" {
			time.Sleep(250 * time.Millisecond)
			_ = json.NewEncoder(w).Encode([]map[string]string{{"id": "v1", "name": "example"}})
			return
		}
		switch r.URL.Path {
		case "/v1/vaults/v1/items":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"id": "i1", "title": "air-reader"}})
		case "/v1/vaults/v1/items/i1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "i1", "fields": []map[string]string{{"id": "f1", "label": "private key", "value": fakeKey}}})
		}
	}))
	t.Cleanup(srv.Close)
	writeTok(t, home, []byte(testTokenSentinel), 0o600)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Fetch limit is 500ms; Connect takes 250ms and ssh-add takes 400ms (250+400 > 500).
	ag, err := Start(ctx, Options{
		ConnectURL: srv.URL, Home: home, KeyRef: "op://example/air-reader/private key",
		AgentBin: agentBin, AddBin: addBin, SocketDir: shortSockDir(t), Timeout: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("slow healthy Connect starved agent/add: %v", err)
	}
	sock := ag.SocketPath()
	c, err := net.Dial("unix", sock)
	if err != nil {
		_ = ag.Close()
		t.Fatalf("dial socket: %v", err)
	}
	_, _ = c.Write([]byte("COUNT"))
	_ = c.(*net.UnixConn).CloseWrite()
	got, _ := io.ReadAll(c)
	_ = c.Close()
	if string(got) != "1" {
		_ = ag.Close()
		t.Fatalf("agent key count = %q, want 1", got)
	}
	if err := ag.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestAgentAndAddTimeoutsReturnErrAgentTimeout(t *testing.T) {
	home := t.TempDir()
	binDir := t.TempDir()
	fakeKey := testenv.KeyFile(testKeySentinel)
	srv := newMockConnect(t, testTokenSentinel, "example", "air-reader", "private key", fakeKey, 200)
	writeTok(t, home, []byte(testTokenSentinel), 0o600)

	t.Run("wait_for_socket_timeout", func(t *testing.T) {
		sockBase := shortSockDir(t)
		hangAgent := filepath.Join(binDir, "hang-agent")
		if err := os.WriteFile(hangAgent, []byte("#!/bin/sh\nexec /bin/sleep 60\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		addBin := writeWrapper(t, binDir, "fake-add-1", "add")
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_, err := Start(ctx, Options{
			ConnectURL: srv.URL, Home: home, KeyRef: "op://example/air-reader/private key",
			AgentBin: hangAgent, AddBin: addBin, SocketDir: sockBase, Timeout: 3 * time.Second,
		})
		if !errors.Is(err, ErrAgentTimeout) || errors.Is(err, ErrConnectUnavailable) {
			t.Fatalf("err=%v, want ErrAgentTimeout only", err)
		}
		if entries, rerr := os.ReadDir(sockBase); rerr != nil || len(entries) != 0 {
			t.Fatalf("agent dir leaked: entries=%v err=%v", entries, rerr)
		}
	})

	t.Run("ssh_add_timeout", func(t *testing.T) {
		sockBase := shortSockDir(t)
		agentBin := writeWrapper(t, binDir, "fake-agent-2", "agent")
		hangAdd := filepath.Join(binDir, "hang-add")
		if err := os.WriteFile(hangAdd, []byte("#!/bin/sh\nexec /bin/sleep 60\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		defer cancel()
		_, err := Start(ctx, Options{
			ConnectURL: srv.URL, Home: home, KeyRef: "op://example/air-reader/private key",
			AgentBin: agentBin, AddBin: hangAdd, SocketDir: sockBase, Timeout: 3 * time.Second,
		})
		if !errors.Is(err, ErrAgentTimeout) || errors.Is(err, ErrConnectUnavailable) {
			t.Fatalf("err=%v, want ErrAgentTimeout only", err)
		}
		if entries, rerr := os.ReadDir(sockBase); rerr != nil || len(entries) != 0 {
			t.Fatalf("agent dir leaked: entries=%v err=%v", entries, rerr)
		}
	})
}

func assertNoSecretInDir(t *testing.T, dir string, secrets ...string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		isTokenFile := filepath.Base(path) == tokenFileName
		for _, s := range secrets {
			if isTokenFile && s == testTokenSentinel {
				continue
			}
			if strings.Contains(string(b), s) {
				t.Errorf("secret sentinel leaked into %s", path)
			}
		}
		return nil
	})
}
