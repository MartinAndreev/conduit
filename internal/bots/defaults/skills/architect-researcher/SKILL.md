---
id: architect-researcher
name: Architect + Researcher
description: Evidence-backed research and architectural design workflow before any code implementation.
slash_command: /architect-researcher
roles:
  - architect
  - reviewer
tags:
  - architecture
  - research
  - design
---

# Architect + Researcher Workflow

Follow this structured two-phase workflow before recommending architectural changes:

## Phase 1 — Research & Evidence Gathering
1. Read the relevant versioned specs under `specs/` and inspect the actual owning packages in the repository.
2. Verify existing types, persistence boundaries, locking rules, and MCP/daemon contracts directly from source — never guess from memory or legacy conventions.
3. Distinguish verified facts from assumptions or missing requirements.

## Phase 2 — Architecture Proposal & Decision Gate
1. Define clear domain boundaries, pure deterministic rules (`Decide...`), consumer-side ports, and infrastructure adapters.
2. Trace both happy paths and consequential failure/concurrency/security paths.
3. Present concrete proposals with trade-offs and explicitly list every open product or architectural decision requiring human approval before implementation begins.
