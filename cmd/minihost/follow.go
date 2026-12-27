package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/consolelabs/minihost/internal/follow"
)

const followUsage = `usage: minihost follow <job> working --by <name> [--cause <text>] [--says <text>]
       minihost follow <job> waits   --by <name> --todo <text> [--step <text>]... [--cause <text>] [--says <text>]
       minihost follow <job> clear
       minihost follow [--json]      lists what is written

Say who works on a failed job. The person reads these texts in the menu of Mini Host, so use plain words.
  <job>    the name of the job in "minihost status --json"
  --by     your name
  --cause  what the failure means, short, starts lower case, no full stop: "the disk is full"
  --says   one thing that happened, one line for the history
  --todo   what the person has to do
  --step   one step of how to do that, up to 6
  --json   answer in JSON
`

// followNow is the clock of follow, so a test can fix it.
var followNow = time.Now

// runFollow is `follow`. It reads no settings and writes only its own file.
func runFollow(args []string, stdout, stderr io.Writer) int {
	fail := func(msg string) int { fmt.Fprintf(stderr, "minihost: %s\n", msg); return 2 }
	var e follow.Entry
	var asJSON bool
	f := flag.NewFlagSet("follow", flag.ContinueOnError)
	f.SetOutput(stderr)
	f.Usage = func() { fmt.Fprint(stderr, followUsage) }
	f.BoolVar(&asJSON, "json", false, "")
	f.StringVar(&e.By, "by", "", "")
	f.StringVar(&e.Cause, "cause", "", "")
	f.StringVar(&e.Says, "says", "", "")
	f.StringVar(&e.Todo, "todo", "", "")
	f.Func("step", "", func(s string) error { e.Steps = append(e.Steps, s); return nil })
	var pos []string
	for { // flag stops at each word that is no flag, and the job stands before the flags
		if err := f.Parse(args); errors.Is(err, flag.ErrHelp) {
			return 0
		} else if err != nil {
			return 2
		}
		if f.NArg() == 0 {
			break
		}
		pos, args = append(pos, f.Arg(0)), f.Args()[1:]
	}
	texts := false
	f.Visit(func(fl *flag.Flag) { texts = texts || fl.Name != "json" })
	home, err := os.UserHomeDir()
	if err != nil {
		return fail("the home folder of this user is not known")
	}
	switch {
	case len(pos) == 0 && !texts:
		notes, err := follow.List(home)
		if err != nil {
			return fail(err.Error())
		}
		if asJSON {
			writeJSON(stdout, map[string]any{"schema_version": 1, "follow": notes})
		} else {
			printFollow(stdout, notes)
		}
	case len(pos) == 2 && pos[1] == "clear":
		if texts {
			return fail("follow clear takes no text")
		}
		cleared, err := follow.Clear(home, pos[0])
		if err != nil {
			return fail(err.Error())
		}
		if asJSON {
			writeJSON(stdout, map[string]any{"schema_version": 1, "job": pos[0], "cleared": cleared})
		} else if cleared {
			fmt.Fprintf(stdout, "Cleared: %s\n", pos[0])
		} else {
			fmt.Fprintf(stdout, "Nothing was written for %s\n", pos[0])
		}
	case len(pos) == 2:
		e.Job, e.State = pos[0], pos[1]
		n, err := follow.Write(home, e, followNow())
		if err != nil {
			return fail(err.Error())
		}
		if asJSON {
			writeJSON(stdout, n)
		} else {
			printFollow(stdout, []follow.Note{n})
		}
	default:
		fmt.Fprint(stderr, followUsage)
		return 2
	}
	return 0
}

func printFollow(w io.Writer, notes []follow.Note) {
	if len(notes) == 0 {
		fmt.Fprintln(w, "Nothing is written.")
	}
	for _, n := range notes {
		fmt.Fprintf(w, "%s: %s, by %s, since %s\n", n.Job, n.State, n.By, n.Since)
		if n.Cause != "" {
			fmt.Fprintf(w, "  cause: %s\n", n.Cause)
		}
		if n.Todo != "" {
			fmt.Fprintf(w, "  to do: %s\n", n.Todo)
		}
		for i, s := range n.Steps {
			fmt.Fprintf(w, "    %d. %s\n", i+1, s)
		}
		for _, s := range n.Says {
			fmt.Fprintf(w, "  %s  %s\n", s.At, s.Text)
		}
	}
}
