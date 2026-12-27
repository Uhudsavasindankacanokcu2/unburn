package workspace

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Uhudsavasindankacanokcu2/unburn/internal/tok"
)

// FileFootprint records the token footprint of one rule, skill, or MCP config file.
type FileFootprint struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"` // always_on, skill, mcp_config
	Bytes  int    `json:"bytes"`
	Tokens int    `json:"tokens"`
	SHA256 string `json:"sha256"`
}

// MCPToolTax measures one MCP tool's per-turn schema token tax.
type MCPToolTax struct {
	Name   string `json:"name"`
	Tokens int    `json:"tokens"`
}

// MCPServerTax measures one MCP server's total tools/list schema token tax.
type MCPServerTax struct {
	Server      string       `json:"server"`
	Command     string       `json:"command"`
	ConfigPath  string       `json:"config_path"`
	Probed      bool         `json:"probed"`
	ToolCount   int          `json:"tool_count"`
	TotalTokens int          `json:"total_tokens"`
	ProbeError  string       `json:"probe_error,omitempty"`
	Tools       []MCPToolTax `json:"tools,omitempty"`
}

// Finding represents a workspace context/prompt-cache/ignore hazard.
type Finding struct {
	RuleID   string `json:"rule_id"`
	Severity string `json:"severity"` // high, medium, low
	File     string `json:"file"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Tokens   int    `json:"tokens,omitempty"`
}

// Report summarizes a workspace context and MCP tax audit.
type Report struct {
	Root               string          `json:"root"`
	AlwaysOnTokens     int             `json:"always_on_tokens"`
	SkillTokens        int             `json:"skill_tokens"`
	MCPConfigTokens    int             `json:"mcp_config_tokens"`
	MCPSchemaTokens    int             `json:"mcp_schema_tokens"`
	Files              []FileFootprint `json:"files"`
	MCPServers         []MCPServerTax  `json:"mcp_servers,omitempty"`
	HeavyUnignoredDirs []string        `json:"heavy_unignored_dirs,omitempty"`
	Findings           []Finding       `json:"findings"`
}

var alwaysOnNames = map[string]bool{
	"claude.md":               true,
	"agents.md":               true,
	"gemini.md":               true,
	".cursorrules":            true,
	".windsurfrules":          true,
	"copilot-instructions.md": true,
}

var mcpConfigNames = map[string]bool{
	".mcp.json":       true,
	"mcp_config.json": true,
	"mcp.json":        true,
}

var heavyDirs = map[string]bool{
	"node_modules": true,
	"target":       true,
	"dist":         true,
	"build":        true,
	".next":        true,
	".nuxt":        true,
	"coverage":     true,
	"__pycache__":  true,
	".venv":        true,
	"venv":         true,
	"vendor":       true,
}

// Audit inspects a repository for always-on context bloat, volatile prompt-cache busters,
// duplicate skills, missing agent ignore fences, and (when probeMCP is true) live stdio MCP tools/list schema tax.
func Audit(root string, probeMCP bool, maxAlwaysOnTokens int) (*Report, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if maxAlwaysOnTokens <= 0 {
		maxAlwaysOnTokens = 4000
	}

	rep := &Report{Root: absRoot}

	hasIgnore := fileExists(filepath.Join(absRoot, ".claudeignore")) ||
		fileExists(filepath.Join(absRoot, ".cursorignore")) ||
		fileExists(filepath.Join(absRoot, ".aiignore"))

	skillHashes := make(map[string]string) // sha256 -> first path
	skillNames := make(map[string]string)  // skill dir name -> first path
	heavyFound := make(map[string]bool)

	err = filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		rel, rerr := filepath.Rel(absRoot, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		name := d.Name()
		low := strings.ToLower(name)

		if d.IsDir() {
			if name == ".git" {
				return filepath.SkipDir
			}
			if heavyDirs[name] {
				if !hasIgnore {
					heavyFound[rel] = true
				}
				return filepath.SkipDir
			}
			return nil
		}

		// Classify always-on rule files, skills, and MCP configs
		kind := ""
		if alwaysOnNames[low] && isAlwaysOnPath(rel) {
			kind = "always_on"
		} else if low == "skill.md" {
			kind = "skill"
		} else if mcpConfigNames[low] && (rel == name || strings.HasPrefix(rel, ".cursor/") || strings.HasPrefix(rel, ".claude/") || strings.HasPrefix(rel, ".gemini/") || strings.HasPrefix(rel, ".agents/")) {
			kind = "mcp_config"
		}
		if kind == "" {
			return nil
		}

		data, rerr := os.ReadFile(p)
		if rerr != nil || len(data) > 2*1024*1024 {
			return nil
		}
		text := string(data)
		tCount := tok.Estimate(text)
		sum := sha256.Sum256(data)
		hHex := hex.EncodeToString(sum[:8])

		rep.Files = append(rep.Files, FileFootprint{
			Path:   rel,
			Kind:   kind,
			Bytes:  len(data),
			Tokens: tCount,
			SHA256: hHex,
		})

		switch kind {
		case "always_on":
			rep.AlwaysOnTokens += tCount
			checkVolatilePrompt(rel, text, rep)
		case "skill":
			rep.SkillTokens += tCount
			if prev, exists := skillHashes[hHex]; exists {
				rep.Findings = append(rep.Findings, Finding{
					RuleID:   "BURN-DUP-SKILL",
					Severity: "low",
					File:     rel,
					Title:    "Duplicate SKILL.md content across paths",
					Detail:   fmt.Sprintf("%s has identical content to %s (%d tokens)", rel, prev, tCount),
					Tokens:   tCount,
				})
			} else {
				skillHashes[hHex] = rel
			}
			sName := filepath.Base(filepath.Dir(rel))
			if prev, exists := skillNames[sName]; exists && prev != rel && skillHashes[hHex] != prev {
				rep.Findings = append(rep.Findings, Finding{
					RuleID:   "BURN-DUP-SKILL",
					Severity: "low",
					File:     rel,
					Title:    "Overlapping skill name discovered in multiple directories",
					Detail:   fmt.Sprintf("skill %q is defined in both %s and %s", sName, prev, rel),
					Tokens:   tCount,
				})
			} else {
				skillNames[sName] = rel
			}
		case "mcp_config":
			rep.MCPConfigTokens += tCount
			servers := parseMCPServers(rel, data)
			for _, srv := range servers {
				if probeMCP {
					probeStdioMCP(&srv)
					rep.MCPSchemaTokens += srv.TotalTokens
				}
				rep.MCPServers = append(rep.MCPServers, srv)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(rep.Files, func(i, j int) bool {
		return rep.Files[i].Tokens > rep.Files[j].Tokens
	})

	// Evaluate BURN-ALWAYS-ON
	if rep.AlwaysOnTokens > maxAlwaysOnTokens {
		sev := "medium"
		if rep.AlwaysOnTokens > maxAlwaysOnTokens*3/2 || rep.AlwaysOnTokens > 6000 {
			sev = "high"
		}
		rep.Findings = append(rep.Findings, Finding{
			RuleID:   "BURN-ALWAYS-ON",
			Severity: sev,
			File:     ".",
			Title:    "Always-on rule files exceed per-turn token budget",
			Detail:   fmt.Sprintf("unconditional rule files inject %d tokens/turn (budget: %d); move task-specific workflows into progressive SKILL.md files", rep.AlwaysOnTokens, maxAlwaysOnTokens),
			Tokens:   rep.AlwaysOnTokens,
		})
	}

	// Evaluate BURN-MCP-SCHEMA
	for _, srv := range rep.MCPServers {
		if srv.Probed && srv.TotalTokens > 8000 {
			rep.Findings = append(rep.Findings, Finding{
				RuleID:   "BURN-MCP-SCHEMA",
				Severity: "high",
				File:     srv.ConfigPath,
				Title:    "Bloated MCP server tools/list schema tax",
				Detail:   fmt.Sprintf("server %q injects %d tokens/turn across %d tools", srv.Server, srv.TotalTokens, srv.ToolCount),
				Tokens:   srv.TotalTokens,
			})
		}
	}
	if rep.MCPSchemaTokens > 15000 {
		rep.Findings = append(rep.Findings, Finding{
			RuleID:   "BURN-MCP-SCHEMA",
			Severity: "high",
			File:     ".",
			Title:    "Combined MCP tool schemas exceed 15,000 tokens/turn",
			Detail:   fmt.Sprintf("total probed MCP schema footprint is %d tokens/turn across %d server(s)", rep.MCPSchemaTokens, len(rep.MCPServers)),
			Tokens:   rep.MCPSchemaTokens,
		})
	}

	// Evaluate BURN-MISSING-IGNORE
	for dir := range heavyFound {
		rep.HeavyUnignoredDirs = append(rep.HeavyUnignoredDirs, dir)
	}
	sort.Strings(rep.HeavyUnignoredDirs)
	if len(rep.HeavyUnignoredDirs) > 0 && !hasIgnore {
		rep.Findings = append(rep.Findings, Finding{
			RuleID:   "BURN-MISSING-IGNORE",
			Severity: "medium",
			File:     ".",
			Title:    "Heavy build or dependency directories lack .claudeignore / .cursorignore",
			Detail:   fmt.Sprintf("detected %s without an agent ignore fence; run `unburn fix-ignore --write`", strings.Join(rep.HeavyUnignoredDirs, ", ")),
		})
	}

	sort.Slice(rep.Findings, func(i, j int) bool {
		return severityRank(rep.Findings[i].Severity) > severityRank(rep.Findings[j].Severity)
	})
	return rep, nil
}

// GenerateIgnoreFile returns tailored .claudeignore / .cursorignore content based on detected directories.
func GenerateIgnoreFile(root string) string {
	lines := []string{
		"# Generated by unburn fix-ignore to prevent agent context pollution",
		".git/",
		"*.min.js",
		"*.min.css",
		"*.map",
		"*.lock",
		"package-lock.json",
		"yarn.lock",
		"pnpm-lock.yaml",
		"Cargo.lock",
	}
	candidates := []string{"node_modules", "target", "dist", "build", ".next", ".nuxt", "coverage", "__pycache__", ".venv", "venv", "vendor"}
	for _, c := range candidates {
		if info, err := os.Stat(filepath.Join(root, c)); err == nil && info.IsDir() {
			lines = append(lines, c+"/")
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func isAlwaysOnPath(rel string) bool {
	if !strings.Contains(rel, "/") {
		return true
	}
	return strings.HasPrefix(rel, ".github/") ||
		strings.HasPrefix(rel, "rules/") ||
		strings.HasPrefix(rel, ".agents/rules/") ||
		strings.HasPrefix(rel, ".cursor/rules/")
}

func checkVolatilePrompt(rel, text string, rep *Report) {
	volatileMarkers := []string{
		"$(date",
		"`date ",
		"{{timestamp}}",
		"{{now}}",
		"{{uuid}}",
		"uuidgen",
	}
	low := strings.ToLower(text)
	for _, m := range volatileMarkers {
		if strings.Contains(low, m) {
			rep.Findings = append(rep.Findings, Finding{
				RuleID:   "BURN-VOLATILE-PROMPT",
				Severity: "medium",
				File:     rel,
				Title:    "Volatile dynamic marker in always-on rule file busts prompt cache",
				Detail:   fmt.Sprintf("found %q in %s; dynamic tokens in prefix invalidate cached KV prefix across turns", m, rel),
			})
			return
		}
	}
}

type rawMCPFile struct {
	MCPServers map[string]struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	} `json:"mcpServers"`
}

func parseMCPServers(rel string, data []byte) []MCPServerTax {
	var parsed rawMCPFile
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil
	}
	var out []MCPServerTax
	names := make([]string, 0, len(parsed.MCPServers))
	for k := range parsed.MCPServers {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, name := range names {
		cfg := parsed.MCPServers[name]
		if cfg.Command == "" {
			continue
		}
		cmdStr := strings.TrimSpace(cfg.Command + " " + strings.Join(cfg.Args, " "))
		out = append(out, MCPServerTax{
			Server:     name,
			Command:    cmdStr,
			ConfigPath: rel,
		})
	}
	return out
}

func probeStdioMCP(srv *MCPServerTax) {
	parts := strings.Fields(srv.Command)
	if len(parts) == 0 {
		srv.ProbeError = "empty command"
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(ctx, parts[0], parts[1:]...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		srv.ProbeError = err.Error()
		return
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		srv.ProbeError = err.Error()
		return
	}
	if err := cmd.Start(); err != nil {
		srv.ProbeError = err.Error()
		return
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	_, _ = stdin.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"unburn","version":"1.0.0"}}}` + "\n"))
	_, _ = stdin.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"))
	_, _ = stdin.Write([]byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n"))

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var env struct {
			ID     any `json:"id"`
			Result struct {
				Tools []map[string]any `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			continue
		}
		if fmt.Sprintf("%v", env.ID) == "2" {
			srv.Probed = true
			srv.ToolCount = len(env.Result.Tools)
			total := 0
			for _, t := range env.Result.Tools {
				tName, _ := t["name"].(string)
				tt := tok.EstimateJSON(t)
				total += tt
				srv.Tools = append(srv.Tools, MCPToolTax{Name: tName, Tokens: tt})
			}
			sort.Slice(srv.Tools, func(i, j int) bool {
				return srv.Tools[i].Tokens > srv.Tools[j].Tokens
			})
			srv.TotalTokens = total
			return
		}
	}
	if srv.ProbeError == "" {
		srv.ProbeError = "no tools/list response within timeout"
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// SeverityRank maps severity strings to numeric ranks for threshold checks.
func SeverityRank(s string) int {
	return severityRank(s)
}

func severityRank(s string) int {
	switch strings.ToLower(s) {
	case "high", "critical":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	default:
		return 0
	}
}
