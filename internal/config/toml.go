package config

import (
	"fmt"
	"strconv"
	"strings"
)

// TableArray holds subtables (e.g. [jobs.unmanaged_allowlist]) and [[jobs]] items together.
type TableArray struct {
	Table map[string]any
	Items []map[string]any
}

// ParseTOML parses the strict stdlib TOML subset used by minihost.toml.
func ParseTOML(src string) (map[string]any, error) {
	root, explicit, lines := map[string]any{}, map[string]bool{}, strings.Split(src, "\n")
	curr, currPath := root, ""
	for i := 0; i < len(lines); i++ {
		ln, line := i+1, strings.TrimSpace(stripComment(lines[i]))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			isArr := strings.HasPrefix(line, "[[") && strings.HasSuffix(line, "]]")
			pad := 1
			if isArr {
				pad = 2
			}
			tbl, p, err := openSection(root, strings.TrimSpace(line[pad:len(line)-pad]), ln, isArr, explicit)
			if err != nil {
				return nil, err
			}
			curr, currPath = tbl, p
			continue
		}
		k, raw, ok := splitKeyValue(line)
		if !ok || k == "" {
			return nil, fmt.Errorf("line %d: expected key = value", ln)
		}
		if uk, err := parseKey(k); err != nil {
			return nil, fmt.Errorf("line %d: %w", ln, err)
		} else {
			k = uk
		}
		if _, dup := curr[k]; dup {
			return nil, fmt.Errorf("line %d: duplicate key %q", ln, k)
		}
		if strings.HasPrefix(raw, "[") || strings.HasPrefix(raw, "{") {
			var err error
			if raw, i, err = collectDelimited(lines, i, raw); err != nil {
				return nil, fmt.Errorf("line %d (%s): %w", ln, k, err)
			}
		}
		val, err := parseVal(raw)
		if err != nil {
			return nil, fmt.Errorf("line %d (%s): %w", ln, k, err)
		}
		curr[k] = val
		if _, isMap := val.(map[string]any); isMap {
			explicit[strings.TrimPrefix(currPath+"."+k, ".")] = true
		}
	}
	return root, nil
}

func splitKeyValue(line string) (string, string, bool) {
	inD, inS, esc := false, false, false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if esc {
			esc = false
		} else if inD {
			esc, inD = c == '\\', c != '"'
		} else if inS {
			inS = c != '\''
		} else {
			switch c {
			case '"':
				inD = true
			case '\'':
				inS = true
			case '=':
				return strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:]), true
			}
		}
	}
	return "", "", false
}

func parseKey(k string) (string, error) {
	if len(k) >= 2 && k[0] == '"' && k[len(k)-1] == '"' {
		return strconv.Unquote(k)
	}
	if len(k) >= 2 && k[0] == '\'' && k[len(k)-1] == '\'' && !strings.ContainsRune(k[1:len(k)-1], '\'') {
		return k[1 : len(k)-1], nil
	}
	if strings.ContainsAny(k, "\"'") {
		return "", fmt.Errorf("invalid quoted key %q", k)
	}
	return k, nil
}

func isHybridTopLevel(seg, path string) bool {
	return path == "" && (seg == "jobs" || seg == "devices")
}

func openSection(root map[string]any, name string, ln int, isArr bool, explicit map[string]bool) (map[string]any, string, error) {
	parts := strings.Split(name, ".")
	for i := range parts {
		if parts[i] = strings.TrimSpace(parts[i]); parts[i] == "" {
			return nil, "", fmt.Errorf("line %d: invalid header %q", ln, name)
		}
	}
	cur, path := root, ""
	for _, seg := range parts[:len(parts)-1] {
		np := strings.TrimPrefix(path+"."+seg, ".")
		switch t := cur[seg].(type) {
		case nil:
			m := map[string]any{}
			cur[seg], cur, path = m, m, np
		case map[string]any:
			cur, path = t, np
		case *TableArray:
			cur, path = t.Table, np
		case []map[string]any:
			if isHybridTopLevel(seg, path) {
				ta := &TableArray{Table: map[string]any{}, Items: t}
				cur[seg], cur, path = ta, ta.Table, np
			} else {
				cur, path = t[len(t)-1], fmt.Sprintf("%s[%d]", np, len(t)-1)
			}
		default:
			return nil, "", fmt.Errorf("line %d: %q is not a table", ln, seg)
		}
	}
	leaf := parts[len(parts)-1]
	full := strings.TrimPrefix(path+"."+leaf, ".")
	if !isArr {
		if explicit[full] {
			return nil, "", fmt.Errorf("line %d: duplicate table [%s]", ln, name)
		}
		explicit[full] = true
		if t, ok := cur[leaf].(map[string]any); ok {
			return t, full, nil
		}
		if ta, ok := cur[leaf].(*TableArray); ok {
			return ta.Table, full, nil
		}
		if cur[leaf] != nil {
			return nil, "", fmt.Errorf("line %d: %q is not a table", ln, name)
		}
		m := map[string]any{}
		cur[leaf] = m
		return m, full, nil
	}
	item := map[string]any{}
	switch t := cur[leaf].(type) {
	case nil:
		cur[leaf] = []map[string]any{item}
		return item, full + "[0]", nil
	case []map[string]any:
		cur[leaf] = append(t, item)
		return item, fmt.Sprintf("%s[%d]", full, len(t)), nil
	case *TableArray:
		t.Items = append(t.Items, item)
		return item, fmt.Sprintf("%s[%d]", full, len(t.Items)-1), nil
	case map[string]any:
		if len(parts) == 1 && isHybridTopLevel(leaf, "") {
			cur[leaf] = &TableArray{Table: t, Items: []map[string]any{item}}
			return item, full + "[0]", nil
		}
	}
	return nil, "", fmt.Errorf("line %d: %q already defined as table", ln, name)
}

func collectDelimited(lines []string, start int, first string) (string, int, error) {
	var b strings.Builder
	b.WriteString(first)
	for i := start; ; i++ {
		if i > start {
			if frag := strings.TrimSpace(stripComment(lines[i])); frag != "" {
				b.WriteString(" " + frag)
			}
		}
		depth, trail, _, err := scanTOML(b.String(), 0)
		if err != nil {
			return "", start, err
		}
		if depth == 0 {
			if trail != "" {
				return "", start, fmt.Errorf("trailing tokens: %q", trail)
			}
			return b.String(), i, nil
		}
		if i+1 >= len(lines) {
			return "", start, fmt.Errorf("unterminated array or inline table %q", first)
		}
	}
}

func scanTOML(s string, mode int) (int, string, []string, error) {
	var parts []string
	var stack []byte
	start, inD, inS, esc := 0, false, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if esc {
			esc = false
		} else if inD {
			esc, inD = c == '\\', c != '"'
		} else if inS {
			inS = c != '\''
		} else {
			switch c {
			case '"':
				inD = true
			case '\'':
				inS = true
			case '#':
				if mode == 1 {
					return 0, s[:i], nil, nil
				}
			case '[', '{':
				if mode != 1 {
					stack = append(stack, c)
				}
			case ']', '}':
				if mode == 1 {
					continue
				}
				want := byte('[')
				if c == '}' {
					want = '{'
				}
				if len(stack) == 0 || stack[len(stack)-1] != want {
					return 0, "", nil, fmt.Errorf("unbalanced %q", c)
				}
				stack = stack[:len(stack)-1]
				if mode == 0 && len(stack) == 0 {
					return 0, strings.TrimSpace(s[i+1:]), nil, nil
				}
			case ',':
				if mode == 2 && len(stack) == 0 {
					parts, start = append(parts, s[start:i]), i+1
				}
			}
		}
	}
	if mode != 1 && (inD || inS || (mode == 2 && len(stack) != 0)) {
		return 0, "", nil, fmt.Errorf("unterminated string or delimiter")
	}
	return len(stack), s, append(parts, s[start:]), nil
}

func stripComment(s string) string { _, out, _, _ := scanTOML(s, 1); return out }

func parseVal(s string) (any, error) {
	if s = strings.TrimSpace(s); s == "" {
		return nil, fmt.Errorf("empty value")
	}
	if s[0] == '"' && strings.HasSuffix(s, `"`) && len(s) >= 2 {
		return strconv.Unquote(s)
	}
	if s[0] == '\'' && strings.HasSuffix(s, `'`) && len(s) >= 2 && !strings.ContainsRune(s[1:len(s)-1], '\'') {
		return s[1 : len(s)-1], nil
	}
	if s[0] == '"' || s[0] == '\'' || (s[0] == '[' && !strings.HasSuffix(s, "]")) || (s[0] == '{' && !strings.HasSuffix(s, "}")) {
		return nil, fmt.Errorf("unterminated literal %q", s)
	}
	if s[0] == '{' {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		out := map[string]any{}
		if inner == "" {
			return out, nil
		}
		_, _, parts, err := scanTOML(inner, 2)
		if err != nil {
			return nil, err
		}
		for i, p := range parts {
			if p = strings.TrimSpace(p); p == "" {
				if i == len(parts)-1 {
					continue
				}
				return nil, fmt.Errorf("empty inline table entry")
			}
			k, rv, ok := splitKeyValue(p)
			if !ok || k == "" {
				return nil, fmt.Errorf("inline table expected key = value, got %q", p)
			}
			uk, err := parseKey(k)
			if err != nil {
				return nil, err
			}
			if _, dup := out[uk]; dup {
				return nil, fmt.Errorf("duplicate inline table key %q", uk)
			}
			v, err := parseVal(rv)
			if err != nil {
				return nil, err
			}
			out[uk] = v
		}
		return out, nil
	}
	if s[0] == '[' {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" {
			return []any{}, nil
		}
		_, _, parts, err := scanTOML(inner, 2)
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(parts))
		for i, p := range parts {
			if p = strings.TrimSpace(p); p == "" {
				if i == len(parts)-1 {
					continue
				}
				return nil, fmt.Errorf("empty array element")
			}
			v, err := parseVal(p)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	}
	if s == "true" || s == "false" {
		return s == "true", nil
	}
	clean := strings.ReplaceAll(s, "_", "")
	if n, err := strconv.ParseInt(clean, 10, 64); err == nil {
		return n, nil
	}
	if f, err := strconv.ParseFloat(clean, 64); err == nil {
		return f, nil
	}
	return nil, fmt.Errorf("unsupported value %q", s)
}
