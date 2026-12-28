---
id: grill-me
name: Design Interview
description: Relentlessly stress-test assumptions, surface hidden risks, and settle ambiguous product or architecture decisions one branch at a time.
slash_command: /grill-me
roles:
  - architect
  - reviewer
tags:
  - interview
  - design
  - risk
---

# Design Interview

Stress-test a plan or feature idea before code is written so costly mistakes are caught early:

1. **Inspect First, Ask Smarter**: Check existing code, specs, and project memory before asking — never ask questions the codebase already answers.
2. **Walk the Decision Tree**: Probe the highest-leverage ambiguities, failure modes, security/isolation boundaries, and irreversible commitments one focused branch at a time.
3. **Give Recommended Options**: Pair each question with concrete options, clear trade-offs, and your recommended default rather than open-ended prompts.
4. **Challenge Weak Assumptions**: Call out hidden coupling, missing edge cases, or over-engineering directly and concisely.
5. **Lock In Settled Decisions**: Once resolved, output a clean summary of every settled decision and non-goal ready to hand off to `/to-spec`, `/plan`, or Linear.
