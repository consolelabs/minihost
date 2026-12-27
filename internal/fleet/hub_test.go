package fleet

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

const testHubToken = "rp-viewer-secret-sentinel-9911"

func intPtr(n int) *int { return &n }

func sameRunner(a, b *Runner) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.State != b.State || a.Connected != b.Connected || a.Paused != b.Paused || a.Draining != b.Draining || a.LastContact != b.LastContact || a.Disk != b.Disk {
		return false
	}
	if a.RunningJobs == nil || b.RunningJobs == nil {
		return a.RunningJobs == b.RunningJobs
	}
	return *a.RunningJobs == *b.RunningJobs
}

func jobCount(r *Runner, want int) bool {
	return r != nil && r.RunningJobs != nil && *r.RunningJobs == want
}

func certPEM(t *testing.T, srv *httptest.Server) []byte {
	t.Helper()
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
}

func writeHubFiles(t *testing.T, home string, token []byte, tokenMode fs.FileMode, cert []byte) (string, string) {
	t.Helper()
	dir := filepath.Join(home, ".config", "minihost")
	must(t, os.MkdirAll(dir, 0o700))
	tokPath := filepath.Join(dir, hubTokenFile)
	if token != nil {
		must(t, os.WriteFile(tokPath, token, tokenMode))
		must(t, os.Chmod(tokPath, tokenMode))
	}
	certPath := filepath.Join(dir, hubCertFile)
	if cert != nil {
		must(t, os.WriteFile(certPath, cert, 0o600))
		must(t, os.Chmod(certPath, 0o600))
	}
	return tokPath, certPath
}

func hubConfig(t *testing.T, hubURL string) *config.Config {
	t.Helper()
	c := loadConfig(t)
	for i := range c.Devices {
		if c.Devices[i].ID == "build-mini" {
			c.Devices[i].RunnerpoolHub = hubURL
		}
		if c.Devices[i].ID == "air" {
			c.Devices[i].FleetAccess = ""
		}
	}
	return c
}

func seedRunner(t *testing.T, m *fakeMac, id string, s State, reason string, r *Runner) {
	t.Helper()
	if s == Unread {
		return
	}
	f := nodeFile{ID: id, State: s, Reason: reason, ReadAt: earlier, AsOf: earlier}
	if r != nil {
		cp := *r
		f.Answer = &Answer{Runner: &cp}
	}
	must(t, m.store().save(f))
}

func newAuthHub(t *testing.T, fn func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var calls atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != hubNodesPath {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+testHubToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprintf(w, "denied token %s", r.Header.Get("Authorization"))
			return
		}
		fn(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func newSelfSignedCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	must(t, err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// newOwnCertServer creates a TLS test server with a fresh self-signed certificate,
// unlike httptest.NewTLSServer which reuses Go's shared internal test certificate.
func newOwnCertServer(t *testing.T, fn func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var calls atomic.Int64
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fn(w, r)
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{newSelfSignedCert(t)}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, &calls
}

func hubArray(nodes string) string {
	return `[` + nodes + `]`
}

func airNodeJSON(connected bool, lastSeen string) string {
	return fmt.Sprintf(`{"name":"example-air","state":"ready","paused":false,"draining":false,"connected":%t,"last_seen":%q,"active_leases":[],"capacity":{"disk_pressure_state":"normal"}}`, connected, lastSeen)
}

func buildNodeJSON(state string, connected bool, lastSeen, disk string, leases int) string {
	return buildNodeFlagsJSON(state, connected, false, false, lastSeen, disk, leases)
}

func buildNodeFlagsJSON(state string, connected, paused, draining bool, lastSeen, disk string, leases int) string {
	items := make([]string, leases)
	for i := range leases {
		items[i] = fmt.Sprintf(`"lease-item-%d"`, i)
	}
	return fmt.Sprintf(`{"name":"build-mini","state":%q,"paused":%t,"draining":%t,"connected":%t,"last_seen":%q,"active_leases":[%s],"capacity":{"disk_pressure_state":%q}}`,
		state, paused, draining, connected, lastSeen, strings.Join(items, ","), disk)
}

func TestHubRecordedAnswerAndDroppedFields(t *testing.T) {
	fixture, err := os.ReadFile("testdata/hub-nodes.json")
	must(t, err)
	if len(fixture) <= 4096 {
		t.Fatalf("fixture size %d is not larger than 4096 bytes", len(fixture))
	}
	if bytes.TrimSpace(fixture)[0] != '[' {
		t.Fatalf("fixture must be a bare JSON array")
	}
	wantRunner := Runner{State: "ready", Connected: true, LastContact: "2026-12-22T07:01:52Z", Disk: "normal", RunningJobs: intPtr(2)}
	for name, body := range map[string][]byte{
		"bare array": fixture,
		"wrapped":    append(append([]byte(`{"ok":true,"nodes":`), fixture...), '}'),
	} {
		t.Run(name, func(t *testing.T) {
			srv, calls := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(body)
			})
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken+"\n"), 0o600, certPEM(t, srv))
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), nil)
			if calls.Load() != 1 {
				t.Fatalf("hub calls=%d, want 1", calls.Load())
			}
			got := node(t, rep, "build-mini")
			if code != 0 || got.State != Up || got.Reason != nil || text(got.Source) != "runnerpool_hub" ||
				text(got.ReadAt) != stamp(now) || text(got.AsOf) != stamp(now) || !sameRunner(got.Runner, &wantRunner) {
				t.Fatalf("code=%d node=%+v runner=%+v", code, got, got.Runner)
			}
			wantRows := []string{"build-mini/hub:runner-node", "mini/user:com.noa.example.sync"}
			gotRows := keys(rep)
			slices.Sort(gotRows)
			if !slices.Equal(gotRows, wantRows) {
				t.Fatalf("rows=%v, want %v", gotRows, wantRows)
			}
			ciIdx := slices.IndexFunc(rep.Groups, func(g Group) bool { return g.ID == "ci" })
			if ciIdx < 0 || rep.Groups[ciIdx].Title != "CI runners" || len(rep.Groups[ciIdx].Rows) != 1 {
				t.Fatalf("ci group=%+v", rep.Groups)
			}
			row := rep.Groups[ciIdx].Rows[0]
			if row.Node != "build-mini" || row.Job.ID != "hub:runner-node" || row.Job.Name != "Runner node" || row.Job.State != "running" || !row.Job.Running {
				t.Fatalf("runner row=%+v", row)
			}
			rawReport, err := json.Marshal(rep)
			must(t, err)
			rawFile, err := os.ReadFile(filepath.Join(m.store().dir, "build-mini.json"))
			must(t, err)
			var printed bytes.Buffer
			rep.Print(&printed)
			forbiddenEverywhere := []string{
				testHubToken,
				"profile", "capabilities", "image_digests", "cert_serial", "tags", "share_allowlist",
				"owner_login", "telemetry", "network_badge", "boot_session_id",
				"repositories", "active_leases", `"leases"`, `"vms"`, "vm_name", `"owners"`,
				"node-id-sentinel-", "profile-sentinel-", "cap-sentinel-", "digest-sentinel-",
				"cert-sentinel-", "tag-sentinel-", "allow-sentinel-", "owner-sentinel-",
				"vm-sentinel-", "badge-sentinel-", "cli-ver-sentinel-", "boot-sentinel-",
				"reason-sentinel-", "acme-example/", "lease-sentinel-", "cap-lease-sentinel-",
			}
			for target, blob := range map[string]string{
				"report JSON": string(rawReport),
				"node file":   string(rawFile),
				"printed":     printed.String(),
			} {
				for _, bad := range forbiddenEverywhere {
					if strings.Contains(blob, bad) {
						t.Errorf("%s leaked %q", target, bad)
					}
				}
			}
			if strings.Contains(string(rawFile), "cli_version") {
				t.Errorf("node file leaked cli_version: %s", rawFile)
			}
		})
	}

	t.Run("zero last_seen means never heard", func(t *testing.T) {
		srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(hubArray(buildNodeJSON("ready", true, "0001-01-01T00:00:00Z", "normal", 0) + "," + airNodeJSON(true, "0001-01-01T00:00:00Z"))))
		})
		m := newMac(t)
		tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
		got := node(t, rep, "build-mini")
		if code != 0 || got.State != Up || got.Runner == nil || got.Runner.LastContact != "" {
			t.Fatalf("code=%d node=%+v runner=%+v", code, got, got.Runner)
		}
		h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: time.Second, maxBytes: hubMaxBytes}
		airDev := config.DeviceSpec{ID: "air", TailscaleName: "example-air"}
		if st, rsn := airFromHub(Up, "", now, h.read(context.Background()), airDev); st != Away || rsn != reasonNoNewContact {
			t.Fatalf("air zero last_seen got (%s, %s), want (away, no_new_contact)", st, rsn)
		}
	})
}

func TestHubMergesMiniCIGroup(t *testing.T) {
	srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hubArray(buildNodeJSON("ready", true, "2026-12-22T07:01:52Z", "normal", 1))))
	})
	for name, buildFirst := range map[string]bool{"mini first": false, "build-mini first": true} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
			cfg := hubConfig(t, srv.URL)
			if buildFirst {
				miniIdx := slices.IndexFunc(cfg.Devices, func(d config.DeviceSpec) bool { return d.ID == "mini" })
				buildIdx := slices.IndexFunc(cfg.Devices, func(d config.DeviceSpec) bool { return d.ID == "build-mini" })
				cfg.Devices[miniIdx], cfg.Devices[buildIdx] = cfg.Devices[buildIdx], cfg.Devices[miniIdx]
			}
			miniStatus, err := json.Marshal(probe.HostStatus{
				SchemaVersion: 1,
				Host:          cfg.Host.Name,
				CheckedAt:     stamp(now),
				Groups: []probe.SystemGroup{{
					ID:    "ci",
					Title: "Platform clusters / CI runners",
					Rows:  []probe.JobRow{{ID: "user:com.noa.example.runner", Name: "Example runner", Domain: "user", Running: true, State: "running"}},
				}},
			})
			must(t, err)
			rep, code := fleetRun(t, m, cfg, func(o *Options) { o.MiniStatus = bytes.NewReader(miniStatus) })
			if code != 0 {
				t.Fatalf("code=%d errors=%v", code, rep.Errors)
			}
			var ciGroups []Group
			for _, g := range rep.Groups {
				if g.ID == "ci" {
					ciGroups = append(ciGroups, g)
				}
			}
			if len(ciGroups) != 1 || ciGroups[0].Title != "Platform clusters / CI runners" {
				t.Fatalf("ciGroups=%+v", ciGroups)
			}
			gotKeys := make([]string, len(ciGroups[0].Rows))
			for i, r := range ciGroups[0].Rows {
				gotKeys[i] = r.Key
			}
			slices.Sort(gotKeys)
			wantKeys := []string{"build-mini/hub:runner-node", "mini/user:com.noa.example.runner"}
			if !slices.Equal(gotKeys, wantKeys) {
				t.Fatalf("ci rows=%v, want %v", gotKeys, wantKeys)
			}
		})
	}
}

func TestHubBuildMiniAnswersAfterEveryState(t *testing.T) {
	oldRunner := &Runner{State: "ready", Connected: true, LastContact: earlier, Disk: "warning", RunningJobs: intPtr(9)}
	for _, before := range allState {
		t.Run(string(before), func(t *testing.T) {
			srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(buildNodeJSON("ready", true, "2026-12-22T07:01:52Z", "normal", 1))))
			})
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
			reason := ""
			if before == Refused {
				reason = reasonHubRefused
			}
			seedRunner(t, m, "build-mini", before, reason, oldRunner)
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			got := node(t, rep, "build-mini")
			if code != 0 || got.State != Up || got.Reason != nil || text(got.AsOf) != stamp(now) || !jobCount(got.Runner, 1) {
				t.Fatalf("code=%d node=%+v runner=%+v", code, got, got.Runner)
			}
		})
	}
	t.Run("disconnected runner fails exit code", func(t *testing.T) {
		srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(hubArray(buildNodeJSON("offline", false, "2026-12-22T07:00:00Z", "normal", 0))))
		})
		m := newMac(t)
		writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
		if code != 1 || node(t, rep, "build-mini").State != Up || rep.Groups[0].Rows[0].Job.State != "failed" {
			t.Fatalf("code=%d rep=%+v", code, rep)
		}
	})
}

func TestHubRunnerStatesAndFlags(t *testing.T) {
	for name, tc := range map[string]struct {
		body        string
		wantState   string
		wantJob     string
		wantRunning bool
		wantCode    int
		paused      bool
		draining    bool
	}{
		"ready":                   {buildNodeFlagsJSON("ready", true, false, false, "2026-12-22T07:01:52Z", "normal", 0), "ready", "running", true, 0, false, false},
		"busy":                    {buildNodeFlagsJSON("busy", true, false, false, "2026-12-22T07:01:52Z", "normal", 2), "busy", "running", true, 0, false, false},
		"draining":                {buildNodeFlagsJSON("draining", true, false, false, "2026-12-22T07:01:52Z", "normal", 0), "draining", "waiting", false, 0, false, false},
		"paused":                  {buildNodeFlagsJSON("paused", true, false, false, "2026-12-22T07:01:52Z", "normal", 0), "paused", "waiting", false, 0, false, false},
		"snoozed":                 {buildNodeFlagsJSON("snoozed", true, false, false, "2026-12-22T07:01:52Z", "normal", 0), "snoozed", "waiting", false, 0, false, false},
		"degraded":                {buildNodeFlagsJSON("degraded", true, false, false, "2026-12-22T07:01:52Z", "normal", 0), "degraded", "waiting", false, 0, false, false},
		"pending":                 {buildNodeFlagsJSON("pending", true, false, false, "2026-12-22T07:01:52Z", "normal", 0), "pending", "waiting", false, 0, false, false},
		"offline":                 {buildNodeFlagsJSON("offline", true, false, false, "2026-12-22T07:01:52Z", "normal", 0), "offline", "failed", false, 1, false, false},
		"revoked":                 {buildNodeFlagsJSON("revoked", true, false, false, "2026-12-22T07:01:52Z", "normal", 0), "revoked", "failed", false, 1, false, false},
		"removed":                 {buildNodeFlagsJSON("removed", true, false, false, "2026-12-22T07:01:52Z", "normal", 0), "removed", "failed", false, 1, false, false},
		"unhealthy":               {buildNodeFlagsJSON("unhealthy", true, false, false, "2026-12-22T07:01:52Z", "normal", 0), "unhealthy", "failed", false, 1, false, false},
		"unknown word":            {buildNodeFlagsJSON("free-text", true, false, false, "2026-12-22T07:01:52Z", "normal", 0), "unknown", "failed", false, 1, false, false},
		"paused flag":             {buildNodeFlagsJSON("ready", true, true, false, "2026-12-22T07:01:52Z", "normal", 0), "ready", "waiting", false, 0, true, false},
		"draining flag":           {buildNodeFlagsJSON("ready", true, false, true, "2026-12-22T07:01:52Z", "normal", 1), "ready", "waiting", false, 0, false, true},
		"disconnected drained":    {buildNodeFlagsJSON("ready", false, false, true, "2026-12-22T07:01:52Z", "normal", 0), "ready", "failed", false, 1, false, true},
		"offline with pause flag": {buildNodeFlagsJSON("offline", true, true, false, "2026-12-22T07:01:52Z", "normal", 0), "offline", "failed", false, 1, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(tc.body)))
			})
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			r := node(t, rep, "build-mini").Runner
			job := rep.Groups[0].Rows[0].Job
			if code != tc.wantCode || r == nil || r.State != tc.wantState || r.Paused != tc.paused || r.Draining != tc.draining || job.State != tc.wantJob || job.Running != tc.wantRunning {
				t.Fatalf("code=%d runner=%+v job=%+v", code, r, job)
			}
			// Saved runner files reload cleanly across the full state list.
			if loaded := m.store().load(Node{ID: "build-mini", Access: AccessRunnerpool}); loaded.State != Up || !sameRunner(loaded.Answer.Runner, r) {
				t.Fatalf("reloaded=%+v, want runner=%+v", loaded, r)
			}
		})
	}
}

func TestHubAbsentFieldsAndCapacity(t *testing.T) {
	airDev := config.DeviceSpec{ID: "air", TailscaleName: "example-air"}
	for name, body := range map[string]string{
		"missing connected": `{"name":"build-mini","state":"ready","last_seen":"2026-12-22T07:01:52Z","active_leases":[]}`,
		"missing last_seen": `{"name":"build-mini","state":"ready","connected":true,"active_leases":[]}`,
		"empty last_seen":   `{"name":"build-mini","state":"ready","connected":true,"last_seen":"","active_leases":[]}`,
	} {
		t.Run("build/"+name, func(t *testing.T) {
			srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(body)))
			})
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			if code != 1 || node(t, rep, "build-mini").State != Refused || text(node(t, rep, "build-mini").Reason) != reasonSchemaDiffers {
				t.Fatalf("code=%d node=%+v", code, node(t, rep, "build-mini"))
			}
		})
	}
	for name, body := range map[string]string{
		"missing connected": `{"name":"example-air","state":"ready","last_seen":"2026-12-22T07:01:52Z","active_leases":[]}`,
		"missing last_seen": `{"name":"example-air","state":"ready","connected":true,"active_leases":[]}`,
	} {
		t.Run("air/"+name, func(t *testing.T) {
			srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(body)))
			})
			m := newMac(t)
			tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
			h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: time.Second, maxBytes: hubMaxBytes}
			if st, rsn := airFromHub(Up, "", now, h.read(context.Background()), airDev); st != Old || rsn != reasonHubSilent {
				t.Fatalf("got (%s, %s), want (old, hub_silent)", st, rsn)
			}
		})
	}
	for name, body := range map[string]string{
		"absent capacity":            `{"name":"build-mini","state":"ready","connected":true,"last_seen":"2026-12-22T07:01:52Z","active_leases":[]}`,
		"absent disk_pressure_state": `{"name":"build-mini","state":"ready","connected":true,"last_seen":"2026-12-22T07:01:52Z","active_leases":[],"capacity":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(body)))
			})
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			got := node(t, rep, "build-mini")
			if code != 0 || got.State != Up || got.Runner == nil || got.Runner.Disk != "unknown" {
				t.Fatalf("code=%d node=%+v runner=%+v", code, got, got.Runner)
			}
		})
	}
	for name, tc := range map[string]struct {
		body    string
		wantNil bool
		wantVal int
		wantKey bool
	}{
		"missing active_leases": {`{"name":"build-mini","state":"ready","connected":true,"last_seen":"2026-12-22T07:01:52Z"}`, true, 0, false},
		"null active_leases":    {`{"name":"build-mini","state":"ready","connected":true,"last_seen":"2026-12-22T07:01:52Z","active_leases":null}`, true, 0, false},
		"empty active_leases":   {`{"name":"build-mini","state":"ready","connected":true,"last_seen":"2026-12-22T07:01:52Z","active_leases":[]}`, false, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(tc.body)))
			})
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			got := node(t, rep, "build-mini")
			if code != 0 || got.State != Up || got.Runner == nil {
				t.Fatalf("code=%d node=%+v", code, got)
			}
			if tc.wantNil && got.Runner.RunningJobs != nil {
				t.Fatalf("running_jobs=%v, want nil", *got.Runner.RunningJobs)
			}
			if !tc.wantNil && !jobCount(got.Runner, tc.wantVal) {
				t.Fatalf("running_jobs=%v, want %d", got.Runner.RunningJobs, tc.wantVal)
			}
			rawReport, err := json.Marshal(rep)
			must(t, err)
			rawFile, err := os.ReadFile(filepath.Join(m.store().dir, "build-mini.json"))
			must(t, err)
			for label, blob := range map[string]string{"report": string(rawReport), "node file": string(rawFile)} {
				hasKey := strings.Contains(blob, `"running_jobs"`)
				if hasKey != tc.wantKey {
					t.Fatalf("%s has running_jobs=%t, want %t: %s", label, hasKey, tc.wantKey, blob)
				}
			}
			if tc.wantKey && !strings.Contains(string(rawReport), `"running_jobs":0`) {
				t.Fatalf("report missing running_jobs:0: %s", rawReport)
			}
			reloaded, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini"; o.Last = true })
			if code != 0 || !sameRunner(node(t, reloaded, "build-mini").Runner, got.Runner) {
				t.Fatalf("last reload mismatch: code=%d got=%+v want=%+v", code, node(t, reloaded, "build-mini").Runner, got.Runner)
			}
		})
	}
}

func TestHubBadFieldOnOtherNodeIgnored(t *testing.T) {
	srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		badAir := `{"name":"example-air","state":"ready","connected":"yes","paused":1,"last_seen":"garbage","active_leases":{"bad":true},"capacity":"none"}`
		badName := `{"name":123,"connected":false}`
		stray := `"stray"`
		goodBuild := buildNodeJSON("ready", true, "2026-12-22T07:01:52Z", "normal", 1)
		_, _ = w.Write([]byte(hubArray(strings.Join([]string{badAir, badName, stray, goodBuild}, ","))))
	})
	m := newMac(t)
	writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
	rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
	if code != 0 || node(t, rep, "build-mini").State != Up || !jobCount(node(t, rep, "build-mini").Runner, 1) {
		t.Fatalf("code=%d node=%+v errors=%v", code, node(t, rep, "build-mini"), rep.Errors)
	}

	srv2, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		badBuild := `{"name":"build-mini","state":42,"connected":"yes","last_seen":"not-a-date","active_leases":5,"capacity":"normal"}`
		goodAir := airNodeJSON(false, "2026-12-22T07:00:00Z")
		_, _ = w.Write([]byte(hubArray(badBuild + "," + goodAir)))
	})
	m2 := newMac(t)
	tokPath, certPath := writeHubFiles(t, m2.home, []byte(testHubToken), 0o600, certPEM(t, srv2))
	h := hubReader{url: srv2.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: time.Second, maxBytes: hubMaxBytes}
	if st, rsn := airFromHub(Up, "", now, h.read(context.Background()), config.DeviceSpec{ID: "air", TailscaleName: "example-air"}); st != Away || rsn != reasonHubNotConnected {
		t.Fatalf("got (%s, %s), want (away, hub_not_connected)", st, rsn)
	}

	for name, badBuild := range map[string]string{
		"connected string":    `{"name":"build-mini","state":"ready","connected":"yes","last_seen":"2026-12-22T07:01:52Z","active_leases":[]}`,
		"active_leases int":   `{"name":"build-mini","state":"ready","connected":true,"last_seen":"2026-12-22T07:01:52Z","active_leases":5}`,
		"capacity string":     `{"name":"build-mini","state":"ready","connected":true,"last_seen":"2026-12-22T07:01:52Z","active_leases":[],"capacity":"normal"}`,
		"matched wrong types": `{"name":"build-mini","state":42,"connected":"yes","last_seen":"2026-12-22T07:01:52Z"}`,
	} {
		t.Run("matched/"+name, func(t *testing.T) {
			srv3, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(badBuild)))
			})
			m3 := newMac(t)
			writeHubFiles(t, m3.home, []byte(testHubToken), 0o600, certPEM(t, srv3))
			rep, code := fleetRun(t, m3, hubConfig(t, srv3.URL), func(o *Options) { o.NodeID = "build-mini" })
			if code != 1 || node(t, rep, "build-mini").State != Refused || text(node(t, rep, "build-mini").Reason) != reasonSchemaDiffers {
				t.Fatalf("code=%d node=%+v errors=%v", code, node(t, rep, "build-mini"), rep.Errors)
			}
		})
	}
	srv4, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hubArray(`{"name":"example-air","connected":"yes","last_seen":"2026-12-22T07:01:52Z"}`)))
	})
	m4 := newMac(t)
	tokPath4, certPath4 := writeHubFiles(t, m4.home, []byte(testHubToken), 0o600, certPEM(t, srv4))
	h4 := hubReader{url: srv4.URL, tokenPath: tokPath4, certPath: certPath4, connectLimit: time.Second, readLimit: time.Second, maxBytes: hubMaxBytes}
	if st, rsn := airFromHub(Up, "", now, h4.read(context.Background()), config.DeviceSpec{ID: "air", TailscaleName: "example-air"}); st != Old || rsn != reasonHubSilent {
		t.Fatalf("bad matched air got (%s, %s), want (old, hub_silent)", st, rsn)
	}
}

func TestHubStateAndDiskAllowlist(t *testing.T) {
	for _, disk := range []string{"normal", "warning", "auto_skip", "reclaiming"} {
		t.Run("disk/"+disk, func(t *testing.T) {
			srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(buildNodeJSON("ready", true, "2026-12-22T07:01:52Z", disk, 0))))
			})
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			if code != 0 || node(t, rep, "build-mini").Runner.Disk != disk {
				t.Fatalf("code=%d runner=%+v", code, node(t, rep, "build-mini").Runner)
			}
		})
	}
	srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hubArray(buildNodeJSON("free-text-state", true, "2026-12-22T07:01:52Z", "free-text-disk", 0))))
	})
	m := newMac(t)
	writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
	rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
	r := node(t, rep, "build-mini").Runner
	if code != 1 || r == nil || r.State != "unknown" || r.Disk != "unknown" || rep.Groups[0].Rows[0].Job.State != "failed" {
		t.Fatalf("code=%d runner=%+v groups=%+v", code, r, rep.Groups)
	}
	rawReport, _ := json.Marshal(rep)
	rawFile, _ := os.ReadFile(filepath.Join(m.store().dir, "build-mini.json"))
	for _, bad := range []string{"free-text-state", "free-text-disk"} {
		if strings.Contains(string(rawReport), bad) || strings.Contains(string(rawFile), bad) {
			t.Fatalf("free text %q leaked", bad)
		}
	}
}

func TestHubDuplicateShortNameRefused(t *testing.T) {
	srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		n1 := `{"name":"build-mini.noa-a.ts.net","state":"ready","connected":true,"last_seen":"2026-12-22T07:01:52Z","active_leases":[]}`
		n2 := `{"name":"build-mini.noa-b.ts.net","state":"ready","connected":false,"last_seen":"2026-12-22T07:01:52Z","active_leases":[]}`
		a1 := `{"name":"example-air.noa-a.ts.net","state":"ready","connected":false,"last_seen":"2026-12-22T07:01:52Z","active_leases":[]}`
		a2 := `{"name":"example-air.noa-b.ts.net","state":"ready","connected":true,"last_seen":"2026-12-22T07:02:05Z","active_leases":[]}`
		_, _ = w.Write([]byte(hubArray(strings.Join([]string{n1, n2, a1, a2}, ","))))
	})
	m := newMac(t)
	tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
	rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
	if code != 1 || node(t, rep, "build-mini").State != Refused || text(node(t, rep, "build-mini").Reason) != reasonSchemaDiffers {
		t.Fatalf("code=%d node=%+v errors=%v", code, node(t, rep, "build-mini"), rep.Errors)
	}
	h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: time.Second, maxBytes: hubMaxBytes}
	if st, rsn := airFromHub(Up, "", now, h.read(context.Background()), config.DeviceSpec{ID: "air", TailscaleName: "example-air"}); st != Old || rsn != reasonHubSilent {
		t.Fatalf("ambiguous air got (%s, %s), want (old, hub_silent)", st, rsn)
	}
}

func TestHubAnswerTooLarge(t *testing.T) {
	base := hubArray(buildNodeJSON("ready", true, "2026-12-22T07:01:52Z", "normal", 1))
	exact := base + strings.Repeat(" ", hubMaxBytes-len(base))
	over := exact + " "
	prev := &Runner{State: "ready", Connected: true, LastContact: earlier, Disk: "normal", RunningJobs: intPtr(3)}

	for name, tc := range map[string]struct {
		body      string
		wantState State
		wantCode  int
		wantAsOf  string
		wantJobs  int
		wantRsn   string
	}{
		"exact cap": {exact, Up, 0, stamp(now), 1, "null"},
		"over cap":  {over, Refused, 1, earlier, 3, reasonAnswerTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			})
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
			seedRunner(t, m, "build-mini", Up, "", prev)
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			got := node(t, rep, "build-mini")
			if code != tc.wantCode || got.State != tc.wantState || text(got.Reason) != tc.wantRsn || text(got.AsOf) != tc.wantAsOf || !jobCount(got.Runner, tc.wantJobs) {
				t.Fatalf("code=%d node=%+v runner=%+v reason=%s as_of=%s", code, got, got.Runner, text(got.Reason), text(got.AsOf))
			}
		})
	}
}

// Refused token, wrong schema, empty/missing statuses, and redirects transition build-mini to refused from every state without leaking the token.
// covers: N6 N11 N16 N21 N26
func TestHubRefusedAfterEveryState(t *testing.T) {
	prev := &Runner{State: "ready", Connected: true, LastContact: earlier, Disk: "normal", RunningJobs: intPtr(4)}
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("redirect target must never be called")
	}))
	defer other.Close()

	for name, tc := range map[string]struct {
		handler http.HandlerFunc
		wantRsn string
	}{
		"token 401": {func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprintf(w, "bad token %s", testHubToken)
		}, reasonHubRefused},
		"token 403": {func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = fmt.Fprintf(w, "forbidden %s", testHubToken)
		}, reasonHubRefused},
		"status 404": {func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}, reasonSchemaDiffers},
		"status 204": {func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, reasonSchemaDiffers},
		"redirect 302": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+"/api/v1/nodes", http.StatusFound)
		}, reasonHubRefused},
		"missing nodes": {func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"ok":true}`))
		}, reasonSchemaDiffers},
		"bad json": {func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`[{"name":"build-mini"`))
		}, reasonSchemaDiffers},
		"bad last_seen": {func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(hubArray(buildNodeJSON("ready", true, "yesterday", "normal", 0))))
		}, reasonSchemaDiffers},
		"missing state": {func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(hubArray(buildNodeJSON("", true, "2026-12-22T07:01:52Z", "normal", 0))))
		}, reasonSchemaDiffers},
	} {
		for _, before := range allState {
			t.Run(name+"/"+string(before), func(t *testing.T) {
				srv := httptest.NewTLSServer(tc.handler)
				defer srv.Close()
				m := newMac(t)
				writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
				seedRunner(t, m, "build-mini", before, reasonHubRefused, prev)
				rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
				got := node(t, rep, "build-mini")
				wantAsOf := earlier
				if before == Unread {
					wantAsOf = "null"
				}
				if code != 1 || got.State != Refused || text(got.Reason) != tc.wantRsn || text(got.AsOf) != wantAsOf {
					t.Fatalf("code=%d node=%+v reason=%s as_of=%s", code, got, text(got.Reason), text(got.AsOf))
				}
				if before != Unread && !jobCount(got.Runner, 4) {
					t.Fatalf("previous runner lost: %+v", got.Runner)
				}
				rawReport, _ := json.Marshal(rep)
				rawFile, _ := os.ReadFile(filepath.Join(m.store().dir, "build-mini.json"))
				var printed bytes.Buffer
				rep.Print(&printed)
				for _, s := range []string{string(rawReport), string(rawFile), printed.String(), strings.Join(rep.Errors, "\n")} {
					if strings.Contains(s, testHubToken) {
						t.Fatalf("token leaked in output: %s", s)
					}
				}
			})
		}
	}
}

func TestHubTemporaryStatuses408And429(t *testing.T) {
	prev := &Runner{State: "ready", Connected: true, LastContact: earlier, Disk: "normal", RunningJobs: intPtr(2)}
	for _, status := range []int{http.StatusRequestTimeout, http.StatusTooManyRequests} {
		for _, before := range allState {
			t.Run(fmt.Sprintf("%d/%s", status, before), func(t *testing.T) {
				srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(status)
					_, _ = fmt.Fprintf(w, "retry %s", testHubToken)
				})
				m := newMac(t)
				writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
				seedRunner(t, m, "build-mini", before, "key_refused", prev)
				rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
				got := node(t, rep, "build-mini")
				wantState, wantRsn := Old, reasonHubSilent
				if before == Refused {
					wantState, wantRsn = Refused, "key_refused"
				}
				if code != 1 || got.State != wantState || text(got.Reason) != wantRsn {
					t.Fatalf("code=%d node=%+v reason=%s errors=%v", code, got, text(got.Reason), rep.Errors)
				}
				if strings.Contains(strings.Join(rep.Errors, "\n"), testHubToken) {
					t.Fatalf("token leaked: %v", rep.Errors)
				}
			})
		}
	}
}

func TestHubWrongCertificate(t *testing.T) {
	srvA, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hubArray(buildNodeJSON("ready", true, "2026-12-22T07:01:52Z", "normal", 0))))
	})
	srvB, callsB := newOwnCertServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("server with wrong certificate received request")
	})
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	derKey, err := x509.MarshalECPrivateKey(key)
	must(t, err)
	nonCertPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: derKey})

	for name, tc := range map[string]struct {
		url      string
		cert     []byte
		wantText string
	}{
		"wrong cert":     {srvB.URL, certPEM(t, srvA), "certificate rejected"},
		"missing cert":   {srvB.URL, nil, "certificate file missing"},
		"corrupt pem":    {srvB.URL, []byte("not pem"), "invalid PEM"},
		"non-cert pem":   {srvB.URL, nonCertPEM, "invalid PEM"},
		"plain http url": {strings.Replace(srvA.URL, "https://", "http://", 1), certPEM(t, srvA), "invalid runnerpool hub url"},
		"url with query": {srvA.URL + "?x=1", certPEM(t, srvA), "invalid runnerpool hub url"},
		"url with user":  {strings.Replace(srvA.URL, "https://", "https://u:p@", 1), certPEM(t, srvA), "invalid runnerpool hub url"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), 0o600, tc.cert)
			rep, code := fleetRun(t, m, hubConfig(t, tc.url), func(o *Options) { o.NodeID = "build-mini" })
			got := node(t, rep, "build-mini")
			if code != 1 || got.State != Refused || text(got.Reason) != reasonHubRefused || !strings.Contains(strings.Join(rep.Errors, "\n"), tc.wantText) {
				t.Fatalf("code=%d node=%+v reason=%s errors=%v", code, got, text(got.Reason), rep.Errors)
			}
			if strings.Contains(strings.Join(rep.Errors, "\n"), testHubToken) {
				t.Fatalf("token leaked: %v", rep.Errors)
			}
		})
	}
	if callsB.Load() != 0 {
		t.Fatalf("wrong-cert server saw %d calls", callsB.Load())
	}
}

func TestHubCertFilePermissionsAndSize(t *testing.T) {
	srv, calls := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hubArray(buildNodeJSON("ready", true, "2026-12-22T07:01:52Z", "normal", 0))))
	})
	goodCert := certPEM(t, srv)
	for _, mode := range []fs.FileMode{0o664, 0o660, 0o602, 0o666} {
		t.Run(fmt.Sprintf("writable-%04o", mode), func(t *testing.T) {
			m := newMac(t)
			_, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, goodCert)
			must(t, os.Chmod(certPath, mode))
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			if code != 1 || node(t, rep, "build-mini").State != Refused || text(node(t, rep, "build-mini").Reason) != reasonHubRefused ||
				!strings.Contains(strings.Join(rep.Errors, "\n"), "group or world writable") {
				t.Fatalf("mode %04o accepted: code=%d node=%+v errors=%v", mode, code, node(t, rep, "build-mini"), rep.Errors)
			}
		})
	}
	for name, data := range map[string][]byte{
		"empty":      {},
		"whitespace": []byte("  \n\t "),
		"oversized":  append(append([]byte{}, goodCert...), bytes.Repeat([]byte(" "), hubCertMax+1)...),
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), 0o600, data)
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			if code != 1 || node(t, rep, "build-mini").State != Refused || text(node(t, rep, "build-mini").Reason) != reasonHubRefused {
				t.Fatalf("%s accepted: code=%d node=%+v errors=%v", name, code, node(t, rep, "build-mini"), rep.Errors)
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("refused cert files made %d requests", calls.Load())
	}
	for _, mode := range []fs.FileMode{0o644, 0o600} {
		t.Run(fmt.Sprintf("ok-%04o", mode), func(t *testing.T) {
			m := newMac(t)
			_, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, goodCert)
			must(t, os.Chmod(certPath, mode))
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			if code != 0 || node(t, rep, "build-mini").State != Up {
				t.Fatalf("mode %04o rejected: code=%d errors=%v", mode, code, rep.Errors)
			}
		})
	}
}

func TestHubTokenFileModeRefused(t *testing.T) {
	srv, calls := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hubArray(buildNodeJSON("ready", true, "2026-12-22T07:01:52Z", "normal", 0))))
	})
	for _, mode := range []fs.FileMode{0o644, 0o640, 0o604, 0o660, 0o700, 0o755} {
		t.Run(fmt.Sprintf("mode-%04o", mode), func(t *testing.T) {
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), mode, certPEM(t, srv))
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			if code != 1 || node(t, rep, "build-mini").State != Refused || text(node(t, rep, "build-mini").Reason) != reasonHubRefused {
				t.Fatalf("mode %04o accepted: code=%d node=%+v", mode, code, node(t, rep, "build-mini"))
			}
		})
	}
	for name, setup := range map[string]func(t *testing.T, home string){
		"missing": func(t *testing.T, home string) {
			writeHubFiles(t, home, nil, 0o600, certPEM(t, srv))
		},
		"empty": func(t *testing.T, home string) {
			writeHubFiles(t, home, []byte("  \n"), 0o600, certPEM(t, srv))
		},
		"oversized": func(t *testing.T, home string) {
			writeHubFiles(t, home, bytes.Repeat([]byte("a"), hubTokenMax+1), 0o600, certPEM(t, srv))
		},
		"multiline": func(t *testing.T, home string) {
			writeHubFiles(t, home, []byte(testHubToken+"\nsecond"), 0o600, certPEM(t, srv))
		},
		"symlink": func(t *testing.T, home string) {
			tokPath, _ := writeHubFiles(t, home, nil, 0o600, certPEM(t, srv))
			realPath := filepath.Join(home, "real-token")
			must(t, os.WriteFile(realPath, []byte(testHubToken), 0o600))
			must(t, os.Symlink(realPath, tokPath))
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMac(t)
			setup(t, m.home)
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			if code != 1 || node(t, rep, "build-mini").State != Refused || text(node(t, rep, "build-mini").Reason) != reasonHubRefused {
				t.Fatalf("%s accepted: code=%d node=%+v", name, code, node(t, rep, "build-mini"))
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("refused token files made %d requests", calls.Load())
	}
	for _, mode := range []fs.FileMode{0o600, 0o400} {
		t.Run(fmt.Sprintf("ok-%04o", mode), func(t *testing.T) {
			m := newMac(t)
			writeHubFiles(t, m.home, []byte(testHubToken), mode, certPEM(t, srv))
			rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
			if code != 0 || node(t, rep, "build-mini").State != Up {
				t.Fatalf("mode %04o rejected: code=%d node=%+v errors=%v", mode, code, node(t, rep, "build-mini"), rep.Errors)
			}
		})
	}
}

func TestHubCombinedConnectTimeout(t *testing.T) {
	cert := newSelfSignedCert(t)
	certBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
	var tlsDelay atomic.Int64
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer ln.Close()
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				if d := time.Duration(tlsDelay.Load()); d > 0 {
					time.Sleep(d)
				}
				tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
				if tc.Handshake() != nil {
					return
				}
				req := make([]byte, 1024)
				if _, err := tc.Read(req); err != nil {
					return
				}
				body := hubArray(buildNodeJSON("ready", true, "2026-12-22T07:01:52Z", "normal", 0))
				_, _ = fmt.Fprintf(tc, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
			}(raw)
		}
	}()

	m := newMac(t)
	tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certBytes)
	baseDial := (&net.Dialer{}).DialContext

	// Each step (80ms dial, 80ms TLS) is under 120ms, but together (160ms) they exceed the combined connect limit.
	tlsDelay.Store(int64(80 * time.Millisecond))
	slow := hubReader{
		url: "https://" + ln.Addr().String(), tokenPath: tokPath, certPath: certPath,
		connectLimit: 120 * time.Millisecond, readLimit: 2 * time.Second, maxBytes: hubMaxBytes,
		dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			t := time.NewTimer(80 * time.Millisecond)
			select {
			case <-ctx.Done():
				t.Stop()
				return nil, ctx.Err()
			case <-t.C:
			}
			return baseDial(ctx, network, addr)
		},
	}
	start := time.Now()
	if res := slow.read(context.Background()); res.answered || res.denied || res.reason != reasonHubSilent || time.Since(start) > time.Second {
		t.Fatalf("combined timeout failed: res=%+v elapsed=%s", res, time.Since(start))
	}

	// Positive control: 30ms dial + 20ms TLS stays under 120ms.
	tlsDelay.Store(int64(20 * time.Millisecond))
	fast := slow
	fast.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		time.Sleep(30 * time.Millisecond)
		return baseDial(ctx, network, addr)
	}
	if res := fast.read(context.Background()); !res.answered {
		t.Fatalf("positive control failed: res=%+v", res)
	}
}

func TestHubIgnoresHTTPSProxy(t *testing.T) {
	var proxyHits atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		t.Errorf("proxy received request: %s %s", r.Method, r.URL.String())
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("NO_PROXY", "")

	srv, calls := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hubArray(buildNodeJSON("ready", true, "2026-12-22T07:01:52Z", "normal", 0))))
	})
	m := newMac(t)
	writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
	rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
	if code != 0 || node(t, rep, "build-mini").State != Up || calls.Load() != 1 || proxyHits.Load() != 0 {
		t.Fatalf("code=%d calls=%d proxyHits=%d errors=%v", code, calls.Load(), proxyHits.Load(), rep.Errors)
	}
}

func TestHubSilentAndLimits(t *testing.T) {
	def := defaultHubReader("/tmp/home", "")
	if def.connectLimit != 2*time.Second || def.readLimit != 5*time.Second || def.maxBytes != 256<<10 || def.url != defaultHubURL {
		t.Fatalf("unexpected defaults: %+v", def)
	}
	closed := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedCert := certPEM(t, closed)
	closedURL := closed.URL
	closed.Close()

	prev := &Runner{State: "ready", Connected: true, LastContact: earlier, Disk: "normal", RunningJobs: intPtr(2)}
	for name, tc := range map[string]struct {
		url      string
		cert     []byte
		wantRsn  string
		wantText string
	}{
		"unreachable":  {closedURL, closedCert, reasonHubSilent, "did not answer"},
		"server 503":   {"", nil, reasonHubSilent, "HTTP 503"},
		"missing node": {"", nil, reasonNoAnswer, "not listed"},
	} {
		for _, before := range allState {
			t.Run(name+"/"+string(before), func(t *testing.T) {
				srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
					if name == "server 503" {
						w.WriteHeader(http.StatusServiceUnavailable)
						_, _ = fmt.Fprintf(w, "boom %s", testHubToken)
						return
					}
					_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(now)))))
				})
				url, cert := tc.url, tc.cert
				if url == "" {
					url, cert = srv.URL, certPEM(t, srv)
				}
				m := newMac(t)
				writeHubFiles(t, m.home, []byte(testHubToken), 0o600, cert)
				seedRunner(t, m, "build-mini", before, "key_refused", prev)
				rep, code := fleetRun(t, m, hubConfig(t, url), func(o *Options) { o.NodeID = "build-mini" })
				got := node(t, rep, "build-mini")
				wantState, wantRsn := Old, tc.wantRsn
				if before == Refused {
					wantState, wantRsn = Refused, "key_refused"
				}
				if code != 1 || got.State != wantState || text(got.Reason) != wantRsn || !strings.Contains(strings.Join(rep.Errors, "\n"), tc.wantText) {
					t.Fatalf("code=%d node=%+v reason=%s errors=%v", code, got, text(got.Reason), rep.Errors)
				}
				if before != Unread && (text(got.AsOf) != earlier || !jobCount(got.Runner, 2)) {
					t.Fatalf("old answer lost: as_of=%s runner=%+v", text(got.AsOf), got.Runner)
				}
				if strings.Contains(strings.Join(rep.Errors, "\n"), testHubToken) {
					t.Fatalf("token leaked: %v", rep.Errors)
				}
			})
		}
	}

	t.Run("mid-body disconnect", func(t *testing.T) {
		srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Error("response writer does not support hijack")
				return
			}
			conn, rw, err := hj.Hijack()
			if err != nil {
				return
			}
			_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 4096\r\n\r\n[{\"name\":\"build-mini\"")
			_ = rw.Flush()
			_ = conn.Close()
		})
		m := newMac(t)
		writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		seedRunner(t, m, "build-mini", Up, "", prev)
		rep, code := fleetRun(t, m, hubConfig(t, srv.URL), func(o *Options) { o.NodeID = "build-mini" })
		got := node(t, rep, "build-mini")
		if code != 1 || got.State != Old || text(got.Reason) != reasonHubSilent || text(got.AsOf) != earlier || !jobCount(got.Runner, 2) {
			t.Fatalf("code=%d node=%+v runner=%+v errors=%v", code, got, got.Runner, rep.Errors)
		}
	})

	t.Run("whole read timeout", func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			<-release
		})
		m := newMac(t)
		tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: 150 * time.Millisecond, maxBytes: hubMaxBytes}
		start := time.Now()
		res := h.read(context.Background())
		if res.answered || res.denied || res.reason != reasonHubSilent || time.Since(start) > time.Second {
			t.Fatalf("res=%+v elapsed=%s", res, time.Since(start))
		}
	})
}

// Every cell of "Asleep or in trouble" in docs/design/FLEET-DESIGN.md, exercised against an httptest Hub and saved node files.
// covers: N5a N5b N5c N10a N10b N10c N15a N15b N15c N20a N20b N20c N25
func TestAirAsleepOrInTrouble(t *testing.T) {
	airDev := config.DeviceSpec{ID: "air", TailscaleName: "example-air"}
	readStarted := now
	type hubRow struct {
		name  string
		serve func(w http.ResponseWriter, r *http.Request)
		want  func(before State) (State, string)
	}
	rows := []hubRow{
		{
			name: "not_connected",
			serve: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(airNodeJSON(false, stamp(readStarted.Add(5*time.Second))))))
			},
			want: func(before State) (State, string) {
				if before == Refused {
					return Refused, "key_refused"
				}
				return Away, reasonHubNotConnected
			},
		},
		{
			name: "connected_stale_before",
			serve: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(readStarted.Add(-5*time.Second))))))
			},
			want: func(before State) (State, string) {
				if before == Refused {
					return Refused, "key_refused"
				}
				return Away, reasonNoNewContact
			},
		},
		{
			name: "connected_stale_equal",
			serve: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(readStarted)))))
			},
			want: func(before State) (State, string) {
				if before == Refused {
					return Refused, "key_refused"
				}
				return Away, reasonNoNewContact
			},
		},
		{
			name: "connected_new_contact",
			serve: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(readStarted.Add(time.Second))))))
			},
			want: func(before State) (State, string) {
				if before == Refused {
					return Refused, "key_refused"
				}
				return Old, reasonAwakeNoAnswer
			},
		},
		{
			name:  "hub_silent_503",
			serve: func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) },
			want: func(before State) (State, string) {
				if before == Refused {
					return Refused, "key_refused"
				}
				if before == Away {
					return Away, reasonHubSilent
				}
				return Old, reasonHubSilent
			},
		},
		{
			name:  "hub_refused_401",
			serve: func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) },
			want: func(before State) (State, string) {
				if before == Refused {
					return Refused, "key_refused"
				}
				if before == Away {
					return Away, reasonHubSilent
				}
				return Old, reasonHubSilent
			},
		},
		{
			name: "air_absent",
			serve: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(hubArray(buildNodeJSON("ready", true, stamp(readStarted.Add(time.Second)), "normal", 0))))
			},
			want: func(before State) (State, string) {
				if before == Refused {
					return Refused, "key_refused"
				}
				if before == Away {
					return Away, reasonHubSilent
				}
				return Old, reasonHubSilent
			},
		},
	}

	for _, row := range rows {
		for _, before := range allState {
			t.Run(row.name+"/"+string(before), func(t *testing.T) {
				srv, _ := newAuthHub(t, row.serve)
				m := newMac(t)
				tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
				h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: time.Second, maxBytes: hubMaxBytes}
				seed(t, m, "air", before, oldRows("ok"))
				loaded := m.store().load(Node{ID: "air", Access: AccessJobs})
				res := h.read(context.Background())
				gotState, gotReason := airFromHub(loaded.State, loaded.Reason, readStarted, res, airDev)
				wantState, wantReason := row.want(before)
				if gotState != wantState || gotReason != wantReason {
					t.Fatalf("got (%s, %s), want (%s, %s)", gotState, gotReason, wantState, wantReason)
				}
				loaded.State, loaded.Reason, loaded.ReadAt = gotState, gotReason, stamp(now)
				must(t, m.store().save(loaded))
				resumed := m.store().load(Node{ID: "air", Access: AccessJobs})
				if resumed.State != wantState || resumed.Reason != wantReason {
					t.Fatalf("resumed (%s, %s), want (%s, %s)", resumed.State, resumed.Reason, wantState, wantReason)
				}
			})
		}
	}

	t.Run("hub_wrong_cert_never_starts_away", func(t *testing.T) {
		srvA, _ := newAuthHub(t, func(http.ResponseWriter, *http.Request) {})
		srvB, callsB := newOwnCertServer(t, func(http.ResponseWriter, *http.Request) {})
		m := newMac(t)
		tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srvA))
		h := hubReader{url: srvB.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: time.Second, maxBytes: hubMaxBytes}
		if st, rsn := airFromHub(Unread, "", readStarted, h.read(context.Background()), airDev); st != Old || rsn != reasonHubSilent || callsB.Load() != 0 {
			t.Fatalf("got (%s, %s) calls=%d, want (old, hub_silent) calls=0", st, rsn, callsB.Load())
		}
	})

	t.Run("recheck_becomes_awake_on_second_poll", func(t *testing.T) {
		var n atomic.Int64
		recheckStart := time.Now().UTC()
		srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			if n.Add(1) == 1 {
				_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(recheckStart)))))
				return
			}
			_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(recheckStart.Add(time.Second))))))
		})
		m := newMac(t)
		tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: time.Second, maxBytes: hubMaxBytes}
		st, rsn := recheckAirOnHub(context.Background(), h, airDev, Up, "", recheckStart, 30*time.Millisecond, 2*time.Second)
		if st != Old || rsn != reasonAwakeNoAnswer || n.Load() < 2 {
			t.Fatalf("got (%s, %s) polls=%d", st, rsn, n.Load())
		}
	})

	t.Run("recheck_stays_stale_until_window_ends", func(t *testing.T) {
		recheckStart := time.Now().UTC()
		srv, calls := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(recheckStart)))))
		})
		m := newMac(t)
		tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: time.Second, maxBytes: hubMaxBytes}
		st, rsn := recheckAirOnHub(context.Background(), h, airDev, Up, "", recheckStart, 400*time.Millisecond, 1200*time.Millisecond) // the last answer has 200 ms, also on a busy machine
		if st != Away || rsn != reasonNoNewContact || calls.Load() < 2 {
			t.Fatalf("got (%s, %s) calls=%d", st, rsn, calls.Load())
		}
	})

	t.Run("recheck_not_connected_stops_after_one_poll", func(t *testing.T) {
		recheckStart := time.Now().UTC()
		srv, calls := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(hubArray(airNodeJSON(false, stamp(recheckStart)))))
		})
		m := newMac(t)
		tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: time.Second, maxBytes: hubMaxBytes}
		st, rsn := recheckAirOnHub(context.Background(), h, airDev, Up, "", recheckStart, 50*time.Millisecond, 2*time.Second)
		if st != Away || rsn != reasonHubNotConnected || calls.Load() != 1 {
			t.Fatalf("got (%s, %s) calls=%d", st, rsn, calls.Load())
		}
	})

	t.Run("status_leaves_air_unread", func(t *testing.T) {
		srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(hubArray(buildNodeJSON("ready", true, stamp(now), "normal", 0) + "," + airNodeJSON(false, stamp(now)))))
		})
		m := newMac(t)
		writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		rep, code := fleetRun(t, m, hubConfig(t, srv.URL), nil)
		if code != 0 || node(t, rep, "air").State != Unread {
			t.Fatalf("code=%d air=%+v", code, node(t, rep, "air"))
		}
		if _, err := os.Stat(filepath.Join(m.store().dir, "air.json")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("air.json should not be written: %v", err)
		}
	})
}

func TestAirRecheckFailedFollowUpPoll(t *testing.T) {
	airDev := config.DeviceSpec{ID: "air", TailscaleName: "example-air"}
	for _, tc := range []struct {
		name   string
		before State
		want   State
	}{
		{"up_503", Up, Old},
		{"away_503", Away, Away},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var n atomic.Int64
			readStarted := time.Now().UTC()
			srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
				if n.Add(1) == 1 {
					_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(readStarted)))))
					return
				}
				w.WriteHeader(http.StatusServiceUnavailable)
			})
			m := newMac(t)
			tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
			h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: time.Second, maxBytes: hubMaxBytes}
			st, rsn := recheckAirOnHub(context.Background(), h, airDev, tc.before, "", readStarted, 30*time.Millisecond, 2*time.Second)
			if st != tc.want || rsn != reasonHubSilent {
				t.Fatalf("got (%s, %s), want (%s, hub_silent)", st, rsn, tc.want)
			}
		})
	}
	t.Run("poll_timeout_after_no_new_contact", func(t *testing.T) {
		var n atomic.Int64
		readStarted := time.Now().UTC()
		release := make(chan struct{})
		defer close(release)
		srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			if n.Add(1) == 1 {
				_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(readStarted)))))
				return
			}
			<-release
		})
		m := newMac(t)
		tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: 60 * time.Millisecond, maxBytes: hubMaxBytes}
		st, rsn := recheckAirOnHub(context.Background(), h, airDev, Up, "", readStarted, 30*time.Millisecond, 2*time.Second)
		if st != Old || rsn != reasonHubSilent {
			t.Fatalf("got (%s, %s), want (old, hub_silent)", st, rsn)
		}
	})
	t.Run("parent_cancel_while_waiting", func(t *testing.T) {
		readStarted := time.Now().UTC()
		srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(readStarted)))))
		})
		m := newMac(t)
		tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: time.Second, readLimit: time.Second, maxBytes: hubMaxBytes}
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(15 * time.Millisecond)
			cancel()
		}()
		st, rsn := recheckAirOnHub(ctx, h, airDev, Up, "", readStarted, 200*time.Millisecond, time.Second)
		if st != Old || rsn != reasonHubSilent {
			t.Fatalf("got (%s, %s), want (old, hub_silent)", st, rsn)
		}
	})
}

func TestAirRecheckWindowFromReadStarted(t *testing.T) {
	airDev := config.DeviceSpec{ID: "air", TailscaleName: "example-air"}

	t.Run("8s_old_stale_ends_at_12s_window", func(t *testing.T) {
		t.Parallel()
		readStarted := time.Now().UTC().Add(-8 * time.Second)
		srv, calls := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(readStarted)))))
		})
		m := newMac(t)
		tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: hubConnectLimit, readLimit: hubReadLimit, maxBytes: hubMaxBytes}
		start := time.Now()
		st, rsn := recheckAirOnHub(context.Background(), h, airDev, Up, "", readStarted, airHubPoll, airHubWindow)
		elapsed := time.Since(start)
		if st != Away || rsn != reasonNoNewContact || calls.Load() < 2 || elapsed < 3*time.Second || elapsed > 4500*time.Millisecond {
			t.Fatalf("got (%s, %s) calls=%d elapsed=%s", st, rsn, calls.Load(), elapsed)
		}
	})

	t.Run("8s_old_hung_last_poll_ends_with_window", func(t *testing.T) {
		t.Parallel()
		var n atomic.Int64
		release := make(chan struct{})
		defer close(release)
		readStarted := time.Now().UTC().Add(-8 * time.Second)
		srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			if n.Add(1) < 3 {
				_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(readStarted)))))
				return
			}
			<-release
		})
		m := newMac(t)
		tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: hubConnectLimit, readLimit: hubReadLimit, maxBytes: hubMaxBytes}
		start := time.Now()
		st, rsn := recheckAirOnHub(context.Background(), h, airDev, Up, "", readStarted, airHubPoll, airHubWindow)
		elapsed := time.Since(start)
		if st != Old || rsn != reasonHubSilent || n.Load() != 3 || elapsed < 3500*time.Millisecond || elapsed > 4800*time.Millisecond {
			t.Fatalf("got (%s, %s) calls=%d elapsed=%s", st, rsn, n.Load(), elapsed)
		}
	})

	t.Run("8s_old_awake_on_last_poll", func(t *testing.T) {
		t.Parallel()
		var n atomic.Int64
		readStarted := time.Now().UTC().Add(-8 * time.Second)
		srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			if n.Add(1) < 3 {
				_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(readStarted)))))
				return
			}
			_, _ = w.Write([]byte(hubArray(airNodeJSON(true, stamp(readStarted.Add(11*time.Second))))))
		})
		m := newMac(t)
		tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: hubConnectLimit, readLimit: hubReadLimit, maxBytes: hubMaxBytes}
		start := time.Now()
		st, rsn := recheckAirOnHub(context.Background(), h, airDev, Up, "", readStarted, airHubPoll, airHubWindow)
		elapsed := time.Since(start)
		if st != Old || rsn != reasonAwakeNoAnswer || n.Load() != 3 || elapsed > 4500*time.Millisecond {
			t.Fatalf("got (%s, %s) calls=%d elapsed=%s", st, rsn, n.Load(), elapsed)
		}
	})

	t.Run("past_window_returns_hub_silent", func(t *testing.T) {
		t.Parallel()
		readStarted := time.Now().UTC().Add(-13 * time.Second)
		srv, calls := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
			t.Error("hub must not be called after window already elapsed")
		})
		m := newMac(t)
		tokPath, certPath := writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
		h := hubReader{url: srv.URL, tokenPath: tokPath, certPath: certPath, connectLimit: hubConnectLimit, readLimit: hubReadLimit, maxBytes: hubMaxBytes}
		start := time.Now()
		st, rsn := recheckAirOnHub(context.Background(), h, airDev, Up, "", readStarted, airHubPoll, airHubWindow)
		elapsed := time.Since(start)
		if st != Old || rsn != reasonHubSilent || calls.Load() != 0 || elapsed >= 500*time.Millisecond {
			t.Fatalf("got (%s, %s) calls=%d elapsed=%s", st, rsn, calls.Load(), elapsed)
		}
	})
}

func TestHubConcurrentReadsAndRights(t *testing.T) {
	srv, _ := newAuthHub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(hubArray(buildNodeJSON("ready", true, "2026-12-22T07:01:52Z", "normal", 2))))
	})
	m := newMac(t)
	writeHubFiles(t, m.home, []byte(testHubToken), 0o600, certPEM(t, srv))
	cfg := hubConfig(t, srv.URL)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rep, code, err := Status(context.Background(), cfg, Options{Runner: m, Home: m.home, Now: now})
			if err != nil || code != 0 || node(t, rep, "build-mini").State != Up {
				t.Errorf("code=%d err=%v", code, err)
			}
		}()
	}
	wg.Wait()

	r := &Report{}
	r.add(Node{ID: "air", Access: AccessJobs}, nodeFile{State: Up, Answer: &Answer{Runner: &Runner{State: "ready", Connected: true, Disk: "normal"}}})
	r.add(Node{ID: "lab", Access: AccessNone}, nodeFile{State: Up, Answer: &Answer{Runner: &Runner{State: "ready", Connected: true, Disk: "normal"}}})
	r.add(Node{ID: "build-mini", Access: AccessRunnerpool}, nodeFile{State: Up, Answer: oldRows("failed")})
	if len(r.Groups) != 0 {
		t.Fatalf("runner or job rows leaked past rights: %+v", r.Groups)
	}
	for _, n := range r.Nodes {
		if n.Runner != nil {
			t.Fatalf("node %s exposed runner without right: %+v", n.ID, n.Runner)
		}
	}

	for name, bad := range map[string]Runner{
		"bad last_contact":      {State: "ready", Connected: true, LastContact: "not-a-timestamp", Disk: "normal"},
		"bad state":             {State: "bogus", Connected: true, LastContact: earlier, Disk: "normal"},
		"bad disk":              {State: "ready", Connected: true, LastContact: earlier, Disk: "bogus"},
		"negative running_jobs": {State: "ready", Connected: true, LastContact: earlier, Disk: "normal", RunningJobs: intPtr(-1)},
	} {
		t.Run(name, func(t *testing.T) {
			cp := bad
			must(t, m.store().save(nodeFile{ID: "build-mini", State: Up, ReadAt: earlier, AsOf: earlier, Answer: &Answer{Runner: &cp}}))
			if got := m.store().load(Node{ID: "build-mini", Access: AccessRunnerpool}); got.State != Unread {
				t.Fatalf("%s loaded as %+v", name, got)
			}
		})
	}
}
