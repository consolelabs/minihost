package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/consolelabs/minihost/internal/config"
	"github.com/consolelabs/minihost/internal/copyhome"
	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/tx"
)

// copyFlags are the flags of each verb. Another one is refused and never passed over.
var copyFlags = map[string]string{"copy make": "config parts out timeout json", "copy look": "config timeout json",
	"copy run": "config timeout json apply dry-run signed-in undo vm-target", "copy compare": "config timeout json"}

// runCopy is `copy make`, `copy look`, `copy run` and `copy compare`. make writes only the file of --out, and only run --apply changes this Mac.
func runCopy(verb string, args []string, stdout, stderr io.Writer, runner probe.CmdRunner) int {
	fail := func(msg string) int { fmt.Fprintf(stderr, "minihost: %s\n", msg); return 2 }
	flags, pos := splitFlagsAndPos(args)
	set := flag.NewFlagSet(verb, flag.ContinueOnError)
	set.SetOutput(stderr)
	cfgPath := set.String("config", "", "minihost.toml, or the folder with it")
	parts := set.String("parts", strings.Join(copyhome.DefaultParts, ","), "copy make: what goes along, with commas ("+strings.Join(copyhome.AllParts, ", ")+")")
	out := set.String("out", "", "copy make: the file to write, FILE.minihost; without it nothing is written")
	limit := set.Duration("timeout", 2*time.Minute, "time limit of the command; for copy run the limit of one probe (30s)")
	apply := set.Bool("apply", false, "copy run: make the changes, step by step; only inside a virtual Mac")
	dryRun := set.Bool("dry-run", false, "copy run: only say what would change (the default)")
	signedIn := set.Bool("signed-in", false, "copy run: you are signed in to 1Password")
	undo := set.Bool("undo", false, "copy run: open the last step again; needs --apply too")
	guest := set.String("vm-target", "", "copy run: the name of the virtual Mac; it opens nothing on a real Mac")
	asJSON := set.Bool("json", false, "emit JSON")
	if set.Parse(flags) != nil {
		return 2
	}
	allowed, ok := copyFlags[verb]
	if !ok || (verb == "copy make") != (len(pos) == 0) || len(pos) > 1 {
		return fail("usage: minihost copy make [--parts tools,services,jobs,macos,names,web] [--out FILE.minihost] | copy <look|run|compare> FILE")
	}
	wrong, isLimited := "", false
	set.Visit(func(f *flag.Flag) {
		isLimited = isLimited || f.Name == "timeout"
		if !slices.Contains(strings.Fields(allowed), f.Name) {
			wrong = f.Name
		}
	})
	if wrong != "" || *apply && *dryRun {
		return fail(cmp.Or(strings.TrimSuffix("--"+wrong+" is not for "+verb, "-- is not for "+verb), "--dry-run and --apply are mutually exclusive"))
	}
	if startedBy != "" {
		return fail(verb + " reads the whole Mac, so a script that Mini Host runs cannot call it")
	}
	if *out != "" {
		if !strings.HasSuffix(*out, ".minihost") {
			return fail("--out has to end with .minihost")
		}
		if _, err := os.Lstat(*out); err == nil && !isCopy(*out) {
			return fail(*out + " is there and is no file of `copy make`, so it stays as it is")
		}
	}
	home, _ := os.UserHomeDir()
	path, isSet, err := config.ResolvePath(*cfgPath, home)
	if err != nil {
		return fail(err.Error())
	}
	own, err := config.Load(path)
	if !isSet && errors.Is(err, fs.ErrNotExist) && config.Missing(path) {
		own, path = nil, "" // a Mac without settings can be copied too
	} else if err != nil {
		return fail(err.Error())
	}
	erBin := ""
	if own != nil {
		erBin = own.RootWall.EstateRootBin
	}
	o := copyhome.Options{Runner: asTxRunner(runner, erBin), Store: tx.NewStore(home), Own: own, ConfigPath: path, Home: home, Parts: strings.Split(*parts, ","), Now: time.Now(),
		Apply: *apply, Undo: *undo, SignedIn: *signedIn, VMTarget: *guest, ProbeTimeout: 30 * time.Second}
	if verb == "copy run" {
		if isLimited {
			o.ProbeTimeout = *limit
		}
		ctx, stop := restoreContext() // no limit for the whole run: packages can take an hour
		defer stop()
		if !*asJSON {
			o.Progress = stderr
		}
		return useCopy(ctx, verb, pos[0], o, *asJSON, stdout, fail)
	}
	ctx, cancel := context.WithTimeout(context.Background(), *limit)
	defer cancel()
	if verb != "copy make" {
		return useCopy(ctx, verb, pos[0], o, *asJSON, stdout, fail)
	}
	made, err := copyhome.Make(ctx, o)
	if err = cmp.Or(ctx.Err(), err); err != nil { // a Mac that was read by half makes no file
		return fail(err.Error())
	}
	if *out != "" {
		if err := o.Runner.WriteFileAtomic(*out, []byte(made.Text), 0o600); err != nil {
			return fail(err.Error())
		}
		made.SavedTo = *out
	}
	if *asJSON {
		writeJSON(stdout, made)
		return 0
	}
	made.Print(stdout)
	return 0
}

// useCopy is the side of the new Mac.
func useCopy(ctx context.Context, verb, file string, o copyhome.Options, asJSON bool, stdout io.Writer, fail func(string) int) int {
	src, err := readCopy(file)
	if err != nil {
		return fail(err.Error())
	}
	var answer interface{ Print(io.Writer) }
	code := 0
	switch verb {
	case "copy compare":
		answer, code, err = copyhome.Compare(ctx, src, o)
	case "copy look":
		answer, code, err = copyhome.Look(ctx, src, o)
	default:
		answer, code, err = copyhome.Run(ctx, src, o)
	}
	if err != nil {
		return fail(err.Error())
	}
	if asJSON {
		writeJSON(stdout, answer)
	} else {
		answer.Print(stdout)
	}
	return code
}

func isCopy(path string) bool {
	src, err := readCopy(path)
	if err == nil {
		_, err = copyhome.Read(src)
	}
	return err == nil
}

// readCopy opens no device, no pipe, no link and no large file.
func readCopy(path string) (string, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() || st.Size() > copyhome.MaxFile {
		return "", fmt.Errorf("%s is no plain file, or it is too large", path)
	}
	b, err := os.ReadFile(path)
	return string(b), err
}
