---
id: test-verification
name: Test & Verification
description: Design targeted unit/race/integration checks and record durable verification evidence.
slash_command: /test-verification
roles:
  - tester
  - coder
tags:
  - testing
  - verification
---

# Test & Verification

1. Cover every pure rule with deterministic table-driven tests including invalid facts and precedence edges.
2. Verify isolation, trust-gate denial, redaction, concurrency (`-race`), and crash/round-trip recovery where applicable.
3. Record exact commands, exit codes, and any untested limitations honestly.
