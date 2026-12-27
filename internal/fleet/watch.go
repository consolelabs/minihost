package fleet

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
)

const (
	watchKeyFile      = "fleet-watch-key"
	watchConnectLimit = 2 * time.Second
	watchReadLimit    = 5 * time.Second
	watchMaxBytes     = 16 << 10
	watchClockAhead   = 120 * time.Second // how far the clock of the host may run ahead of Watchkeeper
)

// WatchOptions overrides trust and limits of the Watchkeeper reader (used by tests).
type WatchOptions struct {
	Roots                   *x509.CertPool
	ConnectLimit, ReadLimit time.Duration
}

// watchResult is one answer about one host. Neither answered nor denied means no answer.
type watchResult struct {
	answered, denied, alive bool
	extraUse                bool
	lastHeard, err          string // lastHeard is empty when the host was never heard
}

// readLiveness makes the one call of this reader, a read-only GET to Watchkeeper. It never connects to the host it
// asks about. id is a checked node id, so it goes into the path as it stands.
func readLiveness(ctx context.Context, opts Options, base, id string) watchResult {
	ao := WatchOptions{}
	if opts.Watch != nil {
		ao = *opts.Watch
	}
	if ao.ConnectLimit <= 0 {
		ao.ConnectLimit = watchConnectLimit
	}
	if ao.ReadLimit <= 0 {
		ao.ReadLimit = watchReadLimit
	}
	if !strings.HasPrefix(base, "https://") || !config.ValidFleetID(id) {
		return watchResult{err: "watchkeeper address or node id is invalid"}
	}
	key, err := readSecretFile(filepath.Join(opts.Home, ".config", "minihost", watchKeyFile), "watchkeeper key")
	if err != nil {
		return watchResult{denied: true, err: err.Error()}
	}
	ctx, cancel := context.WithTimeout(ctx, ao.ReadLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/v1/agent/hosts/"+id+"/liveness", nil)
	if err != nil {
		return watchResult{err: "invalid watchkeeper request"}
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	client, done := httpsClient(opts.Dial, ao.ConnectLimit, ao.Roots)
	defer done()
	resp, err := client.Do(req)
	if err != nil {
		return watchResult{err: "watchkeeper did not answer"}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return watchResult{denied: true, err: fmt.Sprintf("watchkeeper refused our key (HTTP %d)", resp.StatusCode)}
	default:
		return watchResult{err: fmt.Sprintf("watchkeeper gave no answer (HTTP %d)", resp.StatusCode)}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, watchMaxBytes+1))
	if err != nil {
		return watchResult{err: "watchkeeper read failed"}
	}
	if len(b) > watchMaxBytes {
		return watchResult{err: "watchkeeper answer exceeds 16 KB"}
	}
	res, err := decodeLiveness(b, id)
	if err != nil {
		return watchResult{err: err.Error()}
	}
	return res
}

// decodeLiveness takes a whole answer about the asked host, or nothing.
func decodeLiveness(b []byte, id string) (watchResult, error) {
	var a struct {
		HostID     string          `json:"host_id"`
		Alive      *bool           `json:"alive"`
		LastHeard  json.RawMessage `json:"last_heard"` // null is an answer, a missing field is not
		AnsweredAt string          `json:"answered_at"`
		Use        json.RawMessage `json:"use"` // only to say that it was dropped
	}
	bad := errors.New("watchkeeper answer schema differs")
	if json.Unmarshal(b, &a) != nil || a.Alive == nil || len(a.LastHeard) == 0 {
		return watchResult{}, bad
	}
	if a.HostID != id {
		return watchResult{}, errors.New("watchkeeper answered about another host")
	}
	answered, err := time.Parse(time.RFC3339, a.AnsweredAt)
	var heard *string
	if err != nil || json.Unmarshal(a.LastHeard, &heard) != nil {
		return watchResult{}, bad
	}
	res := watchResult{answered: true, alive: *a.Alive, extraUse: readUse(a.Use) != nil}
	if heard == nil {
		if res.alive {
			return watchResult{}, bad
		}
		return res, nil
	}
	at, err := time.Parse(time.RFC3339, *heard)
	if err != nil || at.Sub(answered) > watchClockAhead {
		return watchResult{}, bad
	}
	res.lastHeard = stamp(at)
	return res, nil
}

// readWatchNode asks Watchkeeper about an isolated host. Without a good answer the last word and its time stay.
func readWatchNode(ctx context.Context, cfg *config.Config, opts Options, files store, n Node, f nodeFile) (nodeFile, []string) {
	unlock, busy, err := tryLockNode(files.dir, n.ID)
	if err != nil {
		return f, []string{"lock node: " + err.Error()}
	}
	if busy {
		return files.load(n), nil
	}
	defer unlock()
	f = files.load(n)
	res := readLiveness(ctx, opts, cfg.Fleet.WatchkeeperURL, n.ID)
	if ctx.Err() != nil {
		return f, []string{"read canceled"}
	}
	f.State, f.ReadAt = Isolated, stamp(opts.Now)
	switch {
	case res.denied:
		f.Reason = reasonWatchKeyRefused
	case !res.answered:
		f.Reason = reasonNoAnswer
	default:
		f.Reason, f.AsOf, f.Alive = "", res.lastHeard, &res.alive
	}
	var problems []string
	if res.err != "" {
		problems = append(problems, res.err)
	}
	if res.extraUse {
		problems = append(problems, useExtra)
	}
	if err := files.save(f); err != nil {
		problems = append(problems, err.Error())
	}
	return f, problems
}
