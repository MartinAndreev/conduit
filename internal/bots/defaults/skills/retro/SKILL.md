---
id: retro
name: Task Retrospective
description: Run a concise post-task retrospective to turn friction, bugs, or surprises into durable Memory, SOUL, or Skill improvements.
slash_command: /retro
roles:
  - assistant
  - reviewer
  - architect
tags:
  - retrospective
  - learning
  - memory
---

# Post-Task Retrospective

After finishing a task, bug hunt, or PR review, extract only durable lessons worth carrying forward:

1. **What Went Well**: Briefly note workflows, checks, or seams that caught issues early or made delivery smooth.
2. **Friction & Surprises**: Identify concrete root causes of rework, missed edge cases, flaky checks, or unclear instructions (skip one-off noise).
3. **Route Durable Learnings**:
   - **SOUL.md** (with user confirmation): Standing workflow rules or behavioral boundaries for this bot.
   - **Global Bot Memory**: Cross-project user preferences or recurring corrections.
   - **Project Bot Memory**: Repo-specific gotchas, intentional trade-offs, or setup traps.
   - **Skills**: Reusable checklist items (always ask `scope="bot"` vs `scope="global"` before editing a skill).
4. **Memory Hygiene**: Clean up or replace any stale memory bullets contradicted by what you just learned.
