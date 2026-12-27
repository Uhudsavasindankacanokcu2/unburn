package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Uhudsavasindankacanokcu2/unburn/internal/tok"
)

// ExtractedSkill describes one heavy Markdown section extracted into a progressive SKILL.md.
type ExtractedSkill struct {
	Slug        string `json:"slug"`
	Heading     string `json:"heading"`
	SkillPath   string `json:"skill_path"`
	Tokens      int    `json:"tokens"`
	Description string `json:"description"`
	Content     string `json:"-"`
}

// SplitResult summarizes the token savings of splitting an oversized CLAUDE.md/AGENTS.md into progressive skills.
type SplitResult struct {
	SourceFile   string           `json:"source_file"`
	OutDir       string           `json:"out_dir"`
	MinTokens    int              `json:"min_tokens"`
	BeforeTokens int              `json:"before_tokens"`
	AfterTokens  int              `json:"after_tokens"`
	SavedPerTurn int              `json:"saved_per_turn"`
	Saved40Turns int              `json:"saved_40_turns"`
	Written      bool             `json:"written"`
	SlimRoot     string           `json:"-"`
	Extracted    []ExtractedSkill `json:"extracted_skills"`
	KeptSections []string         `json:"kept_sections"`
}

type mdSection struct {
	heading string
	body    string
	tokens  int
}

// SplitRules parses a Markdown rule file (CLAUDE.md, AGENTS.md, GEMINI.md), keeps preamble
// and lightweight sections (< minTokens) in the root file, and extracts heavy domain sections
// (>= minTokens) into progressive <outDir>/<slug>/SKILL.md files with YAML frontmatter.
func SplitRules(filePath, outDir string, minTokens int, write bool) (*SplitResult, error) {
	rawBytes, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	if minTokens <= 0 {
		minTokens = 250
	}
	if strings.TrimSpace(outDir) == "" {
		outDir = filepath.Join(filepath.Dir(filePath), ".agents", "skills")
	}

	raw := string(rawBytes)
	beforeTok := tok.Estimate(raw)
	preamble, sections := parseMarkdownH2Sections(raw)

	var kept []mdSection
	var extracted []ExtractedSkill
	usedSlugs := make(map[string]int)

	for _, sec := range sections {
		if sec.tokens >= minTokens && !isCoreInvariantHeading(sec.heading) {
			slug := slugifyHeading(sec.heading)
			if slug == "" {
				slug = "section"
			}
			usedSlugs[slug]++
			if usedSlugs[slug] > 1 {
				slug = fmt.Sprintf("%s-%d", slug, usedSlugs[slug])
			}
			desc := firstSummarySentence(sec.body, sec.heading)
			skillPath := filepath.Join(outDir, slug, "SKILL.md")
			skillContent := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n# %s\n\n%s\n",
				slug, escapeYAMLString(desc), sec.heading, strings.TrimSpace(sec.body))
			extracted = append(extracted, ExtractedSkill{
				Slug:        slug,
				Heading:     sec.heading,
				SkillPath:   filepath.ToSlash(skillPath),
				Tokens:      sec.tokens,
				Description: desc,
				Content:     skillContent,
			})
		} else {
			kept = append(kept, sec)
		}
	}

	var slim strings.Builder
	if strings.TrimSpace(preamble) != "" {
		slim.WriteString(strings.TrimRight(preamble, "\n"))
		slim.WriteString("\n")
	}
	var keptTitles []string
	for _, sec := range kept {
		keptTitles = append(keptTitles, sec.heading)
		if slim.Len() > 0 {
			slim.WriteString("\n")
		}
		slim.WriteString("## ")
		slim.WriteString(sec.heading)
		slim.WriteString("\n\n")
		slim.WriteString(strings.TrimSpace(sec.body))
		slim.WriteString("\n")
	}
	if len(extracted) > 0 {
		if slim.Len() > 0 {
			slim.WriteString("\n")
		}
		slim.WriteString("## Progressive Skills\n\n")
		slim.WriteString("Load on demand only when the task touches these areas:\n\n")
		for _, sk := range extracted {
			relPath := sk.SkillPath
			if r, rerr := filepath.Rel(filepath.Dir(filePath), sk.SkillPath); rerr == nil && !strings.HasPrefix(r, "..") {
				relPath = filepath.ToSlash(r)
			}
			slim.WriteString(fmt.Sprintf("- `%s` (`%s`): %s\n", sk.Slug, relPath, sk.Description))
		}
	}

	slimStr := slim.String()
	afterTok := tok.Estimate(slimStr)
	savedPerTurn := beforeTok - afterTok
	if savedPerTurn < 0 {
		savedPerTurn = 0
	}

	res := &SplitResult{
		SourceFile:   filepath.ToSlash(filePath),
		OutDir:       filepath.ToSlash(outDir),
		MinTokens:    minTokens,
		BeforeTokens: beforeTok,
		AfterTokens:  afterTok,
		SavedPerTurn: savedPerTurn,
		Saved40Turns: savedPerTurn * 40,
		Written:      false,
		SlimRoot:     slimStr,
		Extracted:    extracted,
		KeptSections: keptTitles,
	}

	if write && len(extracted) > 0 {
		for _, sk := range extracted {
			dir := filepath.Dir(sk.SkillPath)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(sk.SkillPath, []byte(sk.Content), 0o644); err != nil {
				return nil, err
			}
		}
		if err := os.WriteFile(filePath, []byte(slimStr), 0o644); err != nil {
			return nil, err
		}
		res.Written = true
	}

	return res, nil
}

// FormatSplitText renders a human-readable progressive split summary.
func FormatSplitText(res *SplitResult) string {
	var sb strings.Builder
	mode := "dry-run (pass --write to apply)"
	if res.Written {
		mode = "written"
	}
	fmt.Fprintf(&sb, "unburn split  source=%s  mode=%s\n", res.SourceFile, mode)
	fmt.Fprintf(&sb, "  before=%d tok/turn  after=%d tok/turn  saved=%d tok/turn (%d tok over 40 turns)\n",
		res.BeforeTokens, res.AfterTokens, res.SavedPerTurn, res.Saved40Turns)
	if len(res.Extracted) == 0 {
		fmt.Fprintf(&sb, "\nno sections exceeded --min-tokens %d; file is already compact.\n", res.MinTokens)
		return sb.String()
	}
	sb.WriteString("\nExtracted progressive skills:\n")
	for _, sk := range res.Extracted {
		fmt.Fprintf(&sb, "  - %-28s  %4d tok  -> %s\n", sk.Slug, sk.Tokens, sk.SkillPath)
	}
	if len(res.KeptSections) > 0 {
		fmt.Fprintf(&sb, "\nKept inline (%d): %s\n", len(res.KeptSections), strings.Join(res.KeptSections, ", "))
	}
	return sb.String()
}

func parseMarkdownH2Sections(raw string) (string, []mdSection) {
	lines := strings.Split(raw, "\n")
	var preLines []string
	var sections []mdSection
	var curHeading string
	var curBody []string
	inFence := false
	fenceChar := byte(0)

	flush := func() {
		if curHeading != "" {
			body := strings.Join(curBody, "\n")
			full := "## " + curHeading + "\n" + body
			sections = append(sections, mdSection{
				heading: curHeading,
				body:    body,
				tokens:  tok.Estimate(full),
			})
			curHeading = ""
			curBody = nil
		}
	}

	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			ch := trim[0]
			if !inFence {
				inFence = true
				fenceChar = ch
			} else if ch == fenceChar {
				inFence = false
			}
		}
		if !inFence && strings.HasPrefix(line, "## ") {
			flush()
			curHeading = strings.TrimSpace(strings.TrimPrefix(line, "## "))
			continue
		}
		if curHeading == "" {
			preLines = append(preLines, line)
		} else {
			curBody = append(curBody, line)
		}
	}
	flush()
	return strings.Join(preLines, "\n"), sections
}

func isCoreInvariantHeading(h string) bool {
	low := strings.ToLower(strings.TrimSpace(h))
	return low == "progressive skills" || low == "overview" || low == "core rules"
}

func slugifyHeading(h string) string {
	var out strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(h) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			out.WriteRune(r)
			prevDash = false
		} else if !prevDash && out.Len() > 0 {
			out.WriteByte('-')
			prevDash = true
		}
		if out.Len() >= 40 {
			break
		}
	}
	return strings.Trim(out.String(), "-")
}

func firstSummarySentence(body, fallback string) string {
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "```") || strings.HasPrefix(t, "|") {
			continue
		}
		t = strings.TrimLeft(t, "-*0123456789. ")
		if t == "" {
			continue
		}
		if len(t) > 120 {
			t = t[:117] + "..."
		}
		return t
	}
	return "On-demand guidance for " + fallback
}

func escapeYAMLString(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}
