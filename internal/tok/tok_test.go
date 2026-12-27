package tok

import "testing"

func TestEstimateProseVsHighEntropy(t *testing.T) {
	prose := "The quick brown fox jumps over the lazy dog while checking cache hit rates."
	b64 := "ZXlKaGJHY2lPaUpJVXpJMU5pSXNJblI1Y0NJNklrcFhWQ0o5LmV5SnpkV0lpT2lJeE1qTTBOU0o5"
	pt := Estimate(prose)
	bt := Estimate(b64)
	if pt < 10 || pt > 25 {
		t.Fatalf("unexpected prose token count: %d", pt)
	}
	if bt <= pt {
		t.Fatalf("high-entropy base64 (%d) should cost more tokens than same-length prose (%d)", bt, pt)
	}
}

func TestEstimateJSON(t *testing.T) {
	n := EstimateJSON(map[string]any{
		"name":        "read_file",
		"description": "Read a file from disk",
		"parameters":  map[string]any{"path": "string"},
	})
	if n < 15 {
		t.Fatalf("expected >= 15 JSON tokens, got %d", n)
	}
}
