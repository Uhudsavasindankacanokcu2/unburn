package autopsy

import (
	"testing"

	"github.com/Uhudsavasindankacanokcu2/unburn/internal/ingest"
)

func TestAnalyzeDetectsCompoundingAndCacheBust(t *testing.T) {
	sess := &ingest.Session{
		Path:  "test.jsonl",
		Model: "claude-sonnet-4-5",
		Turns: []ingest.Turn{
			{
				Index:     1,
				CacheRead: 20000,
				Tools:     []ingest.ToolEvent{{Turn: 1, ToolName: "Bash", OutputTokens: 12000}},
			},
			{
				Index:      2,
				CacheRead:  1200,
				CacheWrite: 22000,
			},
			{Index: 3},
			{Index: 4},
		},
	}
	rep := Analyze(sess, 0, 0)
	if len(rep.CompoundingBombs) != 1 || rep.CompoundingBombs[0].CompoundedTokens != 36000 {
		t.Fatalf("unexpected compounding bombs: %+v", rep.CompoundingBombs)
	}
	foundFlood, foundBust := false, false
	for _, f := range rep.Findings {
		if f.RuleID == "BURN-FLOOD" {
			foundFlood = true
		}
		if f.RuleID == "BURN-CACHE-BUST" {
			foundBust = true
		}
	}
	if !foundFlood || !foundBust {
		t.Fatalf("expected BURN-FLOOD and BURN-CACHE-BUST, got %+v", rep.Findings)
	}
}
