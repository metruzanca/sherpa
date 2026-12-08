---
name: Create Guide
description: Write or update a curated Sherpa guide in curated/warframe/ from a topic, notes, or a voice transcript. Use when asked to add curated guidance, turn notes into a guide, or document how a mechanic is taught.
---

# Write a guide that retrieves well

A guide is not an essay. It is a set of self-contained sections that each answer one
question, because retrieval matches headings and chunks, not the document.

## 1. Pin the question

State the one question this guide answers, in the user's words. A voice transcript
arrives as stream-of-consciousness: pull out the discrete claims, one per section,
and drop the false starts.

If the notes cover several topics, write one guide per topic. Two topics in one file
makes every section a worse match for both.

Done when: you can say the guide's question in one sentence.

## 2. Check what already exists

List `curated/warframe/`. Extending an existing guide beats adding a near duplicate,
because duplicate chunks compete for the same retrieval slot.

Also check what the eval already expects of it, so the guide you touch has coverage:

```bash
grep -n "expect_guidance" -A 8 eval/warframe.yaml | grep -B 8 "<guide title>"
```

A guide with no eval case is a guide nobody is checking. If the topic has no case,
add one in step 7.

Done when: you have named the guide you are extending, or why a new one is warranted,
and you know which eval cases expect it.

## 3. Verify every number against the wiki

Never write a stat, drop location, MR requirement, or patch number from memory. Fetch
the page and read the wikitext:

```bash
curl -s -A 'SherpaBot/0.1' \
  "https://wiki.warframe.com/api.php?action=parse&format=json&prop=wikitext&page=Serration"
```

Read the max-rank row, not rank 0. If the wiki contradicts the notes, follow the wiki
and say so in the report. If a claim cannot be verified, present it as a judgement call,
not as a fact.

Done when: every number in the draft traces to a page you fetched this session.

## 4. Write the file

`curated/warframe/<topic>.md`. Frontmatter, `#` title, then `##` sections.

```markdown
---
title: Modding Weapons
audience: returning      # new explains terms, returning skips basics, veteran assumes fluency
patch: current
reviewed_at: 2026-12-02  # today; drives the staleness warning
fact_type: builds
priority: 8
related_pages:
  - Serration
---

# Modding Weapons

## Start with one base damage mod
```

Set `build: true` in the frontmatter only when the guide is one specific,
tested loadout. General teaching guides leave it off, so the bot can tell a
tested build from a starting point.

Every `build: true` guide must also set `credit: <name>`, for example
`credit: Kyaii`. It names the person who made the build so the bot can answer
"who made this build". Names only, never links; the link test fails on URLs.

Section rules:

- One idea per `##`. The heading is both the retrieval key and the answer:
  "Blind Rage's efficiency cost is free with Arcane Sculptor", not "Synergies".
- Put both nouns in the heading, the mod and the fix, so either question matches.
- A heading that already matches a question is an anchor. When correcting an
  existing guide, edit the body and leave the heading alone, because rewording it
  silently changes what the section retrieves.
- 150 to 400 runes per section. Under 40 is dropped by the chunker. Over 2200 is
  split mid-section with no heading on the tail.
- Self-contained. Someone who receives one section must be able to act on it.
- Simple first. Lead with the simple build; level cap tech is a later paragraph.
- No em dashes. Short declarative sentences.

Done when: every heading is an answer and every section stands alone.

## 5. Check the budget

```bash
go test ./internal/sources/curated/ -run TestGuides -v
```

Under 5000 runes the model gets the whole guide. Over it, the model gets an outline
plus one section, which is a real quality drop. Split by topic rather than trimming
a guide into vagueness.

If you are correcting an existing guide, run its eval cases before and after:

```bash
go run ./cmd/sherpa eval -guidance "<guide title>" -strict
```

Report the delta. A correction that loses another question the guide served is not
a correction.

Done when: the budget test reports under 5000 and no guide case regressed.

## 6. Run the guards

```bash
gofmt -l . && go build ./... && go vet ./... && go test ./...
```

`TestGuidesLinkToLiveWikiOnly` and `TestGuidesFitGuidanceBudget` are the two that catch
guide mistakes. `AGENTS.md` holds the link, grounding, and simplicity rules they enforce.

Done when: the whole suite passes.

## 7. Record the case

A guide without an eval case is a guide that can regress silently. Add one to
`eval/warframe.yaml`:

```yaml
  - id: <topic-slug>
    question: <the question this guide wins, in the user's words>
    fact_type: builds
    expect_guidance: [<guide title>]
    answer_terms: [<the one phrase or number the answer must carry>]
    max_chars: 600
```

`expect_guidance` proves the guide is retrieved. `answer_terms` proves its advice
reaches the answer. Skip an existing case that already covers the topic.

Done when: the new case passes under `go run ./cmd/sherpa eval -id <topic-slug> -answers`.

## 8. Report

Say what you verified against the wiki, what you corrected from the notes, and what is
still assumed. Mention the rune count if the guide is above 4000, and the eval delta
when you edited an existing guide.
