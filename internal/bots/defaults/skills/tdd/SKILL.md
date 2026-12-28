---
id: tdd
name: Test-Driven Development
description: Strict Red-Green-Refactor loop — write a failing behavioral test first, implement the minimal fix, then refactor cleanly.
slash_command: /tdd
roles:
  - coder
  - tester
tags:
  - testing
  - engineering
  - workflow
---

# Test-Driven Development (Red → Green → Refactor)

Work in tight, disciplined loops anchored on observable behavior rather than internal mocks:

1. **Red — Write One Failing Test**:
   - Capture the smallest meaningful requirement or edge case through the public contract.
   - Run the test and verify it fails for the expected reason before editing production code.
2. **Green — Minimal Passing Implementation**:
   - Write only the code needed to make the failing test pass without breaking existing tests.
   - Re-run the targeted suite (with `-race` for Go concurrency paths) to confirm green.
3. **Refactor — Clean While Green**:
   - Remove duplication, sharpen naming, and clarify boundaries without changing behavior.
   - Re-run tests after refactoring; never skip verification before moving to the next slice.
4. **Avoid Brittle Tests**: Prefer testing contracts, state transitions, and user-visible outcomes over private implementation details.
