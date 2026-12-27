package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// sayNames are the texts of [say] that this CLI uses, each with the words in braces that it may hold. {root} may stand in all.
var sayNames = map[string]string{
	"agent_upgrade":         "{version}",
	"connect_files":         "{credentials_ref} {token_ref}",
	"container_upgrade":     "",
	"harden_root_wall":      "",
	"install_root_helper":   "",
	"password_file":         "",
	"password_file_missing": "{user}",
	"password_file_wrong":   "{user}",
	"reclaim_disk":          "",
	"restore_root_helper":   "{home}",
	"restore_root_wall":     "",
	"revert_caddy":          "",
	"revert_caddy_reason":   "",
	"root_helper_verb":      "",
	"service_account":       "",
	"sshd_keys_only":        "{key} {user}",
	"sshd_unfinished":       "{file} {check}",
	"thunderbolt_cable":     "",
	"thunderbolt_disk":      "",
	"thunderbolt_volume":    "",
	"watchkeeper_agent":     "{home} {host}",
}

// The words of the app stand in the same table, and only the app reads them.
var appWords = regexp.MustCompile(`^(page|system|sign|word|note)\.`)

// A word in braces, also with a slip in it such as {User} or { user }. With a $ in front it belongs to the shell.
var braceRe = regexp.MustCompile(`\$?\{\s*[\pL\pN_-]+\s*\}`)

// Say is the text of this host for a person, or other when this host has none that can be shown. With holds a word in braces and
// its value, in turn. Each value is one word of a shell command, but {check}, which is a whole one.
// The text is only ever printed: no caller may run it.
func (c *Config) Say(name, other string, with ...string) string {
	if c == nil || c.HostTools == nil || c.HostTools.Say[name] == "" || badText(name, c.HostTools.Say[name]) {
		return other
	}
	text := c.HostTools.Say[name]
	with = append(slices.Clone(with), "{root}", c.HostTools.Root)
	for i := 0; i < len(with); i += 2 {
		if strings.Contains(text, with[i]) && (with[i+1] == "" || Hidden(with[i+1])) {
			return other
		}
		if with[i] != "{check}" {
			with[i+1] = ShellWord(with[i+1])
		}
	}
	return strings.NewReplacer(with...).Replace(text)
}

// badText is true for a text with a sign that could change what the terminal shows, or with a word in braces that nobody fills in
// or that stands in quote marks.
func badText(name, text string) bool {
	known := strings.Fields(sayNames[name] + " {root}")
	return Hidden(text) || inQuotes(text) || slices.ContainsFunc(braceRe.FindAllString(text, -1), func(w string) bool {
		if word, shell := strings.CutPrefix(w, "$"); shell {
			return slices.Contains(known, word)
		}
		return !slices.Contains(known, w)
	})
}

// inQuotes finds a word in braces between quote marks or behind a backslash. Its value brings its own quote marks, so the ones around it
// would open it again.
func inQuotes(text string) bool {
	var mark byte
	for i := 0; i < len(text); i++ {
		c := text[i]
		escaped := c == '\\' && mark != '\''
		if escaped {
			i++
		}
		if word := braceRe.FindStringIndex(text[min(i, len(text)):]); (escaped || mark != 0) && word != nil && word[0] == 0 {
			return true
		}
		switch {
		case escaped:
		case c == mark:
			mark = 0
		case mark == 0 && strings.IndexByte("'\"`", c) >= 0:
			mark = c
		}
	}
	return false
}

// Hidden finds control characters, and those that turn the direction of a line or take no room.
func Hidden(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) || r == unicode.ReplacementChar
	})
}

// BadSay gives the names in [say] whose text is not shown, sorted.
func (t *HostTools) BadSay() (names []string) {
	if t == nil {
		return nil
	}
	for name, text := range t.Say {
		if _, ok := sayNames[name]; ok && badText(name, text) || appWords.MatchString(name) && Hidden(text) {
			names = append(names, "say."+name)
		}
	}
	slices.Sort(names)
	return names
}

// ShellQuote makes one word of a shell command that a person copies.
func ShellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

var plainWord = regexp.MustCompile(`^[\w@%+:,./-]+$`)

// ShellWord quotes only what needs it, so a plain path stays as it is.
func ShellWord(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return ShellQuote(s)
}

// Command puts words into the %s of a command that a person pastes. With a control character in one of them it is the sentence.
func Command(sentence, format string, words ...string) string {
	args := make([]any, len(words))
	for i, w := range words {
		if Hidden(w) {
			return sentence
		}
		args[i] = ShellWord(w)
	}
	return fmt.Sprintf(format, args...)
}
