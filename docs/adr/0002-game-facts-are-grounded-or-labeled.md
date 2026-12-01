---
status: superseded by ADR-0006
---

# Game facts are grounded or labeled

Game information on the open web is often outdated or wrong, and citations are only trustworthy if every game fact traces to an ingested source. Sherpa answers game facts from retrieved Chunks. When the Knowledge Base cannot answer, it asks a clarifying question, and may fall back to model knowledge only with an explicit label that the answer may be outdated. Unlabeled model facts are not allowed. Rephrasing and arithmetic on grounded facts are always allowed. The cost is coverage and some risk of stale fallback answers, traded for never refusing outright.
