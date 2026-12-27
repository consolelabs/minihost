package agent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
)

const maxLine = 1 << 20 // of one question

var protocols = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

var tools = map[string]string{
	Machines: "Machines and how they are: names, state, disks, memory.",
	Jobs:     "Jobs and how they went: last run, result, how long it took. The end of the log of a failed job comes too when the person shares it. Give the name of one job to get more of its log.",
	Services: "Services and web addresses: what runs where, what needs what.",
	Backups:  "Backups: how old each copy is.",
	Devices:  "Devices at home: what is on the Wi-Fi or on a cable.",
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Serve answers one agent over standard input and output, one JSON object in a line, until the input ends.
// shortcut: one question after the other, so a slow read holds the next one. Enough for one agent.
func (s *Server) Serve(in io.Reader, out io.Writer) error {
	lines, enc := bufio.NewReaderSize(in, maxLine), json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	for {
		line, end := lines.ReadSlice('\n')
		tooLong := errors.Is(end, bufio.ErrBufferFull)
		for errors.Is(end, bufio.ErrBufferFull) { // the rest of it is read and forgotten
			_, end = lines.ReadSlice('\n')
		}
		if end != nil && end != io.EOF {
			return end
		} else if len(bytes.TrimSpace(line)) == 0 && !tooLong {
			if end == io.EOF {
				return nil
			}
			continue
		}
		var q message
		a := message{JSONRPC: "2.0"}
		if tooLong {
			a.ID, a.Error = json.RawMessage("null"), &rpcError{-32600, "This question is longer than 1 MB. The next one gets an answer again."}
		} else if err := json.Unmarshal(line, &q); err != nil {
			a.ID, a.Error = json.RawMessage("null"), &rpcError{-32700, "This is not one JSON object in one line."}
		} else if q.ID == nil {
			continue // a notification gets no answer
		} else {
			a.ID = q.ID
			a.Result, a.Error = s.answer(q)
		}
		if err := enc.Encode(a); err != nil {
			return err
		}
	}
}

func (s *Server) answer(q message) (any, *rpcError) {
	switch q.Method {
	case "initialize":
		var p struct{ ProtocolVersion string }
		_ = json.Unmarshal(q.Params, &p)
		if !slices.Contains(protocols, p.ProtocolVersion) {
			p.ProtocolVersion = protocols[0]
		}
		return map[string]any{"protocolVersion": p.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]string{"name": "mini-host", "version": s.Version}, "instructions": "Mini Host knows the machines and jobs of this home. Say how old an answer is, and say what was not read. " + note}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": s.list()}, nil
	case "tools/call":
		var p struct {
			Name      string
			Arguments json.RawMessage
		}
		if json.Unmarshal(q.Params, &p) != nil || !s.has(p.Name) {
			return nil, &rpcError{-32602, "There is no tool with this name. The person can switch off a part in Mini Host."}
		}
		return s.call(p.Name, p.Arguments), nil
	}
	return nil, &rpcError{-32601, "Mini Host does not know this method."}
}

func (s *Server) has(tool string) bool {
	set, _ := s.Settings()
	return tools[tool] != "" && set.Read[tool] || tool == Prepare && set.Prepare
}

func (s *Server) list() []any {
	out := []any{}
	for _, name := range Parts {
		if !s.has(name) {
			continue
		}
		props := map[string]any{}
		if name == Jobs {
			props["job"] = map[string]string{"type": "string", "description": "the name of one job"}
		}
		out = append(out, map[string]any{"name": name, "description": tools[name], "annotations": map[string]bool{"readOnlyHint": true},
			"inputSchema": map[string]any{"type": "object", "properties": props, "additionalProperties": false}})
	}
	if s.has(Prepare) {
		out = append(out, prepareTool)
	}
	return out
}

func (s *Server) call(tool string, args json.RawMessage) any {
	var p struct {
		Job string
		proposal
	}
	_ = json.Unmarshal(args, &p)
	var a Answer
	part, save := tool, func() error { return nil }
	if tool == Prepare {
		part = "plan"
		a, save = s.prepare(p.proposal)
	} else {
		a = s.Read(tool, p.Job)
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(a)
	err := s.remember(tool, part, b.Len())
	if err == nil {
		err = save()
	}
	if err != nil { // the person would not see that somebody asked, so nothing goes out
		b.Reset()
		b.WriteString("Mini Host could not write to its folder, so it gives no answer and prepared nothing.")
	}
	return map[string]any{"content": []any{map[string]string{"type": "text", "text": b.String()}}, "isError": err != nil}
}
