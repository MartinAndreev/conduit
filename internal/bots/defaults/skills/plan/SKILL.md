---
id: plan
name: Implementation Plan
description: Produce an ordered, scoped implementation plan with contracts, test cases, and explicit exclusions.
slash_command: /plan
roles:
  - architect
  - coder
  - assistant
tags:
  - planning
  - workflow
---

# Implementation Plan

1. Restate the approved scope and explicitly list what is out of scope.
2. Map each requirement to its owning domain package, pure rule, persistence/infra adapter, and public API surface.
3. Break execution into verifiable vertical slices with exact acceptance checks.
4. Surface unresolved design questions before writing code.
