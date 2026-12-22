---
id: code-review
name: Code & Contract Review
description: Independent advisory review of contracts, security, concurrency, error boundaries, and readability.
slash_command: /code-review
roles:
  - reviewer
  - architect
tags:
  - review
  - security
  - quality
---

# Code & Contract Review

1. Verify implementation matches the approved spec, pure rules, and package dependency direction.
2. Inspect failure paths, error wrapping, cancellation, lock scopes (`internal/lockscope`), and security boundaries (redaction, isolation, trust gates).
3. Report findings grouped by severity (blocking defects vs non-blocking suggestions) with exact file paths and reproduction steps.
