package pricing

import "strings"

// Rates are USD per 1,000,000 tokens.
type Rates struct {
	Model      string  `json:"model"`
	Input      float64 `json:"input_per_1m"`
	CacheRead  float64 `json:"cache_read_per_1m"`
	CacheWrite float64 `json:"cache_write_per_1m"`
	Output     float64 `json:"output_per_1m"`
	Reasoning  float64 `json:"reasoning_per_1m"`
}

var table = []struct {
	needle string
	rates  Rates
}{
	{"claude-opus", Rates{"claude-opus", 15.00, 1.50, 18.75, 75.00, 75.00}},
	{"claude-sonnet", Rates{"claude-sonnet", 3.00, 0.30, 3.75, 15.00, 15.00}},
	{"claude-haiku", Rates{"claude-haiku", 0.80, 0.08, 1.00, 4.00, 4.00}},
	{"opus", Rates{"claude-opus", 15.00, 1.50, 18.75, 75.00, 75.00}},
	{"sonnet", Rates{"claude-sonnet", 3.00, 0.30, 3.75, 15.00, 15.00}},
	{"haiku", Rates{"claude-haiku", 0.80, 0.08, 1.00, 4.00, 4.00}},
	{"gpt-5", Rates{"gpt-5", 1.25, 0.125, 1.25, 10.00, 10.00}},
	{"codex", Rates{"codex", 1.50, 0.15, 1.50, 10.00, 10.00}},
	{"o3", Rates{"o3", 2.00, 0.50, 2.00, 8.00, 8.00}},
	{"o4", Rates{"o4-mini", 1.10, 0.275, 1.10, 4.40, 4.40}},
	{"gpt-4.1", Rates{"gpt-4.1", 2.00, 0.50, 2.00, 8.00, 8.00}},
	{"gpt-4o", Rates{"gpt-4o", 2.50, 1.25, 2.50, 10.00, 10.00}},
	{"gemini-2.5-pro", Rates{"gemini-2.5-pro", 1.25, 0.31, 1.25, 10.00, 10.00}},
	{"gemini-3", Rates{"gemini-3", 1.25, 0.31, 1.25, 10.00, 10.00}},
	{"flash", Rates{"gemini-flash", 0.30, 0.075, 0.30, 2.50, 2.50}},
	{"pro", Rates{"gemini-pro", 1.25, 0.31, 1.25, 10.00, 10.00}},
	{"deepseek-reasoner", Rates{"deepseek-reasoner", 0.55, 0.14, 0.55, 2.19, 2.19}},
	{"deepseek", Rates{"deepseek-chat", 0.27, 0.07, 0.27, 1.10, 1.10}},
}

// DefaultRates returns a conservative fallback rate if the model is unknown.
var DefaultRates = Rates{
	Model:      "default",
	Input:      3.00,
	CacheRead:  0.30,
	CacheWrite: 3.75,
	Output:     15.00,
	Reasoning:  15.00,
}

// Lookup returns built-in offline rates for a model identifier, applying any explicit CLI overrides.
func Lookup(model string, overrideIn, overrideOut float64) Rates {
	low := strings.ToLower(strings.TrimSpace(model))
	r := DefaultRates
	for _, entry := range table {
		if strings.Contains(low, entry.needle) {
			r = entry.rates
			break
		}
	}
	if overrideIn > 0 {
		r.Input = overrideIn
		r.CacheRead = overrideIn * 0.10
		r.CacheWrite = overrideIn * 1.25
	}
	if overrideOut > 0 {
		r.Output = overrideOut
		r.Reasoning = overrideOut
	}
	return r
}

// CostUSD calculates the dollar cost for a set of token counts.
func CostUSD(r Rates, input, cacheRead, cacheWrite, output, reasoning int64) float64 {
	const m = 1_000_000.0
	return (float64(input)/m)*r.Input +
		(float64(cacheRead)/m)*r.CacheRead +
		(float64(cacheWrite)/m)*r.CacheWrite +
		(float64(output)/m)*r.Output +
		(float64(reasoning)/m)*r.Reasoning
}
