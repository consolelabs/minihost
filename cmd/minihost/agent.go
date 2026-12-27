package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/agent"
	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/probe"
)

// runAgent is `agent serve`, which answers an AI agent over standard input and output with no network port, `agent text`, the same facts as Markdown,
// and `agent connect`. A question runs a reading command of this program, in this process.
func runAgent(verb, cfgPath string, apply, asJSON bool, stdout, stderr io.Writer, runner probe.CmdRunner) int {
	fail := func(msg string) int { fmt.Fprintf(stderr, "minihost: %s\n", msg); return 2 }
	home, err := os.UserHomeDir()
	if err != nil {
		return fail("the home folder of this user is not known")
	}
	var set []string
	if cfgPath != "" {
		if cfgPath, err = filepath.Abs(cfgPath); err != nil {
			return fail("the path of the settings cannot be read")
		}
		set = []string{"--config", cfgPath}
	}
	// An agent starts this in the folder it works on. The settings, and the scripts they name, must never come from there.
	if err := os.Chdir(home); err != nil {
		return fail("the home folder cannot be opened")
	}
	if verb == "agent connect" {
		return connectAgent(cfgPath, home, apply, asJSON, stdout, fail, runner)
	}
	info, _ := debug.ReadBuildInfo()
	s := &agent.Server{Home: home, Version: cliVersion(info), Now: time.Now, Ask: func(args ...string) []byte {
		var out bytes.Buffer
		run(append(args, set...), &out, io.Discard, runner) // an error text can hold private words, so it goes nowhere
		return out.Bytes()
	}}
	if path, _, err := config.ResolvePath(cfgPath, home); err == nil {
		if cfg, err := config.Load(path); err == nil {
			op := cfg.Secrets.OnePasswordConnect
			s.Private = agent.VaultAddresses(op.LoopbackURL, op.TailnetURL)
		}
	}
	if verb == "agent text" {
		text, err := s.Text()
		if err != nil {
			return fail(err.Error())
		}
		fmt.Fprint(stdout, text)
		return 0
	}
	if err := s.Serve(stdin, stdout); err != nil {
		return fail("the questions could not be read: " + err.Error())
	}
	return 0
}

// connectAgent shows the command that adds this server to Claude Code, and says what stands in its list. Only --apply runs it.
func connectAgent(cfgPath, home string, apply, asJSON bool, stdout io.Writer, fail func(string) int, runner probe.CmdRunner) int {
	cli, err := os.Executable()
	if err != nil {
		return fail("the path of this program is not known")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := agent.Connector{CLI: cli, Config: cfgPath, Home: home, Read: runner, Change: asTxRunner(runner, "").RunMutate}.Connect(ctx, apply)
	if asJSON {
		writeJSON(stdout, c)
	} else {
		fmt.Fprintf(stdout, "%s\n\nState: %s\n", c.Command, strings.ReplaceAll(c.State, "_", " "))
		if !apply && c.State == agent.NotAdded {
			fmt.Fprintln(stdout, "Nothing was run. Add --apply to run it.")
		}
	}
	if c.Error != "" {
		return fail(c.Error)
	}
	return 0
}
