package fleet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"io/fs"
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
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/testenv"
)

const (
	airKeySentinel   = "AIR-PRIVATE-KEY-SENTINEL-6612"
	airTokenSentinel = "AIR-CONNECT-TOKEN-SENTINEL-5521"
	airFakePubKey    = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMadeUpexampleTestKey air-reader"
	airFakeKnownHost = "air ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMadeUpHostKeyAir"
)

func init() {
	switch os.Getenv("AIR_TEST_HELPER_ROLE") {
	case "agent":
		os.Exit(airFakeAgent())
	case "add":
		os.Exit(airFakeAdd())
	case "ssh":
		os.Exit(airFakeSSH())
	}
}

func airFakeAgent() int {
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
	hasKey := false
	for {
		c, err := ln.Accept()
		if err != nil {
			return 0
		}
		go func(conn net.Conn) {
			defer conn.Close()
			cmd, _ := io.ReadAll(io.LimitReader(conn, 128<<10))
			switch {
			case bytes.HasPrefix(cmd, []byte("ADD:")):
				mu.Lock()
				hasKey = true
				mu.Unlock()
				_, _ = conn.Write([]byte("OK\n"))
			case bytes.Equal(cmd, []byte("REMOVE")):
				mu.Lock()
				hasKey = false
				mu.Unlock()
				_, _ = conn.Write([]byte("OK\n"))
			case bytes.Equal(cmd, []byte("HAS")):
				mu.Lock()
				v := hasKey
				mu.Unlock()
				if v {
					_, _ = conn.Write([]byte("YES"))
				} else {
					_, _ = conn.Write([]byte("NO"))
				}
			}
		}(c)
	}
}

func airFakeAdd() int {
	if !slices.Equal(os.Args[1:], []string{"-t", "30", "-"}) {
		return 2
	}
	sock := os.Getenv("SSH_AUTH_SOCK")
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 128<<10))
	if err != nil || sock == "" || len(bytes.TrimSpace(data)) == 0 {
		return 2
	}
	if os.Getenv("AIR_TEST_ADD_ECHO_SECRET") == "1" {
		_, _ = io.WriteString(os.Stderr, "err echoing "+airKeySentinel+" "+airTokenSentinel)
		return 1
	}
	if os.Getenv("AIR_TEST_ADD_DROP_KEY") == "1" {
		return 0 // simulate key removed / empty private agent
	}
	c, err := net.Dial("unix", sock)
	if err != nil {
		return 3
	}
	defer c.Close()
	_, _ = c.Write(append([]byte("ADD:"), data...))
	if uc, ok := c.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	resp, _ := io.ReadAll(c)
	if strings.TrimSpace(string(resp)) != "OK" {
		return 4
	}
	return 0
}

func airFakeSSH() int {
	if rec := os.Getenv("AIR_TEST_RECORD_FILE"); rec != "" {
		envMap := map[string]string{}
		for _, kv := range os.Environ() {
			if k, v, ok := strings.Cut(kv, "="); ok {
				envMap[k] = v
			}
		}
		b, _ := json.Marshal(struct {
			Args []string          `json:"args"`
			Env  map[string]string `json:"env"`
		}{os.Args[1:], envMap})
		_ = os.WriteFile(rec, b, 0o600)
	}
	// Find IdentityAgent socket from -o IdentityAgent=<path>.
	var agentSock string
	for i := 0; i < len(os.Args)-1; i++ {
		if os.Args[i] == "-o" {
			if s, ok := strings.CutPrefix(os.Args[i+1], "IdentityAgent="); ok {
				agentSock = s
			}
		}
	}
	mode := os.Getenv("AIR_TEST_SSH_MODE")
	switch mode {
	case "hang":
		child := exec.Command("/bin/sleep", "60")
		child.Stdout = os.Stdout // grandchild holds stdout open
		if err := child.Start(); err != nil {
			return 2
		}
		if pidFile := os.Getenv("AIR_TEST_CHILD_PID"); pidFile != "" {
			_ = os.WriteFile(pidFile, []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		}
		_ = child.Wait()
		return 0
	case "host_key_changed":
		_, _ = io.WriteString(os.Stderr, "@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @\nHost key verification failed.\n")
		return 255
	case "cli_missing":
		_, _ = io.WriteString(os.Stderr, "bash: minihost: command not found\n")
		return 127
	case "no_answer":
		_, _ = io.WriteString(os.Stderr, "ssh: connect to host 198.51.100.12 port 22: Operation timed out\n")
		return 255
	case "echo_secret_fail":
		_, _ = io.WriteString(os.Stderr, "Permission denied "+airKeySentinel+" "+airTokenSentinel+"\n")
		return 255
	}
	// Verify private IdentityAgent holds a key (ambient SSH_AUTH_SOCK is ignored!).
	if agentSock == "" {
		_, _ = io.WriteString(os.Stderr, "Permission denied (publickey).\n")
		return 255
	}
	c, err := net.Dial("unix", agentSock)
	if err != nil {
		_, _ = io.WriteString(os.Stderr, "Permission denied (publickey).\n")
		return 255
	}
	_, _ = c.Write([]byte("HAS"))
	if uc, ok := c.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	has, _ := io.ReadAll(c)
	_ = c.Close()
	if string(has) != "YES" {
		_, _ = io.WriteString(os.Stderr, "Permission denied (publickey).\n")
		return 255
	}
	if outFile := os.Getenv("AIR_TEST_STDOUT_FILE"); outFile != "" {
		b, _ := os.ReadFile(outFile)
		_, _ = os.Stdout.Write(b)
		return 0
	}
	_, _ = os.Stdout.WriteString(os.Getenv("AIR_TEST_STDOUT"))
	return 0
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

func airWrapper(t *testing.T, dir, name, role string, extraEnv ...string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	sb.WriteString("#!/bin/sh\n")
	sb.WriteString("AIR_TEST_HELPER_ROLE=" + role + " ")
	for _, kv := range extraEnv {
		sb.WriteString(kv + " ")
	}
	sb.WriteString("exec \"" + exe + "\" \"$@\"\n")
	p := filepath.Join(dir, name)
	must(t, os.WriteFile(p, []byte(sb.String()), 0o700))
	return p
}

func airEnv(t *testing.T, m *fakeMac, hubURL string, connectStatus int, sshMode string, stdout string) (*config.Config, *AirOptions, string) {
	t.Helper()
	cfg := loadConfig(t)
	for i := range cfg.Devices {
		switch cfg.Devices[i].ID {
		case "air":
			cfg.Devices[i].FleetAccess = "jobs"
			cfg.Devices[i].SSHUser = "noa"
			cfg.Devices[i].TailscaleIP = "198.51.100.12"
			cfg.Devices[i].FleetKeyRef = "op://example/air-reader/private key"
		case "build-mini":
			cfg.Devices[i].FleetAccess = ""
			cfg.Devices[i].RunnerpoolHub = hubURL
		}
	}
	cfgDir := filepath.Join(m.home, ".config", "minihost")
	must(t, os.MkdirAll(cfgDir, 0o700))
	must(t, os.WriteFile(filepath.Join(cfgDir, "fleet-connect-token"), []byte(airTokenSentinel+"\n"), 0o600))
	must(t, os.WriteFile(filepath.Join(cfgDir, "fleet-air.pub"), []byte(airFakePubKey+"\n"), 0o600))
	must(t, os.WriteFile(filepath.Join(cfgDir, airKnownHosts), []byte(airFakeKnownHost+"\n"), 0o600))
	cfg.HostTools.Root = m.home
	sysPath := cfg.Tool("systems")
	must(t, os.MkdirAll(filepath.Dir(sysPath), 0o700))
	must(t, os.WriteFile(sysPath, []byte(`{"schema":1,"kinds":{"work":"Workload clusters"},"systems":[{"id":"upkeep","kind":"work","label":"Kit and workspace upkeep"}],"jobs":{"com.noa.example.sync":"upkeep"}}`), 0o600))

	fakeKey := testenv.KeyFile(airKeySentinel)
	connectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if connectStatus != 0 && connectStatus != 200 {
			w.WriteHeader(connectStatus)
			_, _ = w.Write([]byte("denied " + airTokenSentinel + " " + airKeySentinel))
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+airTokenSentinel {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/vaults":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"id": "v1", "name": "example"}})
		case "/v1/vaults/v1/items":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"id": "i1", "title": "air-reader"}})
		case "/v1/vaults/v1/items/i1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "i1", "fields": []map[string]string{{"id": "f1", "label": "private key", "value": fakeKey}}})
		}
	}))
	t.Cleanup(connectSrv.Close)

	binDir := t.TempDir()
	recFile := filepath.Join(t.TempDir(), "ssh-record.json")
	outFile := filepath.Join(t.TempDir(), "ssh-stdout.json")
	must(t, os.WriteFile(outFile, []byte(stdout), 0o600))
	ao := &AirOptions{
		SSHBin:     airWrapper(t, binDir, "fake-ssh", "ssh", "AIR_TEST_SSH_MODE="+sshMode, "AIR_TEST_RECORD_FILE="+recFile, "AIR_TEST_STDOUT_FILE="+outFile),
		AgentBin:   airWrapper(t, binDir, "fake-agent", "agent"),
		AddBin:     airWrapper(t, binDir, "fake-add", "add"),
		ConnectURL: connectSrv.URL,
		SocketDir:  shortSockDir(t),
		ReadLimit:  6 * time.Second,
		MaxBytes:   airMaxBytes,
		HubWindow:  200 * time.Millisecond,
		HubPoll:    30 * time.Millisecond,
	}
	return cfg, ao, recFile
}

func sampleAirJSON(labels ...string) string {
	if len(labels) == 0 {
		labels = []string{"com.noa.example.sync"}
	}
	jobs := make([]NodeJob, 0, len(labels))
	for _, l := range labels {
		c := 0
		jobs = append(jobs, NodeJob{Label: l, LastExitCode: &c, LastExitText: "0", State: "ok"})
	}
	b, _ := json.Marshal(NodeStatus{
		SchemaVersion: 1, CheckedAt: stamp(now), CLIVersion: "20261222.010203-abcdef123",
		Load: &Load{Load1: 1.9, Cores: 10}, Disks: []Disk{{Mount: "/", UsedPct: 74}}, Jobs: jobs,
	})
	return string(b)
}

type stubJobRead struct {
	facts probe.JobFacts
	err   error
}

type nodeStubRunner struct {
	home       string
	launchExit int
	sleep      time.Duration
	reads      map[string]stubJobRead
}

func (r *nodeStubRunner) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	if r.sleep > 0 {
		select {
		case <-time.After(r.sleep):
		case <-ctx.Done():
			return probe.CmdResult{ExitCode: 2, Err: ctx.Err()}
		}
	}
	line := name + " " + strings.Join(args, " ")
	switch {
	case strings.Contains(line, "vm.loadavg"):
		return probe.CmdResult{Stdout: "vm.loadavg: { 1.90 1.50 1.20 }\n"}
	case strings.Contains(line, "/bin/df"):
		return probe.CmdResult{Stdout: "FS blocks Used Available Capacity\n/dev/disk3 100 74 26 74% /\n"}
	case strings.HasPrefix(line, "/bin/launchctl list"):
		return probe.CmdResult{ExitCode: r.launchExit, Stdout: "PID\tStatus\tLabel\n-\t0\tcom.noa.example.never\n-\t0\tcom.noa.example.sync\n123\t1\tcom.noa.example.run\n-\t78\tcom.noa.example.fail0\n-\t0\tcom.noa.example.nocount\n-\t0\tcom.apple.Finder\n"}
	}
	return probe.CmdResult{}
}

func (r *nodeStubRunner) ReadJob(_ context.Context, target string) (probe.JobFacts, error) {
	if r.reads == nil {
		return probe.JobFacts{}, errors.New("no counter")
	}
	idx := strings.LastIndex(target, "/")
	lbl := target[idx+1:]
	got, ok := r.reads[lbl]
	if !ok {
		return probe.JobFacts{}, errors.New("missing counter")
	}
	return got.facts, got.err
}

func (r *nodeStubRunner) HTTPGetStatus(context.Context, string) (int, error) { return 200, nil }
func (r *nodeStubRunner) ReadFile(p string) ([]byte, error)                  { return os.ReadFile(p) }
func (r *nodeStubRunner) ReadDir(p string) ([]fs.DirEntry, error)            { return os.ReadDir(p) }
func (r *nodeStubRunner) Stat(string) (probe.PathStat, error)                { return probe.PathStat{}, nil }

func TestNodeStatusNoConfigNoWritesNoLogPathAndTimeout(t *testing.T) {
	home := t.TempDir()
	agents := filepath.Join(home, "Library", "LaunchAgents")
	must(t, os.MkdirAll(agents, 0o700))
	plist := `<plist><dict><key>Label</key><string>com.noa.example.sync</string><key>StandardErrorPath</key><string>/Users/noa/Library/Logs/secret-err.log</string><key>StandardOutPath</key><string>/Users/noa/Library/Logs/secret-out.log</string></dict></plist>`
	must(t, os.WriteFile(filepath.Join(agents, "com.noa.example.sync.plist"), []byte(plist), 0o600))
	zero, one, seventyEight := 0, 1, 78
	runner := &nodeStubRunner{
		home: home,
		reads: map[string]stubJobRead{
			"com.noa.example.never":   {facts: probe.JobFacts{Runs: 0, Exit: &zero}},
			"com.noa.example.sync":    {facts: probe.JobFacts{Runs: 3, Exit: &zero}},
			"com.noa.example.run":     {facts: probe.JobFacts{Runs: 2, PID: 123, Exit: &one}},
			"com.noa.example.fail0":   {facts: probe.JobFacts{Runs: 0, Exit: &seventyEight}},
			"com.noa.example.nocount": {err: errors.New("launchd busy")},
		},
	}
	ns, code := CollectNodeStatus(context.Background(), NodeStatusOptions{
		Runner: runner, Home: home, Version: "v-air", CoreCount: 10, Now: now, Timeout: 30 * time.Second,
	})
	if code != 0 || ns.SchemaVersion != 1 || ns.CLIVersion != "v-air" || ns.Load == nil || ns.Load.Load1 != 1.9 || len(ns.Disks) != 1 || ns.Disks[0].UsedPct != 74 {
		t.Fatalf("code=%d ns=%+v", code, ns)
	}
	raw, err := json.Marshal(ns)
	must(t, err)
	if strings.Contains(string(raw), "secret-err.log") || strings.Contains(string(raw), "secret-out.log") || strings.Contains(string(raw), "log_path") || strings.Contains(string(raw), "com.apple.") {
		t.Fatalf("unexpected field in node status JSON: %s", raw)
	}
	byLabel := map[string]NodeJob{}
	for _, j := range ns.Jobs {
		byLabel[j.Label] = j
	}
	if len(byLabel) != 5 {
		t.Fatalf("expected 5 jobs, got %+v", ns.Jobs)
	}
	if j := byLabel["com.noa.example.never"]; j.State != "scheduled" || j.LastExitCode != nil || j.LastExitText != "never exited" || j.RunCount == nil || *j.RunCount != 0 {
		t.Fatalf("never job=%+v", j)
	}
	if j := byLabel["com.noa.example.sync"]; j.State != "ok" || j.LastExitCode == nil || *j.LastExitCode != 0 || j.RunCount == nil || *j.RunCount != 3 {
		t.Fatalf("sync job=%+v", j)
	}
	if j := byLabel["com.noa.example.run"]; j.State != "running" || j.RestartedAfterExit == nil || *j.RestartedAfterExit != 1 || j.RunCount == nil || *j.RunCount != 2 {
		t.Fatalf("run job=%+v", j)
	}
	if j := byLabel["com.noa.example.fail0"]; j.State != "failed" || j.LastExitCode == nil || *j.LastExitCode != 78 {
		t.Fatalf("fail0 job=%+v", j)
	}
	if j := byLabel["com.noa.example.nocount"]; j.State != "waiting" || j.LastExitCode != nil || j.LastExitText != "unknown" {
		t.Fatalf("nocount job=%+v", j)
	}
	// Verify no files were written anywhere in home beyond the seeded plist.
	var files []string
	_ = filepath.WalkDir(home, func(p string, d fs.DirEntry, _ error) error {
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 1 {
		t.Fatalf("node status wrote files: %v", files)
	}
	// Timeout stops promptly and returns exit 1.
	start := time.Now()
	_, tcode := CollectNodeStatus(context.Background(), NodeStatusOptions{
		Runner: &nodeStubRunner{home: home, sleep: 2 * time.Second}, Home: home, Timeout: 100 * time.Millisecond,
	})
	if tcode != 1 || time.Since(start) > time.Second {
		t.Fatalf("timeout: code=%d elapsed=%s", tcode, time.Since(start))
	}
}

func TestNodeStatusLaunchctlListFailing(t *testing.T) {
	home := t.TempDir()
	ns, code := CollectNodeStatus(context.Background(), NodeStatusOptions{
		Runner: &nodeStubRunner{home: home, launchExit: 1}, Home: home, Version: "v-air", CoreCount: 10, Now: now,
	})
	if code != 1 || !slices.Contains(ns.Errors, "launchctl list failed") {
		t.Fatalf("code=%d errs=%v", code, ns.Errors)
	}
}

func TestAirSSHOptionsWordByWord(t *testing.T) {
	t.Setenv("PATH", "")
	t.Setenv("SSH_AUTH_SOCK", "/tmp/ambient-noa-agent.sock")
	m := newMac(t)
	cfg, ao, recFile := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
	rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	if code != 0 || node(t, rep, "air").State != Up {
		t.Fatalf("code=%d air=%+v errs=%v", code, node(t, rep, "air"), rep.Errors)
	}
	var rec struct {
		Args []string          `json:"args"`
		Env  map[string]string `json:"env"`
	}
	b, err := os.ReadFile(recFile)
	must(t, err)
	must(t, json.Unmarshal(b, &rec))
	if _, has := rec.Env["SSH_AUTH_SOCK"]; has {
		t.Fatalf("SSH_AUTH_SOCK leaked into ssh env: %v", rec.Env)
	}
	pubPath := filepath.Join(m.home, ".config", "minihost", "fleet-air.pub")
	khPath := filepath.Join(m.home, ".config", "minihost", airKnownHosts)
	var agentSock string
	for i := 0; i < len(rec.Args)-1; i++ {
		if rec.Args[i] == "-o" {
			if s, ok := strings.CutPrefix(rec.Args[i+1], "IdentityAgent="); ok {
				agentSock = s
			}
		}
	}
	if agentSock == "" || !strings.HasPrefix(agentSock, ao.SocketDir) {
		t.Fatalf("unexpected IdentityAgent=%q (dir=%q)", agentSock, ao.SocketDir)
	}
	want := []string{
		"-F", "none", "-T",
		"-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes",
		"-o", "IdentityFile=" + pubPath, "-o", "IdentityAgent=" + agentSock,
		"-o", "PreferredAuthentications=publickey", "-o", "StrictHostKeyChecking=yes",
		"-o", "HostKeyAlias=air", "-o", "UserKnownHostsFile=" + khPath,
		"-o", "GlobalKnownHostsFile=/dev/null", "-o", "UpdateHostKeys=no",
		"-o", "ForwardAgent=no", "-o", "ForwardX11=no",
		"-o", "ClearAllForwardings=yes", "-o", "PermitLocalCommand=no",
		"-o", "ProxyCommand=none", "-o", "ControlMaster=no", "-o", "ControlPath=none",
		"-o", "ConnectTimeout=3", "-o", "ConnectionAttempts=1",
		"-o", "ServerAliveInterval=2", "-o", "ServerAliveCountMax=1",
		"-l", "noa", "--", "198.51.100.12",
	}
	if !slices.Equal(rec.Args, want) {
		t.Fatalf("ssh argv mismatch:\n got: %q\nwant: %q", rec.Args, want)
	}
}

// covers: N2a N2b N2c N2d N3 N4 N8 N9 N13 N14 N18 N19 N23 N24
func TestAirAnswersAfterEveryState(t *testing.T) {
	t.Setenv("PATH", "")
	for _, before := range allState {
		t.Run(string(before), func(t *testing.T) {
			m := newMac(t)
			seed(t, m, "air", before, oldRows("ok"))
			cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON("com.noa.example.sync", "com.noa.unknown.job"))
			rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
			got := node(t, rep, "air")
			if code != 0 || got.State != Up || got.Reason != nil || text(got.Source) != "ssh" || text(got.AsOf) != stamp(now) || got.UnknownJobs != 1 {
				t.Fatalf("code=%d node=%+v errs=%v", code, got, rep.Errors)
			}
			if k := keys(rep); !slices.Equal(k, []string{"air/user:com.noa.example.sync"}) {
				t.Fatalf("rows=%v", k)
			}
		})
	}
}

// The times of a node whose clock is wrong are those of this Mac, and the file says how wrong it is.
func TestAirClockIsWrong(t *testing.T) {
	for off, want := range map[time.Duration]int{3 * time.Hour: 10800, -time.Hour: -3600, time.Minute: 0} {
		m := newMac(t)
		cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", strings.Replace(sampleAirJSON(), stamp(now), stamp(now.Add(off)), 1))
		rep, _ := fleetRun(t, m, cfg, func(o *Options) { o.NodeID, o.Air = "air", ao })
		if n := node(t, rep, "air"); n.State != Up || text(n.AsOf) != stamp(now) || n.ClockOff != want {
			t.Errorf("%s: %+v, want %d", off, n, want)
		}
	}
}

// covers: N6 N11 N16 N21 N26
func TestAirRefusedAfterEveryState(t *testing.T) {
	t.Setenv("PATH", "")
	cases := []struct {
		name, sshMode, stdout, want string
		connectCode                 int
		mutate                      func(home string)
	}{
		{"connect_401", "ok", sampleAirJSON(), reasonKeyRefused, 401, nil},
		{"pub_has_private", "ok", sampleAirJSON(), reasonKeyRefused, 200, func(h string) {
			_ = os.WriteFile(filepath.Join(h, ".config/minihost/fleet-air.pub"), []byte(testenv.KeyHeader), 0o600)
		}},
		{"known_hosts_missing", "ok", sampleAirJSON(), reasonHostKeyChanged, 200, func(h string) {
			_ = os.Remove(filepath.Join(h, ".config/minihost/"+airKnownHosts))
		}},
		{"known_hosts_writable", "ok", sampleAirJSON(), reasonHostKeyChanged, 200, func(h string) {
			_ = os.Chmod(filepath.Join(h, ".config/minihost/"+airKnownHosts), 0o664)
		}},
		{"host_key_changed", "host_key_changed", "", reasonHostKeyChanged, 200, nil},
		{"cli_missing", "cli_missing", "", reasonCLIMissing, 200, nil},
		{"schema_v2", "ok", strings.Replace(sampleAirJSON(), `"schema_version":1`, `"schema_version":2`, 1), reasonSchemaDiffers, 200, nil},
		{"missing_jobs", "ok", `{"schema_version":1,"checked_at":"2026-12-22T07:02:00Z"}`, reasonSchemaDiffers, 200, nil},
		{"bad_row_type", "ok", `{"schema_version":1,"checked_at":"2026-12-22T07:02:00Z","jobs":[{"label":123,"state":"ok"}]}`, reasonSchemaDiffers, 200, nil},
		{"unknown_row_state", "ok", `{"schema_version":1,"checked_at":"2026-12-22T07:02:00Z","jobs":[{"label":"a","state":"weird"}]}`, reasonSchemaDiffers, 200, nil},
		{"trailing_garbage", "ok", sampleAirJSON() + "{}", reasonSchemaDiffers, 200, nil},
	}
	for _, tc := range cases {
		for _, before := range allState {
			t.Run(tc.name+"/"+string(before), func(t *testing.T) {
				m := newMac(t)
				seed(t, m, "air", before, oldRows("ok"))
				cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", tc.connectCode, tc.sshMode, tc.stdout)
				if tc.mutate != nil {
					tc.mutate(m.home)
				}
				rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
				got := node(t, rep, "air")
				if code != 1 || got.State != Refused || text(got.Reason) != tc.want {
					t.Fatalf("code=%d got=(%s,%s) want=(refused,%s) errs=%v", code, got.State, text(got.Reason), tc.want, rep.Errors)
				}
				if before != Unread && text(got.AsOf) != earlier {
					t.Fatalf("refused read changed as_of: %s", text(got.AsOf))
				}
			})
		}
	}
}

func TestAirKeyRemovedGivesKeyRefused(t *testing.T) {
	t.Setenv("PATH", "")
	// Ambient agent holds Noa's key; private agent drops the fleet key.
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(t.TempDir(), "noa-login-agent.sock"))
	m := newMac(t)
	cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
	ao.AddBin = airWrapper(t, t.TempDir(), "drop-add", "add", "AIR_TEST_ADD_DROP_KEY=1")
	rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	got := node(t, rep, "air")
	if code != 1 || got.State != Refused || text(got.Reason) != reasonKeyRefused {
		t.Fatalf("code=%d got=(%s,%s) want=(refused,key_refused)", code, got.State, text(got.Reason))
	}
}

func TestAirAnswerTooLarge(t *testing.T) {
	t.Setenv("PATH", "")
	exact := sampleAirJSON()
	pad := strings.Repeat(" ", airMaxBytes-len(exact))
	for name, body := range map[string]string{"exact": exact + pad, "over": exact + pad + " "} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			seed(t, m, "air", Up, oldRows("ok"))
			cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", body)
			rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
			got := node(t, rep, "air")
			if name == "exact" {
				if code != 0 || got.State != Up {
					t.Fatalf("exact 256 KB failed: code=%d got=%+v", code, got)
				}
				return
			}
			if code != 1 || got.State != Refused || text(got.Reason) != reasonAnswerTooLarge || text(got.AsOf) != earlier {
				t.Fatalf("over cap: code=%d got=(%s,%s) as_of=%s", code, got.State, text(got.Reason), text(got.AsOf))
			}
		})
	}
}

func TestAirHangingChildKilledWithGroup(t *testing.T) {
	m := newMac(t)
	childPIDFile := filepath.Join(t.TempDir(), "child.pid")
	cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "hang", "")
	hangSSH := filepath.Join(t.TempDir(), "hang-ssh")
	script := "#!/bin/sh\n/bin/sleep 60 &\npid=$!\nprintf '%s\\n' \"$pid\" > \"" + childPIDFile + ".tmp\" && mv \"" + childPIDFile + ".tmp\" \"" + childPIDFile + "\"\nwait\n"
	must(t, os.WriteFile(hangSSH, []byte(script), 0o700))
	ao.SSHBin = hangSSH
	ao.ReadLimit = 2 * time.Second
	ao.HubWindow = 50 * time.Millisecond
	start := time.Now()
	rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	elapsed := time.Since(start)
	if code != 1 || node(t, rep, "air").State != Old || elapsed > 5*time.Second {
		t.Fatalf("code=%d state=%s elapsed=%s errs=%v", code, node(t, rep, "air").State, elapsed, rep.Errors)
	}
	b, err := os.ReadFile(childPIDFile)
	must(t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	must(t, err)
	waitGone(t, pid)
}

// covers: N5a N5b N5c N10a N10b N10c N15a N15b N15c N20a N20b N20c N25
func TestAirNoAnswerRechecksHub(t *testing.T) {
	t.Setenv("PATH", "")
	var mode atomic.Value
	srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load().(string) {
		case "not_connected":
			_, _ = w.Write([]byte(hubArray(airNodeJSON(false, stamp(time.Now().UTC().Add(-time.Minute))))))
		case "stale":
			_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(time.Now().UTC().Add(-time.Minute))))))
		case "awake":
			_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(time.Now().UTC().Add(time.Minute))))))
		case "silent":
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	for _, tc := range []struct {
		hubMode    string
		before     State
		wantState  State
		wantReason string
	}{
		{"not_connected", Unread, Away, reasonHubNotConnected},
		{"not_connected", Up, Away, reasonHubNotConnected},
		{"not_connected", Away, Away, reasonHubNotConnected},
		{"not_connected", Old, Away, reasonHubNotConnected},
		{"not_connected", Refused, Refused, reasonKeyRefused},
		{"stale", Unread, Away, reasonNoNewContact},
		{"stale", Up, Away, reasonNoNewContact},
		{"stale", Away, Away, reasonNoNewContact},
		{"stale", Old, Away, reasonNoNewContact},
		{"stale", Refused, Refused, reasonKeyRefused},
		{"awake", Unread, Old, reasonAwakeNoAnswer},
		{"awake", Up, Old, reasonAwakeNoAnswer},
		{"awake", Away, Old, reasonAwakeNoAnswer},
		{"awake", Old, Old, reasonAwakeNoAnswer},
		{"awake", Refused, Refused, reasonKeyRefused},
		{"silent", Unread, Old, reasonHubSilent},
		{"silent", Up, Old, reasonHubSilent},
		{"silent", Away, Away, reasonHubSilent},
		{"silent", Old, Old, reasonHubSilent},
		{"silent", Refused, Refused, reasonKeyRefused},
	} {
		t.Run(tc.hubMode+"/"+string(tc.before), func(t *testing.T) {
			mode.Store(tc.hubMode)
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
			seed(t, m, "air", tc.before, oldRows("ok"))
			cfg, ao, _ := airEnv(t, m, srv.URL, 200, "no_answer", "")
			ao.HubWindow = 4 * time.Second
			ao.HubPoll = time.Second // leaves the last question 500 ms, as in the product. 25 ms was too short under -race
			rep, _ := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
			got := node(t, rep, "air")
			if got.State != tc.wantState || text(got.Reason) != tc.wantReason {
				t.Fatalf("got (%s,%s) want (%s,%s)", got.State, text(got.Reason), tc.wantState, tc.wantReason)
			}
		})
	}
}

// covers: N1 N28a
func TestAirIsolatedNodeNeverRead(t *testing.T) {
	m := newMac(t)
	cfg, ao, recFile := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
	cfg.DeviceIsolation = append(cfg.DeviceIsolation, config.IsolationSpec{To: "air"})
	files := m.store()
	for _, n := range Nodes(cfg) {
		if n.ID == "air" {
			f, _ := read(context.Background(), cfg, Options{Runner: m, Home: m.home, Now: now, Air: ao}, files, n, files.load(n))
			if f.State != Isolated {
				t.Fatalf("isolated air state = %s", f.State)
			}
		}
	}
	if _, err := os.Stat(recFile); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("ssh ran for isolated node")
	}
}

func TestAirSameLabelOnTwoNodes(t *testing.T) {
	t.Setenv("PATH", "")
	m := newMac(t)
	cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON("com.noa.example.sync"))
	// Make Mini's group id match systems.json ("upkeep") by seeding Mini via MiniStatus.
	miniStatus, _ := json.Marshal(probe.HostStatus{
		SchemaVersion: 1, CheckedAt: stamp(now), Host: "example-mini", CoreCount: 14,
		Metrics: probe.SystemMetrics{Load1: 1.0},
		Groups:  []probe.SystemGroup{{ID: "upkeep", Title: "Workload clusters / Kit and workspace upkeep", Rows: []probe.JobRow{{ID: "user:com.noa.example.sync", Name: "com.noa.example.sync", State: "ok"}}}},
	})
	rep, code := fleetRun(t, m, cfg, func(o *Options) { o.MiniStatus = bytes.NewReader(miniStatus); o.Air = ao })
	if code != 0 || len(rep.Groups) != 1 || !slices.Equal(keys(rep), []string{"mini/user:com.noa.example.sync", "air/user:com.noa.example.sync"}) {
		t.Fatalf("code=%d groups=%+v rows=%v errs=%v", code, rep.Groups, keys(rep), rep.Errors)
	}
}

func TestAirLogPathNeverComesOut(t *testing.T) {
	t.Setenv("PATH", "")
	injected := `{"schema_version":1,"checked_at":"2026-12-22T07:02:00Z","cli_version":"v1","jobs":[{"label":"com.noa.example.sync","state":"ok","log_path":"/Users/noa/Library/Logs/private.log"}]}`
	m := newMac(t)
	cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", injected)
	rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	if code != 0 {
		t.Fatalf("code=%d errs=%v", code, rep.Errors)
	}
	repJSON, _ := json.Marshal(rep)
	var printed bytes.Buffer
	rep.Print(&printed)
	nodeFileBytes, _ := os.ReadFile(filepath.Join(m.store().dir, "air.json"))
	for label, data := range map[string]string{"report": string(repJSON), "printed": printed.String(), "nodeFile": string(nodeFileBytes)} {
		if strings.Contains(data, "private.log") {
			t.Fatalf("log path leaked into %s: %s", label, data)
		}
	}
}

func TestAirNoSecretInAnyOutput(t *testing.T) {
	t.Setenv("PATH", "")
	for _, tc := range []struct {
		name, sshMode string
		connectCode   int
		addEcho       bool
	}{
		{"ok", "ok", 200, false},
		{"connect_401", "ok", 401, false},
		{"ssh_echo", "echo_secret_fail", 200, false},
		{"add_echo", "ok", 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMac(t)
			cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", tc.connectCode, tc.sshMode, sampleAirJSON())
			if tc.addEcho {
				ao.AddBin = airWrapper(t, t.TempDir(), "echo-add", "add", "AIR_TEST_ADD_ECHO_SECRET=1")
			}
			rep, _ := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
			repJSON, _ := json.Marshal(rep)
			var printed bytes.Buffer
			rep.Print(&printed)
			for _, secret := range []string{airKeySentinel, airTokenSentinel} {
				if strings.Contains(string(repJSON), secret) || strings.Contains(printed.String(), secret) {
					t.Fatalf("secret leaked in report/print for %s", tc.name)
				}
			}
			// Scan every file in state and temp agent dir (excluding the seeded Connect token file itself).
			_ = filepath.WalkDir(m.home, func(p string, d fs.DirEntry, _ error) error {
				if d.IsDir() || filepath.Base(p) == "fleet-connect-token" {
					return nil
				}
				b, _ := os.ReadFile(p)
				for _, secret := range []string{airKeySentinel, airTokenSentinel} {
					if strings.Contains(string(b), secret) {
						t.Errorf("secret leaked into %s", p)
					}
				}
				return nil
			})
		})
	}
}

func TestAirAgentExitsBeforeSocketGivesKeyRefused(t *testing.T) {
	m := newMac(t)
	cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
	exitAgent := filepath.Join(t.TempDir(), "exit-agent")
	must(t, os.WriteFile(exitAgent, []byte("#!/bin/sh\nexit 1\n"), 0o700))
	ao.AgentBin = exitAgent
	start := time.Now()
	rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	got := node(t, rep, "air")
	if code != 1 || got.State != Refused || text(got.Reason) != reasonKeyRefused || time.Since(start) > 2*time.Second {
		t.Fatalf("code=%d got=(%s,%s) elapsed=%s errs=%v", code, got.State, text(got.Reason), time.Since(start), rep.Errors)
	}
	entries, err := os.ReadDir(ao.SocketDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("socket dir leaked: entries=%v err=%v", entries, err)
	}
}

func TestAirAgentClosedBeforeHubRecheck(t *testing.T) {
	t.Setenv("PATH", "")
	m := newMac(t)
	cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "no_answer", "")
	var hubCalled atomic.Bool
	var leftover atomic.Int64
	srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		hubCalled.Store(true)
		entries, _ := os.ReadDir(ao.SocketDir)
		leftover.Store(int64(len(entries)))
		_, _ = w.Write([]byte(hubArray(airNodeJSON(false, stamp(time.Now().UTC().Add(-time.Minute))))))
	})
	writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
	for i := range cfg.Devices {
		if cfg.Devices[i].ID == "build-mini" {
			cfg.Devices[i].RunnerpoolHub = srv.URL
		}
	}
	ao.HubWindow = 4 * time.Second
	ao.HubPoll = 50 * time.Millisecond
	rep, _ := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	got := node(t, rep, "air")
	if !hubCalled.Load() {
		t.Fatal("Hub recheck did not run")
	}
	if leftover.Load() != 0 {
		t.Fatalf("ssh-agent socket dir still present during Hub recheck (entries=%d)", leftover.Load())
	}
	if got.State != Away || text(got.Reason) != reasonHubNotConnected {
		t.Fatalf("got (%s,%s), want (away,hub_not_connected)", got.State, text(got.Reason))
	}
}

func TestAirContextCancelClosesAgent(t *testing.T) {
	m := newMac(t)
	seed(t, m, "air", Up, oldRows("ok"))
	cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
	sockRec := filepath.Join(t.TempDir(), "agent-sock.txt")
	waitSSH := filepath.Join(t.TempDir(), "wait-ssh")
	script := "#!/bin/sh\n" +
		"for a in \"$@\"; do\n" +
		"  case \"$a\" in IdentityAgent=*) printf '%s' \"${a#IdentityAgent=}\" > \"" + sockRec + "\" ;; esac\n" +
		"done\n" +
		"exec /bin/sleep 60\n"
	must(t, os.WriteFile(waitSSH, []byte(script), 0o700))
	ao.SSHBin = waitSSH
	ao.ReadLimit = 10 * time.Second

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _, _ = Status(ctx, cfg, Options{Runner: m, ConfigPath: filepath.Join(m.home, "minihost.toml"), Home: m.home, Version: "v-test", Now: now, NodeID: "air", Air: ao})
	}()
	var sock string
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(sockRec); err == nil && len(b) > 0 {
			sock = string(b)
			if _, serr := os.Lstat(sock); serr == nil {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if sock == "" {
		cancel()
		<-done
		t.Fatal("fake ssh never recorded IdentityAgent socket")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Status did not stop after context cancel")
	}
	if _, err := os.Stat(sock); !os.IsNotExist(err) {
		t.Fatalf("socket still exists after cancel: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(sock)); !os.IsNotExist(err) {
		t.Fatalf("agent dir still exists after cancel: %v", err)
	}
	saved := m.store().load(Node{ID: "air", Access: AccessJobs})
	if saved.State != Up || saved.AsOf != earlier {
		t.Fatalf("canceled read modified saved state: %+v", saved)
	}
}

func TestAirFlockCrossProcessSkipsReadAndReturnsSaved(t *testing.T) {
	m := newMac(t)
	seed(t, m, "air", Up, oldRows("ok"))
	cfg, ao, recFile := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
	var connectCalls atomic.Int64
	fakeKey := testenv.KeyFile(airKeySentinel)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connectCalls.Add(1)
		switch r.URL.Path {
		case "/v1/vaults":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"id": "v1", "name": "example"}})
		case "/v1/vaults/v1/items":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"id": "i1", "title": "air-reader"}})
		case "/v1/vaults/v1/items/i1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "i1", "fields": []map[string]string{{"id": "f1", "label": "private key", "value": fakeKey}}})
		}
	}))
	t.Cleanup(srv.Close)
	ao.ConnectURL = srv.URL

	// First file descriptor holds the exclusive flock on air.lock.
	must(t, os.MkdirAll(m.store().dir, 0o700))
	lockPath := filepath.Join(m.store().dir, "air.lock")
	fd1, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|syscall.O_CLOEXEC, 0o600)
	must(t, err)
	defer fd1.Close()
	must(t, syscall.Flock(int(fd1.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))

	// Air read opens a second file descriptor; must skip Connect and SSH and return saved state.
	rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	got := node(t, rep, "air")
	if code != 0 || got.State != Up || text(got.AsOf) != earlier || len(keys(rep)) != 1 {
		t.Fatalf("while locked: code=%d got=%+v keys=%v errs=%v", code, got, keys(rep), rep.Errors)
	}
	if connectCalls.Load() != 0 {
		t.Fatalf("Connect called %d times while node lock was held", connectCalls.Load())
	}
	if _, serr := os.Stat(recFile); !errors.Is(serr, fs.ErrNotExist) {
		t.Fatal("ssh ran while node lock was held")
	}

	// Release fd1: next read acquires fd2 and succeeds.
	must(t, syscall.Flock(int(fd1.Fd()), syscall.LOCK_UN))
	must(t, fd1.Close())
	rep, code = fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	got = node(t, rep, "air")
	if code != 0 || got.State != Up || text(got.AsOf) != stamp(now) || connectCalls.Load() == 0 {
		t.Fatalf("after unlock: code=%d got=%+v connectCalls=%d errs=%v", code, got, connectCalls.Load(), rep.Errors)
	}
}

// covers: N5c N10c N15c N20c N25
func TestAirConnectUnreachableGivesOldAndDoesNotStay(t *testing.T) {
	t.Setenv("PATH", "")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	closedURL := "http://" + ln.Addr().String()
	must(t, ln.Close())
	srv503 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv503.Close)

	for _, src := range []struct{ name, url string }{{"closed_port", closedURL}, {"http_503", srv503.URL}} {
		for _, before := range allState {
			t.Run(src.name+"/"+string(before), func(t *testing.T) {
				m := newMac(t)
				seed(t, m, "air", before, oldRows("ok"))
				cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
				ao.ConnectURL = src.url
				rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
				got := node(t, rep, "air")
				if before == Refused {
					if code != 1 || got.State != Refused || text(got.Reason) != reasonKeyRefused || text(got.AsOf) != earlier {
						t.Fatalf("refused stayed? code=%d got=(%s,%s) as_of=%s", code, got.State, text(got.Reason), text(got.AsOf))
					}
					return
				}
				if code != 1 || got.State != Old || text(got.Reason) != reasonConnectUnreachable {
					t.Fatalf("code=%d got=(%s,%s) want=(old,%s) errs=%v", code, got.State, text(got.Reason), reasonConnectUnreachable, rep.Errors)
				}
				if before != Unread && text(got.AsOf) != earlier {
					t.Fatalf("connect outage changed as_of: %s", text(got.AsOf))
				}
			})
		}
	}

	// Recovery 1: Connect back + Air answering -> up (not sticky).
	m := newMac(t)
	cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
	goodConnect := ao.ConnectURL
	ao.ConnectURL = closedURL
	rep, _ := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	if node(t, rep, "air").State != Old || text(node(t, rep, "air").Reason) != reasonConnectUnreachable {
		t.Fatalf("expected old/connect_unreachable, got %+v", node(t, rep, "air"))
	}
	ao.ConnectURL = goodConnect
	rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	if code != 0 || node(t, rep, "air").State != Up || node(t, rep, "air").Reason != nil {
		t.Fatalf("recovery to up failed: code=%d got=%+v errs=%v", code, node(t, rep, "air"), rep.Errors)
	}

	// Recovery 2: Connect outage -> Connect back + Air sleeping -> away (not stuck in refused).
	m2 := newMac(t)
	srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hubArray(airNodeJSON(false, stamp(time.Now().UTC().Add(-time.Minute))))))
	})
	writeHubFiles(t, m2.home, []byte(testHubToken), 0o600, certPEM(t, srv))
	cfg2, ao2, _ := airEnv(t, m2, srv.URL, 200, "no_answer", "")
	goodConnect2 := ao2.ConnectURL
	ao2.ConnectURL = closedURL
	ao2.HubWindow = 4 * time.Second
	ao2.HubPoll = 50 * time.Millisecond
	rep, _ = fleetRun(t, m2, cfg2, func(o *Options) { o.NodeID = "air"; o.Air = ao2 })
	if node(t, rep, "air").State != Old {
		t.Fatalf("expected old before sleep recovery, got %+v", node(t, rep, "air"))
	}
	ao2.ConnectURL = goodConnect2
	rep, _ = fleetRun(t, m2, cfg2, func(o *Options) { o.NodeID = "air"; o.Air = ao2 })
	if got := node(t, rep, "air"); got.State != Away || text(got.Reason) != reasonHubNotConnected {
		t.Fatalf("recovery to away failed: got (%s,%s)", got.State, text(got.Reason))
	}
}

func TestAirReadLimitIncludesKeyFetch(t *testing.T) {
	m := newMac(t)
	cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
	fakeKey := testenv.KeyFile(airKeySentinel)
	slowConnect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/vaults" {
			time.Sleep(1000 * time.Millisecond)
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
	t.Cleanup(slowConnect.Close)
	outFile := filepath.Join(t.TempDir(), "ok.json")
	must(t, os.WriteFile(outFile, []byte(sampleAirJSON()), 0o600))
	slowSSH := filepath.Join(t.TempDir(), "slow-ssh")
	must(t, os.WriteFile(slowSSH, []byte("#!/bin/sh\n/bin/sleep 4\ncat \""+outFile+"\"\n"), 0o700))
	ao.ConnectURL = slowConnect.URL
	ao.SSHBin = slowSSH
	ao.ReadLimit = 4500 * time.Millisecond
	ao.HubWindow = 50 * time.Millisecond

	start := time.Now()
	rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	got := node(t, rep, "air")
	if code != 1 || got.State != Old {
		t.Fatalf("shared ReadLimit not enforced (Connect 1.0s + SSH 4.0s > 4.5s): code=%d got=(%s,%s) elapsed=%s errs=%v", code, got.State, text(got.Reason), time.Since(start), rep.Errors)
	}
}

func TestAirSystemsJSONBroken(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before State
		setup  func(path string)
		wantSt State
	}{
		{"missing_from_up", Up, func(p string) { _ = os.Remove(p) }, Old},
		{"malformed_from_up", Up, func(p string) { _ = os.WriteFile(p, []byte("{bad"), 0o600) }, Old},
		{"missing_from_refused", Refused, func(p string) { _ = os.Remove(p) }, Refused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", "")
			m := newMac(t)
			seed(t, m, "air", tc.before, oldRows("ok"))
			cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
			tc.setup(cfg.Tool("systems"))
			rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
			got := node(t, rep, "air")
			if code != 1 || got.State != tc.wantSt || text(got.AsOf) != earlier {
				t.Fatalf("code=%d got=%+v wantState=%s errs=%v", code, got, tc.wantSt, rep.Errors)
			}
			if !strings.Contains(strings.Join(rep.Errors, " "), "systems.json") {
				t.Fatalf("expected systems.json error, got %v", rep.Errors)
			}
		})
	}
}

func TestAirInvalidSSHUserOrAddress(t *testing.T) {
	for _, tc := range []struct{ name, user, ip string }{
		{"empty_user", "", "198.51.100.12"},
		{"flag_user", "-oProxyCommand=x", "198.51.100.12"},
		{"shell_user", "noa;id", "198.51.100.12"},
		{"empty_ip", "noa", ""},
		{"hostname_ip", "noa", "noa-air.local"},
		{"flag_ip", "noa", "-oFoo=1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMac(t)
			cfg, ao, recFile := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
			var connectCalls atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				connectCalls.Add(1)
			}))
			t.Cleanup(srv.Close)
			ao.ConnectURL = srv.URL
			for i := range cfg.Devices {
				if cfg.Devices[i].ID == "air" {
					cfg.Devices[i].SSHUser = tc.user
					cfg.Devices[i].TailscaleIP = tc.ip
				}
			}
			rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
			got := node(t, rep, "air")
			if code != 1 || got.State != Refused || text(got.Reason) != reasonKeyRefused {
				t.Fatalf("code=%d got=(%s,%s) errs=%v", code, got.State, text(got.Reason), rep.Errors)
			}
			if connectCalls.Load() != 0 {
				t.Fatalf("Connect called %d times for invalid target", connectCalls.Load())
			}
			if _, serr := os.Stat(recFile); !errors.Is(serr, fs.ErrNotExist) {
				t.Fatal("ssh ran for invalid target")
			}
		})
	}
}

func TestAirNon255ExitDoesNotAskHub(t *testing.T) {
	t.Setenv("PATH", "")
	var hubCalls atomic.Int64
	srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		hubCalls.Add(1)
		_, _ = w.Write([]byte(hubArray(airNodeJSON(false, stamp(time.Now().UTC().Add(-time.Minute))))))
	})
	writeErrSSH := func(t *testing.T, exitCode int, stdout, stderr string) string {
		t.Helper()
		d := t.TempDir()
		outFile := filepath.Join(d, "out.txt")
		errFile := filepath.Join(d, "err.txt")
		must(t, os.WriteFile(outFile, []byte(stdout), 0o600))
		must(t, os.WriteFile(errFile, []byte(stderr), 0o600))
		p := filepath.Join(d, "fake-ssh")
		script := "#!/bin/sh\ncat \"" + outFile + "\"\ncat \"" + errFile + "\" >&2\nexit " + strconv.Itoa(exitCode) + "\n"
		must(t, os.WriteFile(p, []byte(script), 0o700))
		return p
	}
	errJSON := `{"schema_version":1,"checked_at":"2026-12-22T07:02:00Z","cli_version":"v1","jobs":[],"errors":["launchctl list failed"]}`
	for _, tc := range []struct {
		name      string
		before    State
		exitCode  int
		stdout    string
		stderr    string
		wantState State
		wantReas  string
		wantErr   string
		wantHub   bool
	}{
		{"exit_1_readable_answer", Up, 1, errJSON, "", Old, reasonNoAnswer, "air: launchctl list failed", false},
		{"exit_1_readable_keeps_refused", Refused, 1, errJSON, "", Refused, reasonKeyRefused, "air: launchctl list failed", false},
		{"exit_1_unreadable", Up, 1, "", "", Old, reasonNoAnswer, "air: node command exited 1", false},
		{"exit_2_unknown_verb", Up, 2, "", "minihost: \"node status\" is not in this build\n", Refused, reasonCLIMissing, "does not support node status", false},
		{"exit_2_other", Up, 2, "", "minihost: bad flag\n", Refused, reasonSchemaDiffers, "exit 2", false},
		{"exit_127", Up, 127, "", "bash: minihost: command not found\n", Refused, reasonCLIMissing, "CLI missing", false},
		{"exit_255_asks_hub", Up, 255, "", "ssh: connect to host 198.51.100.12 port 22: Operation timed out\n", Away, reasonHubNotConnected, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hubCalls.Store(0)
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
			seed(t, m, "air", tc.before, oldRows("ok"))
			cfg, ao, _ := airEnv(t, m, srv.URL, 200, "ok", sampleAirJSON())
			ao.SSHBin = writeErrSSH(t, tc.exitCode, tc.stdout, tc.stderr)
			ao.HubWindow = 4 * time.Second
			ao.HubPoll = 50 * time.Millisecond
			rep, _ := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
			got := node(t, rep, "air")
			if got.State != tc.wantState || text(got.Reason) != tc.wantReas {
				t.Fatalf("got=(%s,%s) want=(%s,%s) errs=%v", got.State, text(got.Reason), tc.wantState, tc.wantReas, rep.Errors)
			}
			if tc.wantHub && hubCalls.Load() == 0 {
				t.Fatalf("expected Hub call on exit %d, got 0", tc.exitCode)
			}
			if !tc.wantHub && hubCalls.Load() != 0 {
				t.Fatalf("Hub called %d times on non-255 exit %d", hubCalls.Load(), tc.exitCode)
			}
			if tc.wantErr != "" && !strings.Contains(strings.Join(rep.Errors, " | "), tc.wantErr) {
				t.Fatalf("missing %q in errors %v", tc.wantErr, rep.Errors)
			}
			if tc.before != Unread && text(got.AsOf) != earlier {
				t.Fatalf("failed read changed as_of: %s", text(got.AsOf))
			}
		})
	}
}

func TestAirAgentTimeoutGivesOldNotRefused(t *testing.T) {
	t.Run("agent_socket_timeout", func(t *testing.T) {
		m := newMac(t)
		seed(t, m, "air", Up, oldRows("ok"))
		cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
		goodAgent := ao.AgentBin
		hangAgent := filepath.Join(t.TempDir(), "hang-agent")
		must(t, os.WriteFile(hangAgent, []byte("#!/bin/sh\nexec /bin/sleep 60\n"), 0o700))
		ao.AgentBin = hangAgent
		ao.ReadLimit = 500 * time.Millisecond
		rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
		got := node(t, rep, "air")
		if code != 1 || got.State != Old || text(got.Reason) != reasonNoAnswer {
			t.Fatalf("agent timeout: code=%d got=(%s,%s) want=(old,no_answer) errs=%v", code, got.State, text(got.Reason), rep.Errors)
		}
		// Recovers to Up on next good read.
		ao.AgentBin = goodAgent
		ao.ReadLimit = 6 * time.Second
		rep, code = fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
		if code != 0 || node(t, rep, "air").State != Up {
			t.Fatalf("recovery failed: code=%d got=%+v errs=%v", code, node(t, rep, "air"), rep.Errors)
		}
	})

	t.Run("ssh_add_timeout", func(t *testing.T) {
		m := newMac(t)
		seed(t, m, "air", Up, oldRows("ok"))
		cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
		hangAdd := filepath.Join(t.TempDir(), "hang-add")
		must(t, os.WriteFile(hangAdd, []byte("#!/bin/sh\nexec /bin/sleep 60\n"), 0o700))
		ao.AddBin = hangAdd
		ao.ReadLimit = 1200 * time.Millisecond
		rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
		got := node(t, rep, "air")
		if code != 1 || got.State != Old || text(got.Reason) != reasonNoAnswer {
			t.Fatalf("ssh-add timeout: code=%d got=(%s,%s) want=(old,no_answer) errs=%v", code, got.State, text(got.Reason), rep.Errors)
		}
	})

	t.Run("stays_refused_if_previously_refused", func(t *testing.T) {
		m := newMac(t)
		seed(t, m, "air", Refused, oldRows("ok"))
		cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", sampleAirJSON())
		hangAgent := filepath.Join(t.TempDir(), "hang-agent")
		must(t, os.WriteFile(hangAgent, []byte("#!/bin/sh\nexec /bin/sleep 60\n"), 0o700))
		ao.AgentBin = hangAgent
		ao.ReadLimit = 500 * time.Millisecond
		rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
		got := node(t, rep, "air")
		if code != 1 || got.State != Refused || text(got.Reason) != reasonKeyRefused {
			t.Fatalf("refused node changed on agent timeout: code=%d got=(%s,%s)", code, got.State, text(got.Reason))
		}
	})
}

func TestAirReloadsNodeFileAfterLock(t *testing.T) {
	t.Setenv("PATH", "")
	m := newMac(t)
	srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hubArray(airNodeJSON(false, stamp(time.Now().UTC().Add(-time.Minute))))))
	})
	writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
	seed(t, m, "air", Up, oldRows("ok"))
	cfg, ao, _ := airEnv(t, m, srv.URL, 200, "no_answer", "")
	ao.HubWindow = 4 * time.Second
	ao.HubPoll = 50 * time.Millisecond

	files := m.store()
	n := Node{ID: "air", Name: "Air", Access: AccessJobs}
	stale := files.load(n)
	if stale.State != Up {
		t.Fatalf("expected stale Up, got %+v", stale)
	}
	// Another process wrote refused while we waited for the lock.
	seed(t, m, "air", Refused, oldRows("ok"))
	got, _ := readAirNode(context.Background(), cfg, Options{Runner: m, ConfigPath: filepath.Join(m.home, "minihost.toml"), Home: m.home, Version: "v-test", Now: now, Air: ao}, files, n, stale)
	if got.State != Refused || got.Reason != reasonKeyRefused {
		t.Fatalf("readAirNode used stale pre-lock state: got=(%s,%s) want=(refused,%s)", got.State, got.Reason, reasonKeyRefused)
	}
}

func TestAirNodeAnswerErrorsShownOnExit0(t *testing.T) {
	t.Setenv("PATH", "")
	body := `{"schema_version":1,"checked_at":"2026-12-22T07:02:00Z","cli_version":"v1","jobs":[{"label":"com.noa.example.sync","state":"ok"}],"errors":["sysctl probe failed\nline2","df probe failed"]}`
	m := newMac(t)
	cfg, ao, _ := airEnv(t, m, "https://127.0.0.1:9", 200, "ok", body)
	rep, code := fleetRun(t, m, cfg, func(o *Options) { o.NodeID = "air"; o.Air = ao })
	got := node(t, rep, "air")
	if code != 0 || got.State != Up {
		t.Fatalf("code=%d got=%+v errs=%v", code, got, rep.Errors)
	}
	if !slices.Contains(rep.Errors, "air: sysctl probe failed line2") || !slices.Contains(rep.Errors, "air: df probe failed") {
		t.Fatalf("missing node errors in report.Errors: %v", rep.Errors)
	}
}

const contractFile = "../../contract.json"

var writeContract = flag.Bool("write-contract", false, "write contract.json again")

// contract.json is what scripts of a host may lean on: the fixed ssh options of a read, and the script of a push.
// The two parts of the hash in the script are first12sha and rest52sha.
func TestContractIsInStep(t *testing.T) {
	args, err := airSSHArgs(config.DeviceSpec{ID: "node", SSHUser: "me", TailscaleIP: "192.0.2.1"}, "{pub}", "{socket}", "{hosts}")
	if err != nil {
		t.Fatal(err)
	}
	var options []string
	for i, a := range args {
		// A value of one node is no part of the contract: {pub}, {socket}, {hosts} and the id.
		if a == "-o" && !strings.Contains(args[i+1], "{") && args[i+1] != "HostKeyAlias=node" {
			options = append(options, args[i+1])
		}
	}
	slices.Sort(options)
	var want bytes.Buffer
	enc := json.NewEncoder(&want)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(struct {
		Format     int      `json:"format"`
		SSHOptions []string `json:"ssh_options"`
		PushScript string   `json:"push_script"`
	}{1, options, pushRemoteScript("{codesign}", "{first12sha}{rest52sha}", "{team}")}); err != nil {
		t.Fatal(err)
	}
	if *writeContract {
		must(t, os.WriteFile(contractFile, want.Bytes(), 0o644))
	}
	if got, err := os.ReadFile(contractFile); err != nil || !bytes.Equal(got, want.Bytes()) {
		t.Fatalf("contract.json is old (%v). Run: go test ./internal/fleet -run TestContractIsInStep -write-contract. Then copy it to the grant scripts of the host and run its test-fleet-contract.sh", err)
	}
}
