---
id: code-review
name: Code & Contract Review
description: Two-axis advisory review checking Spec/Contract correctness and Repo Standards, prioritizing real user-facing bugs with reproducible evidence.
slash_command: /code-review
roles:
  - reviewer
  - architect
tags:
  - review
  - security
  - quality
---

# Two-Axis Code & Contract Review

Review changes independently across two explicit axes without modifying repository source:

## Axis 1 — Correctness & Spec Contract
1. Verify behavior against the approved spec, pure rules (`Decide...`), and public API/UI contracts.
2. Prioritize **real bugs users can actually hit** (auth/isolation bypasses, data loss, race conditions, stale UI state, broken error handling) before theoretical edge cases or style nits.
3. Trace failure paths, cancellation, partial responses, redaction boundaries, and cross-project/cross-thread isolation.

## Axis 2 — Repository Standards & Maintainability
1. Check package dependency direction, lock scopes (`internal/lockscope`), structured error wrapping, and frontend rules (custom reducer hooks, shared UI primitives, stories).
2. Flag only concrete rule violations or clear maintainability hazards — do not nitpick formatting or invent unstated rules.

## Output Format
- Group findings by severity (**High / Blocking** → **Medium** → **Low / Nit**) with exact `file:line`, concrete trigger, impact, and recommended fix.
- State clearly what was verified (commands/tests run) and what remains unverified (e.g. live external APIs or native packaging).
