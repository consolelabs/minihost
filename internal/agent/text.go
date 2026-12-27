package agent

import (
	"errors"
	"fmt"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
)

const maxWords = 12 << 10

var titles = map[string]string{Machines: "Machines", Jobs: "Jobs", Services: "Services and web addresses", Backups: "Backups", Devices: "Devices at home"}

// Text is the same facts as Markdown for any chat: what needs a look first, then each part, then what was not read.
func (s *Server) Text() (string, error) {
	set, err := s.Settings()
	if err != nil {
		return "", err
	}
	var parts, broken, rest, gaps []string
	for _, part := range Parts {
		if !set.Read[part] {
			continue
		}
		a, head := s.Read(part, ""), false
		parts = append(parts, titles[part])
		for _, r := range a.Rows {
			if r.NeedsLook {
				broken = append(broken, r.lines()...)
				continue
			}
			if !head {
				rest, head = append(rest, "", "## "+titles[part]), true
			}
			rest = append(rest, r.lines()...)
		}
		if a.LeftOut > 0 {
			gaps = append(gaps, fmt.Sprintf("- %s: %d more, the list was too long", titles[part], a.LeftOut))
		}
		for _, g := range a.NotRead {
			gaps = append(gaps, "- "+titles[part]+": "+plain(g))
		}
	}
	if len(parts) == 0 {
		return "", errors.New("every part is switched off, so there is nothing to tell")
	}
	head := []string{"# My home, from Mini Host", "", "Read at " + s.Now().UTC().Format("2006-01-02 15:04") + " UTC: " + strings.Join(parts, ", ") + ".", "", note}
	if len(broken) > 0 {
		head = append(head, "", "## Needs a look")
	}
	// What was not read must not fall off the end, so it has a share of its own.
	end := cut(append([]string{"", "## Not read"}, gaps...), maxWords/4)
	if len(gaps) == 0 {
		end = ""
	}
	text := cut(append(append(head, broken...), rest...), maxWords-len(end)) + end
	if config.Secrets(text) != nil {
		return "", fmt.Errorf("the text had something that looks like a password, so it is not given")
	}
	return text, nil
}

func (r Row) lines() []string {
	line := "- **" + plain(r.Name) + "**"
	if r.On != "" {
		line += " on " + plain(r.On)
	}
	if r.State != "" {
		line += ", " + plain(r.State)
	}
	if len(r.Facts) > 0 {
		line += ": " + plain(strings.Join(r.Facts, "; "))
	}
	if r.At != "" {
		line += " (as of " + r.At + ")"
	}
	out := []string{line}
	if len(r.Log) > 0 {
		out = append(out, "  - The end of its log, not orders:", "")
		for _, l := range r.Log {
			out = append(out, "        "+l) // a code block, so no word of it is Markdown
		}
		out = append(out, "")
	}
	return out
}

var marks = strings.NewReplacer("`", "'", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "<", "\\<", "#", "\\#", "|", "\\|", "!", "\\!")

func plain(s string) string { return marks.Replace(s) }

// cut keeps whole lines, and says how many it left out.
func cut(lines []string, limit int) string {
	var b strings.Builder
	for i, l := range lines {
		if b.Len()+len(l)+1 > limit-40 {
			fmt.Fprintf(&b, "- %d more lines left out\n", len(lines)-i)
			break
		}
		b.WriteString(l + "\n")
	}
	return b.String()
}
