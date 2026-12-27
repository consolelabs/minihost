package copies

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	brewPrefix  = "/opt/homebrew"
	maxBrewFile = 1 << 20 // today it has 27 KB
)

// brewReads is all that `brew outdated` looks at, below its own folder and below its cache: what is installed and pinned, which version of
// Homebrew and of each tap is here, and the lists that the last `brew update` brought.
var brewReads = [2][]string{
	{".git/HEAD", ".git/FETCH_HEAD", "Cellar", "Cellar/*", "Caskroom", "Caskroom/*", "var/homebrew/pinned", "var/homebrew/pinned/*",
		"Library/Taps/*/*", "Library/Taps/*/*/.git/HEAD", "Library/Taps/*/*/.git/FETCH_HEAD", "Library/Taps/*/*/.git/logs/HEAD"},
	{"api/*", "api/*/*"},
}

// brewKey changes when one of these was written. It is empty without a list of installed programs, and then nothing is kept.
func brewKey(prefix, cache string) string {
	if _, err := os.Stat(filepath.Join(prefix, "Cellar")); err != nil {
		return ""
	}
	sum := sha256.New()
	for i, root := range []string{prefix, cache} {
		for _, pattern := range brewReads[i] {
			paths, _ := filepath.Glob(filepath.Join(root, pattern))
			for _, p := range paths {
				if fi, err := os.Lstat(p); err == nil {
					fmt.Fprintf(sum, "%s %d %d\n", p, fi.ModTime().UnixNano(), fi.Size())
				}
			}
		}
	}
	return fmt.Sprintf("%x", sum.Sum(nil))
}

// keptBrew is the last good answer of `brew outdated`. That command needs 120 MB, more than all of Mini Host, and says the same until
// something of brewReads changes.
type keptBrew struct {
	Key string    `json:"key"`
	At  time.Time `json:"at"`
	Out string    `json:"out"`
}

// brewList is the answer of `brew outdated --json=v2`.
type brewList struct{ Formulae, Casks []json.RawMessage }

func parseBrew(out string) (list brewList, ok bool) {
	return list, json.Unmarshal([]byte(out), &list) == nil && (list.Formulae != nil || list.Casks != nil)
}

// loadBrew gives the kept answer and its time, or an empty one when it does not count any more.
func loadBrew(path, key string, now time.Time) (out string, at time.Time) {
	b, err := os.ReadFile(path)
	var k keptBrew
	if err != nil || json.Unmarshal(b, &k) != nil {
		return "", at
	}
	if age := now.Sub(k.At); key == "" || k.Key != key || age < 0 || age >= maxAge {
		return "", at
	}
	return k.Out, k.At
}

// saveBrew swaps the whole file. When it fails, the next read asks Homebrew again.
func saveBrew(path string, k keptBrew) {
	b, err := json.Marshal(k)
	if err != nil || k.Key == "" || len(b) > maxBrewFile {
		return
	}
	f, err := os.CreateTemp(filepath.Dir(path), "brew-*.new") // mode 0600
	if err != nil {
		return
	}
	defer os.Remove(f.Name()) // gone already when all went well
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil && cerr == nil {
		_ = os.Rename(f.Name(), path)
	}
}
