package report

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"

	"github.com/Uhudsavasindankacanokcu2/unburn/internal/autopsy"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/ingest"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/workspace"
)

// FormatWorkspaceText formats a workspace audit as compact UNIX terminal output.
func FormatWorkspaceText(rep *workspace.Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "unburn workspace  root=%s\n", rep.Root)
	fmt.Fprintf(&b, "  always_on=%d tok  skills=%d tok  mcp_configs=%d tok", rep.AlwaysOnTokens, rep.SkillTokens, rep.MCPConfigTokens)
	if rep.MCPSchemaTokens > 0 {
		fmt.Fprintf(&b, "  probed_mcp_schemas=%d tok/turn", rep.MCPSchemaTokens)
	}
	b.WriteString("\n")

	if len(rep.Files) > 0 {
		b.WriteString("\nContext files:\n")
		for _, f := range rep.Files {
			fmt.Fprintf(&b, "  %-10s %6d tok  %s\n", f.Kind, f.Tokens, f.Path)
		}
	}
	if len(rep.MCPServers) > 0 {
		b.WriteString("\nMCP servers:\n")
		for _, srv := range rep.MCPServers {
			if srv.Probed {
				fmt.Fprintf(&b, "  %-16s %6d tok/turn (%d tools)  [%s]\n", srv.Server, srv.TotalTokens, srv.ToolCount, srv.ConfigPath)
			} else if srv.ProbeError != "" {
				fmt.Fprintf(&b, "  %-16s probe error: %s  [%s]\n", srv.Server, srv.ProbeError, srv.ConfigPath)
			} else {
				fmt.Fprintf(&b, "  %-16s configured (pass --probe-mcp to measure tools/list)  [%s]\n", srv.Server, srv.ConfigPath)
			}
		}
	}

	b.WriteString("\nFindings:\n")
	if len(rep.Findings) == 0 {
		b.WriteString("  none.\n")
	} else {
		for _, f := range rep.Findings {
			fmt.Fprintf(&b, "  [%s] %-22s %s\n         %s\n", strings.ToUpper(f.Severity), f.RuleID, f.File, f.Detail)
		}
	}
	return b.String()
}

// FormatAutopsyText formats a session trajectory autopsy for terminal display.
func FormatAutopsyText(rep *autopsy.Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "unburn autopsy  %s  (%s / %s)\n", rep.Path, rep.Harness, rep.Model)
	fmt.Fprintf(&b, "  turns=%d  in=%d  cache_read=%d  cache_write=%d  out=%d  cache_hit=%.1f%%  cost=$%.4f\n",
		rep.TotalTurns, rep.TotalInput, rep.TotalCacheRead, rep.TotalCacheWrite, rep.TotalOutput, rep.CacheHitRatioPct, rep.TotalCostUSD)

	if len(rep.CompoundingBombs) > 0 {
		b.WriteString("\nTop O(N^2) compounding context bombs:\n")
		for _, cb := range rep.CompoundingBombs {
			tgt := cb.ToolName
			if cb.TargetPath != "" {
				tgt = fmt.Sprintf("%s(%s)", cb.ToolName, cb.TargetPath)
			}
			fmt.Fprintf(&b, "  turn %-3d %-28s %6d tok x %d rem turns = %8d tok ($%.4f)\n",
				cb.Turn, tgt, cb.PayloadTokens, cb.RemainingTurns, cb.CompoundedTokens, cb.CompoundedUSD)
		}
	}

	b.WriteString("\nFindings:\n")
	if len(rep.Findings) == 0 {
		b.WriteString("  none.\n")
	} else {
		for _, f := range rep.Findings {
			fmt.Fprintf(&b, "  [%s] %-18s turn=%d  %s\n         %s (est. $%.4f)\n",
				strings.ToUpper(f.Severity), f.RuleID, f.Turn, f.Title, f.Detail, f.WastedUSD)
		}
	}
	return b.String()
}

// FormatStatsText formats a multi-session FinOps ledger.
func FormatStatsText(sessions []*ingest.Session) string {
	var b strings.Builder
	var totalIn, totalCR, totalCW, totalOut int64
	var totalCost float64
	byModel := make(map[string]float64)
	for _, s := range sessions {
		totalIn += s.TotalIn
		totalCR += s.CacheRead
		totalCW += s.CacheWrt
		totalOut += s.TotalOut
		totalCost += s.CostUSD
		byModel[s.Model] += s.CostUSD
	}
	denom := totalIn + totalCR + totalCW
	hit := 0.0
	if denom > 0 {
		hit = (float64(totalCR) / float64(denom)) * 100.0
	}
	fmt.Fprintf(&b, "unburn stats  sessions=%d  total_cost=$%.4f  cache_hit=%.1f%%\n", len(sessions), totalCost, hit)
	fmt.Fprintf(&b, "  tokens: input=%d  cache_read=%d  cache_write=%d  output=%d\n", totalIn, totalCR, totalCW, totalOut)
	if len(sessions) > 0 {
		b.WriteString("\nTop sessions by USD cost:\n")
		limit := len(sessions)
		if limit > 15 {
			limit = 15
		}
		for _, s := range sessions[:limit] {
			fmt.Fprintf(&b, "  $%7.4f  turns=%-4d  %-8s  %-22s  %s\n", s.CostUSD, len(s.Turns), s.Harness, s.Model, s.Path)
		}
	}
	return b.String()
}

// FormatSARIF emits SARIF 2.1.0 for either workspace or autopsy findings.
func FormatSARIF(version string, items []SARIFItem) (string, error) {
	results := make([]map[string]any, 0, len(items))
	ruleSeen := make(map[string]bool)
	rules := make([]map[string]any, 0)
	for _, it := range items {
		if !ruleSeen[it.RuleID] {
			ruleSeen[it.RuleID] = true
			rules = append(rules, map[string]any{
				"id":               it.RuleID,
				"shortDescription": map[string]any{"text": it.Title},
			})
		}
		lvl := "warning"
		if strings.EqualFold(it.Severity, "high") || strings.EqualFold(it.Severity, "critical") {
			lvl = "error"
		} else if strings.EqualFold(it.Severity, "low") {
			lvl = "note"
		}
		line := it.Line
		if line <= 0 {
			line = 1
		}
		results = append(results, map[string]any{
			"ruleId":  it.RuleID,
			"level":   lvl,
			"message": map[string]any{"text": it.Detail},
			"locations": []map[string]any{
				{
					"physicalLocation": map[string]any{
						"artifactLocation": map[string]any{"uri": it.File},
						"region":           map[string]any{"startLine": line},
					},
				},
			},
		})
	}
	doc := map[string]any{
		"version": "2.1.0",
		"$schema": "https://json.schemastore.org/sarif-2.1.0.json",
		"runs": []map[string]any{
			{
				"tool": map[string]any{
					"driver": map[string]any{
						"name":    "unburn",
						"version": version,
						"rules":   rules,
					},
				},
				"results": results,
			},
		},
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	return string(raw) + "\n", err
}

// SARIFItem is a normalized finding for SARIF 2.1.0 rendering.
type SARIFItem struct {
	RuleID   string
	Severity string
	File     string
	Line     int
	Title    string
	Detail   string
}

// RenderHTML emits a self-contained, zero-CDN offline HTML FinOps ledger.
func RenderHTML(sessions []*ingest.Session, ws *workspace.Report) string {
	var totalCost float64
	var totalIn, totalCR, totalOut int64
	for _, s := range sessions {
		totalCost += s.CostUSD
		totalIn += s.TotalIn
		totalCR += s.CacheRead
		totalOut += s.TotalOut
	}
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>unburn offline FinOps ledger</title>
<style>body{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;background:#0f1117;color:#e5e7eb;max-width:980px;margin:2rem auto;padding:0 1rem;line-height:1.5}
h1,h2{color:#f9fafb;border-bottom:1px solid #262b36;padding-bottom:.3rem}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:.8rem;margin:1rem 0}
.card{background:#171a23;border:1px solid #262b36;border-radius:8px;padding:.9rem}
.k{font-size:.78rem;color:#9ca3af}.v{font-size:1.3rem;font-weight:700;margin-top:.2rem}
table{width:100%;border-collapse:collapse;margin:1rem 0;font-size:.86rem}
th,td{text-align:left;padding:.45rem .6rem;border-bottom:1px solid #262b36}
.high{color:#f87171}.medium{color:#fbbf24}.low{color:#60a5fa}</style></head><body>
<h1>unburn - Offline Agent Token FinOps Ledger</h1>`)
	fmt.Fprintf(&b, `<div class="grid"><div class="card"><div class="k">Sessions</div><div class="v">%d</div></div><div class="card"><div class="k">Total Cost</div><div class="v">$%.4f</div></div><div class="card"><div class="k">Cached Reads</div><div class="v">%d</div></div><div class="card"><div class="k">Output Tokens</div><div class="v">%d</div></div></div>`,
		len(sessions), totalCost, totalCR, totalOut)

	if ws != nil {
		fmt.Fprintf(&b, `<h2>Workspace Context Budget (%s)</h2><p>Always-on: <b>%d tok/turn</b> | Progressive skills: <b>%d tok</b> | MCP configs: <b>%d tok</b> | Probed MCP schemas: <b>%d tok/turn</b></p>`,
			html.EscapeString(ws.Root), ws.AlwaysOnTokens, ws.SkillTokens, ws.MCPConfigTokens, ws.MCPSchemaTokens)
		if len(ws.Findings) > 0 {
			b.WriteString(`<table><tr><th>Severity</th><th>Rule</th><th>Target</th><th>Detail</th></tr>`)
			for _, f := range ws.Findings {
				fmt.Fprintf(&b, `<tr><td class="%s">%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
					html.EscapeString(f.Severity), html.EscapeString(strings.ToUpper(f.Severity)),
					html.EscapeString(f.RuleID), html.EscapeString(f.File), html.EscapeString(f.Detail))
			}
			b.WriteString(`</table>`)
		}
	}

	if len(sessions) > 0 {
		b.WriteString(`<h2>Sessions</h2><table><tr><th>Cost</th><th>Turns</th><th>Harness</th><th>Model</th><th>Session</th></tr>`)
		for _, s := range sessions {
			fmt.Fprintf(&b, `<tr><td>$%.4f</td><td>%d</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
				s.CostUSD, len(s.Turns), html.EscapeString(s.Harness), html.EscapeString(s.Model), html.EscapeString(s.Path))
		}
		b.WriteString(`</table>`)
	}
	b.WriteString(`</body></html>`)
	return b.String()
}
