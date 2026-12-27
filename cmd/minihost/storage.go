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
	home, err := os.UserHomeDir()
	if err != nil {
		return fail(fmt.Errorf("the home folder of this user is not known"))
	}
	path, isSet, err := config.ResolvePath(*cfgPath, home)
	if err != nil {
		return fail(err)
	}
	cfg, err := config.LoadOrBuiltIn(path, isSet, func() string { return "" }) // nothing here asks for the name
	if err != nil {
		return fail(err)
	}
	const disk = "/System/Volumes/Data" // where macOS keeps all that is not macOS
	space := func() (int64, int64, error) { return storage.Space(disk) }
	env := storage.Env{Home: home, Now: time.Now, Run: runner.Run, Disk: disk, Space: space, Limit: time.Minute, Places: storage.Places(cfg)}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	if verb == "storage measure" {
		storage.BeQuiet()
		env.FullAccess, env.Git = storage.HasFullAccess(home), storage.FindGit()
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
