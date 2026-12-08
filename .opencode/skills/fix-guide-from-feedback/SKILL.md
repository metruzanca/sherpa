---
name: Fix Guide From Feedback
description: Repair a curated Sherpa guide from a bad answer plus a corrected answer, without regressing the other questions the guide serves. Use when a thumbs down answer was wrong advice, when a guide needs correcting from feedback, or when asked to fix a guide that gave a bad answer.
---

# Fix a guide from a reported bad answer

The input is a wrong answer, the sources it retrieved, and the correction. The job
is the smallest edit to the guide that makes the answer right, proven by the eval,
with nothing else broken.

`create-guide` owns how a guide is written. Read it before editing a section, and
follow its frontmatter, rune, heading, and link rules. This skill owns the correction
loop: reproduce, classify, edit, prove.

If the sources were right and only the wording was wrong, stop. That is an exemplar,
which `create-exemplar` covers.

## 1. Reproduce before you touch anything

```bash
go run ./cmd/sherpa eval -id <id> -answers -strict
```

Read `top_titles`, `guidance_titles`, `refusal`, `terms_hit`, and the answer. If no
eval case covers the question, add one first, with `expect_guidance` naming the
guide, `answer_terms` for the corrected fact, and `max_chars` for the target length.
A fix with no case is a fix you will lose at the next guide edit.

Done when: you have the current result for that question and a case that fails.

## 2. Classify the cause

| What the trace shows | What changed | Fix |
| --- | --- | --- |
| `top_titles` missing the right page | retrieval, not advice | heading that carries both nouns, or a `related_pages` seed |
| right page, wrong binding | the wiki row or variant rule | say the variant rule in the section, do not invent a fact |
| `guidance_hit` false on a how-to | no section answers it | add one section in the guide that owns the topic |
| guidance hit, advice wrong | stale or wrong recommendation | rewrite that one section |
| guidance hit, shape wrong | prompt style | hand off to `create-exemplar` |

Done when: you can name the class in one sentence.

## 3. Make the smallest edit

- Leave a heading alone when it already matched the failing question. Rewording a
  heading silently changes retrieval for every question that matched it, and no
  budget test catches that.
- Edit one section. If the fix needs a second section, ask whether it is a second
  guide.
- Keep both nouns in the heading if you must add one: the item and the fix.
- Verify every number against the wiki, as `create-guide` step 3 says.
- Bump `reviewed_at` to today.

Done when: `git diff` is one section, plus a heading only if it was the retrieval fault.

## 4. Check the neighbours

The guide serves more questions than the one that failed. Find them, then compare:

```bash
grep -n "expect_guidance" -A 6 eval/warframe.yaml | grep -B 6 "<guide title>"
go run ./cmd/sherpa eval -guidance "<guide title>" -strict
```

Run it before the edit if you can, and after. Report the delta. A guide fix that
loses another question is not a fix.

Done when: the failing case passes and every other case for that guide holds.

## 5. Run the guards and commit

```bash
gofmt -l . && go build ./... && go vet ./... && go test ./...
```

`TestGuidesFitGuidanceBudget`, `TestGuidesHaveUsableSections`, and
`TestGuidesLinkToLiveWikiOnly` are the guide checks. Then commit with
`docs(wiki):` or `feat(guides):` as fits, and push. Push to `main` is the deploy.

Done when: the suite passes and the commit tells a reader which question it fixes.

## 6. Report

Name the question, the class of cause, the one section you changed, and the eval
delta for the guide. Note what is still assumed, and whether the fix needs a new
wiki page ingested.
