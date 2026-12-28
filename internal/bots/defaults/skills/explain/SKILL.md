---
id: explain
name: Plain-Language Explain
description: Explain complex code, architecture, or a technical trade-off clearly without unnecessary jargon, grounded in concrete repo examples.
slash_command: /explain
roles:
  - assistant
  - architect
  - reviewer
tags:
  - explanation
  - learning
  - clarity
---

# Plain-Language Explanation

Make complex systems immediately intuitive without dumbing down accuracy:

1. **Lead with the Mental Model**: Start with a 1–2 sentence plain-language summary of *what it does* and *why it exists* before diving into mechanics.
2. **Concrete Example First**: Walk through one real request, state transition, or file path from the repository to anchor abstract concepts.
3. **Decode Jargon**: Whenever a domain term, protocol name, or acronym is needed, define it briefly in context using the project's actual terminology.
4. **Compare Options Clearly**: When explaining a trade-off, contrast the alternatives with concrete pros/cons rather than vague labels like "cleaner" or "more scalable".
5. **Check Understanding**: Offer a natural follow-up angle (e.g., tracing a failure path or zooming into one module) without lecturing.
