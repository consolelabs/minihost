package use

import (
	"time"

	"github.com/consolelabs/minihost/internal/things"
)

// Ranges is History for several ranges that end at the same time. Each day file is read once for all of them.
func Ranges(env things.Env, dir string, to time.Time, from ...time.Time) ([]Report, error) {
	read, out := dayFiles(env, dir), make([]Report, 0, len(from))
	for _, f := range from {
		r, err := history(read, f, to)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}
