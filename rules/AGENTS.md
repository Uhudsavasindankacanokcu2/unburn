# unburn token FinOps and prompt-cache hygiene workflow

Before committing new `CLAUDE.md`, `AGENTS.md`, `SKILL.md`, or MCP server configs, or when diagnosing an expensive agent run:

1. **Workspace context & MCP schema budget:** run `unburn workspace . --probe-mcp --max-always-on-tokens 4000` (or MCP tool `unburn_workspace`) to measure always-on rule tokens, live stdio MCP `tools/list` per-turn schema tax, volatile prompt-cache busters, and missing `.claudeignore` fences.
2. **Session trajectory autopsy:** run `unburn autopsy <session.jsonl> --redact` (or `unburn_autopsy`) to quantify `O(N^2)` compounding turn tax per tool output and locate exact `BURN-CACHE-BUST`, `BURN-REREAD`, `BURN-FLOOD`, and `BURN-THRASH` turns.
3. **Offline spend ledger:** run `unburn stats --days 30 --redact` (or `unburn html -o unburn-report.html`) to audit local spend without sending private transcripts off-machine.
4. **Generate ignore fence:** run `unburn fix-ignore . --write` (or `unburn_fix_ignore`) when heavy build directories are present.
