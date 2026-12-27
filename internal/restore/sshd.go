package restore

// Reading sshd's config the way sshd does, far enough to say whether a password
// login is on anywhere.

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

const (
	sshdDir  = "/etc/ssh"
	sshdMain = sshdDir + "/sshd_config"
	// sshd refuses to nest Include deeper than this.
	sshdMaxDepth = 16
)

// sshdLine splits one config line. sshd takes "Key value" and "Key=value",
// ignores case in keys, and ends the arguments at a "#".
func sshdLine(line string) (key string, args []string) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", nil
	}
	end := strings.IndexAny(line, " \t=")
	if end < 0 {
		end = len(line)
	}
	rest := strings.TrimPrefix(strings.TrimSpace(line[end:]), "=")
	for _, a := range strings.Fields(rest) {
		if strings.HasPrefix(a, "#") {
			break
		}
		args = append(args, a)
	}
	return strings.ToLower(strings.Trim(line[:end], `"`)), args
}

// passwordOption names the password login a key switches, or "".
func passwordOption(key string) string {
	switch key {
	case "passwordauthentication":
		return "PasswordAuthentication"
	case "kbdinteractiveauthentication", "challengeresponseauthentication", "skeyauthentication":
		return "KbdInteractiveAuthentication"
	}
	return ""
}

func saysNo(args []string) bool {
	return len(args) > 0 && strings.EqualFold(strings.Trim(args[0], `"`), "no")
}

// passwordLoginLeft names the first password login that the lines for every
// login (those before a Match) do not turn off, or "". sshd keeps the first
// value it reads.
func passwordLoginLeft(text string) string {
	off := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		key, args := sshdLine(line)
		if key == "match" {
			break
		}
		if o := passwordOption(key); o != "" {
			if _, seen := off[o]; !seen {
				off[o] = saysNo(args)
			}
		}
	}
	for _, o := range []string{"PasswordAuthentication", "KbdInteractiveAuthentication"} {
		if !off[o] {
			return o
		}
	}
	return ""
}

// matchPasswordLogin reads file and what it includes, in sshd's order, and
// returns the first file where a Match block leaves a password login on. sshd -G
// without a user does not show those. An error names what could not be followed.
// A Match inside an included file ends with that file; an Include inside a Match
// stays inside it.
func (x *run) matchPasswordLogin(file string, inMatch bool, depth int) (where, option string, err error) {
	if depth > sshdMaxDepth {
		return "", "", fmt.Errorf("cannot follow Include: %s is nested too deep", file)
	}
	text, err := x.r.ReadFile(file)
	if err != nil {
		return "", "", fmt.Errorf("cannot read %s: %w", file, err)
	}
	for _, line := range strings.Split(string(text), "\n") {
		key, args := sshdLine(line)
		switch o := passwordOption(key); {
		case key == "match":
			inMatch = true
		case key == "include":
			for _, pattern := range args {
				files, err := x.sshdIncluded(pattern)
				if err != nil {
					return "", "", err
				}
				for _, f := range files {
					if where, option, err = x.matchPasswordLogin(f, inMatch, depth+1); where != "" || err != nil {
						return where, option, err
					}
				}
			}
		case inMatch && o != "" && !saysNo(args):
			return file, o, nil
		}
	}
	return "", "", nil
}

// sshdIncluded lists the files one Include argument reads. It follows "*" and
// "?" in the file name; anything else it cannot be sure of is an error.
func (x *run) sshdIncluded(pattern string) ([]string, error) {
	cannot := func(why string) ([]string, error) {
		return nil, fmt.Errorf("cannot follow Include %s: %s", pattern, why)
	}
	path := pattern
	if len(path) > 1 && strings.HasPrefix(path, `"`) && strings.HasSuffix(path, `"`) {
		path = path[1 : len(path)-1]
	}
	if strings.ContainsAny(path, `"'\[`) || strings.HasPrefix(path, "~") {
		return cannot("it uses quoting, a home directory or a character class")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(sshdDir, path)
	}
	dir, name := filepath.Split(path)
	dir = filepath.Clean(dir)
	if strings.ContainsAny(dir, "*?") {
		return cannot("its folder has a wildcard")
	}
	if !strings.ContainsAny(name, "*?") {
		st, err := x.r.Stat(path)
		if err != nil {
			return cannot(err.Error())
		}
		if !st.Exists {
			return nil, nil // sshd skips an Include that matches nothing
		}
		return []string{path}, nil
	}
	entries, err := x.r.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return cannot(err.Error())
	}
	files := []string{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(name, ".") {
			continue
		}
		if ok, err := filepath.Match(name, e.Name()); err != nil {
			return cannot(err.Error())
		} else if ok {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	return files, nil
}
