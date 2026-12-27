package device

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/consolelabs/minihost/internal/config"
)

func quoteSlice(items []string) string {
	ps := make([]string, len(items))
	for i, s := range items {
		ps[i] = strconv.Quote(s)
	}
	return "[" + strings.Join(ps, ", ") + "]"
}

func RenderDeviceBlock(d config.DeviceSpec) string {
	var b strings.Builder
	b.WriteString("[[devices]]\n")
	fmt.Fprintf(&b, "id = %s\n", strconv.Quote(d.ID))
	fmt.Fprintf(&b, "role = %s\n", strconv.Quote(d.Role))
	if len(d.Roles) > 0 {
		fmt.Fprintf(&b, "roles = %s\n", quoteSlice(d.Roles))
	}
	fmt.Fprintf(&b, "state = %s\n", strconv.Quote(d.State))
	for _, kv := range [][2]string{
		{"tailnet", d.Tailnet},
		{"tailscale_name", d.TailscaleName},
		{"tailscale_ip", d.TailscaleIP},
		{"secondary_ts", d.SecondaryTS},
		{"share_mode", d.ShareMode},
		{"ssh_alias", d.SSHAlias},
		{"ssh_user", d.SSHUser},
		{"ssh_key_ref", d.SSHKeyRef},
		{"runnerpool_hub", d.RunnerpoolHub},
		{"archived_at", d.ArchivedAt},
		{"fleet_access", d.FleetAccess},
	} {
		if kv[1] != "" {
			fmt.Fprintf(&b, "%s = %s\n", kv[0], strconv.Quote(kv[1]))
		}
	}
	if len(d.Tags) > 0 {
		fmt.Fprintf(&b, "tags = %s\n", quoteSlice(d.Tags))
	}
	if len(d.ExpectedServices) > 0 {
		fmt.Fprintf(&b, "expected_services = %s\n", quoteSlice(d.ExpectedServices))
	}
	if d.PrimaryHost {
		b.WriteString("primary_host = true\n")
	}
	return b.String()
}

func isSectionHeader(line string) (string, bool) {
	t := strings.TrimSpace(line)
	if strings.HasPrefix(t, "[[") && strings.HasSuffix(t, "]]") && len(t) > 4 && !strings.Contains(t, "=") {
		return strings.TrimSpace(t[2 : len(t)-2]), true
	}
	if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") && len(t) > 2 && !strings.Contains(t, "=") && !strings.Contains(t, "\"") && !strings.Contains(t, "'") {
		return strings.TrimSpace(t[1 : len(t)-1]), true
	}
	return "", false
}

// UpsertDeviceInTOML updates or inserts a [[devices]] block without altering unrelated sections. The new text is checked with
// what this host must never connect to, so no file is written that the next command would refuse.
func UpsertDeviceInTOML(src string, d config.DeviceSpec, tools *config.HostTools) (string, error) {
	lines := strings.Split(src, "\n")
	type span struct{ start, end int }
	var devSpans []span
	matchIdx, isoStart, hostEnd := -1, -1, -1
	inHost := false
	for i := 0; i < len(lines); i++ {
		hdr, ok := isSectionHeader(lines[i])
		if !ok {
			continue
		}
		if inHost && hostEnd < 0 {
			hostEnd = i
			inHost = false
		}
		if hdr == "host" {
			inHost = true
		}
		if hdr == "devices.isolation" && isoStart < 0 {
			isoStart = i
		}
		if hdr == "devices" && strings.HasPrefix(strings.TrimSpace(lines[i]), "[[") {
			end := len(lines)
			for j := i + 1; j < len(lines); j++ {
				if _, nextHdr := isSectionHeader(lines[j]); nextHdr {
					end = j
					break
				}
			}
			devSpans = append(devSpans, span{i, end})
			block := strings.Join(lines[i:end], "\n")
			if parsed, err := config.ParseTOML(block); err == nil {
				if items, ok := parsed["devices"].([]map[string]any); ok && len(items) == 1 {
					if id, _ := items[0]["id"].(string); id == d.ID {
						matchIdx = len(devSpans) - 1
					}
				}
			}
			i = end - 1
		}
	}
	if inHost && hostEnd < 0 {
		hostEnd = len(lines)
	}
	renderedLines := strings.Split(strings.TrimSuffix(RenderDeviceBlock(d), "\n"), "\n")
	var out []string
	switch {
	case matchIdx >= 0:
		sp := devSpans[matchIdx]
		out = append(out, lines[:sp.start]...)
		out = append(out, renderedLines...)
		out = append(out, lines[sp.end:]...)
	case len(devSpans) > 0:
		at := devSpans[len(devSpans)-1].end
		out = append(out, lines[:at]...)
		out = append(out, renderedLines...)
		out = append(out, lines[at:]...)
	case isoStart >= 0:
		out = append(out, lines[:isoStart]...)
		out = append(out, renderedLines...)
		out = append(out, lines[isoStart:]...)
	case hostEnd >= 0:
		out = append(out, lines[:hostEnd]...)
		out = append(out, renderedLines...)
		out = append(out, lines[hostEnd:]...)
	default:
		out = append(out, lines...)
		if len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, "")
		}
		out = append(out, renderedLines...)
	}
	updated := strings.Join(out, "\n")
	if !strings.HasSuffix(updated, "\n") {
		updated += "\n"
	}
	if err := config.ScanSecretsString(updated); err != nil {
		return "", err
	}
	if _, err := config.ParseFor(updated, tools); err != nil {
		return "", fmt.Errorf("updated manifest failed validation: %w", err)
	}
	return updated, nil
}
