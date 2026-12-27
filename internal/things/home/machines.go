package home

import (
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/machines"
)

const others = "Other machines"

func init() {
	Names = append(Names, "machines") // last: what this Mac sees itself counts first
	looksAt["machines"] = others
}

// ReaderOf is Reader for every name: machines needs the whole config, not only the part of things.
func ReaderOf(name string, cfg *config.Config, home string) things.Reader {
	if name == "machines" {
		return machines.Reader{Config: cfg}
	}
	return Reader(name, cfg.Things, home)
}

func linkMachines(all []things.Thing, now time.Time) []things.Thing {
	return machines.Link(all, This, now)
}
