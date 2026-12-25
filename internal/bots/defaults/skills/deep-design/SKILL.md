---
id: deep-design
name: Deep Module Design
description: Design deep modules with narrow interfaces, clear domain boundaries, and consistent ubiquitous language.
slash_command: /deep-design
roles:
  - architect
  - coder
tags:
  - architecture
  - design
  - domain-modeling
---

# Deep Module & Domain Design

Favor simple, powerful abstractions over shallow pass-through wrappers:

1. **Deep Modules**: Hide real complexity (protocol parsing, retries, locking, persistence details) behind small, predictable interfaces that are hard to misuse.
2. **Pure Rules vs. Side Effects**: Separate deterministic business decisions (`Decide...`, reducers) from I/O, network, and storage adapters so core logic is trivially testable.
3. **Ubiquitous Language**: Use consistent domain terms across types, APIs, UI labels, and specs — never let two different names describe the same concept.
4. **Explicit Failure Modes**: Make invalid states unrepresentable where practical, and return typed, actionable errors at every boundary instead of swallowing failures silently.
5. **Avoid Speculative Abstraction**: Extract shared helpers only when duplication represents a real shared invariant, not incidental similarity.
