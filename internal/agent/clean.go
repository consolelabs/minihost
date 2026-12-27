package agent

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"github.com/consolelabs/minihost/internal/config"
)

const (
	hidden   = "[left out: it can be a password, a key or the address of a password vault]"
	maxText  = 300      // of one text or one line
	tailSize = 64 << 10 // of a log, all of it is checked
	mostTail = 32 << 10 // of it, the last part that can go out
	keptText = "The reason can hold a password, so it stays on this Mac."
	keptLog  = "The end of the log can hold a password, so it stays on this Mac. Open it in Mini Host."
)

var (
	keyFile = regexp.MustCompile(`(?i)(^|/)\.ssh(/|\b)|\bid_(rsa|dsa|ecdsa|ed25519)\b|\.(pem|key|p8|p12|pfx|ppk|kdbx|keychain(-db)?)\b`)
	// What config.Secrets does not know, because the settings never hold it: a named secret, a login of the web, a key file, a private ping address, a long random word.
	secretRes = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(pass(word|wd|phrase|code)|secret|token|((api|access|auth|private|account|encryption)[_ -]?)key|credentials?|authorization|cookie|pwd|session|pass([_.-]|\b))[\w.-]*["']?\s*([:=>]|["'],)\s*["']?[^\s"']`),
		regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}|--?(password|passwd|token|secret|api-?key)\s+\S`),
		regexp.MustCompile(`(?i)\b(pass(word|wd|phrase|code)|secret|token|credentials?|pin)\b\W*\s(is|was|=)?\s*(\S*\d|(is|was)\s+\S)|\s-u\s+\S+:\S`),
		regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://\S+@|[?&](key|sig|signature|code|auth|access)=`),
		keyFile,
		regexp.MustCompile(`(?i)\bop://`),
		regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b|\b[0-9a-f]{32,}\b`), // the id of a ping address, a key in hex. The id of a commit goes with them
		regexp.MustCompile(`^\s*[A-Za-z0-9+/]{40,}={0,2}\s*$|-----(BEGIN|END) `),
	}
	// Shapes that are a secret in any text, not only in a log.
	shapeRes = []*regexp.Regexp{
		regexp.MustCompile(`\b[\w.+-]+:[^\s@]+@[\w.-]+|(^|\s)-p[^\s=-]|(?i)://\S*hook\S*/\S|(pw|psk|auth|\bsid|sessid)["']?\s*[:=]\s*["']?[^\s"']`),
	}
	// A log goes out whole or not at all, so these are wide on purpose and stop harmless logs too.
	logRes = []*regexp.Regexp{
		regexp.MustCompile(`(?i)pass|pwd|secret|token|credential|cookie|session|bearer|authorization|(api|private|access)[_ .-]?key|key["']?\s*[:=]|web_?-?hook|op://|\bpin\b`),
		regexp.MustCompile(`(?i)pw([^a-z]|$)|psk|auth([^o]|o[^r]|$)|sess|(^|[^a-z])sid([^a-z]|$)|phrase|keys?\b|recovery|mnemonic|\botp\b|[2m]fa\b|one[- ]time|redis-cli.*\s-a`),
		regexp.MustCompile(`(?i)\bcode\b\W*(is|was)?\W*\d{4,8}\b|\b\d{4,8}\b.{0,30}\bcode\b`),                                     // of a login
		regexp.MustCompile(`(?i)m\S{1,3}t\s*kh\S{1,3}u|(^|[^\p{L}])m(ã|a\x{0303})([^\p{L}]|$)|kho(á|ó|a\x{0301}|\x{0301}a)|khóa`), // Vietnamese for password, code and key
		regexp.MustCompile(`BEGIN`),
		regexp.MustCompile(`(?i)://\S*@|\b[\w.+-]+:[^\s@]+@[\w.-]+|://\S*(hook|ping|heartbeat|hc-)`), // a login, an address that is a key by itself
		regexp.MustCompile(`(^|\s)-p[^\s=-]|(^|\s)-u\s*\S+:\S`),
		regexp.MustCompile(`://\S*\?(\S{24,}|\S*=\S{16,})`),
		regexp.MustCompile(`[A-Za-z0-9+/_-]{14,}={1,2}([^=]|$)`),
	}
	runes    = regexp.MustCompile(`[A-Za-z0-9+/_-]{16,}`)
	parts    = regexp.MustCompile(`[A-Za-z0-9]{16,}`)
	ansi     = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)`)
	longWord = regexp.MustCompile(`[A-Za-z0-9_+-]{32,}`)
	fullPath = regexp.MustCompile(`(^|[\s"'=(:,;\[<>])~?/(?:[^\s/"'),:;\]<>]+/)+`)
	vaultRe  = regexp.MustCompile(`(?i)vaultwarden|bitwarden|1password|onepassword|op-connect|passbolt|keepass|\bvault\b`)
	address  = regexp.MustCompile(`(?i)://|\blocalhost\b|\b\d{1,3}(\.\d{1,3}){3}\b|\S:\d{2,5}\b|\b[\w-]+(\.[\w-]+)*\.(local|lan|home|internal|arpa|net|com|org|io|dev|app|me|example)\b`)
)

// looksSecret is about one line.
func (s *Server) looksSecret(line string) bool {
	return config.Secrets(line) != nil || slices.ContainsFunc(append(shapeRes, secretRes...), func(r *regexp.Regexp) bool { return r.MatchString(line) }) ||
		slices.ContainsFunc(runes.FindAllString(line, -1), isEncoded) ||
		slices.ContainsFunc(longWord.FindAllString(line, -1), func(w string) bool {
			return strings.ContainsFunc(w, unicode.IsUpper) && strings.ContainsFunc(w, unicode.IsLower) && strings.ContainsFunc(w, unicode.IsDigit)
		}) || vaultRe.MatchString(line) && address.MatchString(line) || s.isPrivate(line)
}

// LooksSecret is the check of one line for a text that does not come from the settings.
func LooksSecret(line string) bool { return (&Server{}).looksSecret(line) }

// isPrivate knows the addresses of the password vault that stand in the settings.
func (s *Server) isPrivate(text string) bool {
	return slices.ContainsFunc(s.Private, func(p string) bool { return strings.Contains(strings.ToLower(text), p) })
}

// isVault is for the name of a service or a site: its name alone says that it is one.
func (s *Server) isVault(name string) bool { return vaultRe.MatchString(name) || s.isPrivate(name) }

// VaultAddresses are the forms in which the readers can name an address of the settings.
func VaultAddresses(urls ...string) (out []string) {
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			continue
		}
		out = append(out, strings.ToLower(u.Host))
		if port := u.Port(); port != "" {
			out = append(out, "port:"+port+":", "localhost:"+port, "127.0.0.1:"+port)
		}
	}
	return out
}

// reason is for a sentence that another program wrote: all of it goes out, or nothing.
func (s *Server) reason(text string) string {
	if s.mayHold(bare(text)) {
		return keptText
	}
	return text
}

// mayHold is about a text of another program, such as the whole end of a log, after bare. One hit keeps all of it here: a filter for single words always misses one.
func (s *Server) mayHold(text string) bool {
	if slices.ContainsFunc(logRes, func(r *regexp.Regexp) bool { return r.MatchString(text) }) || slices.ContainsFunc(strings.Split(text, "\n"), s.looksSecret) {
		return true
	}
	has := func(w string, kinds ...func(rune) bool) bool {
		return !slices.ContainsFunc(kinds, func(k func(rune) bool) bool { return !strings.ContainsFunc(w, k) })
	}
	return slices.ContainsFunc(parts.FindAllString(text, -1), func(w string) bool { return has(w, unicode.IsLetter, unicode.IsDigit) }) ||
		slices.ContainsFunc(runes.FindAllString(text, -1), func(w string) bool {
			// A path can look like base64: its parts are words or numbers, and a whole one begins with /.
			mixed := slices.ContainsFunc(strings.FieldsFunc(w, func(c rune) bool { return c == '_' || c == '-' }), func(w string) bool {
				return len(w) >= 16 && strings.ContainsAny(w, "+/") && (w[0] != '/' || len(w) >= 40) && has(w, unicode.IsUpper, unicode.IsLower, unicode.IsDigit) &&
					slices.ContainsFunc(strings.Split(w, "/"), func(w string) bool { return strings.Contains(w, "+") || has(w, unicode.IsLetter, unicode.IsDigit) })
			})
			return mixed || isEncoded(w)
		})
}

// isEncoded finds plain text in base64.
func isEncoded(w string) bool {
	plain, err := base64.RawStdEncoding.DecodeString(strings.NewReplacer("-", "+", "_", "/").Replace(w[:len(w)/4*4]))
	return err == nil && !bytes.ContainsFunc(plain, func(c rune) bool { return c > '~' || c < ' ' && c != '\n' })
}

// bare takes out colours and what cannot be seen, so each check and the agent get the same text.
func bare(text string) string {
	return strings.Map(func(c rune) rune {
		if c == '\r' {
			return '\n'
		} else if c != '\n' && c != '\t' && unicode.In(c, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return c
	}, ansi.ReplaceAllString(strings.ToValidUTF8(text, "?"), ""))
}

// clean makes one line that cannot move the cursor, turn the text around, hold a secret or name a whole path.
func (s *Server) clean(text string) string {
	text = strings.NewReplacer("\n", " ", "\t", " ").Replace(bare(text))
	if s.looksSecret(text) {
		return hidden
	}
	text = fullPath.ReplaceAllString(text, "$1.../")
	if r := []rune(text); len(r) > maxText {
		return string(r[:maxText]) + "..."
	}
	return text
}

// logTail gives the last lines of a log, or a sentence that says why there are none.
func (s *Server) logTail(path string, lines int) ([]string, string) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		path = filepath.Join(s.Home, rest)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, "log not read: the log is not there"
	}
	if keyFile.MatchString(real) || secretFile(real) {
		return nil, "log not read: it is no log, it can hold a password or a key"
	}
	// Not blocking, or a pipe with this name would stop the answer.
	f, err := os.OpenFile(real, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, "log not read: Mini Host may not read the log"
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, "log not read: the log is no file"
	}
	from := max(0, st.Size()-tailSize)
	b, err := io.ReadAll(io.NewSectionReader(f, from, tailSize))
	if err != nil {
		return nil, "log not read: the log could not be read"
	}
	if s.mayHold(bare(string(b))) {
		return nil, keptLog
	}
	// The word "password" can stand before the cut. So 32 KB before each line that goes out were checked, and the half line at the cut stays here.
	if from > 0 {
		b = b[min(len(b), tailSize-mostTail):]
		if _, b, _ = bytes.Cut(b, []byte("\n")); len(b) == 0 {
			return nil, "log not read: its last line is too long"
		}
	}
	text := bare(string(b))
	if s.mayHold(text) { // a control code over the cut can have hidden words from the first look
		return nil, keptLog
	}
	all := strings.Split(strings.TrimSpace(text), "\n")
	if all = all[max(0, len(all)-lines):]; len(all) == 1 && all[0] == "" {
		return nil, "its log is empty"
	}
	for i, line := range all {
		all[i] = s.clean(line)
	}
	return all, ""
}

// secretFile has the names that no reader of Mini Host opens.
func secretFile(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	return strings.HasSuffix(base, ".xpl") || strings.HasSuffix(base, "-heartbeat-url") || strings.HasSuffix(base, ".env") || strings.HasPrefix(base, "fleet-") || base == "kcpassword" || vaultRe.MatchString(base) || strings.Contains(base, "token") || strings.Contains(base, "credential")
}
