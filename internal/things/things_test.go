package things

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	_ "github.com/consolelabs/minihost/internal/testenv"
)

func good() Result {
	at := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	return Result{Reader: "ports", At: at, Things: []Thing{
		{ID: "port:443", Kind: "port", Name: "Caddy", Facts: []Fact{{Name: "reach", Value: Val("home"), Sure: Read, Source: "lsof", At: at, MaxAge: time.Minute}}},
		{ID: "port:22", Kind: "port", Name: "SSH"},
	}}
}

func TestCheck(t *testing.T) {
	if err := good().Check(); err != nil {
		t.Fatal(err)
	}
	for name, breakIt := range map[string]func(*Result){
		"no reader":      func(r *Result) { r.Reader = "" },
		"twice":          func(r *Result) { r.Things[1].ID = "port:443" },
		"no name":        func(r *Result) { r.Things[1].Name = "" },
		"not sure":       func(r *Result) { r.Things[0].Facts[0].Sure = "" },
		"no source":      func(r *Result) { r.Things[0].Facts[0].Source = "" },
		"broken value":   func(r *Result) { r.Things[0].Facts[0].Value = []byte("{") },
		"gap, no reason": func(r *Result) { r.Gaps = []Gap{{What: "x"}} },
		"gap, no what":   func(r *Result) { r.Gaps = []Gap{{Why: "x"}} },
		"no time":        func(r *Result) { r.At = time.Time{} },
		"no id":          func(r *Result) { r.Things[0].ID = "" },
		"no kind":        func(r *Result) { r.Things[0].Kind = "" },
		"fact, no name":  func(r *Result) { r.Things[0].Facts[0].Name = "" },
		"fact, no time":  func(r *Result) { r.Things[0].Facts[0].At = time.Time{} },
		"null":           func(r *Result) { r.Things[0].Facts[0].Value = Val(math.NaN()) },
		"future":         func(r *Result) { r.Things[0].Facts[0].At = r.At.Add(ahead + 1) },
		"negative age":   func(r *Result) { r.Things[0].Facts[0].MaxAge = -1 },
		"fact twice":     func(r *Result) { r.Things[0].Facts = append(r.Things[0].Facts, r.Things[0].Facts[0]) },
	} {
		r := good()
		breakIt(&r)
		if r.Check() == nil {
			t.Errorf("%s: passed", name)
		}
	}
}

func TestOldAndSort(t *testing.T) {
	r := good()
	f := r.Things[0].Facts[0]
	if f.Old(f.At.Add(time.Minute)) || !f.Old(f.At.Add(time.Minute+1)) {
		t.Error("old is off by one")
	}
	r.Sort()
	if r.Things[0].ID != "port:22" {
		t.Error("not sorted")
	}
}

// A plain date reader in Swift takes no part of a second, and no null in the place of a list.
func TestSortGivesWhatAViewCanRead(t *testing.T) {
	r := Result{Reader: "ports", At: time.Date(2026, 12, 24, 0, 31, 5, 123456789, time.FixedZone("", 3600))}
	r.Sort()
	b, err := json.Marshal(r)
	if err != nil || !strings.Contains(string(b), `"2026-12-24T00:31:05+01:00"`) || !strings.Contains(string(b), `"things":[]`) {
		t.Error(string(b), err)
	}
}
