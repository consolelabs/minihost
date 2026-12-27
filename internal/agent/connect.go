package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/consolelabs/minihost/internal/gate"
	"github.com/consolelabs/minihost/internal/probe"
)

const name = "mini-host" // in the list of Claude Code

// The states of the connection. Only Connected means that Claude Code has started this server.
const (
	Connected  = "connected"
	Added      = "added"       // it stands in the list, and Claude Code did not check it
	NotWorking = "not_working" // it stands in the list, and Claude Code cannot start it
	Another    = "another"     // the name is taken by another program
	NotAdded   = "not_added"
	NoClaude   = "no_claude"
	Unread     = "not_read"
)

// Connection is the answer of `agent connect`.
type Connection struct {
	SchemaVersion int    `json:"schema_version"`
	State         string `json:"state"`
	Command       string `json:"command"`         // as a person types it
	Settings      string `json:"settings"`        // the block for any other program that speaks MCP over standard input and output
	Ran           bool   `json:"ran"`             // Command was run just now
	Error         string `json:"error,omitempty"` // never a text of claude: its list has the commands of other servers
}

// Connector knows how this program is started. Change is the runner that may change something, and only Connect with apply uses it.
type Connector struct {
	CLI    string // the full path of this program
	Config string // of --config, or empty
	Home   string
	Read   probe.CmdRunner
	Change func(ctx context.Context, name string, args ...string) probe.CmdResult
}

func (c Connector) serve() []string {
	if c.Config == "" {
		return []string{"agent", "serve"}
	}
	return []string{"agent", "serve", "--config", c.Config}
}

func (c Connector) add() []string {
	return append([]string{"mcp", "add", "--scope", "user", name, "--", c.CLI}, c.serve()...)
}

// Connect says what stands in the list of Claude Code. With apply it adds this program first, when the name is free.
func (c Connector) Connect(ctx context.Context, apply bool) Connection {
	words := []string{"claude"}
	for _, w := range c.add() {
		words = append(words, quoted(w))
	}
	var block bytes.Buffer
	enc := json.NewEncoder(&block)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(map[string]any{"mcpServers": map[string]any{name: map[string]any{"command": c.CLI, "args": c.serve()}}})
	out := Connection{SchemaVersion: 1, Command: strings.Join(words, " "), Settings: strings.TrimSpace(block.String())}

	found := c.Read.Run(ctx, "/bin/sh", "-c", gate.FindProgram, "sh", "claude", c.Home)
	claude := strings.TrimSpace(found.Stdout)
	if found.Err != nil || !strings.HasPrefix(claude, "/") {
		out.State = NoClaude
		return out
	}
	if out.State = c.state(ctx, claude); !apply || out.State != NotAdded {
		return out
	}
	if res := c.Change(ctx, claude, c.add()...); res.Err != nil || res.ExitCode != 0 {
		out.Error = "Claude Code did not take it. Type the command in Terminal to see why."
		return out
	}
	out.Ran, out.State = true, c.state(ctx, claude)
	return out
}

// state reads our line of `claude mcp list` and nothing else.
func (c Connector) state(ctx context.Context, claude string) string {
	res := c.Read.Run(ctx, claude, "mcp", "list")
	if res.Err != nil || res.ExitCode != 0 {
		return Unread
	}
	for line := range strings.Lines(res.Stdout) {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), name+": ")
		if !ok {
			continue
		}
		said, ours := strings.CutPrefix(rest, strings.Join(append([]string{c.CLI}, c.serve()...), " ")+" - ")
		switch {
		case !ours:
			return Another
		case strings.HasSuffix(said, " Connected"):
			return Connected
		case strings.Contains(said, "Failed"):
			return NotWorking
		}
		return Added
	}
	return NotAdded
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

func quoted(word string) string {
	if plainWord.MatchString(word) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}
