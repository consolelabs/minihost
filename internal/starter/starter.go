// Package starter implements app-starter packaging, replacing the untracked
// app-start.sh and wrapper-to-app.sh helpers. It strictly verifies Developer ID
// codesign signatures and copies starter bytes verbatim without modification.
package starter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/consolelabs/minihost/internal/probe"
	"github.com/consolelabs/minihost/internal/tx"
)

const (
	DefaultBundleID    = "so.console.minihost"
	DefaultStarterPath = "/Applications/Mini Host.app/Contents/MacOS/minihost"
)

// ErrBadCodesign is returned when a starter binary fails strict Developer ID verification.
var ErrBadCodesign = errors.New("starter failed codesign check")

// StageOptions configures staging a signed starter for one user LaunchAgent.
type StageOptions struct {
	Label        string
	StarterSrc   string
	RequiredTeam string
	BundleID     string
	JobsDir      string
	PlistPath    string

	ExpectedStarterSHA256 string
	SkipPlistBackup       bool
}

// StageResult describes the files written and backups recorded by StageUserStarter.
type StageResult struct {
	Backups       []tx.BackupEntry
	StarterSHA256 string
	StarterDest   string
	PlistPath     string
	RealProgram   string
}

var execWrapperRe = regexp.MustCompile(`^exec\s+"([^"]+)"\s+"\$@"\s*$`)

// DeveloperIDRequirement returns the codesign requirement enforcing Apple Developer ID teamID.
func DeveloperIDRequirement(teamID string) string {
	return fmt.Sprintf(`=anchor apple generic and certificate leaf[subject.OU] = "%s" and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[field.1.2.840.113635.100.6.1.13] exists`, teamID)
}

// VerifyStarter enforces strict Developer ID Mach-O signature checks and rejects
// symlinks, ad-hoc signatures, wrong teams, and non-Mach-O files.
func VerifyStarter(ctx context.Context, r probe.CmdRunner, starterPath, requiredTeam string) error {
	if requiredTeam == "" {
		return fmt.Errorf("%w: no required_team in [root_wall] says who has to sign it", ErrBadCodesign)
	}
	st, err := r.Stat(starterPath)
	if err != nil {
		return fmt.Errorf("%w: stat %s: %v", ErrBadCodesign, starterPath, err)
	}
	if !st.Exists || st.IsDir || st.IsSymlink {
		return fmt.Errorf("%w: %s must be an existing regular file", ErrBadCodesign, starterPath)
	}
	strict := r.Run(ctx, "/usr/bin/codesign", "--verify", "--strict", starterPath)
	if strict.Err != nil || strict.ExitCode != 0 {
		return fmt.Errorf("%w: strict verify failed for %s", ErrBadCodesign, starterPath)
	}
	dv := r.Run(ctx, "/usr/bin/codesign", "-dvv", starterPath)
	if dv.Err != nil || dv.ExitCode != 0 {
		return fmt.Errorf("%w: codesign -dvv failed for %s", ErrBadCodesign, starterPath)
	}
	out := dv.Stdout + "\n" + dv.Stderr
	var hasMachO, hasTeam, hasDevID, isAdhoc bool
	wantTeam := "TeamIdentifier=" + requiredTeam
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Format=Mach-O "):
			hasMachO = true
		case line == wantTeam:
			hasTeam = true
		case strings.HasPrefix(line, "Authority=Developer ID Application:"):
			hasDevID = true
		case line == "Signature=adhoc":
			isAdhoc = true
		}
	}
	if isAdhoc {
		return fmt.Errorf("%w: %s is ad-hoc signed", ErrBadCodesign, starterPath)
	}
	if !hasMachO {
		return fmt.Errorf("%w: %s is not a Mach-O binary", ErrBadCodesign, starterPath)
	}
	if !hasTeam {
		return fmt.Errorf("%w: %s missing exact %s", ErrBadCodesign, starterPath, wantTeam)
	}
	if !hasDevID {
		return fmt.Errorf("%w: %s missing Developer ID Application authority", ErrBadCodesign, starterPath)
	}
	req := r.Run(ctx, "/usr/bin/codesign", "--verify", "--strict", "--test-requirement", DeveloperIDRequirement(requiredTeam), starterPath)
	if req.Err != nil || req.ExitCode != 0 {
		return fmt.Errorf("%w: %s failed Developer ID requirement check for team %s", ErrBadCodesign, starterPath, requiredTeam)
	}
	return nil
}

// ExtractRealProgram resolves the target executable and extra arguments from a
// direct plist, a symlink wrapper, a two-line shell wrapper, or an existing starter.
func ExtractRealProgram(plistBytes []byte, label, jobsDir string, r probe.CmdRunner) (string, []string, error) {
	meta := probe.ReadPlistMeta(plistBytes)
	args := meta.ProgramArguments
	if len(args) == 0 {
		return "", nil, fmt.Errorf("plist %s has empty ProgramArguments", label)
	}
	expectedSlot := filepath.Join(jobsDir, label)
	if args[0] != expectedSlot {
		return args[0], append([]string(nil), args[1:]...), nil
	}
	st, err := r.Stat(args[0])
	if err != nil {
		return "", nil, err
	}
	if st.IsSymlink {
		sr, ok := r.(probe.SymlinkReader)
		if !ok {
			return "", nil, fmt.Errorf("cannot read symlink %s", args[0])
		}
		target, err := sr.Readlink(args[0])
		if err != nil {
			return "", nil, err
		}
		return target, append([]string(nil), args[1:]...), nil
	}
	data, err := r.ReadFile(args[0])
	if err == nil && bytes.HasPrefix(data, []byte("#!")) {
		for _, line := range strings.Split(string(data), "\n") {
			if m := execWrapperRe.FindStringSubmatch(strings.TrimSpace(line)); len(m) == 2 {
				return m[1], append([]string(nil), args[1:]...), nil
			}
		}
		return "", nil, fmt.Errorf("wrapper %s does not match exec \"<path>\" \"$@\"", args[0])
	}
	if len(args) < 2 {
		return "", nil, fmt.Errorf("starter plist %s missing ProgramArguments[1]", label)
	}
	return args[1], append([]string(nil), args[2:]...), nil
}

type xmlSpan struct{ start, end int }

type plistEdit struct {
	start, end int
	text       string
}

// RewritePlistForStarter updates ProgramArguments and AssociatedBundleIdentifiers
// in an XML1 plist while leaving nested dictionaries and unrelated keys untouched.
func RewritePlistForStarter(xmlBytes []byte, starterDest, realProg string, extraArgs []string, bundleID string) ([]byte, error) {
	src := string(xmlBytes)
	spans, dictClose, err := findTopLevelPlistKeys(src)
	if err != nil {
		return nil, err
	}
	var progBuf strings.Builder
	progBuf.WriteString("<array>\n    <string>")
	xmlEscapeInto(&progBuf, starterDest)
	progBuf.WriteString("</string>\n    <string>")
	xmlEscapeInto(&progBuf, realProg)
	progBuf.WriteString("</string>\n")
	for _, a := range extraArgs {
		progBuf.WriteString("    <string>")
		xmlEscapeInto(&progBuf, a)
		progBuf.WriteString("</string>\n")
	}
	progBuf.WriteString("  </array>")

	var abiBuf strings.Builder
	abiBuf.WriteString("<array>\n    <string>")
	xmlEscapeInto(&abiBuf, bundleID)
	abiBuf.WriteString("</string>\n  </array>")

	var edits []plistEdit
	if sp, ok := spans["ProgramArguments"]; ok {
		edits = append(edits, plistEdit{sp.start, sp.end, progBuf.String()})
	} else {
		edits = append(edits, plistEdit{dictClose, dictClose, "  <key>ProgramArguments</key>\n  " + progBuf.String() + "\n"})
	}
	if sp, ok := spans["AssociatedBundleIdentifiers"]; ok {
		edits = append(edits, plistEdit{sp.start, sp.end, abiBuf.String()})
	} else {
		edits = append(edits, plistEdit{dictClose, dictClose, "  <key>AssociatedBundleIdentifiers</key>\n  " + abiBuf.String() + "\n"})
	}
	sort.Slice(edits, func(i, j int) bool {
		if edits[i].start != edits[j].start {
			return edits[i].start > edits[j].start
		}
		return edits[i].end > edits[j].end
	})
	out := src
	for _, e := range edits {
		out = out[:e.start] + e.text + out[e.end:]
	}
	res := []byte(out)
	meta := probe.ReadPlistMeta(res)
	wantArgs := append([]string{starterDest, realProg}, extraArgs...)
	if len(meta.ProgramArguments) != len(wantArgs) {
		return nil, fmt.Errorf("rewritten plist ProgramArguments count mismatch")
	}
	for i := range wantArgs {
		if meta.ProgramArguments[i] != wantArgs[i] {
			return nil, fmt.Errorf("rewritten plist ProgramArguments[%d] mismatch", i)
		}
	}
	if len(meta.AssociatedBundleIdentifiers) != 1 || meta.AssociatedBundleIdentifiers[0] != bundleID {
		return nil, fmt.Errorf("rewritten plist AssociatedBundleIdentifiers mismatch")
	}
	return res, nil
}

func xmlEscapeInto(b *strings.Builder, s string) {
	_ = xml.EscapeText(b, []byte(s))
}

func findTopLevelPlistKeys(src string) (map[string]xmlSpan, int, error) {
	spans := map[string]xmlSpan{}
	i, n := 0, len(src)
	dictDepth := 0
	inRootDict := false
	waitingValKey := ""
	dictClose := -1
	for i < n {
		lt := strings.IndexByte(src[i:], '<')
		if lt < 0 {
			break
		}
		pos := i + lt
		if strings.HasPrefix(src[pos:], "<!--") {
			end := strings.Index(src[pos+4:], "-->")
			if end < 0 {
				return nil, -1, fmt.Errorf("unterminated xml comment")
			}
			i = pos + 4 + end + 3
			continue
		}
		if strings.HasPrefix(src[pos:], "<?") {
			end := strings.Index(src[pos+2:], "?>")
			if end < 0 {
				return nil, -1, fmt.Errorf("unterminated xml processing instruction")
			}
			i = pos + 2 + end + 2
			continue
		}
		if strings.HasPrefix(src[pos:], "<!") {
			end := strings.IndexByte(src[pos+2:], '>')
			if end < 0 {
				return nil, -1, fmt.Errorf("unterminated xml declaration")
			}
			i = pos + 2 + end + 1
			continue
		}
		gt := strings.IndexByte(src[pos:], '>')
		if gt < 0 {
			return nil, -1, fmt.Errorf("unterminated xml tag")
		}
		tag := strings.TrimSpace(src[pos+1 : pos+gt])
		tagEnd := pos + gt + 1
		if strings.HasPrefix(tag, "/") {
			name := strings.TrimSpace(tag[1:])
			if name == "dict" {
				dictDepth--
				if inRootDict && dictDepth == 0 {
					dictClose = pos
					break
				}
			}
			i = tagEnd
			continue
		}
		selfClose := strings.HasSuffix(tag, "/")
		if selfClose {
			tag = strings.TrimSpace(tag[:len(tag)-1])
		}
		name := strings.Fields(tag)[0]
		if !inRootDict {
			if name == "dict" && !selfClose {
				inRootDict = true
				dictDepth = 1
			}
			i = tagEnd
			continue
		}
		if dictDepth == 1 && waitingValKey != "" {
			valEnd, err := skipElement(src, pos, name, tagEnd, selfClose)
			if err != nil {
				return nil, -1, err
			}
			spans[waitingValKey] = xmlSpan{start: pos, end: valEnd}
			waitingValKey = ""
			i = valEnd
			continue
		}
		if dictDepth == 1 && name == "key" && !selfClose {
			closeIdx := strings.Index(src[tagEnd:], "</key>")
			if closeIdx < 0 {
				return nil, -1, fmt.Errorf("unterminated <key>")
			}
			waitingValKey = strings.TrimSpace(src[tagEnd : tagEnd+closeIdx])
			i = tagEnd + closeIdx + len("</key>")
			continue
		}
		if name == "dict" && !selfClose {
			dictDepth++
		}
		i = tagEnd
	}
	if dictClose < 0 {
		return nil, -1, fmt.Errorf("plist missing top-level <dict>")
	}
	return spans, dictClose, nil
}

func skipElement(src string, start int, name string, afterOpen int, selfClose bool) (int, error) {
	if selfClose {
		return afterOpen, nil
	}
	depth := 1
	i := afterOpen
	openTok := "<" + name
	closeTok := "</" + name + ">"
	for i < len(src) && depth > 0 {
		lt := strings.IndexByte(src[i:], '<')
		if lt < 0 {
			return -1, fmt.Errorf("unterminated <%s> at offset %d", name, start)
		}
		pos := i + lt
		if strings.HasPrefix(src[pos:], "<!--") {
			end := strings.Index(src[pos+4:], "-->")
			if end < 0 {
				return -1, fmt.Errorf("unterminated xml comment")
			}
			i = pos + 4 + end + 3
			continue
		}
		if strings.HasPrefix(src[pos:], closeTok) {
			depth--
			i = pos + len(closeTok)
			continue
		}
		if strings.HasPrefix(src[pos:], openTok) {
			gt := strings.IndexByte(src[pos:], '>')
			if gt < 0 {
				return -1, fmt.Errorf("unterminated tag <%s>", name)
			}
			ch := src[pos+len(openTok)]
			if ch == '>' || ch == ' ' || ch == '\t' || ch == '\n' || ch == '/' {
				if !strings.HasSuffix(strings.TrimSpace(src[pos+1:pos+gt]), "/") {
					depth++
				}
			}
			i = pos + gt + 1
			continue
		}
		i = pos + 1
	}
	if depth != 0 {
		return -1, fmt.Errorf("unterminated <%s>", name)
	}
	return i, nil
}

// StageUserStarter verifies a signed starter binary, backs up existing user
// files, copies the starter verbatim (checking SHA-256), and rewrites the plist.
func StageUserStarter(ctx context.Context, r tx.Runner, store *tx.Store, planID string, opts StageOptions) (StageResult, error) {
	if opts.StarterSrc == "" {
		opts.StarterSrc = DefaultStarterPath
	}
	if opts.BundleID == "" {
		opts.BundleID = DefaultBundleID
	}
	if err := VerifyStarter(ctx, r, opts.StarterSrc, opts.RequiredTeam); err != nil {
		return StageResult{}, err
	}
	starterBytes, err := r.ReadFile(opts.StarterSrc)
	if err != nil {
		return StageResult{}, err
	}
	wantSum := sha256.Sum256(starterBytes)
	wantHex := hex.EncodeToString(wantSum[:])
	if opts.ExpectedStarterSHA256 != "" && wantHex != strings.TrimPrefix(opts.ExpectedStarterSHA256, "sha256:") {
		return StageResult{}, fmt.Errorf("starter bytes changed after plan confirmation")
	}

	plistBytes, err := r.ReadFile(opts.PlistPath)
	if err != nil {
		return StageResult{}, err
	}
	trimmed := bytes.TrimSpace(plistBytes)
	if !bytes.HasPrefix(trimmed, []byte("<?xml")) && !bytes.HasPrefix(trimmed, []byte("<plist")) {
		conv := r.Run(ctx, "/usr/bin/plutil", "-convert", "xml1", "-o", "-", opts.PlistPath)
		if conv.Err != nil || conv.ExitCode != 0 {
			return StageResult{}, fmt.Errorf("failed to convert %s to xml1", opts.PlistPath)
		}
		plistBytes = []byte(conv.Stdout)
	}
	realProg, extraArgs, err := ExtractRealProgram(plistBytes, opts.Label, opts.JobsDir, r)
	if err != nil {
		return StageResult{}, err
	}
	starterDest := filepath.Join(opts.JobsDir, opts.Label)
	newPlist, err := RewritePlistForStarter(plistBytes, starterDest, realProg, extraArgs, opts.BundleID)
	if err != nil {
		return StageResult{}, err
	}

	var backups []tx.BackupEntry
	if !opts.SkipPlistBackup {
		bkPlist, err := store.BackupUserFile(planID, opts.PlistPath, r)
		if err != nil {
			return StageResult{}, err
		}
		backups = append(backups, bkPlist)
	}
	bkDest, err := store.BackupUserFile(planID, starterDest, r)
	if err != nil {
		return StageResult{Backups: backups}, err
	}
	backups = append(backups, bkDest)

	if err := r.MkdirAll(opts.JobsDir, 0o755); err != nil {
		return StageResult{Backups: backups}, err
	}
	if err := r.WriteFileAtomic(starterDest, starterBytes, 0o755); err != nil {
		return StageResult{Backups: backups}, err
	}
	writtenBytes, err := r.ReadFile(starterDest)
	if err != nil {
		return StageResult{Backups: backups}, err
	}
	gotSum := sha256.Sum256(writtenBytes)
	if hex.EncodeToString(gotSum[:]) != wantHex {
		return StageResult{Backups: backups}, fmt.Errorf("starter bytes modified during copy to %s", starterDest)
	}
	if err := r.WriteFileAtomic(opts.PlistPath, newPlist, 0o644); err != nil {
		return StageResult{Backups: backups}, err
	}
	return StageResult{
		Backups:       backups,
		StarterSHA256: wantHex,
		StarterDest:   starterDest,
		PlistPath:     opts.PlistPath,
		RealProgram:   realProg,
	}, nil
}
