# Sherpa

Sherpa is a Discord bot that helps people learn Warframe. It answers questions using current facts from the wiki and short guides written by people in the community, so it can explain why a choice works instead of only listing numbers.

This README is for anyone who wants to help with the project. You do not need to be a programmer to make it noticeably better.

## What it does

- Current numbers, drop locations and patch changes come from the wiki. Live prices come from warframe.market. Item and mod stats come from the game's own data. Vendor catalogs and world-state timers come from live lookups.
- The shape of an answer, meaning what to emphasize, in what order, and what to recommend, comes from the guides in `curated/warframe/`.
- If a guide and the wiki disagree, the current facts win and the bot says the guide may be out of date.
- When nothing covers a question, the bot says it has no sourced answer rather than guessing.
- It remembers a few personal details you share, like your platform or main, so it does not ask again. Those are context, not game facts.

In Discord you can mention it or reply to one of its messages, use `/ask question:<text>` where the app is installed (including DMs with a user install), use `/lookup item:<name>` for a stat card, use `/memory` to see or clear what it remembers about you, and use `/about` for the short version of the above.

## Screenshots

Sherpa's model can read images, so you can attach a screenshot of your build to a mention and ask it what it thinks. If the picture is already in the channel, reply to it and mention Sherpa, or post it again with the mention. Treat the answer as early advice. The model can see the mods and stats on screen, but the guides are not written for screenshot critique yet, so it may miss context or give a rough read.

Critiquing a build from a screenshot alone is something we want to get good at. For now it is a useful second opinion, not a verdict.

## Contributing

The best thing you can do is write a guide. The bot's answers are shaped by the Markdown files in [`curated/warframe/`](curated/warframe), so a clear guide there improves every question it touches. If you know how a system works and can explain it simply, that knowledge is more valuable to this project than code.

You do not need permission to start, and you do not need to be an expert. A correction to one section is a real contribution.

Here is where effort pays off, roughly in order:

1. **Write or fix a guide.** Most of what the bot teaches comes from `curated/warframe/`. One clear guide can improve a whole category of answers, which makes this the best place to spend an hour.
2. **Report an answer that was wrong or unhelpful.** Include the question, the reply, and the guide you think should have covered it. A question that reproduces is the most useful kind of report.
3. **Suggest questions the bot should handle well.** If you can describe what a good answer would look like, that is already useful.
4. **Code and infrastructure.** Always welcome, and there is plenty to do, though it usually moves the quality of answers less than the guides do.

## Getting access

Servers are whitelisted. A server also needs its own billing key and at least one allowed role, and all three have to be in place before the bot will answer. If it tells you the server is not set up, ask a server admin, or message the contact named in the denial.

## Writing and improving guides

The guides are Markdown files under `curated/warframe/`. They are written by people, they are imperfect, and they get better when someone with a different perspective adds to them. The wiki supplies current facts; the guides supply the order, the emphasis and the recommendations.

You do not need to run anything or understand the code. A guide is a text file with a short header and some headings.

### Improve a guide that already exists

1. Find the file closest to the answer you want to improve. The current set covers modding weapons, build principles and tricks, arcanes, acolyte mods, market basics, mod farming, gun CO, Steel Path, survivability, focus schools, easy mastery and weapon recommendations.
2. Find the `##` heading that should answer the question. If the right section is missing, add one.
3. Write the version you want the bot to follow, in the order you want it said.
4. Update `reviewed_at` to today's date, in `YYYY-MM-DD` form.

### Write a new guide

Create a new `.md` file in `curated/warframe/`. Keep it under about 5,000 characters so the whole thing gets pulled in rather than trimmed. One idea per `##` heading, and phrase the heading as the answer, not the topic. "Start with one base damage mod" teaches; "Base damage" does not.

Start with a header like this:

```markdown
---
title: Modding Weapons
patch: current
author: metruzanca
audience: new
reviewed_at: 2026-11-30
fact_type: builds
priority: 10
related_pages:
  - Mod
  - Serration
---

# Modding Weapons

## Start with one base damage mod

...
```

In plain terms:

| Field | What it does |
| --- | --- |
| `title` | The guide's name. Humans read this; so does the bot. |
| `patch` | The patch era the advice is for. `current` is fine for live advice. |
| `author` | Who wrote it. Optional. |
| `audience` | Who it is for, such as `new` or `returning`. |
| `reviewed_at` | The last date someone checked it against the live game. Keep it honest. |
| `fact_type` | The broad area, such as `builds` or `farming`. Used to group guides. |
| `priority` | Tie-breaker when two guides both match. Higher wins. |
| `build` | Set `true` only for one specific, tested loadout. General teaching guides leave it off. |
| `credit` | The person who made a specific build, such as `Kyaii`. Required when `build` is true. Names only, never links. |
| `related_pages` | Wiki pages this guide depends on. Optional, and fine to leave out. |

### Links in a guide

Link only to `https://wiki.warframe.com`. The old Fandom wiki is retired and banned, and video links are banned too, because the bot has to be able to cite what it points you at. A build check fails if either slips into `curated/warframe/`, so a bad link will not go live by accident.

### Submit it

Open a pull request or an issue at <https://github.com/metruzanca/sherpa> with the new or edited file, or just paste the text. Review is mostly about the advice itself, so edits and disagreements are welcome, not just polished writing.

If GitHub is unfamiliar, that is not a problem. DM **metruzanca** on Discord with the guide or the change and it will get added.

## Credit and license

Item stats come from [WFCD warframe-items](https://github.com/WFCD/warframe-items), MIT licensed, generated from Warframe's own data. Sherpa itself is MIT licensed; see `LICENSE`. The bot is built mostly by AI models working from a single maintainer's direction. That is disclosed in full in `AI.md`, and it is part of why every answer links its sources.

Several guides in `curated/warframe/` were adapted from [Charithw's WF Guide Hub](https://cw-warframe-guides.github.io/), used with permission. The facts in them are re-checked against the Warframe wiki; only the teaching and structure came from that site.

### Video sources

Several guides started from community videos, then were rewritten and checked against the wiki.

- [Kyaii](https://www.youtube.com/@kyaii) is the project's main video source. Most Warframe kit and build guides started from his channel, and his tested builds and mechanics explanations have been an incredible source throughout.
- [Sanctum Aeterna Modding Workshop, featuring -DL-Cinnibuns](https://www.youtube.com/watch?v=JQMPQU16iSE) is the source for the caster, exalted, and weapon-platform structures, the extra-hit and faction multiplier mechanics, the multiplicative Condition Overload rules, the survivability and armor material, and the Tektolyst artifact guide.
- [How to break Warframe, hosted by DeathKnight21](https://www.youtube.com/watch?v=RP78S7xb_ug) is the source for the damage-layer and diminishing-returns material, the arcane-as-a-slot discussion, the elemental and status rules, and the beam multishot behavior.
