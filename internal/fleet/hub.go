package fleet

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/probe"
)

const (
	defaultHubURL   = "https://127.0.0.1:9443"
	hubNodesPath    = "/api/v1/nodes"
	hubTokenFile    = "fleet-hub-token"
	hubCertFile     = "fleet-hub-cert.pem"
	hubConnectLimit = 2 * time.Second
	hubReadLimit    = 5 * time.Second
	hubMaxBytes     = 256 << 10
	hubTokenMax     = 4096
	hubCertMax      = 64 << 10
	airHubWindow    = 12 * time.Second
	airHubPoll      = 2 * time.Second
)

var (
	knownRunnerStates = map[string]bool{
		"ready": true, "busy": true, "pending": true,
		"draining": true, "paused": true, "snoozed": true, "degraded": true,
		"offline": true, "unhealthy": true, "revoked": true, "removed": true,
	}
	knownDiskStates = map[string]bool{
		"normal": true, "warning": true, "auto_skip": true, "reclaiming": true,
	}
)

// Runner is the short allowlisted view of one Runnerpool node kept from the Hub answer.
type Runner struct {
	State       string `json:"state"`
	Connected   bool   `json:"connected"`
	Paused      bool   `json:"paused,omitempty"`
	Draining    bool   `json:"draining,omitempty"`
	LastContact string `json:"last_contact"`
	Disk        string `json:"disk"`
	RunningJobs *int   `json:"running_jobs,omitempty"`
}

type hubNode struct {
	Name     string
	LastSeen time.Time
	Runner   Runner
	extraUse bool
}

type hubResult struct {
	rawNodes []json.RawMessage
	answered bool
	denied   bool
	reason   string
	err      string
}

type hubReader struct {
	url          string
	tokenPath    string
	certPath     string
	connectLimit time.Duration
	readLimit    time.Duration
	maxBytes     int64
	dial         dialFunc
}

type hubNodeRaw struct {
	Name         string            `json:"name"`
	State        string            `json:"state"`
	Paused       bool              `json:"paused"`
	Draining     bool              `json:"draining"`
	Connected    *bool             `json:"connected"`
	LastSeen     *string           `json:"last_seen"`
	ActiveLeases []json.RawMessage `json:"active_leases"`
	Capacity     *struct {
		DiskPressureState string `json:"disk_pressure_state"`
	} `json:"capacity"`
	Use json.RawMessage `json:"use"` // only to say that it was dropped
}

type nodeMatch int

const (
	matchOK nodeMatch = iota
	matchMissing
	matchAmbiguous
	matchBadSchema
)

func cleanRunnerState(s string) string {
	v := strings.ToLower(strings.TrimSpace(s))
	if knownRunnerStates[v] {
		return v
	}
	return "unknown"
}

func cleanDisk(s string) string {
	v := strings.ToLower(strings.TrimSpace(s))
	if knownDiskStates[v] {
		return v
	}
	return "unknown"
}

func defaultHubReader(home, rawURL string) hubReader {
	if rawURL == "" {
		rawURL = defaultHubURL
	}
	cfgDir := filepath.Join(home, ".config", "minihost")
	return hubReader{
		url:          rawURL,
		tokenPath:    filepath.Join(cfgDir, hubTokenFile),
		certPath:     filepath.Join(cfgDir, hubCertFile),
		connectLimit: hubConnectLimit,
		readLimit:    hubReadLimit,
		maxBytes:     hubMaxBytes,
	}
}

func hubEndpoint(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("invalid runnerpool hub url")
	}
	u.Path = strings.TrimRight(u.Path, "/") + hubNodesPath
	return u.String(), nil
}

// readSecretFile returns the one line of a token or key file that only its owner can read. No error holds its bytes.
func readSecretFile(path, label string) (string, error) {
	lfi, err := os.Lstat(path)
	if err != nil {
		return "", errors.New(label + " file missing or unreadable")
	}
	if lfi.Mode()&os.ModeSymlink != 0 || !lfi.Mode().IsRegular() {
		return "", errors.New(label + " file must be a regular file")
	}
	if lfi.Mode().Perm()&0o177 != 0 {
		return "", errors.New(label + " file mode is too wide")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New(label + " file missing or unreadable")
	}
	defer f.Close()
	ffi, err := f.Stat()
	if err != nil || !os.SameFile(lfi, ffi) || !ffi.Mode().IsRegular() {
		return "", errors.New(label + " file changed during open")
	}
	if ffi.Mode().Perm()&0o177 != 0 {
		return "", errors.New(label + " file mode is too wide")
	}
	b, err := io.ReadAll(io.LimitReader(f, hubTokenMax+1))
	if err != nil || len(b) > hubTokenMax {
		return "", errors.New(label + " file invalid size")
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" || strings.ContainsAny(tok, "\r\n") {
		return "", errors.New(label + " file empty or malformed")
	}
	return tok, nil
}

func loadPinnedCerts(path string) (*x509.CertPool, error) {
	lfi, err := os.Lstat(path)
	if err != nil {
		return nil, errors.New("runnerpool hub certificate file missing or unreadable")
	}
	if lfi.Mode()&os.ModeSymlink != 0 || !lfi.Mode().IsRegular() {
		return nil, errors.New("runnerpool hub certificate file must be a regular file")
	}
	if lfi.Mode().Perm()&0o022 != 0 {
		return nil, errors.New("runnerpool hub certificate file is group or world writable")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("runnerpool hub certificate file missing or unreadable")
	}
	defer f.Close()
	ffi, err := f.Stat()
	if err != nil || !os.SameFile(lfi, ffi) || !ffi.Mode().IsRegular() {
		return nil, errors.New("runnerpool hub certificate file changed during open")
	}
	if ffi.Mode().Perm()&0o022 != 0 {
		return nil, errors.New("runnerpool hub certificate file is group or world writable")
	}
	b, err := io.ReadAll(io.LimitReader(f, hubCertMax+1))
	if err != nil || len(b) > hubCertMax {
		return nil, errors.New("runnerpool hub certificate file invalid size")
	}
	pool := x509.NewCertPool()
	count := 0
	for rest := b; len(bytes.TrimSpace(rest)) > 0; {
		var blk *pem.Block
		blk, rest = pem.Decode(rest)
		if blk == nil || blk.Type != "CERTIFICATE" {
			return nil, errors.New("runnerpool hub certificate file invalid PEM")
		}
		cert, err := x509.ParseCertificate(blk.Bytes)
		if err != nil {
			return nil, errors.New("runnerpool hub certificate file invalid certificate")
		}
		pool.AddCert(cert)
		count++
	}
	if count == 0 {
		return nil, errors.New("runnerpool hub certificate file contains no certificate")
	}
	return pool, nil
}

func isCertError(err error) bool {
	var certVerify *tls.CertificateVerificationError
	var unknownAuth x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalidCert x509.CertificateInvalidError
	var sysRoots x509.SystemRootsError
	return errors.As(err, &certVerify) ||
		errors.As(err, &unknownAuth) ||
		errors.As(err, &hostname) ||
		errors.As(err, &invalidCert) ||
		errors.As(err, &sysRoots)
}

type dialFunc = func(context.Context, string, string) (net.Conn, error)

// httpsClient is the client of both HTTP readers: a new connection, no proxy, no redirect, TLS 1.2 or later, and one
// time limit for the connection with its handshake. Nil roots means the roots of the system.
func httpsClient(dial dialFunc, connectLimit time.Duration, roots *x509.CertPool) (*http.Client, func()) {
	if dial == nil {
		dial = gate.Dialer(config.InUse()).DialContext
	}
	tr := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		DialTLSContext: func(dctx context.Context, network, addr string) (net.Conn, error) {
			dctx, cancel := context.WithTimeout(dctx, connectLimit)
			defer cancel()
			rawConn, err := dial(dctx, network, addr)
			if err != nil {
				return nil, err
			}
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				host = addr
			}
			tlsConn := tls.Client(rawConn, &tls.Config{RootCAs: roots, ServerName: host, MinVersion: tls.VersionTLS12})
			if err := tlsConn.HandshakeContext(dctx); err != nil {
				_ = rawConn.Close()
				return nil, err
			}
			return tlsConn, nil
		},
	}
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return client, tr.CloseIdleConnections
}

// read performs the Hub reader's single call, a read-only GET of /api/v1/nodes.
// Raw response bodies and tokens never enter returned errors or answers.
func (h hubReader) read(ctx context.Context) hubResult {
	endpoint, err := hubEndpoint(h.url)
	if err != nil {
		return hubResult{denied: true, reason: reasonHubRefused, err: err.Error()}
	}
	tok, err := readSecretFile(h.tokenPath, "runnerpool hub token")
	if err != nil {
		return hubResult{denied: true, reason: reasonHubRefused, err: err.Error()}
	}
	pool, err := loadPinnedCerts(h.certPath)
	if err != nil {
		return hubResult{denied: true, reason: reasonHubRefused, err: err.Error()}
	}
	client, done := httpsClient(h.dial, h.connectLimit, pool)
	defer done()
	reqCtx, cancel := context.WithTimeout(ctx, h.readLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return hubResult{denied: true, reason: reasonHubRefused, err: "invalid runnerpool hub request"}
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if isCertError(err) {
			return hubResult{denied: true, reason: reasonHubRefused, err: "runnerpool hub certificate rejected"}
		}
		return hubResult{reason: reasonHubSilent, err: "runnerpool hub did not answer"}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return hubResult{denied: true, reason: reasonHubRefused, err: fmt.Sprintf("runnerpool hub refused token (HTTP %d)", resp.StatusCode)}
	case resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests:
		return hubResult{reason: reasonHubSilent, err: fmt.Sprintf("runnerpool hub busy or timed out (HTTP %d)", resp.StatusCode)}
	case resp.StatusCode == http.StatusNotFound:
		return hubResult{denied: true, reason: reasonSchemaDiffers, err: "runnerpool hub endpoint not found (HTTP 404)"}
	case resp.StatusCode >= 300 && resp.StatusCode < 500:
		return hubResult{denied: true, reason: reasonHubRefused, err: fmt.Sprintf("runnerpool hub refused request (HTTP %d)", resp.StatusCode)}
	case resp.StatusCode >= 200 && resp.StatusCode < 300 && resp.StatusCode != http.StatusOK:
		return hubResult{denied: true, reason: reasonSchemaDiffers, err: fmt.Sprintf("runnerpool hub returned empty status (HTTP %d)", resp.StatusCode)}
	case resp.StatusCode != http.StatusOK:
		return hubResult{reason: reasonHubSilent, err: fmt.Sprintf("runnerpool hub unavailable (HTTP %d)", resp.StatusCode)}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, h.maxBytes+1))
	if err != nil {
		return hubResult{reason: reasonHubSilent, err: "runnerpool hub read failed"}
	}
	if int64(len(b)) > h.maxBytes {
		return hubResult{denied: true, reason: reasonAnswerTooLarge, err: "runnerpool hub answer exceeds 256 KB"}
	}
	return decodeHubNodes(b)
}

func decodeHubNodes(b []byte) hubResult {
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) == 0 {
		return hubResult{denied: true, reason: reasonSchemaDiffers, err: "runnerpool hub answer empty"}
	}
	var raw []json.RawMessage
	switch trimmed[0] {
	case '[':
		if json.Unmarshal(trimmed, &raw) != nil || raw == nil {
			return hubResult{denied: true, reason: reasonSchemaDiffers, err: "runnerpool hub answer schema differs"}
		}
	case '{':
		var doc struct {
			Nodes []json.RawMessage `json:"nodes"`
		}
		if json.Unmarshal(trimmed, &doc) != nil || doc.Nodes == nil {
			return hubResult{denied: true, reason: reasonSchemaDiffers, err: "runnerpool hub answer schema differs"}
		}
		raw = doc.Nodes
	default:
		return hubResult{denied: true, reason: reasonSchemaDiffers, err: "runnerpool hub answer schema differs"}
	}
	return hubResult{rawNodes: raw, answered: true}
}

func shortHost(s string) string {
	h, _, _ := strings.Cut(strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".")), ".")
	return h
}

func findHubNode(rawNodes []json.RawMessage, dev config.DeviceSpec, requireState bool) (hubNode, nodeMatch, string) {
	cands := []string{dev.ID, dev.TailscaleName, dev.SecondaryTS}
	var matches []json.RawMessage
	for _, elem := range rawNodes {
		var meta struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(elem, &meta) != nil {
			continue
		}
		name := strings.TrimSuffix(strings.TrimSpace(meta.Name), ".")
		if name == "" {
			continue
		}
		nameShort := shortHost(name)
		for _, c := range cands {
			c = strings.TrimSuffix(strings.TrimSpace(c), ".")
			if c == "" {
				continue
			}
			if strings.EqualFold(name, c) || nameShort == shortHost(c) {
				matches = append(matches, elem)
				break
			}
		}
	}
	if len(matches) == 0 {
		return hubNode{}, matchMissing, "not listed by runnerpool hub"
	}
	if len(matches) > 1 {
		return hubNode{}, matchAmbiguous, "multiple runnerpool hub nodes match"
	}
	var raw hubNodeRaw
	if json.Unmarshal(matches[0], &raw) != nil {
		return hubNode{}, matchBadSchema, "runnerpool hub node schema differs"
	}
	if raw.Connected == nil {
		return hubNode{}, matchBadSchema, "runnerpool hub node missing connected"
	}
	if raw.LastSeen == nil || *raw.LastSeen == "" {
		return hubNode{}, matchBadSchema, "runnerpool hub node missing last_seen"
	}
	t, err := time.Parse(time.RFC3339Nano, *raw.LastSeen)
	if err != nil {
		return hubNode{}, matchBadSchema, "runnerpool hub node invalid last_seen"
	}
	if requireState && strings.TrimSpace(raw.State) == "" {
		return hubNode{}, matchBadSchema, "runnerpool hub node missing state"
	}
	var seen time.Time
	contact := ""
	if !t.UTC().IsZero() {
		seen = t.UTC()
		contact = stamp(seen)
	}
	disk := "unknown"
	if raw.Capacity != nil {
		disk = cleanDisk(raw.Capacity.DiskPressureState)
	}
	var runningJobs *int
	if raw.ActiveLeases != nil {
		n := len(raw.ActiveLeases)
		runningJobs = &n
	}
	return hubNode{
		Name:     raw.Name,
		LastSeen: seen,
		extraUse: readUse(raw.Use) != nil,
		Runner: Runner{
			State:       cleanRunnerState(raw.State),
			Connected:   *raw.Connected,
			Paused:      raw.Paused,
			Draining:    raw.Draining,
			LastContact: contact,
			Disk:        disk,
			RunningJobs: runningJobs,
		},
	}, matchOK, ""
}

func runnerJobRow(r Runner) probe.JobRow {
	row := probe.JobRow{ID: "hub:runner-node", Name: "Runner node", Domain: "hub"}
	switch {
	case !r.Connected:
		row.State = "failed"
	case r.State == "offline" || r.State == "unhealthy" || r.State == "revoked" || r.State == "removed" || r.State == "unknown":
		row.State = "failed"
	case r.Draining || r.Paused:
		row.State = "waiting"
	case r.State == "draining" || r.State == "paused" || r.State == "snoozed" || r.State == "degraded" || r.State == "pending":
		row.State = "waiting"
	case r.State == "ready" || r.State == "busy":
		row.Running = true
		row.State = "running"
	default:
		row.State = "failed"
	}
	return row
}

// airFromHub turns a Hub answer after an Air read failure into a node state and fixed reason.
func airFromHub(saved State, savedReason string, readStarted time.Time, res hubResult, dev config.DeviceSpec) (State, string) {
	if !res.answered {
		return afterNoAnswer(saved, savedReason, true, readStarted, hubNode{}, false, reasonHubSilent)
	}
	node, match, _ := findHubNode(res.rawNodes, dev, false)
	if match != matchOK {
		return afterNoAnswer(saved, savedReason, true, readStarted, hubNode{}, false, reasonHubSilent)
	}
	return afterNoAnswer(saved, savedReason, true, readStarted, node, true, "")
}

// recheckAirOnHub asks the Hub until the Air is proven awake, not connected, or a live answer near the end of the window stays stale.
// The window starts at readStarted, every poll's context ends with the window, and any failed follow-up poll returns hub_silent.
func recheckAirOnHub(ctx context.Context, h hubReader, dev config.DeviceSpec, saved State, savedReason string, readStarted time.Time, pollWait, window time.Duration) (State, string) {
	if saved == Refused {
		return Refused, savedReason
	}
	if pollWait <= 0 {
		pollWait = airHubPoll
	}
	deadline := readStarted.Add(window)
	if !deadline.After(time.Now()) {
		return afterNoAnswer(saved, savedReason, true, readStarted, hubNode{}, false, reasonHubSilent)
	}
	reserve := min(pollWait/2, 500*time.Millisecond)
	lastPoll := false
	for {
		callCtx, cancel := context.WithDeadline(ctx, deadline)
		res := h.read(callCtx)
		cancel()
		state, reason := airFromHub(saved, savedReason, readStarted, res, dev)
		if reason != reasonNoNewContact {
			return state, reason
		}
		if lastPoll {
			return Away, reasonNoNewContact
		}
		left := time.Until(deadline)
		if left <= reserve {
			return Away, reasonNoNewContact
		}
		if ctx.Err() != nil {
			return afterNoAnswer(saved, savedReason, true, readStarted, hubNode{}, false, reasonHubSilent)
		}
		wait := pollWait
		if left <= pollWait+reserve {
			wait = left - reserve
			lastPoll = true
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return afterNoAnswer(saved, savedReason, true, readStarted, hubNode{}, false, reasonHubSilent)
		case <-t.C:
		}
	}
}
