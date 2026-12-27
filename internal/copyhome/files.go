package copyhome

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/starter"
)

const (
	fromHomebrew = "Homebrew"
	fromBackup   = "your backup"
)

var (
	ofMacOS   = regexp.MustCompile(`^(/usr)?/s?bin/|^/usr/libexec/|^/System/`)
	runsMore  = regexp.MustCompile(`^((ba|z|da|k|fi)?sh|env|nice|caffeinate|wait4path|osascript|node|bun|deno|uv|(python|ruby|perl)[0-9.]*)$`) // it starts what stands behind it
	noProgram = regexp.MustCompile(`^($|-|[0-9]+$|[A-Za-z_][A-Za-z0-9_]*=|(exec|cd|run)$)`)                                                    // it stands in front of a program and is none
	longWord  = regexp.MustCompile(`[A-Za-z0-9]{20,}`)
	// Where apps and package managers put their programs. An own script is never in one of these.
	ofAnother  = regexp.MustCompile(`^((~|/Users/[^/]+)?/Applications/(.+/)?[^/]+\.app|/Library/[^/]+|/nix)/`)
	ofPerson   = regexp.MustCompile(`^(~|/Users/[^/]+)/`)
	inLibrary  = regexp.MustCompile(`^(~|/Users/[^/]+)/(Library|Applications)/`)
	ofHomebrew = regexp.MustCompile(`^(/opt/homebrew|/usr/local/(Cellar|Caskroom|opt))/`)
	remote     = regexp.MustCompile(`^(?:(?:https|ssh)://(?:[^@/]*@)?|[A-Za-z0-9._-]+@)((?:[A-Za-z0-9-]+\.)+[A-Za-z]{2,})(?::[0-9]+)?[:/]/?([A-Za-z0-9][A-Za-z0-9._/-]*)$`)
)

// commandOf are the words of a job without the starter of Mini Host in front. A text for a shell is cut into words.
func (o Options) commandOf(label string, plist []byte) []string {
	meta := probe.ReadPlistMeta(plist)
	args := meta.ProgramArguments
	if meta.Program != "" {
		args = append([]string{meta.Program}, args[min(1, len(args)):]...)
	}
	if len(args) > 0 && filepath.Base(args[0]) == label {
		if program, more, err := starter.ExtractRealProgram(plist, label, filepath.Dir(args[0]), o.Runner); err == nil {
			args = append([]string{program}, more...)
		} else {
			args = args[1:]
		}
	} else if len(args) > 0 && o.isStarter(args[0]) {
		args = args[1:]
	}
	words := []string{}
	for i, arg := range args {
		arg = strings.NewReplacer("$HOME/", "~/", "${HOME}/", "~/", o.Home+"/", "~/").Replace(arg)
		if i == 0 || !strings.ContainsAny(arg, " \t\n") || o.isHere(arg) {
			words = append(words, arg)
			continue
		}
		// shortcut: a path with a space inside a text for a shell is cut, so its job stays here. A parser for shells when a real job needs it.
		for _, w := range strings.Fields(arg) {
			words = append(words, strings.Trim(w, `"';()&|`))
		}
	}
	return words
}

func isPath(w string) bool { return strings.HasPrefix(w, "/") || strings.HasPrefix(w, "~/") }

func (o Options) isHere(file string) bool {
	if !isPath(file) {
		return false
	}
	st, err := o.Runner.Stat(o.place(file))
	return err == nil && st.Exists
}

func (o Options) isStarter(program string) bool {
	return o.Own != nil && o.Own.App.StarterPath != "" && strings.HasPrefix(program, filepath.Dir(o.Own.App.StarterPath)+"/")
}

// runs are the files that a job starts: its program, and the script when that program is one that runs scripts. What macOS has is left out.
// An argument can be a secret and can start with a slash, so a word counts only when that file is on this Mac. isGone: the job starts one that is not.
func (o Options) runs(label string, plist []byte) (out []string, isGone bool) {
	isNext := true // no argument of another program came yet, so a path is what the job starts
	for _, w := range o.commandOf(label, plist) {
		if !isPath(w) {
			isNext = isNext && (noProgram.MatchString(w) || runsMore.MatchString(w))
			continue
		}
		if !ofMacOS.MatchString(w) {
			if !o.isHere(w) {
				if isNext {
					return out, true
				}
				continue
			}
			if !slices.Contains(out, w) {
				out = append(out, w)
			}
		}
		if !runsMore.MatchString(filepath.Base(w)) {
			break
		}
	}
	return out, false
}

// broughtByAnother: an app or a package manager puts this job on the new Mac by itself. A job that runs a script of the person is never one.
func (o Options) broughtByAnother(label string, plist []byte, runs, tools []string) bool {
	if slices.ContainsFunc(runs, func(p string) bool { return ofPerson.MatchString(p) && !inLibrary.MatchString(p) }) {
		return false
	}
	if len(runs) == 0 { // a program of macOS that works on the disk of Nix
		return slices.ContainsFunc(o.commandOf(label, plist), func(w string) bool { return w == "/nix" || strings.HasPrefix(w, "/nix/") })
	}
	if !slices.ContainsFunc(runs, func(p string) bool { return !ofAnother.MatchString(p) }) {
		return true
	}
	name := strings.Split(strings.ToLower(label), ".")
	return len(name) > 2 && slices.ContainsFunc(tools, func(tool string) bool { // the second word of a label is the vendor, and the app is "vendor" or "vendor-app"
		tool, _, _ = strings.Cut(strings.ToLower(filepath.Base(tool)), "=")
		return tool == name[1] || strings.HasPrefix(tool, name[1]+"-") || strings.HasPrefix(tool, name[1]+" ")
	})
}

// needs are the files that must stand on the new Mac before a job can start, each with the place it comes from. isInGit: no file of it needs the backup.
func (o Options) needs(ctx context.Context, plistSource string, runs []string) (needs []any, isInGit bool) {
	isInGit = true
	for _, file := range append([]string{plistSource}, runs...) {
		from := o.origin(ctx, file)
		isInGit = isInGit && from != fromBackup
		needs = append(needs, file+" from "+from)
	}
	return needs, isInGit
}

// place is where a file of a job stands on this Mac.
func (o Options) place(file string) string {
	full := probe.ExpandPath(file, o.Home)
	if !filepath.IsAbs(full) {
		full = filepath.Join(probe.RepoRootFromConfig(o.ConfigPath, ""), full)
	}
	return full
}

// origin says Homebrew, or the address of a git repo and the path in it, or your backup. In git is only what the other side of the repo has too.
func (o Options) origin(ctx context.Context, file string) string {
	if ofHomebrew.MatchString(file) {
		return fromHomebrew
	}
	full := o.place(file)
	if links, ok := o.Runner.(probe.SymlinkReader); ok {
		if to, err := links.Readlink(full); err == nil {
			if !filepath.IsAbs(to) {
				to = filepath.Join(filepath.Dir(full), to)
			}
			full = to
		}
	}
	dir := filepath.Dir(full)
	root := dir
	for ; root != "/" && root != "."; root = filepath.Dir(root) {
		if st, err := o.Runner.Stat(filepath.Join(root, ".git")); err == nil && st.Exists {
			break
		}
	}
	if root == "/" || root == "." {
		return fromBackup
	}
	git := func(args ...string) string {
		res := o.Runner.Run(ctx, "/usr/bin/git", append([]string{"-C", dir}, args...)...)
		if res.Err != nil || res.ExitCode != 0 {
			return ""
		}
		return strings.TrimSpace(res.Stdout)
	}
	at := remote.FindStringSubmatch(git("ls-remote", "--get-url", "origin")) // no connection: it only says the address
	if at == nil || strings.HasSuffix(at[1], ".local") || strings.HasSuffix(at[1], ".ts.net") {
		return fromBackup // a repo on this Mac or in this home helps nobody else
	}
	if slices.ContainsFunc(longWord.FindAllString(at[2], -1), func(w string) bool { return strings.ContainsAny(w, "0123456789") }) {
		return fromBackup // it looks like a sign-in inside the address
	}
	for _, branch := range []string{"origin/HEAD", "@{upstream}"} {
		if in := git("ls-tree", "--name-only", "--full-name", branch, "--", filepath.Base(full)); in != "" {
			return "https://" + at[1] + "/" + at[2] + ", " + in
		}
	}
	return fromBackup
}
