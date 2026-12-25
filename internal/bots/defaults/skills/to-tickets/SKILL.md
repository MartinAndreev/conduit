---
id: to-tickets
name: Slice into Tickets
description: Decompose a specification or plan into small, independently verifiable vertical slices ready for Linear or Kanban execution.
slash_command: /to-tickets
roles:
  - architect
  - assistant
tags:
  - planning
  - decomposition
  - tickets
---

# Slice into Tickets

Break the approved spec or feature plan into small, sequential or parallel vertical slices:

1. **Vertical over Horizontal**: Each ticket should deliver an end-to-end testable behavior (or a clean foundational contract) rather than an untestable half-layer.
2. **Right-Sized Scope**: Keep every slice small enough to implement, verify, and review in one focused PR without overflowing agent context.
3. **Ticket Anatomy**: For each ticket include:
   - Clear title and concise goal
   - Exact affected packages/boundaries and dependencies (`blocked by` / `blocks`)
   - Concrete acceptance checks (commands, tests, or UI behaviors)
   - Explicit out-of-scope items so scope doesn't creep
4. **Execution Order**: Highlight which tickets must run sequentially and which can safely run in parallel across worktrees.
