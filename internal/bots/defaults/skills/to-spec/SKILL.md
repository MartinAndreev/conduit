---
id: to-spec
name: Write Specification
description: Turn an agreed idea or design interview into a concise, verifiable specification with contracts, non-goals, and open decisions.
slash_command: /to-spec
roles:
  - architect
  - assistant
tags:
  - specification
  - architecture
  - planning
---

# Write Specification

Convert the current conversation and verified codebase facts into a concrete, implementation-ready specification:

1. **Problem & Goal**: State the exact user problem, target outcome, and why now in 2–4 crisp sentences.
2. **Scope & Explicit Non-Goals**: Draw a hard boundary around what is in scope and what is deliberately excluded.
3. **Contracts & Domain Model**: Define owned types, state transitions, invariants, API/event shapes, and failure semantics (check actual repo code — never invent paths or APIs).
4. **Security, Isolation & Edge Cases**: Document trust boundaries, permissions, concurrency/cancellation rules, and degraded-mode behavior.
5. **Acceptance Criteria**: List concrete, testable behaviors that prove the spec is satisfied.
6. **Open Decisions**: Call out any unresolved product or architectural question requiring explicit human approval before coding starts.
