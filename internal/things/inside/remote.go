package inside

import (
	"context"
	"strings"
	"sync"

	"github.com/consolelabs/minihost/internal/things"
)

// The two parts of this reader that `minihost node status` tells to the main Mac of the home.

// FreeMemory is the part of the memory that is free, in percent, or why it could not be read.
func FreeMemory(ctx context.Context, env things.Env) (percent int64, why string) {
	s := source{ctx: ctx, env: env, limit: cmdLimit}
	percent, ok := readPressure(&s)
	if !ok {
		return 0, s.gaps[0].Why
	}
	return percent, ""
}

// notAsked names no program: which ones are on the laptop is more than the owner said yes to. Who wants to know it
// runs `minihost things` on that Mac itself.
const notAsked = "A program for virtual machines could not be asked"

var vmReaders = []func(*source){readLume, readLima, readOrb, readUTM}

// VMs gives the names of the virtual machines of this user, and why the list can miss some. Nothing else about them.
func VMs(ctx context.Context, env things.Env) (names []string, why string) {
	found, names := make([]source, len(vmReaders)), []string{}
	var wg sync.WaitGroup
	for i, read := range vmReaders {
		found[i] = source{ctx: ctx, env: env, limit: cmdLimit}
		wg.Go(func() { read(&found[i]) })
	}
	wg.Wait()
	for _, s := range found {
		for _, t := range s.things {
			names = append(names, t.Name)
		}
		for _, g := range s.gaps { // the others are about the state and the memory, and nobody asked for those
			if strings.HasPrefix(g.What, vmsOf) {
				why = notAsked
			}
		}
	}
	return names, why
}
