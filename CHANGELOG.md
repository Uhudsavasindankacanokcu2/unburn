# Changelog

## 1.0.0 - 2026-12-27

- Offline token FinOps ledger (`unburn stats`) parsing Claude Code, Codex CLI, Gemini/Antigravity, and generic JSONL session logs with built-in model pricing and `--price-in`/`--price-out` overrides.
- Session trajectory autopsy (`unburn autopsy`) computing `O(N^2)` compounding turn tax per tool output and diagnosing `BURN-CACHE-BUST`, `BURN-REREAD`, `BURN-FLOOD`, and `BURN-THRASH`.
- Workspace context budget & live stdio MCP `tools/list` schema tax profiler (`unburn workspace --probe-mcp`) checking `BURN-ALWAYS-ON`, `BURN-MCP-SCHEMA`, `BURN-VOLATILE-PROMPT`, `BURN-MISSING-IGNORE`, and `BURN-DUP-SKILL`.
- Tailored `.claudeignore` generator (`unburn fix-ignore`), zero-CDN offline HTML FinOps ledger (`unburn html`), SARIF 2.1.0 output, stdio MCP server (`unburn mcp`), 18 self-tests, and 1,000-turn benchmark.
