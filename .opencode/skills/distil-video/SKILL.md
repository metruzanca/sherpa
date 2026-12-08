---
name: Distil Video
description: Pull a YouTube transcript and extract claim notes from a long video or live stream, then hand the notes to create-guide. Use when asked to summarize a video, mine a stream for builds or mechanics, or turn YouTube content into Sherpa guides.
---

# Distil a video into claim notes

A video is not a source you can quote. It is a pile of claims, opinions, and filler
that has to be reduced to timestamped notes before any guide can be written. This
skill covers the reduction. `create-guide` owns the writing.

Keep every download and note under `/tmp/opencode/video/<id>/`. Never commit a
transcript, and never copy transcript prose into `curated/warframe/`.

## 1. Identify the video before downloading

```bash
yt-dlp --skip-download \
  --print "%(id)s|%(title)s|%(duration)s|%(live_status)s|%(upload_date)s" "$URL"
yt-dlp --skip-download --print "%(chapters)j" "$URL"
```

Record the duration and, if present, the chapter starts and titles. Confirm captions
exist:

```bash
yt-dlp --list-subs "$URL" | grep -E "en-orig|en "
```

If there are no captions, stop and say so. Do not download audio or video.

Done when: you know the length, whether it is a live stream, the chapter map, and that
English captions exist.

## 2. Pull captions only

```bash
bash scripts/fetch_captions.sh "$URL"
```

The script writes `meta.txt`, `chapters.json`, `description.txt`, and the `.vtt`
captions under `/tmp/opencode/video/<id>/`. It tries the normal client first, then the
fallback that works when YouTube rate limits or asks for a bot check:

```
--extractor-args "youtube:player_client=ios" --ignore-no-formats-error
```

If both fail, wait and retry with `--sleep-requests 2` and no parallelism. Do not use
cookies you do not own and do not try to defeat a login wall.

Done when: at least one `.vtt` file exists and is larger than a few kilobytes.

## 3. Clean the captions

```bash
python3 scripts/clean_captions.py /tmp/opencode/video/<id>/*.vtt
```

`clean_captions.py` applies an overlap merge to YouTube's rolling captions and
writes `<id>.ts.txt` with one timestamped line per short paragraph. A naive join
repeats every line two or three times, which is why this step exists.

Done when: the timestamped transcript reads as continuous speech and the word count is
plausible for the duration, roughly 120 to 160 words per minute.

## 4. Segment the transcript

With chapters:

```bash
python3 scripts/slice_chapters.py \
  /tmp/opencode/video/<id>/<id>.ts.txt \
  /tmp/opencode/video/<id>/chapters.json \
  /tmp/opencode/video/<id>/chapters
```

Without chapters, split by topic shift and write the ranges down. Signs of a new
topic: the speaker introduces a new build or frame, moves from theory to a demo,
answers a different viewer question, or says "next". For a live stream, also expect
long stretches with no usable content.

Done when: every slice has a short topic label and a word count, and you know which
slices are filler.

## 5. Extract claims, not a summary

Read each slice fully. Keep only:

- rules and formulas, with every number quoted verbatim and timestamped
- mod, arcane, ability, and weapon choices, and the reason given
- interactions between mechanics that the video demonstrates
- tested loadouts, flagged as tested
- opinions, flagged as opinion

Drop live chat, thanks, donations, gameplay narration, repeats, and anything the
speaker says they are unsure about without testing. A sparse chapter produces
nothing. That is a normal result, not a failure.

Auto-captions mangle names. Repair the common ones and mark anything you cannot
identify:

| Caption | Likely |
| --- | --- |
| helmet ability | Helminth |
| Zada's Whisper, Zaws | Xata's Whisper |
| CO, gun CO | Condition Overload, Galvanized Aptitude |
| Sobeek | Sobek |
| Corvex | Qorvex |
| Araxia | Oraxia |
| Calervo | Kullervo |
| Gunko | GunCO |

For a stream over an hour, one subagent per chapter is allowed. Give each subagent the
slice path, the timestamp and quote requirement, and the repair table, then merge the
notes yourself and re-check the quotes. Never let a subagent write guide prose.

Done when: every numeric claim has a timestamp and a quote, and every opinion is marked
as one.

## 6. Triage against the corpus

Before writing anything, search `curated/warframe/` for an existing home. Extending a
guide beats adding a near duplicate, because duplicate chunks compete for the same
retrieval slot.

For each batch of notes decide: edit guide X, new guide Y, or drop Z for lack of
verification. State the one question each new guide answers.

Done when: no note is left unassigned.

## 7. Hand off to create-guide

Read `.opencode/skills/create-guide/SKILL.md` and follow it from step 2 onward. It
owns the wiki checks, frontmatter, section rules, rune budget, and guards.

Things this skill has already decided for you:

- the topic split and which existing guides to extend
- the claims worth keeping, with their timestamps
- which claims are tested and which are opinion

Things `create-guide` still has to do:

- verify every number against the wiki and follow the wiki when it disagrees
- write the sections in your own words, never the transcript's
- set `build: true` only for a specific tested loadout
- set `credit` to the creator named by the video or workshop, names only
- run the budget, link, and full test guards

Done when: `create-guide`'s checklist passes.

## 8. Report

Say what was sparse, what was dropped, and what could not be verified. If a claim was
left out because the wiki contradicted it, name the claim and the wiki page. That is
more useful than silently omitting it.
