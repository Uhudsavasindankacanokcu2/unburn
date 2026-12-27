package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Uhudsavasindankacanokcu2/unburn/internal/autopsy"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/ingest"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/mcp"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/pricing"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/report"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/tok"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/workspace"
)

var (
	version = "v1.1.0"
	commit  = "dev"
)

const usageText = `unburn - Offline AI agent token FinOps ledger, O(N^2) turn-tax autopsy, OTLP GenAI ingest, prompt-cache bust detector, progressive SKILL.md splitter, and MCP schema profiler

Usage:
  unburn workspace [dir] [--probe-mcp] [--max-always-on-tokens 4000] [--fail-on low|medium|high] [--format text|json|sarif]
  unburn autopsy <session.jsonl|otlp.json> [--redact] [--price-in USD] [--price-out USD] [--format text|json|sarif]
  unburn stats [--dir PATH] [--days 30] [--redact] [--price-in USD] [--price-out USD] [--json]
  unburn html [--dir PATH] [--workspace .] [-o unburn.html]
  unburn fix-ignore [dir] [--write]
  unburn split <CLAUDE.md|AGENTS.md> [--out-dir .agents/skills] [--min-tokens 250] [--write] [--json]
  unburn mcp [--dir .]
  unburn selftest
  unburn bench
  unburn version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usageText)
		os.Exit(0)
	}
	sub := os.Args[1]
	args := os.Args[2:]

	var err error
	code := 0
	switch sub {
	case "workspace":
		code, err = cmdWorkspace(args)
	case "autopsy":
		err = cmdAutopsy(args)
	case "stats":
		err = cmdStats(args)
	case "html":
		err = cmdHTML(args)
	case "fix-ignore":
		err = cmdFixIgnore(args)
	case "split":
		err = cmdSplit(args)
	case "mcp":
		err = cmdMCP(args)
	case "selftest":
		err = cmdSelftest()
	case "bench":
		err = cmdBench()
	case "version", "-v", "--version":
		fmt.Printf("unburn %s (%s)\n", version, commit)
	case "help", "-h", "--help":
		fmt.Print(usageText)
	default:
		fmt.Fprintf(os.Stderr, "unburn: unknown command %q\n\n%s", sub, usageText)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "unburn: %v\n", err)
		os.Exit(1)
	}
	if code != 0 {
		os.Exit(code)
	}
}

func cmdWorkspace(args []string) (int, error) {
	fs := flag.NewFlagSet("workspace", flag.ContinueOnError)
	probeMCP := fs.Bool("probe-mcp", false, "spawn local stdio MCP servers to measure tools/list token tax")
	maxToks := fs.Int("max-always-on-tokens", 4000, "always-on rule token budget")
	failOn := fs.String("fail-on", "", "exit 1 when findings reach severity: low, medium, high")
	format := fs.String("format", "text", "output format: text, json, sarif")
	asJSON := fs.Bool("json", false, "alias for --format json")
	reordered := reorderFlags(args, map[string]bool{"max-always-on-tokens": true, "fail-on": true, "format": true})
	if err := fs.Parse(reordered); err != nil {
		return 2, err
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	rep, err := workspace.Audit(dir, *probeMCP, *maxToks)
	if err != nil {
		return 1, err
	}
	fmtMode := strings.ToLower(*format)
	if *asJSON {
		fmtMode = "json"
	}
	switch fmtMode {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	case "sarif":
		items := make([]report.SARIFItem, 0, len(rep.Findings))
		for _, f := range rep.Findings {
			items = append(items, report.SARIFItem{
				RuleID:   f.RuleID,
				Severity: f.Severity,
				File:     f.File,
				Line:     1,
				Title:    f.Title,
				Detail:   f.Detail,
			})
		}
		s, err := report.FormatSARIF(version, items)
		if err != nil {
			return 1, err
		}
		fmt.Print(s)
	default:
		fmt.Print(report.FormatWorkspaceText(rep))
	}

	if *failOn != "" {
		thresh := workspace.SeverityRank(*failOn)
		for _, f := range rep.Findings {
			if workspace.SeverityRank(f.Severity) >= thresh {
				return 1, nil
			}
		}
	}
	return 0, nil
}

func cmdAutopsy(args []string) error {
	fs := flag.NewFlagSet("autopsy", flag.ContinueOnError)
	redact := fs.Bool("redact", false, "strip directory prefixes from paths")
	priceIn := fs.Float64("price-in", 0, "override input USD per 1M tokens")
	priceOut := fs.Float64("price-out", 0, "override output USD per 1M tokens")
	format := fs.String("format", "text", "output format: text, json, sarif")
	asJSON := fs.Bool("json", false, "alias for --format json")
	reordered := reorderFlags(args, map[string]bool{"price-in": true, "price-out": true, "format": true})
	if err := fs.Parse(reordered); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("usage: unburn autopsy <session.jsonl>")
	}
	sess, err := ingest.ParseSessionFile(fs.Arg(0), *redact, *priceIn, *priceOut)
	if err != nil {
		return err
	}
	rep := autopsy.Analyze(sess, *priceIn, *priceOut)
	fmtMode := strings.ToLower(*format)
	if *asJSON {
		fmtMode = "json"
	}
	switch fmtMode {
	case "json":
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	case "sarif":
		items := make([]report.SARIFItem, 0, len(rep.Findings))
		for _, f := range rep.Findings {
			items = append(items, report.SARIFItem{
				RuleID:   f.RuleID,
				Severity: f.Severity,
				File:     rep.Path,
				Line:     f.Turn,
				Title:    f.Title,
				Detail:   f.Detail,
			})
		}
		s, err := report.FormatSARIF(version, items)
		if err != nil {
			return err
		}
		fmt.Print(s)
		return nil
	default:
		fmt.Print(report.FormatAutopsyText(rep))
		return nil
	}
}

func cmdStats(args []string) error {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	dir := fs.String("dir", "", "directory containing JSONL session logs (defaults to auto-detect ~/.claude/projects and ~/.codex/sessions)")
	days := fs.Int("days", 30, "lookback window in days (0 = all)")
	redact := fs.Bool("redact", false, "redact session directory prefixes")
	priceIn := fs.Float64("price-in", 0, "override input USD per 1M tokens")
	priceOut := fs.Float64("price-out", 0, "override output USD per 1M tokens")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var all []*ingest.Session
	for _, root := range resolveSessionDirs(*dir) {
		list, err := ingest.ScanDirectory(root, *days, *redact, *priceIn, *priceOut)
		if err == nil {
			all = append(all, list...)
		}
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(all)
	}
	fmt.Print(report.FormatStatsText(all))
	return nil
}

func cmdHTML(args []string) error {
	fs := flag.NewFlagSet("html", flag.ContinueOnError)
	dir := fs.String("dir", "", "optional sessions directory")
	wsDir := fs.String("workspace", ".", "workspace directory to audit")
	outPath := fs.String("o", "unburn-report.html", "HTML output file path")
	days := fs.Int("days", 30, "lookback window in days")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var sessions []*ingest.Session
	if *dir != "" {
		sessions, _ = ingest.ScanDirectory(*dir, *days, true, 0, 0)
	}
	wsRep, _ := workspace.Audit(*wsDir, false, 4000)
	htmlOut := report.RenderHTML(sessions, wsRep)
	if err := os.WriteFile(*outPath, []byte(htmlOut), 0o644); err != nil {
		return err
	}
	fmt.Printf("Wrote offline FinOps report to %s (%d bytes)\n", *outPath, len(htmlOut))
	return nil
}

func cmdFixIgnore(args []string) error {
	fs := flag.NewFlagSet("fix-ignore", flag.ContinueOnError)
	write := fs.Bool("write", false, "write .claudeignore in place")
	reordered := reorderFlags(args, nil)
	if err := fs.Parse(reordered); err != nil {
		return err
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	content := workspace.GenerateIgnoreFile(dir)
	if *write {
		p := filepath.Join(dir, ".claudeignore")
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			return err
		}
		fmt.Printf("Wrote %s\n", p)
		return nil
	}
	fmt.Print(content)
	return nil
}

func cmdSplit(args []string) error {
	fs := flag.NewFlagSet("split", flag.ContinueOnError)
	outDir := fs.String("out-dir", "", "output directory for extracted progressive SKILL.md files (default: <dir>/.agents/skills)")
	minTok := fs.Int("min-tokens", 250, "minimum section token weight to extract into a progressive SKILL.md")
	write := fs.Bool("write", false, "write extracted SKILL.md files and slimmed rule file in place")
	asJSON := fs.Bool("json", false, "output JSON plan")
	reordered := reorderFlags(args, map[string]bool{"out-dir": true, "min-tokens": true})
	if err := fs.Parse(reordered); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("usage: unburn split <CLAUDE.md|AGENTS.md> [--out-dir DIR] [--min-tokens 250] [--write] [--json]")
	}
	res, err := workspace.SplitRules(fs.Arg(0), *outDir, *minTok, *write)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	fmt.Print(workspace.FormatSplitText(res))
	return nil
}

func cmdMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	dir := fs.String("dir", ".", "default workspace directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return mcp.Serve(*dir, version, os.Stdin, os.Stdout)
}

func resolveSessionDirs(explicit string) []string {
	if strings.TrimSpace(explicit) != "" {
		return []string{explicit}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	var dirs []string
	for _, rel := range []string{".claude/projects", ".codex/sessions"} {
		p := filepath.Join(home, rel)
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			dirs = append(dirs, p)
		}
	}
	return dirs
}

func reorderFlags(args []string, valueFlags map[string]bool) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") && valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			pos = append(pos, a)
		}
	}
	return append(flags, pos...)
}

func cmdSelftest() error {
	fmt.Printf("Running unburn %s self-tests...\n", version)
	tests := []struct {
		name string
		fn   func() error
	}{
		{"01_token_estimator_prose", st01TokenProse},
		{"02_token_estimator_high_entropy", st02TokenHighEntropy},
		{"03_pricing_lookup_and_overrides", st03PricingLookup},
		{"04_ingest_claude_jsonl", st04IngestClaude},
		{"05_ingest_codex_jsonl", st05IngestCodex},
		{"06_ingest_gemini_jsonl", st06IngestGemini},
		{"07_autopsy_compounding_tax", st07CompoundingTax},
		{"08_autopsy_cache_bust", st08CacheBust},
		{"09_autopsy_reread_loop", st09RereadLoop},
		{"10_autopsy_reread_reset_on_edit", st10RereadReset},
		{"11_autopsy_tool_flood", st11ToolFlood},
		{"12_autopsy_error_thrash", st12ErrorThrash},
		{"13_workspace_always_on_budget", st13WorkspaceBudget},
		{"14_workspace_volatile_prompt", st14VolatilePrompt},
		{"15_workspace_missing_ignore_and_fix", st15MissingIgnore},
		{"16_workspace_dup_skills", st16DupSkills},
		{"17_workspace_live_mcp_probe", st17LiveMCPProbe},
		{"18_sarif_html_and_mcp_roundtrip", st18SarifHTMLMCP},
		{"19_ingest_otlp_genai_json", st19OTLPGenAIIngest},
		{"20_autopsy_otlp_cache_and_tool_error", st20OTLPAutopsy},
		{"21_workspace_split_dry_run", st21SplitDryRun},
		{"22_workspace_split_write_progressive", st22SplitWrite},
	}
	for _, tc := range tests {
		if err := tc.fn(); err != nil {
			return fmt.Errorf("FAIL %s: %w", tc.name, err)
		}
		fmt.Printf("  [PASS] %s\n", tc.name)
	}
	fmt.Printf("All %d/%d self-tests passed.\n", len(tests), len(tests))
	return nil
}

func writeTemp(dir, name, body string) string {
	p := filepath.Join(dir, name)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte(body), 0o644)
	return p
}

func st01TokenProse() error {
	n := tok.Estimate("Measure workspace prompt budget and isolate quadratic context bombs.")
	if n < 8 || n > 20 {
		return fmt.Errorf("unexpected count %d", n)
	}
	return nil
}

func st02TokenHighEntropy() error {
	b64 := "ZXlKaGJHY2lPaUpJVXpJMU5pSXNJblI1Y0NJNklrcFhWQ0o5LmV5SnpkV0lpT2lJeE1qTTBOU0o5"
	prose := "this is plain english text of the exact same byte length for testing tokens"
	if tok.Estimate(b64) <= tok.Estimate(prose) {
		return fmt.Errorf("base64 should cost more tokens than equal-length prose")
	}
	return nil
}

func st03PricingLookup() error {
	r := pricing.Lookup("claude-sonnet-4-5", 0, 0)
	if r.Input != 3.00 || r.CacheRead != 0.30 {
		return fmt.Errorf("unexpected sonnet rates: %+v", r)
	}
	ov := pricing.Lookup("custom-model", 5.0, 20.0)
	if ov.Input != 5.0 || ov.Output != 20.0 {
		return fmt.Errorf("override failed: %+v", ov)
	}
	return nil
}

func st04IngestClaude() error {
	dir, _ := os.MkdirTemp("", "unburn-st04-*")
	defer os.RemoveAll(dir)
	p := writeTemp(dir, "claude.jsonl", `{"timestamp":"2026-12-27T06:00:01Z","message":{"model":"claude-sonnet-4-5","usage":{"input_tokens":1200,"cache_read_input_tokens":8000,"cache_creation_input_tokens":500,"output_tokens":300},"content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"/repo/main.go"}}]}}`+"\n")
	s, err := ingest.ParseSessionFile(p, true, 0, 0)
	if err != nil || s.Harness != "claude" || len(s.Turns) != 1 || s.CacheRead != 8000 {
		return fmt.Errorf("claude ingest failed: %+v err=%v", s, err)
	}
	return nil
}

func st05IngestCodex() error {
	dir, _ := os.MkdirTemp("", "unburn-st05-*")
	defer os.RemoveAll(dir)
	p := writeTemp(dir, "codex.jsonl", `{"type":"event_msg","timestamp":"2026-12-27T06:00:01Z","payload":{"type":"token_count","model":"codex-mini","info":{"last_token_usage":{"input_tokens":10000,"cached_input_tokens":7500,"output_tokens":400,"reasoning_output_tokens":200}}}}`+"\n")
	s, err := ingest.ParseSessionFile(p, true, 0, 0)
	if err != nil || s.Harness != "codex" || s.CacheRead != 7500 || s.TotalIn != 2500 || s.Reasoning != 200 {
		return fmt.Errorf("codex ingest failed: %+v err=%v", s, err)
	}
	return nil
}

func st06IngestGemini() error {
	dir, _ := os.MkdirTemp("", "unburn-st06-*")
	defer os.RemoveAll(dir)
	p := writeTemp(dir, "gemini.jsonl", `{"model":"gemini-3-pro","usageMetadata":{"promptTokenCount":9000,"cachedContentTokenCount":6000,"candidatesTokenCount":350,"thoughtsTokenCount":120}}`+"\n")
	s, err := ingest.ParseSessionFile(p, true, 0, 0)
	if err != nil || s.Harness != "gemini" || s.CacheRead != 6000 || s.TotalIn != 3000 {
		return fmt.Errorf("gemini ingest failed: %+v err=%v", s, err)
	}
	return nil
}

func st07CompoundingTax() error {
	s := &ingest.Session{
		Path:  "sim.jsonl",
		Model: "claude-sonnet",
		Turns: []ingest.Turn{
			{Index: 1, Tools: []ingest.ToolEvent{{Turn: 1, ToolName: "Bash", OutputTokens: 5000}}},
			{Index: 2}, {Index: 3}, {Index: 4}, {Index: 5}, {Index: 6},
		},
	}
	rep := autopsy.Analyze(s, 0, 0)
	if len(rep.CompoundingBombs) != 1 || rep.CompoundingBombs[0].CompoundedTokens != 25000 {
		return fmt.Errorf("expected 5000*5=25000 compounded tokens, got %+v", rep.CompoundingBombs)
	}
	return nil
}

func st08CacheBust() error {
	s := &ingest.Session{
		Path:  "bust.jsonl",
		Model: "claude-opus",
		Turns: []ingest.Turn{
			{Index: 1, CacheRead: 24000, InputTokens: 200},
			{Index: 2, CacheRead: 1000, CacheWrite: 25000, InputTokens: 200},
		},
	}
	rep := autopsy.Analyze(s, 0, 0)
	if !hasRule(rep.Findings, "BURN-CACHE-BUST") {
		return fmt.Errorf("expected BURN-CACHE-BUST")
	}
	return nil
}

func st09RereadLoop() error {
	s := &ingest.Session{
		Path:  "reread.jsonl",
		Model: "claude-sonnet",
		Turns: []ingest.Turn{
			{Index: 1, Tools: []ingest.ToolEvent{{ToolName: "Read", TargetPath: "server.go", IsRead: true, OutputTokens: 2000}}},
			{Index: 2, Tools: []ingest.ToolEvent{{ToolName: "Read", TargetPath: "server.go", IsRead: true, OutputTokens: 2000}}},
			{Index: 3, Tools: []ingest.ToolEvent{{ToolName: "Read", TargetPath: "server.go", IsRead: true, OutputTokens: 2000}}},
		},
	}
	rep := autopsy.Analyze(s, 0, 0)
	if !hasRule(rep.Findings, "BURN-REREAD") {
		return fmt.Errorf("expected BURN-REREAD")
	}
	return nil
}

func st10RereadReset() error {
	s := &ingest.Session{
		Path:  "reset.jsonl",
		Model: "claude-sonnet",
		Turns: []ingest.Turn{
			{Index: 1, Tools: []ingest.ToolEvent{{ToolName: "Read", TargetPath: "server.go", IsRead: true, OutputTokens: 1000}}},
			{Index: 2, Tools: []ingest.ToolEvent{{ToolName: "Read", TargetPath: "server.go", IsRead: true, OutputTokens: 1000}}},
			{Index: 3, Tools: []ingest.ToolEvent{{ToolName: "Edit", TargetPath: "server.go", IsWrite: true}}},
			{Index: 4, Tools: []ingest.ToolEvent{{ToolName: "Read", TargetPath: "server.go", IsRead: true, OutputTokens: 1000}}},
		},
	}
	rep := autopsy.Analyze(s, 0, 0)
	if hasRule(rep.Findings, "BURN-REREAD") {
		return fmt.Errorf("intervening edit should reset BURN-REREAD")
	}
	return nil
}

func st11ToolFlood() error {
	s := &ingest.Session{
		Path:  "flood.jsonl",
		Model: "gpt-5",
		Turns: []ingest.Turn{
			{Index: 1, Tools: []ingest.ToolEvent{{ToolName: "Bash", OutputTokens: 14500}}},
			{Index: 2},
		},
	}
	rep := autopsy.Analyze(s, 0, 0)
	if !hasRule(rep.Findings, "BURN-FLOOD") {
		return fmt.Errorf("expected BURN-FLOOD")
	}
	return nil
}

func st12ErrorThrash() error {
	s := &ingest.Session{
		Path:  "thrash.jsonl",
		Model: "claude-sonnet",
		Turns: []ingest.Turn{
			{Index: 1, Tools: []ingest.ToolEvent{{ToolName: "Bash", IsError: true, OutputTokens: 600}}},
			{Index: 2, Tools: []ingest.ToolEvent{{ToolName: "Bash", IsError: true, OutputTokens: 600}}},
			{Index: 3, Tools: []ingest.ToolEvent{{ToolName: "Bash", IsError: true, OutputTokens: 600}}},
			{Index: 4, Tools: []ingest.ToolEvent{{ToolName: "Bash", IsError: true, OutputTokens: 600}}},
		},
	}
	rep := autopsy.Analyze(s, 0, 0)
	if !hasRule(rep.Findings, "BURN-THRASH") {
		return fmt.Errorf("expected BURN-THRASH")
	}
	return nil
}

func st13WorkspaceBudget() error {
	dir, _ := os.MkdirTemp("", "unburn-st13-*")
	defer os.RemoveAll(dir)
	big := strings.Repeat("Always obey this long repetitive boilerplate rule paragraph. ", 500)
	writeTemp(dir, "CLAUDE.md", big)
	rep, err := workspace.Audit(dir, false, 1000)
	if err != nil {
		return err
	}
	if !hasWSRule(rep.Findings, "BURN-ALWAYS-ON") {
		return fmt.Errorf("expected BURN-ALWAYS-ON, got %+v", rep.Findings)
	}
	return nil
}

func st14VolatilePrompt() error {
	dir, _ := os.MkdirTemp("", "unburn-st14-*")
	defer os.RemoveAll(dir)
	writeTemp(dir, "AGENTS.md", "Current date: $(date -u)\nAlways write tests.\n")
	rep, err := workspace.Audit(dir, false, 4000)
	if err != nil {
		return err
	}
	if !hasWSRule(rep.Findings, "BURN-VOLATILE-PROMPT") {
		return fmt.Errorf("expected BURN-VOLATILE-PROMPT")
	}
	return nil
}

func st15MissingIgnore() error {
	dir, _ := os.MkdirTemp("", "unburn-st15-*")
	defer os.RemoveAll(dir)
	_ = os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755)
	rep, err := workspace.Audit(dir, false, 4000)
	if err != nil {
		return err
	}
	if !hasWSRule(rep.Findings, "BURN-MISSING-IGNORE") {
		return fmt.Errorf("expected BURN-MISSING-IGNORE")
	}
	ign := workspace.GenerateIgnoreFile(dir)
	if !strings.Contains(ign, "node_modules/") {
		return fmt.Errorf("generated ignore missing node_modules/")
	}
	return nil
}

func st16DupSkills() error {
	dir, _ := os.MkdirTemp("", "unburn-st16-*")
	defer os.RemoveAll(dir)
	body := "---\nname: demo\ndescription: Demo skill\n---\nRun tests.\n"
	writeTemp(dir, "skills/demo/SKILL.md", body)
	writeTemp(dir, ".agents/skills/demo/SKILL.md", body)
	rep, err := workspace.Audit(dir, false, 4000)
	if err != nil {
		return err
	}
	if !hasWSRule(rep.Findings, "BURN-DUP-SKILL") {
		return fmt.Errorf("expected BURN-DUP-SKILL")
	}
	return nil
}

func st17LiveMCPProbe() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir, _ := os.MkdirTemp("", "unburn-st17-*")
	defer os.RemoveAll(dir)
	cfg := fmt.Sprintf(`{"mcpServers":{"self_unburn":{"command":%q,"args":["mcp"]}}}`, exe)
	writeTemp(dir, "mcp_config.json", cfg)
	rep, err := workspace.Audit(dir, true, 4000)
	if err != nil {
		return err
	}
	if len(rep.MCPServers) != 1 || !rep.MCPServers[0].Probed || rep.MCPServers[0].ToolCount != 5 || rep.MCPServers[0].TotalTokens < 80 {
		return fmt.Errorf("live stdio MCP probe failed: %+v", rep.MCPServers)
	}
	return nil
}

func st18SarifHTMLMCP() error {
	sarif, err := report.FormatSARIF(version, []report.SARIFItem{{RuleID: "BURN-FLOOD", Severity: "high", File: "s.jsonl", Line: 3, Title: "Flood", Detail: "14k tokens"}})
	if err != nil || !strings.Contains(sarif, `"2.1.0"`) {
		return fmt.Errorf("sarif failed: %v", err)
	}
	htmlStr := report.RenderHTML(nil, &workspace.Report{Root: "/demo", AlwaysOnTokens: 420})
	if !strings.Contains(htmlStr, "Offline Agent Token FinOps Ledger") {
		return fmt.Errorf("html render failed")
	}
	resp := mcp.HandleRequest(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, ".", version)
	if resp == nil || resp["result"] == nil {
		return fmt.Errorf("mcp tools/list failed")
	}
	return nil
}

func st19OTLPGenAIIngest() error {
	dir, _ := os.MkdirTemp("", "unburn-st19-*")
	defer os.RemoveAll(dir)
	otlp := `{
  "resourceSpans": [{
    "resource": {"attributes": [{"key": "gen_ai.system", "value": {"stringValue": "anthropic"}}]},
    "scopeSpans": [{
      "spans": [
        {
          "name": "chat claude-sonnet-4-5",
          "startTimeUnixNano": "1766815201000000000",
          "attributes": [
            {"key": "gen_ai.request.model", "value": {"stringValue": "claude-sonnet-4-5"}},
            {"key": "gen_ai.usage.input_tokens", "value": {"intValue": "1400"}},
            {"key": "gen_ai.usage.cache_read_input_tokens", "value": {"intValue": "18000"}},
            {"key": "gen_ai.usage.output_tokens", "value": {"intValue": "320"}}
          ]
        },
        {
          "name": "execute_tool",
          "startTimeUnixNano": "1766815202000000000",
          "attributes": [
            {"key": "gen_ai.operation.name", "value": {"stringValue": "execute_tool"}},
            {"key": "gen_ai.tool.name", "value": {"stringValue": "Read"}},
            {"key": "gen_ai.tool.target_path", "value": {"stringValue": "/repo/internal/db.go"}},
            {"key": "gen_ai.tool.output_tokens", "value": {"intValue": "1800"}}
          ]
        }
      ]
    }]
  }]
}`
	p := writeTemp(dir, "trace.json", otlp)
	s, err := ingest.ParseSessionFile(p, true, 0, 0)
	if err != nil || s.Harness != "otel:anthropic" || len(s.Turns) != 1 || s.CacheRead != 18000 || len(s.Turns[0].Tools) != 1 {
		return fmt.Errorf("otlp ingest failed: %+v err=%v", s, err)
	}
	if s.Turns[0].Tools[0].TargetPath != "db.go" {
		return fmt.Errorf("expected redacted basename db.go, got %q", s.Turns[0].Tools[0].TargetPath)
	}
	return nil
}

func st20OTLPAutopsy() error {
	dir, _ := os.MkdirTemp("", "unburn-st20-*")
	defer os.RemoveAll(dir)
	otlp := `{
  "resourceSpans": [{
    "scopeSpans": [{
      "spans": [
        {
          "name": "gen_ai.chat",
          "startTimeUnixNano": "1766815201000000000",
          "attributes": [
            {"key": "gen_ai.system", "value": {"stringValue": "openai"}},
            {"key": "gen_ai.request.model", "value": {"stringValue": "gpt-5"}},
            {"key": "gen_ai.usage.input_tokens", "value": {"intValue": "400"}},
            {"key": "gen_ai.usage.cache_read_input_tokens", "value": {"intValue": "22000"}},
            {"key": "gen_ai.usage.output_tokens", "value": {"intValue": "150"}}
          ]
        },
        {
          "name": "gen_ai.chat",
          "startTimeUnixNano": "1766815205000000000",
          "attributes": [
            {"key": "gen_ai.request.model", "value": {"stringValue": "gpt-5"}},
            {"key": "gen_ai.usage.input_tokens", "value": {"intValue": "23000"}},
            {"key": "gen_ai.usage.cache_read_input_tokens", "value": {"intValue": "500"}},
            {"key": "gen_ai.usage.cache_creation_input_tokens", "value": {"intValue": "23000"}},
            {"key": "gen_ai.usage.output_tokens", "value": {"intValue": "180"}}
          ]
        }
      ]
    }]
  }]
}`
	_ = writeTemp(dir, "otlp-bust.json", otlp)
	sessions, err := ingest.ScanDirectory(dir, 0, true, 0, 0)
	if err != nil || len(sessions) != 1 {
		return fmt.Errorf("ScanDirectory did not pick up OTLP .json: len=%d err=%v", len(sessions), err)
	}
	rep := autopsy.Analyze(sessions[0], 0, 0)
	if !hasRule(rep.Findings, "BURN-CACHE-BUST") {
		return fmt.Errorf("expected BURN-CACHE-BUST on OTLP trace, got %+v", rep.Findings)
	}
	return nil
}

func st21SplitDryRun() error {
	dir, _ := os.MkdirTemp("", "unburn-st21-*")
	defer os.RemoveAll(dir)
	heavy := strings.Repeat("Always run staging migration dry-runs and inspect lock timeouts carefully before applying schema changes. ", 45)
	doc := "# Project Rules\n\nKeep changes minimal.\n\n## Core Rules\n\nRun unit tests.\n\n## Database Migrations\n\n" + heavy + "\n\n```bash\n## not a heading inside code fence\necho ok\n```\n"
	p := writeTemp(dir, "CLAUDE.md", doc)
	res, err := workspace.SplitRules(p, filepath.Join(dir, "skills"), 200, false)
	if err != nil {
		return err
	}
	if len(res.Extracted) != 1 || res.Extracted[0].Slug != "database-migrations" || res.SavedPerTurn <= 0 || res.Written {
		return fmt.Errorf("unexpected dry-run split result: %+v", res)
	}
	return nil
}

func st22SplitWrite() error {
	dir, _ := os.MkdirTemp("", "unburn-st22-*")
	defer os.RemoveAll(dir)
	heavy := strings.Repeat("Verify blue-green rollback checkpoints, canary latency SLOs, and traffic drain thresholds on every production release. ", 45)
	doc := "# Repo Guide\n\nShort intro.\n\n## Release Runbook\n\n" + heavy + "\n"
	p := writeTemp(dir, "AGENTS.md", doc)
	outDir := filepath.Join(dir, ".agents", "skills")
	res, err := workspace.SplitRules(p, outDir, 200, true)
	if err != nil || !res.Written || len(res.Extracted) != 1 {
		return fmt.Errorf("split --write failed: %+v err=%v", res, err)
	}
	skBytes, err := os.ReadFile(filepath.Join(outDir, "release-runbook", "SKILL.md"))
	if err != nil || !strings.Contains(string(skBytes), "name: release-runbook") {
		return fmt.Errorf("missing generated SKILL.md: %v", err)
	}
	slimBytes, err := os.ReadFile(p)
	if err != nil || !strings.Contains(string(slimBytes), "## Progressive Skills") {
		return fmt.Errorf("root file missing Progressive Skills pointer: %v", err)
	}
	return nil
}

func hasRule(list []autopsy.Finding, id string) bool {
	for _, f := range list {
		if f.RuleID == id {
			return true
		}
	}
	return false
}

func hasWSRule(list []workspace.Finding, id string) bool {
	for _, f := range list {
		if f.RuleID == id {
			return true
		}
	}
	return false
}

func cmdBench() error {
	dir, _ := os.MkdirTemp("", "unburn-bench-*")
	defer os.RemoveAll(dir)

	var sb strings.Builder
	const nTurns = 1000
	for i := 1; i <= nTurns; i++ {
		cr := 18000
		cw := 0
		if i == 500 {
			cr = 500
			cw = 19000
		}
		fmt.Fprintf(&sb, `{"timestamp":"2026-12-27T06:00:01Z","model":"claude-sonnet-4-5","usage":{"input_tokens":320,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d,"output_tokens":180},"tools":[{"name":"Read","path":"src/handler_%d.go","output_tokens":%d}]}`+"\n",
			cr, cw, i%250, 400+(i%5)*100)
	}
	sessPath := writeTemp(dir, "bench.jsonl", sb.String())

	t0 := time.Now()
	sess, err := ingest.ParseSessionFile(sessPath, true, 0, 0)
	if err != nil {
		return err
	}
	rep := autopsy.Analyze(sess, 0, 0)
	elapsed := time.Since(t0)

	ms := float64(elapsed.Microseconds()) / 1000.0
	tps := float64(nTurns) / elapsed.Seconds()
	fmt.Printf("unburn bench (%d turns, %.1f KB JSONL):\n  ingest+autopsy: %.2f ms (%.0f turns/sec, findings=%d, cache_hit=%.1f%%, cost=$%.2f)\n",
		nTurns, float64(sb.Len())/1024.0, ms, tps, len(rep.Findings), rep.CacheHitRatioPct, rep.TotalCostUSD)
	return nil
}
