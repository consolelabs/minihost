package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things"
	"github.com/consolelabs/minihost/internal/things/home"
)

// runThings is `things`, `things sample` and `things read <reader>`. The last one is what `things` starts for each reader.
func runThings(verb string, pos []string, cfgPath, only string, limit time.Duration, asJSON bool, stdout, stderr io.Writer, runner probe.CmdRunner) int {
	fail := func(msg string) int { fmt.Fprintf(stderr, "minihost: %s\n", msg); return 2 }
	names := home.Names
	if only != "" {
		names = strings.Split(only, ",")
	}
	if verb == "things read" {
		if len(pos) != 1 || only != "" {
			return fail("things read requires one <reader>")
		}
		names = pos
	}
	for i, n := range names {
		if !slices.Contains(home.Names, n) || slices.Contains(names[:i], n) {
			return fail(fmt.Sprintf("%q is not a reader or is there twice (%s)", n, strings.Join(home.Names, ", ")))
		}
	}
	if limit <= 0 || verb == "things sample" && only != "" {
		return fail("--timeout must be more than 0, and --only is for things alone")
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		return fail("the home folder of this user is not known")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	env := things.Env{Run: runner.Run, File: runner.ReadFile, Now: time.Now, Home: dir}
	if verb == "things sample" {
		limited, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		res := home.Sample(limited, env)
		res.Stopped = ctx.Err() != nil // only a signal ends this one
		if asJSON {
			writeCompactJSON(stdout, res)
		} else {
			res.Print(stdout)
		}
		return map[bool]int{true: 0, false: 4}[res.Stored && !res.Stopped]
	}
	path, isSet, err := config.ResolvePath(cfgPath, dir)
	if err != nil {
		return fail(err.Error())
	}
	cfg, err := config.LoadOrBuiltIn(path, isSet, func() string { return "" }) // no reader asks for the name
	if err != nil {
		return fail(err.Error())
	}
	if verb == "things read" {
		res, err := home.ReaderOf(names[0], cfg, dir).Read(ctx, env)
		if err != nil {
			return 4
		}
		writeCompactJSON(stdout, res)
		return 0
	}
	exe, err := os.Executable()
	if err != nil {
		return fail("the path of this program is not known")
	}
	rep := home.Collect(ctx, names, limit, func(ctx context.Context, name string) (things.Result, error) {
		args := []string{"things", "read", name}
		if cfgPath != "" {
			args = append(args, "--config", cfgPath)
		}
		return home.Child(ctx, exe, args...)
	})
	rep.Stopped = ctx.Err() != nil // only a signal ends this one
	if asJSON {
		writeCompactJSON(stdout, rep) // half the size, and only programs read it
	} else {
		rep.Print(stdout)
	}
	return map[bool]int{true: 0, false: 4}[rep.Worked() && !rep.Stopped]
}
