// Package storage answers what fills the inside disk of this Mac. It measures a fixed list of places once a day, one after the other,
// and keeps the sizes for 8 days. To look changes nothing. Only Clean in clean.go removes folders, and only those of a list that a person saw.
package storage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
)

// The three kinds. What nobody is sure of is the only copy.
const (
	Again  = "again"  // a program makes it again
	Costly = "costly" // it comes back, with a long download or work
	Only   = "only"   // gone is gone
)

// Place is one folder, or a few that belong together, with a plain name.
type Place struct {
	ID, Name, Kind string
	By, Maker      string // By is job, bot, app or you
	Paths          []string
	Copies         int    // so many levels down each folder is one copy, 0 when the place is one whole
	Logs           bool   // what an agent wrote down: always the only copy, whatever the settings say
	Mine           bool   // from the settings
	Next           string // what happens the next time it is needed. Without this sentence it is never offered for a clean-up
}

// isFixed says that Mini Host itself knows the place as costly or the only copy. The settings cannot call it "again", nor a folder in it.
func (p Place) isFixed() bool { return !p.Mine && p.Kind != Again && p.Paths[0] != "~/" }

func (p Place) next(sentence string) Place { p.Next = sentence; return p }

func app(kind, name, maker string, paths ...string) Place {
	return Place{Name: name, Kind: kind, By: "app", Maker: maker, Paths: paths}
}
func you(name string, paths ...string) Place {
	return Place{Name: name, Kind: Only, By: "you", Paths: paths}
}

// work is a folder where an agent works. Nobody knows what in it is saved, so it never goes, whatever the settings say.
func work(maker string, levels int, path string) Place {
	return Place{Name: "Work folders", Kind: Only, By: "app", Maker: maker, Paths: []string{path}, Copies: levels}
}
func logs(maker string, paths ...string) Place {
	return Place{Name: "Session logs", Kind: Only, By: "app", Maker: maker, Paths: paths, Logs: true}
}

// known is what programs make on any Mac. A place inside another one counts only by itself.
func known() []Place {
	builds := app(Again, "Build files", "Xcode", "~/Library/Developer/Xcode/DerivedData")
	builds.Copies, builds.Next = 1, "The next build takes longer"
	return []Place{
		builds,
		app(Again, "Phone system files", "Xcode", "~/Library/Developer/Xcode/iOS DeviceSupport", "~/Library/Developer/Xcode/watchOS DeviceSupport").next("Xcode copies them again from the phone"),
		app(Again, "Downloads of Homebrew", "Homebrew", "~/Library/Caches/Homebrew").next("It downloads again what it needs"),
		app(Again, "Swift packages", "Xcode and CocoaPods", "~/Library/Caches/org.swift.swiftpm", "~/Library/Caches/CocoaPods").next("The next build downloads them again"),
		app(Again, "JavaScript packages", "npm", "~/.npm").next("The next install downloads them again"),
		app(Again, "JavaScript packages", "pnpm", "~/Library/pnpm/store"),
		app(Again, "JavaScript packages", "Yarn and Bun", "~/Library/Caches/Yarn", "~/.bun/install/cache").next("The next install downloads them again"),
		app(Again, "Build files", "Go", "~/Library/Caches/go-build").next("The next build takes longer"),
		app(Again, "Go packages", "Go", "~/go/pkg/mod"),
		app(Again, "Rust packages", "Cargo", "~/.cargo/registry", "~/.cargo/git").next("The next build downloads them again"),
		app(Again, "Python packages", "uv and pip", "~/.cache/uv", "~/.cache/pip", "~/Library/Caches/pip"),
		app(Again, "Java packages", "Gradle and Maven", "~/.gradle/caches", "~/.m2/repository"),
		app(Again, "Browsers for tests", "Playwright", "~/Library/Caches/ms-playwright", "~/.cache/puppeteer"),
		app(Again, "Caches of programs", "", "~/Library/Caches", "~/.cache"),
		work("Codex", 1, "~/.codex/worktrees"),
		work("Cursor", 2, "~/.cursor/worktrees"),
		work("Conductor", 2, "~/conductor/workspaces"),
		work("Orca", 2, "~/orca/workspaces"),

		app(Costly, "AI models", "Ollama", "~/.ollama/models"),
		app(Costly, "AI models", "Hugging Face", "~/.cache/huggingface"),
		app(Costly, "AI models", "LM Studio", "~/.lmstudio/models", "~/.cache/lm-studio/models"),
		app(Costly, "Phone simulators", "Xcode", "~/Library/Developer/CoreSimulator", "/Library/Developer/CoreSimulator"),
		app(Costly, "Android tools and phones", "Android Studio", "~/Library/Android/sdk", "~/.android/avd"),
		app(Costly, "Programs of Homebrew", "Homebrew", "/opt/homebrew"),
		app(Costly, "Command line tools", "Apple", "/Library/Developer/CommandLineTools"),
		app(Costly, "Versions of languages", "", "~/.rustup", "~/.nvm", "~/.pyenv", "~/.rbenv", "~/.local/share/mise", "~/.local/share/uv"),
		app(Costly, "Apps", "", "/Applications", "~/Applications"),

		logs("Claude Code", "~/.claude/projects"),
		logs("Codex", "~/.codex/sessions", "~/.codex/archived_sessions"),
		logs("Gemini", "~/.gemini/tmp"),
		logs("OpenCode", "~/.local/share/opencode"),
		app(Only, "Virtual machines", "Lume", "~/.lume"),
		app(Only, "Virtual machines", "Tart", "~/.tart/vms"),
		app(Only, "Virtual machines", "Lima", "~/.lima", "~/.colima"),
		app(Only, "Virtual machines", "Parallels", "~/Parallels"),
		app(Only, "Virtual machines", "VMware", "~/Virtual Machines.localized"),
		app(Only, "Containers", "Docker", "~/Library/Containers/com.docker.docker"),
		app(Only, "Containers", "OrbStack", "~/Library/Group Containers/HUAQ24HBR6.dev.orbstack"),
		app(Only, "Finished builds", "Xcode", "~/Library/Developer/Xcode/Archives"),
		app(Only, "Data of apps", "", "~/Library/Application Support"),
		app(Only, "Data of App Store apps", "", "~/Library/Containers", "~/Library/Group Containers"),
		app(Only, "Mail", "Mail", "~/Library/Mail"),
		app(Only, "Messages", "Messages", "~/Library/Messages"),
		you("Phone backups", "~/Library/Application Support/MobileSync/Backup"),
		you("Photo library", "~/Pictures/Photos Library.photoslibrary"),
		you("Pictures", "~/Pictures"),
		you("Movies", "~/Movies"),
		you("Music", "~/Music"),
		you("Documents", "~/Documents"),
		you("Desktop", "~/Desktop"),
		you("Downloads", "~/Downloads"),
		you("iCloud Drive", "~/Library/Mobile Documents"),
		you("Trash", "~/.Trash"),
		you("Other files in the home folder", "~/"),
	}
}

// Places is what the settings add, and then the fixed list. Of two with the same folder the first one gives the name.
func Places(cfg *config.Config) (all []Place) {
	for _, s := range cfg.Storage.Places {
		p := Place{Name: s.Name, Kind: s.Kind, By: "you", Paths: []string{s.Path}, Mine: true}
		if by, maker, ok := strings.Cut(s.Maker, ": "); ok {
			p.By, p.Maker = by, maker
		}
		if p.Kind == "" {
			p.Kind = Only
		}
		if s.Copies {
			p.Copies = 1
		}
		if p.Kind == Again {
			switch {
			case p.Maker == "":
				p.Next = "A program makes it again when it needs it"
			case p.By == "job":
				p.Next = "The next run of " + p.Maker + " takes longer"
			default:
				p.Next = p.Maker + " makes it again when it needs it"
			}
		}
		all = append(all, p)
	}
	all = append(all, known()...)
	for i := range all {
		all[i].ID = all[i].Name + "@" + all[i].Maker
		if all[i].Mine {
			all[i].ID = "mine:" + all[i].Paths[0]
		}
	}
	return all
}

// guarded are the folders for which macOS asks the person, or that it closes to a program without Full Disk Access.
var guarded = []string{
	"Desktop", "Documents", "Downloads", "Pictures", "Movies", "Music", ".Trash",
	"Library/Accounts", "Library/Application Support/AddressBook", "Library/Application Support/CallHistoryDB",
	"Library/Application Support/CallHistoryTransactions", "Library/Application Support/CloudDocs", "Library/Application Support/FileProvider",
	"Library/Application Support/Knowledge", "Library/Application Support/MobileSync", "Library/Assistant", "Library/Autosave Information",
	"Library/Biome", "Library/Calendars", "Library/CloudStorage", "Library/ContainerManager", "Library/Containers", "Library/Cookies",
	"Library/Daemon Containers", "Library/DuetExpertCenter", "Library/Group Containers", "Library/HomeKit", "Library/IdentityServices",
	"Library/IntelligencePlatform", "Library/Mail", "Library/Messages", "Library/Metadata", "Library/Mobile Documents",
	"Library/PersonalizationPortrait", "Library/Photos", "Library/Reminders", "Library/Safari", "Library/Sharing", "Library/StatusKit",
	"Library/Suggestions", "Library/Trial", "Library/Weather",
}

// know takes what the home folder and each guarded folder are, so no way to write a path gets around the guard.
func (e *Env) know() error {
	fi, err := os.Stat(e.Home)
	if err != nil {
		return errors.New("the home folder cannot be read")
	}
	s, _ := statOf(fi)
	e.self, e.closed = s.id, map[id]bool{}
	for _, name := range guarded {
		if fi, err := os.Stat(filepath.Join(e.Home, name)); err == nil {
			s, _ := statOf(fi)
			e.closed[s.id] = true
		}
	}
	return nil
}

// sameName gives one name to what is one folder on the disk of a Mac: large and small letters are the same there, and each home folder has
// a second name where macOS keeps all that is not macOS.
func sameName(path string) string {
	path = strings.ToLower(path)
	for strings.HasPrefix(path+"/", "/system/volumes/data/users/") {
		path = strings.TrimPrefix(path, "/system/volumes/data")
	}
	return path
}

func isIn(path, folder string) bool {
	return strings.HasPrefix(sameName(path)+"/", sameName(folder)+"/")
}

func isLibrary(path string) bool {
	return strings.Contains(strings.ToLower(path)+"/", ".photoslibrary/")
}

// isGuarded has what only a name can tell: photo libraries, what Apple's own programs keep, and a guarded folder that was made since know.
func isGuarded(path, home string) bool {
	rest, isHome := strings.CutPrefix(path, home+"/")
	rest = strings.ToLower(rest) + "/"
	return isLibrary(path) || isHome && (strings.HasPrefix(rest, "library/") && strings.Contains(rest, "/com.apple.") ||
		slices.ContainsFunc(guarded, func(g string) bool {
			return len(rest) > len(g) && rest[len(g)] == '/' && strings.EqualFold(rest[:len(g)], g)
		}))
}

// HasFullAccess says that this program may already look everywhere. macOS never asks about its own lists of permissions, it only says no.
// The list of the person is gone since macOS 27. Where it is there, it must open too.
func HasFullAccess(home string) bool {
	const list = "Library/Application Support/com.apple.TCC/TCC.db"
	return opens("/"+list) && (opens(filepath.Join(home, list)) || !isThere(filepath.Join(home, list)))
}

func opens(path string) bool {
	f, err := os.Open(path)
	if err == nil {
		f.Close()
	}
	return err == nil
}

// isThere is true too when nobody can say it.
func isThere(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}
