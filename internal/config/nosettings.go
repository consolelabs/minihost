package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// OnlyLooks is the answer of each command that changes something, on a Mac without settings.
const OnlyLooks = "this Mac has no settings, so Mini Host only looks at it and changes nothing"

// WithoutSettings says that no settings are set and none are at the last place of ResolvePath. That is a normal state and no error.
// A host-tools.toml that lies alone there is half of the settings, so it is not that state.
func WithoutSettings(path string, isSet bool) bool {
	return path != "" && !isSet && builtInPath == "" && Missing(path) && Missing(filepath.Join(filepath.Dir(path), HostToolsFile))
}

// Missing says that nothing was ever put at a path. A link that leads nowhere is no such place, also when it is a folder higher up: its disk can be away.
func Missing(path string) bool {
	_, err := os.Lstat(path)
	for up := path; errors.Is(err, fs.ErrNotExist); {
		up = filepath.Dir(up)
		if _, e := os.Lstat(up); e == nil || up == filepath.Dir(up) {
			_, e = os.Stat(up)
			return e == nil
		}
	}
	return false
}

// BuiltIn is the settings of a Mac that has none: its name and its inside disk. They stay in memory, no file is written.
func BuiltIn(name string) *Config {
	c := &Config{NoSettings: true, SchemaVersion: int(Reads.SchemaVersion[1])}
	c.Host.Name, c.Things.NoSettings = name, true
	c.Storage.Internal.Mount, c.Storage.Internal.MaxUsedPct = "/", 80
	return c
}

// LoadOrBuiltIn is Load, and BuiltIn for a Mac without settings. name is asked only then.
func LoadOrBuiltIn(path string, isSet bool, name func() string) (*Config, error) {
	cfg, err := Load(path)
	if err != nil && WithoutSettings(path, isSet) {
		return BuiltIn(name()), nil
	}
	return cfg, err
}
