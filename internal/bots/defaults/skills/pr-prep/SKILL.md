---
id: pr-prep
name: PR Preparation
description: Draft a concise, reviewer-ready pull request summary with verification evidence, risk areas, and explicit trade-offs.
slash_command: /pr-prep
roles:
  - coder
  - reviewer
  - assistant
tags:
  - pull-request
  - review
  - delivery
---

# Pull Request Preparation

Inspect the actual git diff against the target branch and produce a high-signal PR brief (never auto-merge — merging is strictly human-only):

1. **Summary**: 2–4 bullets explaining *what* changed and *why* (not a file-by-file transcription of the diff).
2. **Verification Evidence**: Exact test/build/lint commands run and their outcomes, plus what was *not* exercised (e.g., live third-party APIs or native packaging).
3. **Risk & Review Focus**: Highlight the trickiest files, security/auth boundaries, schema or migration changes, and subtle trade-offs reviewers should scrutinize first.
4. **Before / After**: Include concise before/after behavior notes (or UI state changes) when fixing a bug or altering user-visible UX.
5. **Follow-Ups**: List any deliberately deferred items clearly so reviewers know they are tracked rather than forgotten.
