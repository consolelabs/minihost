package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/consolelabs/minihost/internal/addmachine"
	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

const addUsage = `usage: minihost add <user@host[:port]> [--name "Kitchen Mac"] [--config path]
       minihost add ask <host[:port]> [--json] [--config path]
       minihost add check <id or user@host> [--json] [--config path]
       minihost add forget <id> [--json] [--config path]
       minihost add script --kind mac|linux
       minihost added [--last] [--json] [--config path]`

// addFlags are the flags of each form. Another one is refused and never passed over.
var addFlags = map[string]string{"add": "config name", "ask": "config json", "check": "config json", "forget": "config json", "script": "kind", "added": "config json last"}

// runAdd is `add`, which lets this Mac read another machine over SSH with a key for one script, its small forms, and `added`, which reads them all.
func runAdd(verb string, args []string, stdout, stderr io.Writer, runner probe.CmdRunner) int {
	fail := func(msg string) int { fmt.Fprintln(stderr, "minihost: "+msg); return 2 }
	flags, pos := splitFlagsAndPos(args)
	set := flag.NewFlagSet(verb, flag.ContinueOnError)
	set.SetOutput(io.Discard)
	cfgPath, asJSON := set.String("config", "", ""), set.Bool("json", false, "")
	name, kind, last := set.String("name", "", ""), set.String("kind", "", ""), set.Bool("last", false, "")
	form := verb
	if verb == "add" && len(pos) > 0 && !strings.Contains(pos[0], "@") {
		form, pos = pos[0], pos[1:]
	}
	isRight := set.Parse(flags) == nil && addFlags[form] != "" && (form != "added" || verb == "added") && len(pos) == map[bool]int{true: 0, false: 1}[form == "added" || form == "script"]
	set.Visit(func(f *flag.Flag) { isRight = isRight && slices.Contains(strings.Fields(addFlags[form]), f.Name) })
	if !isRight || form == "script" && addmachine.Script(*kind) == "" {
		fmt.Fprintln(stderr, addUsage)
		return 2
	}
	if form == "script" {
		fmt.Fprint(stdout, addmachine.Script(*kind))
		return 0
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fail("the home folder of this user is not known")
	}
	var cfg *config.Config
	if form != "forget" { // it connects to nobody, so it also works with settings that cannot be used
		path, isSet, err := config.ResolvePath(*cfgPath, home)
		if err == nil {
			cfg, err = config.LoadOrBuiltIn(path, isSet, func() string { return "" }) // nothing here asks for the name
		}
		if err != nil {
			return fail(err.Error())
		}
	}
	env := addmachine.New(cfg, runner, home)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	show := func(answer any, text string) {
		if *asJSON {
			writeJSON(stdout, answer)
		} else if text != "" {
			fmt.Fprintln(stdout, text)
		}
	}
	switch form {
	case "ask":
		res, err := env.Ask(ctx, pos[0])
		if err != nil {
			return fail(err.Error())
		}
		show(res, res.Text)
		return res.Code()
	case "check":
		res, err := env.Check(ctx, pos[0])
		if err != nil {
			return fail(err.Error())
		}
		show(res, strings.TrimSpace(res.Text+"\n"+res.Undo))
		return res.Code()
	case "forget":
		res, err := env.Forget(pos[0])
		if err != nil {
			return fail(err.Error())
		}
		show(res, map[string]string{"forgotten": "This Mac has forgotten " + res.ID + ". " + res.Undo, "unknown": "No machine with the id " + res.ID + " is in the list."}[res.State])
		return 0
	case "added":
		res := env.ReadAll(ctx, *last)
		if *asJSON {
			writeCompactJSON(stdout, res) // only a program reads it
		} else {
			res.Print(stdout)
		}
		return res.Code()
	}
	return env.Add(ctx, pos[0], *name, stdout, stderr)
}
