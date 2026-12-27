package home

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/use"
)

// Sampled is the answer of `minihost things sample --json`.
type Sampled struct {
	SchemaVersion int          `json:"schema_version"`
	Stored        bool         `json:"stored"`
	Stopped       bool         `json:"stopped,omitempty"`
	Error         string       `json:"error,omitempty"`
	Gaps          []things.Gap `json:"gaps"`
}

// Sample stores one sample. The first one of a day also makes old days small.
func Sample(ctx context.Context, env things.Env) Sampled {
	dir := UseDir(env.Home)
	_, today := os.Stat(filepath.Join(dir, use.FileOf(env.Now())))
	gaps, err := use.Sample(ctx, env, dir)
	res := Sampled{SchemaVersion: 1, Stored: err == nil, Gaps: append([]things.Gap{}, gaps...)}
	if err == use.ErrNothing {
		err = nil // "stored" says it already, and old days still get small
	}
	if err == nil && errors.Is(today, fs.ErrNotExist) {
		err = use.Fold(env, dir)
	}
	if err != nil {
		res.Error = err.Error()
	}
	return res
}

// Print writes the answer for a person.
func (s Sampled) Print(w io.Writer) {
	fmt.Fprintln(w, map[bool]string{true: "One sample is stored.", false: "No sample is stored."}[s.Stored])
	if s.Error != "" {
		say(w, "  "+s.Error)
	}
	printGaps(w, s.Gaps)
	fmt.Fprint(w, stopped[s.Stopped])
}
