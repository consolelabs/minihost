package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/storage"
)

// runStorage is `storage`, which tells the kept sizes, and `storage measure`, which reads them once a day. Neither changes a folder.
func runStorage(verb string, args []string, stdout, stderr io.Writer, runner probe.CmdRunner) int {
	fail := func(err error) int { fmt.Fprintln(stderr, "minihost: "+err.Error()); return 2 }
	fs := flag.NewFlagSet(verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, asJSON := fs.String("config", "", "minihost.toml, or the folder with it"), fs.Bool("json", false, "emit JSON")
	if fs.Parse(args) != nil || fs.NArg() > 0 || verb != "storage" && verb != "storage measure" {
		fmt.Fprintln(stderr, "usage: minihost storage [measure] [--json] [--config path]")
		return 2
	}
	home, _ := os.UserHomeDir() // New says no to none
	env, err := storage.New(home, runner.Run)
	if err != nil {
		return fail(err)
	}
	path, isSet, err := config.ResolvePath(*cfgPath, env.Home)
	if err != nil {
		return fail(err)
	}
	cfg, err := config.LoadOrBuiltIn(path, isSet, func() string { return "" }) // nothing here asks for the name
	if err != nil {
		return fail(err)
	}
	env.Places = storage.Places(cfg)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	if verb == "storage measure" {
		storage.BeQuiet()
		env.FullAccess = storage.HasFullAccess(env.Home)
		whole, cancel := context.WithCancel(ctx)
		defer cancel()
		go endsWithParent(whole, cancel)
		if err := env.Measure(whole); err != nil {
			fmt.Fprintln(stderr, "minihost: "+err.Error())
			return 4
		}
	}
	rep, err := env.Report(ctx)
	if err != nil {
		return fail(err)
	}
	if *asJSON {
		writeCompactJSON(stdout, rep)
	} else {
		rep.Print(stdout)
	}
	return 0
}

// endsWithParent stops a measurement when the app that started it is gone. launchd takes over what is left behind.
func endsWithParent(ctx context.Context, cancel func()) {
	for first := os.Getppid(); ctx.Err() == nil; time.Sleep(time.Second) {
		if os.Getppid() != first {
			cancel()
		}
	}
}
