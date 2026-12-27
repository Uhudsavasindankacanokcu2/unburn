---
name: unburn
description: Audit workspace always-on rule token budgets (CLAUDE.md/AGENTS.md), probe live stdio MCP tools/list schema token tax, catch volatile prompt-cache busters, and generate .claudeignore fences completely offline.
---

# unburn

Use `unburn` to prevent silent per-turn context bloat and prompt-cache invalidation:

1. **Check workspace & MCP schema tax:** `unburn workspace . --probe-mcp --max-always-on-tokens 4000 --fail-on high`.
2. **Generate missing ignore fence:** `unburn fix-ignore . --write` creates a tailored `.claudeignore` excluding detected `node_modules/`, `target/`, `dist/`, lockfiles, and minified assets.
3. **Export offline HTML ledger:** `unburn html --workspace . -o unburn-report.html`.
