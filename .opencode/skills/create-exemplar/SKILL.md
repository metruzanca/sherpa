---
name: Create Exemplar
description: Promote a good or corrected Sherpa answer into a style exemplar in curated/exemplars/. Use when an answer is correct but worded wrong, when a thumbs up answer should become the house voice, or when asked to add, edit, or retire an exemplar.
---

# Promote an answer into a style exemplar

An exemplar is prompt furniture. It shows the model the shape and voice of a good
answer for one kind of question. It is never a game fact, never retrieved, and never
ingested. The loader is `internal/exemplar`, and it reads
`curated/exemplars/warframe/<intent>.yaml`.

Most candidates should be rejected. One sharp example beats four vague ones, and an
exemplar that carries a stale number teaches the model to repeat it. `create-guide`
owns advice. This skill owns voice.

## 1. Prove the cause is style

Name why the old answer was bad before you write anything:

| Cause | Signal in the eval result or trace | Where it goes |
| --- | --- | --- |
| Wrong chunks | off `top_titles`, `source_hit` false | `fix-guide-from-feedback` or `create-guide` |
| Missing advice | `guidance_hit` false on a how-to | `create-guide` |
| Missing game fact | no source matched at all | ingest, not a guide or an exemplar |
| Right sources, wrong shape | correct but long, rambling, over-explains, caved | here |

An exemplar cannot fix a retrieval miss, and it must not be used to sneak in a fact
the corpus lacks. If the correction changed a number, the fix is in a guide or the
wiki, not here.

Done when: you can say "the sources were right and the wording was wrong".

## 2. Pick the intent

One file per intent, up to three pairs each. The loader rejects an intent it does
not know.

| Intent | Example question | Shape to show |
| --- | --- | --- |
| `definition` | what does Serration do | names the subject, one max-rank number, why it matters, stop |
| `stat` | crit multiplier of Soma Prime | number first, the one stat that gives it meaning, stop |
| `compare` | which primaries have 3x crit damage | the group, the shortlist, the pick, one line on why |
| `build` | how do I build Ash | one recommendation, the odd pick and its reason, the mods that carry it |
| `farm` | how do I farm Endo | best farm, the number and its condition, the fallback, stop |
| `price` | what is Soma Prime worth | never write one; prices are live tool data |

Done when: the file exists, or you can name which existing file this extends.

## 3. Apply the rejection rules

Stop and write nothing when any of these is true:

- The answer only works because a particular guide was in context. That is advice.
- It leans on a number that a patch can change. A stale exemplar is worse than none.
- It is a price answer. Those come from `get_price`, and an example would teach a guess.
- An existing pair already covers the intent and this is not clearly better.
- It is correct but longer than 400 runes. Trim it, or it teaches sprawl.

Done when: the candidate survives every rule.

## 4. Write the pair

```yaml
intent: definition
reviewed_at: 2026-12-08
source: rating            # rating | best-of-n | human
why: names the subject, gives the durable number, says why it matters, then stops
pairs:
  - question: What does Serration do?
    answer: >-
      Serration is the rifle base damage mod. At max rank it gives +165% base
      damage, and every other rifle damage bonus multiplies that number, so it
      goes in first. [Serration](https://wiki.warframe.com/w/Serration)
```

Rules for the answer:

- Under 400 runes, one paragraph, no em dashes.
- Name the subject in the first clause. Lead with the answer, not with context.
- At most one number, and only a max-rank value unlikely to change.
- Wrap that number in one inline link, `[+165% base damage](https://wiki.warframe.com/w/Serration)`,
  and only `https://wiki.warframe.com`. A bare link at the end of the answer teaches the
  model to drop citations, which is a real regression; the number itself must be the link text.
- No acquisition, drop, patch, or build tangent unless the intent is that tangent.
- No "per rank", no caveats, no closing summary.

`why` is one sentence about what the pair teaches, so a future you can delete it
without re-reading the whole guide. `reviewed_at` is today.

Done when: the pair reads like the Answer style block in the agent prompt.

## 5. Keep the fact out of the prompt

Every name and number in the pair must already exist in the corpus today. Check the
source, not your memory:

```bash
grep -rn "165" curated/warframe/ | head
go run ./cmd/sherpa eval -id <matching-id> -answers
```

The prompt tells the model to reuse an exemplar fact only when FACTS, GUIDANCE,
item_data, or a tool result also holds it. This step is what makes that rule true.

Done when: every number in the pair traces to a guide or a wiki page.

## 6. Prove it earns the slot

Find or add the eval case for this intent. A new case needs `id`, `question`,
`fact_type`, `answer_terms` for the number or phrase the exemplar needs, and
`max_chars` for the length it needs.

Run the case, then add the exemplar and run it again:

```bash
go run ./cmd/sherpa eval -id <id> -answers -strict
go run ./cmd/sherpa eval -guidance <nearest-guide> -strict
```

If the answer is not better or at least steady, delete the exemplar and say so. That
is the whole point of the slot cap.

Done when: the case passes and no neighbouring case regressed.

## 7. Run the guards

```bash
gofmt -l . && go build ./... && go vet ./... && go test ./...
```

`TestCuratedExemplars` checks the intent, the 3 pair cap, the `why` field, the date,
the 400 rune target, the em dash ban, and the wiki-only link rule.

Done when: the suite passes.

## 8. Report

Name the intent, what the exemplar teaches, the eval delta before and after, and
what you rejected. If you rejected the candidate, say why in one line so the next
person does not retry it.
