package autopsy

import (
	"fmt"
	"sort"

	"github.com/Uhudsavasindankacanokcu2/unburn/internal/ingest"
	"github.com/Uhudsavasindankacanokcu2/unburn/internal/pricing"
)

// CompoundingBomb captures one tool output's O(N^2) downstream context tax across remaining turns.
type CompoundingBomb struct {
	Turn             int     `json:"turn"`
	ToolName         string  `json:"tool_name"`
	TargetPath       string  `json:"target_path,omitempty"`
	PayloadTokens    int     `json:"payload_tokens"`
	RemainingTurns   int     `json:"remaining_turns"`
	CompoundedTokens int64   `json:"compounded_tokens"`
	CompoundedUSD    float64 `json:"compounded_usd"`
}

// Finding represents a deterministic trajectory token-waste diagnosis.
type Finding struct {
	RuleID       string  `json:"rule_id"`
	Severity     string  `json:"severity"`
	Turn         int     `json:"turn"`
	Title        string  `json:"title"`
	Detail       string  `json:"detail"`
	WastedTokens int64   `json:"wasted_tokens"`
	WastedUSD    float64 `json:"wasted_usd"`
}

// Report summarizes an offline session trajectory autopsy.
type Report struct {
	Path              string            `json:"path"`
	Harness           string            `json:"harness"`
	Model             string            `json:"model"`
	TotalTurns        int               `json:"total_turns"`
	TotalInput        int64             `json:"total_input_tokens"`
	TotalCacheRead    int64             `json:"total_cache_read_tokens"`
	TotalCacheWrite   int64             `json:"total_cache_write_tokens"`
	TotalOutput       int64             `json:"total_output_tokens"`
	CacheHitRatioPct  float64           `json:"cache_hit_ratio_pct"`
	TotalCostUSD      float64           `json:"total_cost_usd"`
	CompoundingBombs  []CompoundingBomb `json:"compounding_bombs"`
	Findings          []Finding         `json:"findings"`
}

// Analyze inspects a parsed Session for O(N^2) compounding context bombs, prompt-cache busts,
// redundant file re-reads, unbounded tool output floods, and retry/edit thrash loops.
func Analyze(sess *ingest.Session, priceIn, priceOut float64) *Report {
	rates := pricing.Lookup(sess.Model, priceIn, priceOut)
	totalTurns := len(sess.Turns)

	denom := sess.TotalIn + sess.CacheRead + sess.CacheWrt
	cacheHitPct := 0.0
	if denom > 0 {
		cacheHitPct = (float64(sess.CacheRead) / float64(denom)) * 100.0
	}

	rep := &Report{
		Path:             sess.Path,
		Harness:          sess.Harness,
		Model:            sess.Model,
		TotalTurns:       totalTurns,
		TotalInput:       sess.TotalIn,
		TotalCacheRead:   sess.CacheRead,
		TotalCacheWrite:  sess.CacheWrt,
		TotalOutput:      sess.TotalOut,
		CacheHitRatioPct: cacheHitPct,
		TotalCostUSD:     sess.CostUSD,
	}

	// 1. O(N^2) Compounding Turn-Tax & BURN-FLOOD
	for _, t := range sess.Turns {
		rem := totalTurns - t.Index
		if rem < 0 {
			rem = 0
		}
		for _, te := range t.Tools {
			if te.OutputTokens >= 1_000 && rem > 0 {
				comp := int64(te.OutputTokens) * int64(rem)
				usd := (float64(comp) / 1_000_000.0) * rates.CacheRead
				rep.CompoundingBombs = append(rep.CompoundingBombs, CompoundingBomb{
					Turn:             t.Index,
					ToolName:         te.ToolName,
					TargetPath:       te.TargetPath,
					PayloadTokens:    te.OutputTokens,
					RemainingTurns:   rem,
					CompoundedTokens: comp,
					CompoundedUSD:    usd,
				})
			}
			if te.OutputTokens >= 10_000 {
				comp := int64(te.OutputTokens) * int64(maxInt(rem, 1))
				usd := (float64(comp) / 1_000_000.0) * rates.CacheRead
				rep.Findings = append(rep.Findings, Finding{
					RuleID:       "BURN-FLOOD",
					Severity:     "high",
					Turn:         t.Index,
					Title:        "Unbounded tool output flood",
					Detail:       fmt.Sprintf("turn %d %s dumped %d tokens into history (%d turns remaining -> %d compounded tokens)", t.Index, te.ToolName, te.OutputTokens, rem, comp),
					WastedTokens: comp,
					WastedUSD:    usd,
				})
			}
		}
	}

	sort.Slice(rep.CompoundingBombs, func(i, j int) bool {
		return rep.CompoundingBombs[i].CompoundedTokens > rep.CompoundingBombs[j].CompoundedTokens
	})
	if len(rep.CompoundingBombs) > 10 {
		rep.CompoundingBombs = rep.CompoundingBombs[:10]
	}

	// 2. BURN-CACHE-BUST: mid-session cache_read collapses > 70% while uncached/cache_write spikes
	for i := 1; i < len(sess.Turns); i++ {
		prev := sess.Turns[i-1]
		cur := sess.Turns[i]
		if prev.CacheRead >= 4_000 && cur.CacheRead < (prev.CacheRead*3)/10 {
			rebuilt := cur.CacheWrite + cur.InputTokens
			if rebuilt >= 4_000 {
				wastedUSD := (float64(cur.CacheWrite)/1_000_000.0)*rates.CacheWrite +
					(float64(cur.InputTokens)/1_000_000.0)*rates.Input
				rep.Findings = append(rep.Findings, Finding{
					RuleID:       "BURN-CACHE-BUST",
					Severity:     "high",
					Turn:         cur.Index,
					Title:        "Prompt-cache prefix bust detected",
					Detail:       fmt.Sprintf("turn %d cache_read dropped %d -> %d while cache_write/uncached jumped to %d tokens", cur.Index, prev.CacheRead, cur.CacheRead, rebuilt),
					WastedTokens: rebuilt,
					WastedUSD:    wastedUSD,
				})
			}
		}
	}

	// 3. BURN-REREAD: identical unchanged file read >= 3 times without an intervening write
	type readStat struct {
		count     int
		firstTurn int
		tokens    int64
	}
	readTracker := make(map[string]*readStat)
	rereadReported := make(map[string]bool)

	for _, t := range sess.Turns {
		for _, te := range t.Tools {
			if te.TargetPath == "" {
				continue
			}
			if te.IsWrite {
				delete(readTracker, te.TargetPath)
				continue
			}
			if te.IsRead {
				st := readTracker[te.TargetPath]
				if st == nil {
					st = &readStat{firstTurn: t.Index}
					readTracker[te.TargetPath] = st
				}
				st.count++
				st.tokens += int64(maxInt(te.OutputTokens, 500))
				if st.count >= 3 && !rereadReported[te.TargetPath] {
					rereadReported[te.TargetPath] = true
				}
			}
		}
	}
	for path, st := range readTracker {
		if st.count >= 3 {
			wasted := (st.tokens * int64(st.count-1)) / int64(st.count)
			usd := (float64(wasted) / 1_000_000.0) * rates.Input
			rep.Findings = append(rep.Findings, Finding{
				RuleID:       "BURN-REREAD",
				Severity:     "medium",
				Turn:         st.firstTurn,
				Title:        "Redundant unchanged file re-read loop",
				Detail:       fmt.Sprintf("%s was read %d times without intervening edits (~%d redundant tokens)", path, st.count, wasted),
				WastedTokens: wasted,
				WastedUSD:    usd,
			})
		}
	}

	// 4. BURN-THRASH: >= 4 consecutive failed tool executions
	errStreak := 0
	streakStart := 0
	var streakTokens int64
	for _, t := range sess.Turns {
		turnHadErr := false
		for _, te := range t.Tools {
			if te.IsError {
				turnHadErr = true
				streakTokens += int64(maxInt(te.OutputTokens, 400))
			}
		}
		if turnHadErr {
			if errStreak == 0 {
				streakStart = t.Index
			}
			errStreak++
		} else {
			if errStreak >= 4 {
				rep.Findings = append(rep.Findings, Finding{
					RuleID:       "BURN-THRASH",
					Severity:     "high",
					Turn:         streakStart,
					Title:        "Consecutive error retry spin loop",
					Detail:       fmt.Sprintf("%d consecutive failing turns starting at turn %d", errStreak, streakStart),
					WastedTokens: streakTokens,
					WastedUSD:    (float64(streakTokens) / 1_000_000.0) * rates.Input,
				})
			}
			errStreak = 0
			streakTokens = 0
		}
	}
	if errStreak >= 4 {
		rep.Findings = append(rep.Findings, Finding{
			RuleID:       "BURN-THRASH",
			Severity:     "high",
			Turn:         streakStart,
			Title:        "Consecutive error retry spin loop",
			Detail:       fmt.Sprintf("%d consecutive failing turns starting at turn %d", errStreak, streakStart),
			WastedTokens: streakTokens,
			WastedUSD:    (float64(streakTokens) / 1_000_000.0) * rates.Input,
		})
	}

	return rep
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
