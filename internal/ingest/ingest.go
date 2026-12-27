package ingest

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Uhudsavasindankacanokcu2/unburn/internal/pricing"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/tok"
)

// ToolEvent records structural metadata for a single tool invocation or output without storing raw prompt prose.
type ToolEvent struct {
	Turn         int    `json:"turn"`
	ToolName     string `json:"tool_name"`
	TargetPath   string `json:"target_path,omitempty"`
	IsWrite      bool   `json:"is_write"`
	IsRead       bool   `json:"is_read"`
	IsError      bool   `json:"is_error"`
	OutputTokens int    `json:"output_tokens"`
}

// Turn captures token usage and tool activity for one model turn.
type Turn struct {
	Index           int         `json:"index"`
	Timestamp       time.Time   `json:"timestamp,omitempty"`
	Model           string      `json:"model"`
	InputTokens     int64       `json:"input_tokens"`
	CacheRead       int64       `json:"cache_read_tokens"`
	CacheWrite      int64       `json:"cache_write_tokens"`
	OutputTokens    int64       `json:"output_tokens"`
	ReasoningTokens int64       `json:"reasoning_tokens"`
	Tools           []ToolEvent `json:"tools,omitempty"`
}

// Session represents a parsed local agent transcript (Claude Code, Codex, Gemini/Antigravity, or generic JSONL).
type Session struct {
	Path      string    `json:"path"`
	Harness   string    `json:"harness"`
	Model     string    `json:"model"`
	Turns     []Turn    `json:"turns"`
	TotalIn   int64     `json:"input_tokens"`
	CacheRead int64     `json:"cache_read_tokens"`
	CacheWrt  int64     `json:"cache_write_tokens"`
	TotalOut  int64     `json:"output_tokens"`
	Reasoning int64     `json:"reasoning_tokens"`
	CostUSD   float64   `json:"cost_usd"`
	ModTime   time.Time `json:"mod_time"`
}

// ParseSessionFile parses a JSONL or JSON agent session file offline.
func ParseSessionFile(path string, redact bool, priceIn, priceOut float64) (*Session, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	displayPath := path
	if redact {
		displayPath = filepath.Base(path)
	}
	sess := &Session{
		Path:    displayPath,
		Harness: "generic",
		ModTime: info.ModTime(),
	}

	// Fast-path: check if file is a full OTLP JSON trace export ({"resourceSpans": [...]})
	if rawAll, rerr := os.ReadFile(path); rerr == nil {
		trimmed := strings.TrimSpace(string(rawAll))
		if strings.HasPrefix(trimmed, "{") && strings.Contains(trimmed, `"resourceSpans"`) {
			if otlpTurns, harness, model, ok := parseOTLPGenAIJSON([]byte(trimmed), redact); ok && len(otlpTurns) > 0 {
				sess.Harness = harness
				sess.Model = model
				sess.Turns = otlpTurns
				finalizeSessionTotals(sess, priceIn, priceOut)
				return sess, nil
			}
		}
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)

	turnIdx := 0
	var pendingTools []ToolEvent
	toolIDMap := make(map[string]ToolEvent) // tool_use_id -> metadata

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] != '{' {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			continue
		}

		// 0. OpenTelemetry GenAI OTLP span line (JSONL resourceSpans or single span with gen_ai.* attributes)
		if _, hasRS := obj["resourceSpans"]; hasRS {
			if otlpTurns, harness, model, ok := parseOTLPGenAIObject(obj, redact); ok && len(otlpTurns) > 0 {
				if sess.Harness == "generic" {
					sess.Harness = harness
				}
				if sess.Model == "" && model != "" {
					sess.Model = model
				}
				for _, t := range otlpTurns {
					turnIdx++
					t.Index = turnIdx
					sess.Turns = append(sess.Turns, t)
				}
				continue
			}
		}

		// 1. Claude Code format: {"type":"assistant","message":{"model":...,"usage":{...},"content":[...]}}
		if msg, ok := obj["message"].(map[string]any); ok {
			sess.Harness = "claude"
			model := strField(msg, "model")
			if model != "" && sess.Model == "" {
				sess.Model = model
			}
			// Extract tool_use and tool_result blocks from message.content
			if contentArr, ok := msg["content"].([]any); ok {
				for _, item := range contentArr {
					blk, ok := item.(map[string]any)
					if !ok {
						continue
					}
					btype := strField(blk, "type")
					switch btype {
					case "tool_use":
						name := strField(blk, "name")
						id := strField(blk, "id")
						inp, _ := blk["input"].(map[string]any)
						tp := extractTargetPath(inp, redact)
						te := ToolEvent{
							Turn:       turnIdx + 1,
							ToolName:   name,
							TargetPath: tp,
							IsRead:     isReadTool(name),
							IsWrite:    isWriteTool(name),
						}
						if id != "" {
							toolIDMap[id] = te
						}
						pendingTools = append(pendingTools, te)
					case "tool_result":
						id := strField(blk, "tool_use_id")
						isErr, _ := blk["is_error"].(bool)
						outToks := estimateAnyContent(blk["content"])
						te, exists := toolIDMap[id]
						if !exists {
							te = ToolEvent{Turn: maxInt(turnIdx, 1), ToolName: "tool_result"}
						}
						te.OutputTokens = outToks
						te.IsError = isErr || looksLikeErrorContent(blk["content"])
						if len(sess.Turns) > 0 {
							last := &sess.Turns[len(sess.Turns)-1]
							attachOrAppendTool(last, te)
						} else {
							pendingTools = append(pendingTools, te)
						}
					}
				}
			}

			if usage, ok := msg["usage"].(map[string]any); ok {
				turnIdx++
				t := Turn{
					Index:        turnIdx,
					Timestamp:    parseTS(strField(obj, "timestamp")),
					Model:        nonEmpty(model, sess.Model),
					InputTokens:  int64Field(usage, "input_tokens"),
					CacheRead:    int64Field(usage, "cache_read_input_tokens"),
					CacheWrite:   int64Field(usage, "cache_creation_input_tokens"),
					OutputTokens: int64Field(usage, "output_tokens"),
					Tools:        pendingTools,
				}
				pendingTools = nil
				sess.Turns = append(sess.Turns, t)
			}
			continue
		}

		// 2. Codex CLI format: event_msg/token_count or response_item function_call/function_call_output
		evType := strField(obj, "type")
		if evType == "event_msg" || evType == "response_item" || evType == "session_meta" {
			sess.Harness = "codex"
			payload, _ := obj["payload"].(map[string]any)
			if payload == nil {
				continue
			}
			if m := strField(payload, "model"); m != "" && sess.Model == "" {
				sess.Model = m
			}
			pType := strField(payload, "type")
			switch pType {
			case "function_call":
				name := strField(payload, "name")
				callID := strField(payload, "call_id")
				var argMap map[string]any
				_ = json.Unmarshal([]byte(strField(payload, "arguments")), &argMap)
				te := ToolEvent{
					Turn:       turnIdx + 1,
					ToolName:   name,
					TargetPath: extractTargetPath(argMap, redact),
					IsRead:     isReadTool(name),
					IsWrite:    isWriteTool(name),
				}
				if callID != "" {
					toolIDMap[callID] = te
				}
				pendingTools = append(pendingTools, te)
			case "function_call_output":
				callID := strField(payload, "call_id")
				outStr := strField(payload, "output")
				te, ok := toolIDMap[callID]
				if !ok {
					te = ToolEvent{Turn: maxInt(turnIdx, 1), ToolName: "shell"}
				}
				te.OutputTokens = tok.Estimate(outStr)
				te.IsError = looksLikeErrorString(outStr)
				if len(sess.Turns) > 0 {
					attachOrAppendTool(&sess.Turns[len(sess.Turns)-1], te)
				} else {
					pendingTools = append(pendingTools, te)
				}
			case "token_count":
				infoMap, _ := payload["info"].(map[string]any)
				if infoMap == nil {
					continue
				}
				lastUsage, _ := infoMap["last_token_usage"].(map[string]any)
				if lastUsage == nil {
					lastUsage, _ = infoMap["total_token_usage"].(map[string]any)
				}
				if lastUsage != nil {
					turnIdx++
					inTok := int64Field(lastUsage, "input_tokens")
					cached := int64Field(lastUsage, "cached_input_tokens")
					uncached := inTok - cached
					if uncached < 0 {
						uncached = 0
					}
					t := Turn{
						Index:           turnIdx,
						Timestamp:       parseTS(strField(obj, "timestamp")),
						Model:           nonEmpty(strField(payload, "model"), sess.Model),
						InputTokens:     uncached,
						CacheRead:       cached,
						OutputTokens:    int64Field(lastUsage, "output_tokens"),
						ReasoningTokens: int64Field(lastUsage, "reasoning_output_tokens"),
						Tools:           pendingTools,
					}
					pendingTools = nil
					sess.Turns = append(sess.Turns, t)
				}
			}
			continue
		}

		// 3. Gemini / Antigravity / OpenCode / OpenAI generic usage lines
		if usage, ok := obj["usageMetadata"].(map[string]any); ok {
			sess.Harness = "gemini"
			model := strField(obj, "model")
			if model != "" && sess.Model == "" {
				sess.Model = model
			}
			turnIdx++
			cached := int64Field(usage, "cachedContentTokenCount")
			prompt := int64Field(usage, "promptTokenCount")
			uncached := prompt - cached
			if uncached < 0 {
				uncached = 0
			}
			t := Turn{
				Index:           turnIdx,
				Timestamp:       parseTS(strField(obj, "timestamp")),
				Model:           nonEmpty(model, sess.Model),
				InputTokens:     uncached,
				CacheRead:       cached,
				OutputTokens:    int64Field(usage, "candidatesTokenCount"),
				ReasoningTokens: int64Field(usage, "thoughtsTokenCount"),
				Tools:           extractGenericTools(obj, turnIdx, redact),
			}
			sess.Turns = append(sess.Turns, t)
			continue
		}

		if usage, ok := obj["usage"].(map[string]any); ok {
			model := strField(obj, "model")
			if model != "" && sess.Model == "" {
				sess.Model = model
			}
			turnIdx++
			inTok := int64Field(usage, "input_tokens")
			if inTok == 0 {
				inTok = int64Field(usage, "prompt_tokens")
			}
			outTok := int64Field(usage, "output_tokens")
			if outTok == 0 {
				outTok = int64Field(usage, "completion_tokens")
			}
			cacheRead := int64Field(usage, "cache_read_input_tokens")
			if cacheRead == 0 {
				cacheRead = int64Field(usage, "cached_tokens")
			}
			cacheWrite := int64Field(usage, "cache_creation_input_tokens")
			t := Turn{
				Index:        turnIdx,
				Timestamp:    parseTS(strField(obj, "timestamp")),
				Model:        nonEmpty(model, sess.Model),
				InputTokens:  inTok,
				CacheRead:    cacheRead,
				CacheWrite:   cacheWrite,
				OutputTokens: outTok,
				Tools:        extractGenericTools(obj, turnIdx, redact),
			}
			sess.Turns = append(sess.Turns, t)
		}
	}

	finalizeSessionTotals(sess, priceIn, priceOut)
	return sess, nil
}

func finalizeSessionTotals(sess *Session, priceIn, priceOut float64) {
	if sess.Model == "" {
		sess.Model = "unknown"
	}
	for _, t := range sess.Turns {
		sess.TotalIn += t.InputTokens
		sess.CacheRead += t.CacheRead
		sess.CacheWrt += t.CacheWrite
		sess.TotalOut += t.OutputTokens
		sess.Reasoning += t.ReasoningTokens
		rates := pricing.Lookup(nonEmpty(t.Model, sess.Model), priceIn, priceOut)
		sess.CostUSD += pricing.CostUSD(rates, t.InputTokens, t.CacheRead, t.CacheWrite, t.OutputTokens, t.ReasoningTokens)
	}
}

type otlpSpanRec struct {
	startNano int64
	turn      *Turn
	tool      *ToolEvent
}

func parseOTLPGenAIJSON(raw []byte, redact bool) ([]Turn, string, string, bool) {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, "", "", false
	}
	return parseOTLPGenAIObject(root, redact)
}

func parseOTLPGenAIObject(root map[string]any, redact bool) ([]Turn, string, string, bool) {
	rsArr, ok := root["resourceSpans"].([]any)
	if !ok || len(rsArr) == 0 {
		return nil, "", "", false
	}

	harness := "otel"
	defaultModel := ""
	var recs []otlpSpanRec

	for _, rsAny := range rsArr {
		rs, ok := rsAny.(map[string]any)
		if !ok {
			continue
		}
		resAttrs := map[string]any{}
		if res, ok := rs["resource"].(map[string]any); ok {
			resAttrs = decodeOTLPAttrs(res["attributes"])
		}
		if sys := attrStr(resAttrs, "gen_ai.system", "gen_ai.provider.name", "service.name"); sys != "" && harness == "otel" {
			harness = "otel:" + sys
		}

		ssArr, _ := rs["scopeSpans"].([]any)
		for _, ssAny := range ssArr {
			ss, ok := ssAny.(map[string]any)
			if !ok {
				continue
			}
			spans, _ := ss["spans"].([]any)
			for _, spAny := range spans {
				sp, ok := spAny.(map[string]any)
				if !ok {
					continue
				}
				attrs := decodeOTLPAttrs(sp["attributes"])
				if sys := attrStr(attrs, "gen_ai.system", "gen_ai.provider.name"); sys != "" && (harness == "otel" || strings.HasPrefix(harness, "otel:")) {
					harness = "otel:" + sys
				}
				startNano := parseOTLPNano(sp["startTimeUnixNano"])
				ts := time.Time{}
				if startNano > 0 {
					ts = time.Unix(0, startNano).UTC()
				}
				isErr := isOTLPErrorStatus(sp["status"])

				// Tool span (gen_ai.tool.name or execute_tool)
				toolName := attrStr(attrs, "gen_ai.tool.name", "tool.name")
				opName := attrStr(attrs, "gen_ai.operation.name")
				if toolName != "" || opName == "execute_tool" {
					if toolName == "" {
						toolName = strField(sp, "name")
					}
					tp := attrStr(attrs, "gen_ai.tool.target_path", "code.filepath", "file.path")
					if redact && tp != "" {
						tp = filepath.Base(tp)
					}
					outTok := int(attrInt(attrs, "gen_ai.tool.output_tokens", "gen_ai.usage.tool_output_tokens"))
					if outTok == 0 {
						outTok = tok.Estimate(attrStr(attrs, "gen_ai.tool.output"))
					}
					recs = append(recs, otlpSpanRec{
						startNano: startNano,
						tool: &ToolEvent{
							ToolName:     toolName,
							TargetPath:   tp,
							IsRead:       isReadTool(toolName),
							IsWrite:      isWriteTool(toolName),
							IsError:      isErr,
							OutputTokens: outTok,
						},
					})
					continue
				}

				// Model invocation span with gen_ai.usage.* attributes
				inTok := attrInt(attrs, "gen_ai.usage.input_tokens", "gen_ai.usage.prompt_tokens")
				outTok := attrInt(attrs, "gen_ai.usage.output_tokens", "gen_ai.usage.completion_tokens")
				cacheRead := attrInt(attrs, "gen_ai.usage.cache_read_input_tokens", "gen_ai.usage.cache_read.input_tokens")
				cacheWrite := attrInt(attrs, "gen_ai.usage.cache_creation_input_tokens", "gen_ai.usage.cache_creation.input_tokens")
				reasoning := attrInt(attrs, "gen_ai.usage.reasoning_tokens")
				if inTok == 0 && outTok == 0 && cacheRead == 0 && cacheWrite == 0 {
					continue
				}
				model := attrStr(attrs, "gen_ai.response.model", "gen_ai.request.model")
				if model != "" && defaultModel == "" {
					defaultModel = model
				}
				recs = append(recs, otlpSpanRec{
					startNano: startNano,
					turn: &Turn{
						Timestamp:       ts,
						Model:           nonEmpty(model, defaultModel),
						InputTokens:     inTok,
						CacheRead:       cacheRead,
						CacheWrite:      cacheWrite,
						OutputTokens:    outTok,
						ReasoningTokens: reasoning,
					},
				})
			}
		}
	}

	if len(recs) == 0 {
		return nil, harness, defaultModel, false
	}
	sort.SliceStable(recs, func(i, j int) bool {
		return recs[i].startNano < recs[j].startNano
	})

	var turns []Turn
	var pending []ToolEvent
	for _, r := range recs {
		if r.turn != nil {
			t := *r.turn
			t.Index = len(turns) + 1
			for i := range pending {
				pending[i].Turn = t.Index
			}
			t.Tools = append(t.Tools, pending...)
			pending = nil
			turns = append(turns, t)
		} else if r.tool != nil {
			te := *r.tool
			if len(turns) > 0 {
				te.Turn = len(turns)
				turns[len(turns)-1].Tools = append(turns[len(turns)-1].Tools, te)
			} else {
				pending = append(pending, te)
			}
		}
	}
	return turns, harness, defaultModel, len(turns) > 0
}

func decodeOTLPAttrs(v any) map[string]any {
	out := map[string]any{}
	arr, ok := v.([]any)
	if !ok {
		return out
	}
	for _, item := range arr {
		kv, ok := item.(map[string]any)
		if !ok {
			continue
		}
		k := strField(kv, "key")
		if k == "" {
			continue
		}
		valObj, ok := kv["value"].(map[string]any)
		if !ok {
			continue
		}
		if s, ok := valObj["stringValue"].(string); ok {
			out[k] = s
		} else if iv, ok := valObj["intValue"]; ok {
			out[k] = iv
		} else if dv, ok := valObj["doubleValue"]; ok {
			out[k] = dv
		} else if bv, ok := valObj["boolValue"]; ok {
			out[k] = bv
		}
	}
	return out
}

func attrStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func attrInt(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		raw, exists := m[k]
		if !exists {
			continue
		}
		switch v := raw.(type) {
		case float64:
			return int64(v)
		case int64:
			return v
		case int:
			return int64(v)
		case string:
			if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
				return n
			}
		}
	}
	return 0
}

func parseOTLPNano(v any) int64 {
	switch x := v.(type) {
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	case float64:
		return int64(x)
	case int64:
		return x
	default:
		return 0
	}
}

func isOTLPErrorStatus(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	switch c := m["code"].(type) {
	case float64:
		return int(c) == 2
	case string:
		return strings.Contains(strings.ToUpper(c), "ERROR")
	default:
		return false
	}
}

// ScanDirectory recursively scans a directory of JSONL session transcripts within the last `days` days.
func ScanDirectory(root string, days int, redact bool, priceIn, priceOut float64) ([]*Session, error) {
	cutoff := time.Time{}
	if days > 0 {
		cutoff = time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	}
	var sessions []*Session
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			base := d.Name()
			if base == ".git" || base == "node_modules" || base == "target" {
				return filepath.SkipDir
			}
			return nil
		}
		low := strings.ToLower(d.Name())
		if !strings.HasSuffix(low, ".jsonl") && !strings.HasSuffix(low, ".ndjson") && !strings.HasSuffix(low, ".json") {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		if !cutoff.IsZero() && info.ModTime().Before(cutoff) {
			return nil
		}
		if info.Size() == 0 || info.Size() > 50*1024*1024 {
			return nil
		}
		s, perr := ParseSessionFile(p, redact, priceIn, priceOut)
		if perr == nil && len(s.Turns) > 0 {
			sessions = append(sessions, s)
		}
		return nil
	})
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].CostUSD > sessions[j].CostUSD
	})
	return sessions, err
}

func extractGenericTools(obj map[string]any, turn int, redact bool) []ToolEvent {
	arr, ok := obj["tools"].([]any)
	if !ok {
		return nil
	}
	var out []ToolEvent
	for _, it := range arr {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		name := strField(m, "name")
		tp := strField(m, "path")
		if redact && tp != "" {
			tp = filepath.Base(tp)
		}
		outTok := int(int64Field(m, "output_tokens"))
		if outTok == 0 {
			outTok = tok.Estimate(strField(m, "output"))
		}
		isErr, _ := m["is_error"].(bool)
		out = append(out, ToolEvent{
			Turn:         turn,
			ToolName:     name,
			TargetPath:   tp,
			IsRead:       isReadTool(name),
			IsWrite:      isWriteTool(name),
			IsError:      isErr,
			OutputTokens: outTok,
		})
	}
	return out
}

func attachOrAppendTool(turn *Turn, te ToolEvent) {
	for i := range turn.Tools {
		if turn.Tools[i].ToolName == te.ToolName && turn.Tools[i].TargetPath == te.TargetPath && turn.Tools[i].OutputTokens == 0 {
			turn.Tools[i].OutputTokens = te.OutputTokens
			turn.Tools[i].IsError = turn.Tools[i].IsError || te.IsError
			return
		}
	}
	turn.Tools = append(turn.Tools, te)
}

func extractTargetPath(m map[string]any, redact bool) string {
	if m == nil {
		return ""
	}
	for _, k := range []string{"file_path", "path", "Path", "target_file", "filename"} {
		if v := strField(m, k); v != "" {
			if redact {
				return filepath.Base(v)
			}
			return v
		}
	}
	return ""
}

func isReadTool(name string) bool {
	low := strings.ToLower(name)
	return low == "read" || low == "read_file" || low == "view_file" || low == "cat"
}

func isWriteTool(name string) bool {
	low := strings.ToLower(name)
	return strings.Contains(low, "edit") || strings.Contains(low, "write") || strings.Contains(low, "patch")
}

func estimateAnyContent(v any) int {
	switch x := v.(type) {
	case string:
		return tok.Estimate(x)
	case []any:
		sum := 0
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				sum += tok.Estimate(strField(m, "text"))
			}
		}
		return sum
	default:
		return tok.EstimateJSON(v)
	}
}

func looksLikeErrorContent(v any) bool {
	if s, ok := v.(string); ok {
		return looksLikeErrorString(s)
	}
	return false
}

func looksLikeErrorString(s string) bool {
	low := strings.ToLower(s)
	return strings.Contains(low, "exit code 1") ||
		strings.Contains(low, "exited with code 1") ||
		strings.Contains(low, "command failed") ||
		strings.Contains(low, "error:")
}

func strField(m map[string]any, k string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return ""
}

func int64Field(m map[string]any, k string) int64 {
	switch v := m[k].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	default:
		return 0
	}
}

func parseTS(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Time{}
}

func nonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
