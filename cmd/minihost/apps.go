package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/apps"
	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/things/home"
	"github.com/consolelabs/minihost/internal/things/ports"
)

// runApps is `apps`: what runs on this Mac, one row for each app. It only looks.
func runApps(args []string, stdout, stderr io.Writer, runner probe.CmdRunner) int {
	fail := func(msg string) int { fmt.Fprintln(stderr, "minihost: "+msg); return 2 }
	fs := flag.NewFlagSet("apps", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, asJSON := fs.String("config", "", "minihost.toml, or the folder with it"), fs.Bool("json", false, "emit JSON")
	limit := fs.Duration("timeout", 10*time.Second, "time limit of the whole look")
	if fs.Parse(args) != nil || fs.NArg() > 0 || *limit <= 0 {
		fmt.Fprintln(stderr, "usage: minihost apps [--json] [--timeout 10s] [--config path]")
		return 2
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		return fail("the home folder of this user is not known")
	}
	path, isSet, err := config.ResolvePath(*cfgPath, dir)
	if err != nil {
		return fail(err.Error())
	}
	cfg, err := config.LoadOrBuiltIn(path, isSet, func() string { return "" }) // nothing here asks for the name
	if err != nil {
		return fail(err.Error())
	}
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signals, *limit)
	defer cancel()
	where, _ := home.Reader("ports", cfg.Things, dir).(ports.Reader)
	rep := apps.Collect(ctx, apps.Options{Runner: runner, Home: dir, Now: time.Now, Cores: runtime.NumCPU(), Self: os.Getpid(), Ports: where, Titles: cfg.Things.Service})
	if *asJSON {
		writeCompactJSON(stdout, rep)
	} else {
		rep.Print(stdout)
	}
	if len(rep.Apps) == 0 || signals.Err() != nil {
		return 4
	}
	return 0
}
