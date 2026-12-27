package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuditDetectsVolatileAndMissingIgnore(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("Timestamp: $(date -u)\nBe concise.\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "target"), 0o755)

	rep, err := Audit(dir, false, 4000)
	if err != nil {
		t.Fatal(err)
	}
	gotVol, gotIgn := false, false
	for _, f := range rep.Findings {
		if f.RuleID == "BURN-VOLATILE-PROMPT" {
			gotVol = true
		}
		if f.RuleID == "BURN-MISSING-IGNORE" {
			gotIgn = true
		}
	}
	if !gotVol || !gotIgn {
		t.Fatalf("expected BURN-VOLATILE-PROMPT and BURN-MISSING-IGNORE, got %+v", rep.Findings)
	}
}
