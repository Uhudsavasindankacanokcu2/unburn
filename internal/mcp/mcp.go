package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Uhudsavasindankacanokcu2/unburn/internal/autopsy"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/ingest"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/report"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/workspace"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Serve runs the stdio JSON-RPC 2.0 MCP server for unburn.
func Serve(defaultDir, version string, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(w)

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		resp := HandleRequest(line, defaultDir, version)
		if resp != nil {
			if err := enc.Encode(resp); err != nil {
				return err
			}
		}
	}
	return sc.Err()
}

// HandleRequest processes a single JSON-RPC 2.0 request line.
func HandleRequest(line, defaultDir, version string) map[string]any {
	var req rpcRequest
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      nil,
			"error":   map[string]any{"code": -32700, "message": "parse error"},
		}
	}
	if strings.HasPrefix(req.Method, "notifications/") {
		return nil
	}

	switch req.Method {
	case "initialize":
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result": map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "unburn", "version": version},
			},
		}
	case "tools/list":
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result": map[string]any{
				"tools": []map[string]any{
					{
						"name":        "unburn_workspace",
						"description": "Audit workspace always-on rules (CLAUDE.md/AGENTS.md), progressive skills, ignore fences, and optional live MCP tools/list schema token tax.",
						"inputSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"dir":                  map[string]any{"type": "string"},
								"probe_mcp":            map[string]any{"type": "boolean"},
								"max_always_on_tokens": map[string]any{"type": "integer"},
							},
						},
					},
					{
						"name":        "unburn_autopsy",
						"description": "Analyze an offline JSONL agent session for O(N^2) compounding context bombs, prompt-cache prefix busts, redundant file re-reads, and error spin loops.",
						"inputSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"path":   map[string]any{"type": "string"},
								"redact": map[string]any{"type": "boolean"},
							},
							"required": []string{"path"},
						},
					},
					{
						"name":        "unburn_stats",
						"description": "Compute offline token and USD cost statistics across a directory of agent JSONL transcripts.",
						"inputSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"dir":    map[string]any{"type": "string"},
								"days":   map[string]any{"type": "integer"},
								"redact": map[string]any{"type": "boolean"},
							},
							"required": []string{"dir"},
						},
					},
					{
						"name":        "unburn_fix_ignore",
						"description": "Preview or write a tailored .claudeignore file excluding heavy build and dependency directories.",
						"inputSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"dir":   map[string]any{"type": "string"},
								"write": map[string]any{"type": "boolean"},
							},
						},
					},
					{
						"name":        "unburn_split",
						"description": "Analyze an oversized CLAUDE.md or AGENTS.md rule file and preview or write progressive SKILL.md extractions with per-turn token savings.",
						"inputSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"path":       map[string]any{"type": "string"},
								"out_dir":    map[string]any{"type": "string"},
								"min_tokens": map[string]any{"type": "integer"},
								"write":      map[string]any{"type": "boolean"},
							},
							"required": []string{"path"},
						},
					},
				},
			},
		}
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return toolErr(req.ID, "invalid params: "+err.Error())
		}
		text, err := dispatch(params.Name, params.Arguments, defaultDir)
		if err != nil {
			return toolErr(req.ID, err.Error())
		}
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": text}},
			},
		}
	default:
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"error":   map[string]any{"code": -32601, "message": "method not found"},
		}
	}
}

func dispatch(name string, args map[string]any, defaultDir string) (string, error) {
	strArg := func(k, def string) string {
		if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
		return def
	}
	boolArg := func(k string, def bool) bool {
		if v, ok := args[k].(bool); ok {
			return v
		}
		return def
	}
	intArg := func(k string, def int) int {
		if v, ok := args[k].(float64); ok {
			return int(v)
		}
		return def
	}

	switch name {
	case "unburn_workspace":
		dir := strArg("dir", defaultDir)
		rep, err := workspace.Audit(dir, boolArg("probe_mcp", false), intArg("max_always_on_tokens", 4000))
		if err != nil {
			return "", err
		}
		return report.FormatWorkspaceText(rep), nil
	case "unburn_autopsy":
		p := strArg("path", "")
		if p == "" {
			return "", fmt.Errorf("unburn_autopsy requires 'path'")
		}
		sess, err := ingest.ParseSessionFile(p, boolArg("redact", true), 0, 0)
		if err != nil {
			return "", err
		}
		rep := autopsy.Analyze(sess, 0, 0)
		return report.FormatAutopsyText(rep), nil
	case "unburn_stats":
		dir := strArg("dir", "")
		if dir == "" {
			return "", fmt.Errorf("unburn_stats requires 'dir'")
		}
		sessions, err := ingest.ScanDirectory(dir, intArg("days", 30), boolArg("redact", true), 0, 0)
		if err != nil {
			return "", err
		}
		return report.FormatStatsText(sessions), nil
	case "unburn_fix_ignore":
		dir := strArg("dir", defaultDir)
		content := workspace.GenerateIgnoreFile(dir)
		if boolArg("write", false) {
			outPath := filepath.Join(dir, ".claudeignore")
			if err := os.WriteFile(outPath, []byte(content), 0o644); err != nil {
				return "", err
			}
			return fmt.Sprintf("Wrote %s:\n\n%s", outPath, content), nil
		}
		return content, nil
	case "unburn_split":
		p := strArg("path", "")
		if p == "" {
			return "", fmt.Errorf("unburn_split requires 'path'")
		}
		res, err := workspace.SplitRules(p, strArg("out_dir", ""), intArg("min_tokens", 250), boolArg("write", false))
		if err != nil {
			return "", err
		}
		return workspace.FormatSplitText(res), nil
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
}

func toolErr(id any, msg string) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result": map[string]any{
			"isError": true,
			"content": []map[string]any{{"type": "text", "text": msg}},
		},
	}
}
