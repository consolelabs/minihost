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

// runStorage is `storage`, which tells the kept sizes, `storage measure`, which reads them once a day, and `storage clean`. Only the last one with --apply changes a folder.
func runStorage(verb string, args []string, stdout, stderr io.Writer, runner probe.CmdRunner) int {
	fail := func(err error) int { fmt.Fprintln(stderr, "minihost: "+err.Error()); return 2 }
	fs := flag.NewFlagSet(verb, flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath, asJSON := fs.String("config", "", "minihost.toml, or the folder with it"), fs.Bool("json", false, "emit JSON")
	way, id, apply, only := storage.AtOnce, "", false, []string{}
	if verb == "storage clean" {
		fs.BoolFunc("to-trash", "move to the Trash, and free no space yet", func(string) error { way = storage.ToTrash; return nil })
		fs.BoolVar(&apply, "apply", false, "do what the list with --plan-id said")
		fs.StringVar(&id, "plan-id", "", "the id of the list")
		fs.Func("only", "take only this thing of the list, can stand more than once", func(s string) error { only = append(only, s); return nil })
	}
	if fs.Parse(args) != nil || fs.NArg() > 0 || verb != "storage" && verb != "storage measure" && verb != "storage clean" || apply != (id != "") || len(only) > 0 && !apply {
		fmt.Fprintln(stderr, "usage: minihost storage [measure] [--json] [--config path]\n       minihost storage clean [--to-trash] [--json] [--config path]\n       minihost storage clean --apply --plan-id id [--to-trash] [--only thing]... [--json] [--config path]")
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
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGPIPE)
	defer stop() // not earlier: a second signal must not kill a clean-up that is ending
	ctx, cancel := context.WithCancel(signals)
	defer cancel()
	if verb != "storage" {
		go endsWithParent(ctx, cancel)
	}
	if verb == "storage clean" {
		return runClean(ctx, env, apply, id, way, only, *asJSON, stdout, stderr)
	}
	if verb == "storage measure" {
		storage.BeQuiet()
		env.FullAccess = storage.HasFullAccess(env.Home)
		if err := env.Measure(ctx); err != nil {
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

// runClean makes the list, or does what a list said: 0 done, 3 refused and nothing changed, 4 partly done.
func runClean(ctx context.Context, env storage.Env, apply bool, id, way string, only []string, asJSON bool, stdout, stderr io.Writer) int {
	var l *storage.Clean
	var err error
	if apply {
		l, err = env.Clean(ctx, id, way, only, func(one storage.Folder) {
			if asJSON {
				writeCompactJSON(stdout, one)
			}
		})
	} else if l, err = env.CleanList(ctx, way); err == nil && asJSON {
		writeCompactJSON(stdout, l)
	}
	if l != nil && !asJSON {
		l.Print(stdout)
	}
	if err != nil {
		fmt.Fprintln(stderr, "minihost: "+err.Error())
	}
	if l == nil {
		return 3
	} else if err != nil || l.IsPartly() {
		return 4
	}
	return 0
}

// endsWithParent stops a measurement or a clean-up when the app that started it is gone. launchd takes over what is left behind.
func endsWithParent(ctx context.Context, cancel func()) {
	for first := os.Getppid(); ctx.Err() == nil; time.Sleep(time.Second) {
		if os.Getppid() != first {
			cancel()
		}
	}
}
