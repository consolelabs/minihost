package fleet

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/consolelabs/minihost/internal/probe"
)

const (
	watchSentinel = "watch-key-sentinel"
	heardNow      = "2026-12-22T07:01:46Z"
	answeredNow   = "2026-12-22T07:02:00Z"
)

func liveness(id string, alive bool, heard string) string {
	if heard != "null" {
		heard = `"` + heard + `"`
	}
	return fmt.Sprintf(`{"host_id":%q,"alive":%v,"last_heard":%s,"answered_at":%q}`, id, alive, heard, answeredNow)
}

// fakeWatch is a local Watchkeeper. It counts what reaches it.
func fakeWatch(t *testing.T, fn http.HandlerFunc) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	hits := &atomic.Int64{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fn(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, hits
}

func says(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

func writeWatchKey(t *testing.T, home string, mode fs.FileMode) {
	t.Helper()
	dir := filepath.Join(home, ".config", "minihost")
	must(t, os.MkdirAll(dir, 0o700))
	p := filepath.Join(dir, "fleet-watch-key")
	must(t, os.WriteFile(p, []byte(watchSentinel+"\n"), 0o600))
	must(t, os.Chmod(p, mode))
}

// watchRun reads Gateway only, after an earlier run that heard it up.
func watchRun(t *testing.T, m *fakeMac, srv *httptest.Server, change func(*Options)) (NodeView, *Report, int) {
	t.Helper()
	cfg := miniOnlyConfig(t)
	cfg.Fleet.WatchkeeperURL = srv.URL
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	rep, code := fleetRun(t, m, cfg, func(o *Options) {
		o.NodeID, o.Watch = gateway, &WatchOptions{Roots: roots}
		if change != nil {
			change(o)
		}
	})
	return node(t, rep, gateway), rep, code
}

func heardBefore(t *testing.T, m *fakeMac, reason string) {
	t.Helper()
	alive := true
	must(t, m.store().save(nodeFile{ID: gateway, State: Isolated, Reason: reason, ReadAt: earlier, AsOf: earlier, Alive: &alive}))
}

// covers: N29a N29b
func TestWatchAnswers(t *testing.T) {
	ahead := "2026-12-22T07:04:00Z" // 120 s ahead of the answer
	for _, tc := range []struct {
		name, heard, asOf string
		alive             bool
		code              int
	}{
		{"alive", heardNow, heardNow, true, 0},
		{"clock of the host ahead", ahead, ahead, true, 0},
		{"not alive", earlier, earlier, false, 1},
		{"never heard", "null", "null", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMac(t)
			writeWatchKey(t, m.home, 0o600)
			heardBefore(t, m, reasonWatchKeyRefused)
			var asked, auth string
			srv, _ := fakeWatch(t, func(w http.ResponseWriter, r *http.Request) {
				asked, auth = r.Method+" "+r.URL.EscapedPath(), r.Header.Get("Authorization")
				says(200, liveness(gateway, tc.alive, tc.heard))(w, r)
			})
			got, rep, code := watchRun(t, m, srv, nil)
			if got.State != Isolated || got.Alive == nil || *got.Alive != tc.alive || text(got.AsOf) != tc.asOf ||
				text(got.ReadAt) != stamp(now) || text(got.Source) != "watchkeeper" || got.Reason != nil || code != tc.code || len(rep.Errors) != 0 {
				t.Errorf("code=%d node=%+v asOf=%s reason=%s errors=%v", code, got, text(got.AsOf), text(got.Reason), rep.Errors)
			}
			if asked != "GET /v1/agent/hosts/work-gateway/liveness" || auth != "Bearer "+watchSentinel {
				t.Errorf("asked %q with %d bytes of header", asked, len(auth))
			}
			var out strings.Builder
			rep.Print(&out)
			if word := map[bool]string{true: "  up", false: "  down"}[tc.alive]; !strings.Contains(out.String(), word) {
				t.Errorf("printed %q, want %q", out.String(), word)
			}
		})
	}
}

// Every way to get no good answer keeps the last word and its time. A refused key also asks the owner.
// covers: N30 N31a
func TestWatchNoAnswerKeepsTheLastWord(t *testing.T) {
	good := liveness(gateway, false, heardNow)
	elsewhere := httptest.NewTLSServer(says(200, good))
	t.Cleanup(elsewhere.Close)
	for _, tc := range []struct {
		name, reason, problem string
		keyMode               fs.FileMode // 0 means no key file
		handler               http.HandlerFunc
		hits                  int64
	}{
		{"401", reasonWatchKeyRefused, "refused our key (HTTP 401)", 0o600, says(401, good), 1},
		{"403", reasonWatchKeyRefused, "refused our key (HTTP 403)", 0o600, says(403, good), 1},
		{"404", reasonNoAnswer, "HTTP 404", 0o600, says(404, good), 1},
		{"429", reasonNoAnswer, "HTTP 429", 0o600, says(429, ""), 1},
		{"500", reasonNoAnswer, "HTTP 500", 0o600, says(500, good), 1},
		{"slow", reasonNoAnswer, "did not answer", 0o600, func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(500 * time.Millisecond)
			says(200, good)(w, r)
		}, 1},
		{"too large", reasonNoAnswer, "exceeds 16 KB", 0o600, says(200, good+strings.Repeat(" ", watchMaxBytes+1-len(good))), 1},
		{"cut JSON", reasonNoAnswer, "schema differs", 0o600, says(200, good[:len(good)-1]), 1},
		{"trailing data", reasonNoAnswer, "schema differs", 0o600, says(200, good+"{}"), 1},
		{"no alive", reasonNoAnswer, "schema differs", 0o600, says(200, strings.Replace(good, `"alive":false,`, "", 1)), 1},
		{"no last_heard", reasonNoAnswer, "schema differs", 0o600, says(200, strings.Replace(good, `"last_heard":"`+heardNow+`",`, "", 1)), 1},
		{"alive but never heard", reasonNoAnswer, "schema differs", 0o600, says(200, liveness(gateway, true, "null")), 1},
		{"too far ahead", reasonNoAnswer, "schema differs", 0o600, says(200, liveness(gateway, true, "2026-12-22T07:04:01Z")), 1},
		{"wrong host_id", reasonNoAnswer, "another host", 0o600, says(200, liveness("host-a", false, heardNow)), 1},
		{"redirect", reasonNoAnswer, "HTTP 302", 0o600, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere.URL, http.StatusFound)
		}, 1},
		{"no key file", reasonWatchKeyRefused, "watchkeeper key file missing", 0, says(200, good), 0},
		{"open key file", reasonWatchKeyRefused, "watchkeeper key file mode is too wide", 0o640, says(200, good), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMac(t)
			if tc.keyMode != 0 {
				writeWatchKey(t, m.home, tc.keyMode)
			}
			heardBefore(t, m, "")
			srv, hits := fakeWatch(t, tc.handler)
			got, rep, code := watchRun(t, m, srv, func(o *Options) { o.Watch.ReadLimit = 200 * time.Millisecond })
			wantCode := 0
			if tc.reason == reasonWatchKeyRefused {
				wantCode = 1
			}
			if got.State != Isolated || got.Alive == nil || !*got.Alive || text(got.AsOf) != earlier || text(got.ReadAt) != stamp(now) ||
				text(got.Reason) != tc.reason || code != wantCode || hits.Load() != tc.hits {
				t.Errorf("code=%d hits=%d node=%+v asOf=%s reason=%s", code, hits.Load(), got, text(got.AsOf), text(got.Reason))
			}
			saved, err := os.ReadFile(filepath.Join(m.store().dir, gateway+".json"))
			must(t, err)
			report, err := json.Marshal(rep)
			must(t, err)
			if !strings.Contains(strings.Join(rep.Errors, "\n"), tc.problem) || strings.Contains(string(report)+string(saved), watchSentinel) {
				t.Errorf("errors=%v", rep.Errors)
			}
		})
	}
}

// Without a certificate that the system trusts there is no answer, and the key is not sent.
func TestWatchUnknownCertificate(t *testing.T) {
	m := newMac(t)
	writeWatchKey(t, m.home, 0o600)
	srv, hits := fakeWatch(t, says(200, liveness(gateway, true, heardNow)))
	got, _, _ := watchRun(t, m, srv, func(o *Options) { o.Watch.Roots = nil })
	if got.Alive != nil || text(got.Reason) != reasonNoAnswer || hits.Load() != 0 {
		t.Errorf("hits=%d node=%+v", hits.Load(), got)
	}
}

// mustNotReach fails the test when a command or a connection names the isolated host.
type mustNotReach struct {
	*fakeMac
	t  *testing.T
	mu sync.Mutex
	to []string
}

var gatewayNames = []string{"gateway", "egress", "gw-box", "203.0.113.7", "198.51.100.30", "203.0.113."}

func (g *mustNotReach) check(what, target string) {
	for _, name := range gatewayNames {
		if strings.Contains(strings.ToLower(target), name) {
			g.t.Errorf("%s reaches the isolated host: %q", what, target)
		}
	}
}

func (g *mustNotReach) Run(ctx context.Context, name string, args ...string) probe.CmdResult {
	g.check("command", name+" "+strings.Join(args, " "))
	return g.fakeMac.Run(ctx, name, args...)
}

func (g *mustNotReach) HTTPGetStatus(ctx context.Context, url string) (int, error) {
	g.check("probe", url)
	return g.fakeMac.HTTPGetStatus(ctx, url)
}

func (g *mustNotReach) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	g.check("dial", addr)
	g.mu.Lock()
	g.to = append(g.to, addr)
	g.mu.Unlock()
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		return nil, errors.New("test dialer: local servers only")
	}
	return (&net.Dialer{}).DialContext(ctx, network, addr)
}

// A whole run, with Gateway in Tailscale and in the file, connects to Watchkeeper and the Hub and to nothing else.
func TestNothingConnectsToTheIsolatedHost(t *testing.T) {
	m := newMac(t)
	m.brew = gatewayPeer("198.51.100.30")
	writeWatchKey(t, m.home, 0o600)
	srv, hits := fakeWatch(t, says(200, liveness(gateway, true, heardNow)))
	hub, _ := newAuthHub(t, says(200, `[]`))
	writeHubFiles(t, m.home, []byte("hub-token\n"), 0o600, certPEM(t, hub))
	cfg := hubConfig(t, hub.URL)
	cfg.DeviceIsolation[0].AlsoNamed = []string{"gw-box", "203.0.113.7"}
	cfg.Fleet.WatchkeeperURL = srv.URL
	g := &mustNotReach{fakeMac: m, t: t}
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	fleetRun(t, m, cfg, func(o *Options) { o.Runner, o.Dial, o.Watch = g, g.dial, &WatchOptions{Roots: roots} })
	want := []string{strings.TrimPrefix(hub.URL, "https://"), strings.TrimPrefix(srv.URL, "https://")}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.to) < 2 || hits.Load() != 1 {
		t.Fatalf("dialed %v, watchkeeper hits %d", g.to, hits.Load())
	}
	for _, to := range g.to {
		if to != want[0] && to != want[1] {
			t.Errorf("dialed %s, only %v are allowed", to, want)
		}
	}
}
