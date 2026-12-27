---
name: unburn-autopsy
description: Diagnose why a Claude Code, Codex, Gemini, or OpenCode JSONL session burned excessive tokens by computing O(N^2) compounding turn tax, mid-session prompt-cache busts, redundant file re-reads, and error retry loops.
---

# unburn-autopsy

Inspect a local JSONL transcript offline without uploading private code:

```bash
unburn autopsy <session.jsonl> --redact
unburn stats --dir ~/.claude/projects --days 30 --redact
```

Review:
1. **Top O(N^2) compounding context bombs**: `payload_tokens * remaining_turns` showing which early tool output silently taxed the entire rest of the conversation.
2. **`BURN-CACHE-BUST`**: exact turn where `cache_read_tokens` collapsed by > 70% while `cache_write` spiked.
3. **`BURN-REREAD`**: unchanged files read >= 3 times without intervening edits.
4. **`BURN-FLOOD` & `BURN-THRASH`**: > 10k-token single tool outputs and >= 4 consecutive failing turns.
