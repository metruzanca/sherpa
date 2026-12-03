# Sherpa

Sherpa is a Discord bot for Warframe questions. It answers from the clan's own guides, checks the live wiki and market data for current numbers, and explains things the way a clan veteran would: the trap first, then the better option.

It is not a wiki search wrapped in a chat window. It has opinions, because the clan wrote them down.

## Why bother

Warframe is bad at teaching modding. New players stack additive damage mods, put IPS mods where elemental mods do more, and copy builds that stop scaling at the first real enemy. Sherpa is meant to be the clanmate who explains the trap in one sentence and hands you the fix.

## How to ask it

- **Mention it, or reply to one of its messages.** That is the main way. Sherpa answers in the channel and links the sources it used.
- **`/lookup item:<name>`** posts a stat card for an item or mod, straight from the game data. No model involved, so it is instant and exact.
- **`/about`** shows what the bot can do, what it cannot, and how to get access.

## What to expect

Sherpa is strong on facts and weak on opinions, and it knows it.

- Numbers, drop locations and patch changes come from the wiki. If the wiki has not covered a fact, Sherpa says it does not have a sourced answer rather than guessing. Model memory is not allowed to fill the gap.
- Prices come from live warframe.market buy orders, so treat them as a snapshot. Sell orders are ignored because they are not what you would pay.
- Item stats come from Warframe's own game data, not from the model.
- Opinions come from the clan guides. When a guide disagrees with the current wiki, the wiki wins and Sherpa tells you the guide may be out of date.
- Links are checked against what was actually retrieved, so a link in an answer is a source you can read, not decoration.

Sherpa can still be wrong. Treat every answer as a draft and check the linked page before you spend platinum on it.

## Getting access

Servers are whitelisted. A server also needs its own billing key and at least one allowed role, and all three have to be in place before the bot will answer. If it tells you the server is not set up, ask a server admin, or message the contact named in the denial.

## How to help improve the answers

The bot's opinions live in Markdown files under `curated/warframe/`. That is the whole teaching layer. The wiki supplies current numbers; the guides supply the order, the emphasis, the recommendations and the traps. If an answer is wrong, thin, or generic, editing a guide is the highest-leverage fix there is.

You do not need to run anything or understand the code. A guide is a text file with a short header and some headings.

### Improve a guide that already exists

1. Find the file closest to the answer you want to fix. The current set covers modding weapons, build principles and tricks, arcanes, acolyte mods, market basics, mod farming, gun CO, Steel Path, survivability, focus schools, easy mastery and weapon recommendations.
2. Find the `##` heading that should answer the question. If the right section is missing, add one.
3. Write the version you want the bot to follow, in the order you want it said.
4. Update `reviewed_at` to today's date, in `YYYY-MM-DD` form.

### Write a new guide

Create a new `.md` file in `curated/warframe/`. Keep it under about 5,000 characters so the whole thing gets pulled in rather than trimmed. One idea per `##` heading, and phrase the heading as the answer, not the topic. "Do not stack additive base damage mods" teaches; "Base damage" does not.

Start with a header like this:

```markdown
---
title: Modding Weapons
patch: current
author: clan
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
| `author` | Who wrote it. `clan` is the usual answer. |
| `audience` | Who it is for, such as `new` or `returning`. |
| `reviewed_at` | The last date someone checked it against the live game. Keep it honest. |
| `fact_type` | The broad area, such as `builds` or `farming`. Used to group guides. |
| `priority` | Tie-breaker when two guides both match. Higher wins. |
| `related_pages` | Wiki pages this guide depends on. Optional, and fine to leave out. |

### Links in a guide

Link only to `https://wiki.warframe.com`. The old Fandom wiki is retired and banned, and video links are banned too, because the bot has to be able to cite what it points you at. A build check fails if either slips into `curated/warframe/`, so a bad link will not go live by accident.

### Submit it

Open a pull request or an issue at <https://github.com/metruzanca/sherpa> with the new or edited file, or just paste the text. Expect review on the advice itself, not just the wording: the guides are the clan's opinion, so a second opinion is the point.

## Credit and license

Item stats come from [WFCD warframe-items](https://github.com/WFCD/warframe-items), MIT licensed, generated from Warframe's own data. Sherpa itself is MIT licensed; see `LICENSE`. The bot is built mostly by AI models working from a single maintainer's direction. That is disclosed in full in `AI.md`, and it is part of why every answer links its sources.
