---
id: diagnose-bug
name: Diagnose Bug
description: Evidence-first debugging workflow — reproduce reliably, isolate the root cause, fix cleanly, and add a regression test.
slash_command: /diagnose-bug
roles:
  - coder
  - tester
  - reviewer
tags:
  - debugging
  - root-cause
  - engineering
---

# Evidence-First Bug Diagnosis

Never guess or shotgun-edit before establishing a concrete reproduction:

1. **Reproduce First**: Establish the smallest reliable reproduction (failing test, exact CLI/HTTP call, or UI trigger) and capture the exact observed vs. expected output.
2. **Narrow the Fault Boundary**: Trace data and control flow across boundaries (UI → API → app service → domain rule → storage/provider) to pinpoint where state first diverges.
3. **Verify Root Cause**: Distinguish the underlying defect from downstream symptoms. Check for sibling call sites or shared helpers carrying the same bug.
4. **Fix & Lock In**:
   - Apply the smallest clean fix at the true owning layer.
   - Keep a permanent regression test covering the exact trigger and boundary condition.
   - Report the root cause, fix, and verification command concisely.
