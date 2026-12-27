<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg" />
    <source media="(prefers-color-scheme: light)" srcset="assets/logo-light.svg" />
    <img alt="unburn" src="assets/logo-dark.svg" width="420" />
  </picture>
</p>

<p align="center">
  <a href="https://github.com/Uhudsavasindankacanokcu2/unburn/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/Uhudsavasindankacanokcu2/unburn/actions/workflows/ci.yml/badge.svg" /></a>
  <a href="https://github.com/Uhudsavasindankacanokcu2/unburn/releases"><img alt="Release" src="https://img.shields.io/github/v/release/Uhudsavasindankacanokcu2/unburn" /></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue.svg" /></a>
  <a href="https://github.com/sponsors/Uhudsavasindankacanokcu2"><img alt="Sponsor" src="https://img.shields.io/badge/Sponsor-%E2%9D%A4-ea4aaa" /></a>
</p>

# unburn

Single-binary, zero-dependency Go engine for offline AI agent token FinOps, `O(N^2)` compounding turn-tax autopsies, OpenTelemetry GenAI (`gen_ai.usage.*`) OTLP trace ingestion, prompt-cache prefix-bust detection, progressive `SKILL.md` splitting, and live stdio MCP `tools/list` schema profiling.

Raw token counters only tell you *how much* a session cost. `unburn` tells you *why*: which early `npm test` or `cat` output sat in context for 40 subsequent turns (`payload_tokens * remaining_turns`), which exact turn invalidated your prompt cache (`BURN-CACHE-BUST`), which unchanged files were re-read four times (`BURN-REREAD`), which oversized `CLAUDE.md`/`AGENTS.md` sections belong in on-demand `SKILL.md` files (`unburn split`), and which MCP server's `tools/list` JSON schema quietly adds thousands of tokens to every single request. Everything runs 100% locally with zero network calls.

<p align="center">
  <img alt="unburn terminal showcase" src="assets/terminal.svg" width="800" />
</p>

## Install

Homebrew:

```bash
brew install Uhudsavasindankacanokcu2/tap/unburn
```

From source (Go 1.24+, zero external dependencies):

```bash
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ~/.local/bin/unburn ./cmd/unburn
```

## Commands

```text
unburn workspace [dir] [--probe-mcp] [--max-always-on-tokens 4000] [--fail-on low|medium|high] [--format text|json|sarif]
unburn autopsy <session.jsonl|otlp.json> [--redact] [--price-in USD] [--price-out USD] [--format text|json|sarif]
unburn stats [--dir PATH] [--days 30] [--redact] [--price-in USD] [--price-out USD] [--json]
unburn html [--dir PATH] [--workspace .] [-o unburn.html]
unburn fix-ignore [dir] [--write]
unburn split <CLAUDE.md|AGENTS.md> [--out-dir .agents/skills] [--min-tokens 250] [--write] [--json]
unburn mcp [--dir .]
unburn selftest
unburn bench
```

## Rules

Workspace context & MCP rules (`unburn workspace`):
- `BURN-ALWAYS-ON`: Unconditional `CLAUDE.md`/`AGENTS.md`/`GEMINI.md`/`.cursorrules` exceeding per-turn token budget
- `BURN-MCP-SCHEMA`: Probed stdio MCP server `tools/list` JSON schema exceeding 8,000 tok/turn (or 15,000 tok/turn combined)
- `BURN-VOLATILE-PROMPT`: Dynamic timestamp/UUID markers (`$(date)`, `{{now}}`, `uuidgen`) in always-on rule files that bust KV prompt caching
- `BURN-MISSING-IGNORE`: Heavy build/dependency directories (`node_modules`, `target`, `dist`, `.next`, `vendor`) lacking `.claudeignore`/`.cursorignore`
- `BURN-DUP-SKILL`: Duplicate `SKILL.md` content or colliding skill names across discovery paths

Session trajectory rules (`unburn autopsy`):
- `BURN-CACHE-BUST`: Mid-session > 70% drop in `cache_read_tokens` accompanied by a >= 4,000-token `cache_write`/uncached spike
- `BURN-REREAD`: Same unchanged file path read >= 3 times without an intervening edit
- `BURN-FLOOD`: Single tool output >= 10,000 tokens compounding across remaining turns
- `BURN-THRASH`: >= 4 consecutive failing tool turns

## Live Dogfood Output

Running `unburn workspace --probe-mcp` against `faultline` spawns its stdio MCP server, calls `initialize` + `tools/list`, and measures exact schema cost:

```text
unburn workspace  root=/path/to/faultline
  always_on=328 tok  skills=558 tok  mcp_configs=37 tok  probed_mcp_schemas=408 tok/turn

MCP servers:
  faultline           408 tok/turn (4 tools)  [mcp_config.json]

Findings:
  none.
```

## Measured Performance

Measured on Apple M2 (`unburn bench`, static 3.0 MB Go binary, 0 external deps):

- `ingest + autopsy` (1,000-turn / 245.7 KB JSONL session): **6.82 ms** (**146,657 turns/sec**)
- Built-in verification suite: `unburn selftest` (`22/22` tests passing offline, including OTLP GenAI spans, progressive `SKILL.md` splitting, and live stdio MCP `tools/list` probing)

## License

MIT
