package tok

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Estimate approximates o200k/cl100k subword token counts without external BPE tables.
// Unlike naive len/4 estimates, it accounts for camelCase/snake_case splits, JSON structural
// tokens, multibyte UTF-8 scripts, and high-entropy hex/base64 strings (~2.2 chars/token).
func Estimate(text string) int {
	if text == "" {
		return 0
	}
	total := 0
	i := 0
	n := len(text)

	for i < n {
		r, _ := utf8.DecodeRuneInString(text[i:])
		if unicode.IsSpace(r) {
			runStart := i
			for i < n {
				nr, ns := utf8.DecodeRuneInString(text[i:])
				if !unicode.IsSpace(nr) {
					break
				}
				i += ns
			}
			// Short whitespace merges into neighbors; long indentation runs cost ~1 token per 4 spaces.
			wsLen := i - runStart
			if wsLen > 3 {
				total += (wsLen + 3) / 4
			}
			continue
		}

		// Non-ASCII (CJK, Cyrillic, emoji, accented scripts) averages ~1.5 tokens per rune
		if r > 127 {
			runes := 0
			for i < n {
				nr, ns := utf8.DecodeRuneInString(text[i:])
				if nr <= 127 {
					break
				}
				runes++
				i += ns
			}
			total += (runes*3 + 1) / 2
			continue
		}

		// Punctuation / JSON syntax tokens
		if !isWordByte(text[i]) {
			pStart := i
			for i < n && text[i] < 128 && !isWordByte(text[i]) && !unicode.IsSpace(rune(text[i])) {
				i++
			}
			pLen := i - pStart
			// Adjacent punctuation like `": "` or `[{"` typically merges ~2 chars per token
			total += (pLen + 1) / 2
			continue
		}

		// Alphanumeric / identifier / hex / base64 run
		wStart := i
		for i < n && text[i] < 128 && isWordByte(text[i]) {
			i++
		}
		word := text[wStart:i]
		total += estimateWord(word)
	}

	if total == 0 && strings.TrimSpace(text) != "" {
		return 1
	}
	return total
}

// EstimateJSON marshals v and estimates its token cost as serialized JSON.
func EstimateJSON(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return Estimate(string(b))
}

func isWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') ||
		(b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9') ||
		b == '_' || b == '-' || b == '+' || b == '/'
}

func estimateWord(w string) int {
	n := len(w)
	if n == 0 {
		return 0
	}
	if n <= 4 {
		return 1
	}

	// Pure numeric runs tokenize in 3-digit chunks in o200k/cl100k
	if isAllDigits(w) {
		return (n + 2) / 3
	}

	// High-entropy hex or base64 blobs split heavily (~2.2 chars/token)
	if n >= 16 && (isHexLike(w) || isHighEntropyBase64(w)) {
		return (n*10 + 21) / 22
	}

	// Split snake_case / kebab-case / paths and camelCase sub-segments
	parts := 0
	curLen := 0
	for i := 0; i < n; i++ {
		b := w[i]
		if b == '_' || b == '-' || b == '/' || b == '+' {
			if curLen > 0 {
				parts += (curLen + 4) / 5
				curLen = 0
			}
			parts++
			continue
		}
		if i > 0 && b >= 'A' && b <= 'Z' && w[i-1] >= 'a' && w[i-1] <= 'z' {
			if curLen > 0 {
				parts += (curLen + 4) / 5
				curLen = 0
			}
		}
		curLen++
	}
	if curLen > 0 {
		parts += (curLen + 4) / 5
	}
	if parts < 1 {
		return 1
	}
	return parts
}

func isAllDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isHexLike(s string) bool {
	start := 0
	if len(s) > 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		start = 2
	}
	digits := 0
	for i := start; i < len(s); i++ {
		c := s[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
		if c >= '0' && c <= '9' {
			digits++
		}
	}
	return digits > 0
}

func isHighEntropyBase64(s string) bool {
	if len(s) < 24 {
		return false
	}
	var upper, lower, digit int
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z':
			upper++
		case c >= 'a' && c <= 'z':
			lower++
		case c >= '0' && c <= '9':
			digit++
		}
	}
	// Mixed case + digits without hyphens/underscores behaves like random tokens/base64
	return upper >= 4 && lower >= 4 && digit >= 3 && !strings.Contains(s, "_") && !strings.Contains(s, "-")
}
