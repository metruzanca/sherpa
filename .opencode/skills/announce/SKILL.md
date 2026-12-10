---
name: Announce
description: Push unpushed commits to main, then draft the Discord changelog for testers that says how responses should change. Use when asked to announce, release, push and announce, send the changelog, or summarize what is unpushed for testers.
---

# Push and announce a drop

Push to `main` is the deploy, so this is the release step. It pushes first, then
writes one Discord message for the people testing the bot.

The readers are testers, plus a few users who know some AI and programming. They
want to know what to try next, not how the code changed. Write for that.

## 1. Collect what is unpushed

```bash
git fetch origin
git log --oneline origin/main..HEAD
git status -sb
```

Stop and say so when the range is empty. Do not write a message about nothing.

Stop when the working tree is dirty. AGENTS.md forbids leaving uncommitted
changes, and the summary must describe what actually ships. Ask for the commit
first.

Stop when `main` is behind `origin/main`. Rebase or ask, never force push.

Done when: you have the commit list and a clean tree.

## 2. Read for meaning

For each commit, read the body and look at what it touches:

```bash
git log --reverse --format='%h %s%n%b' origin/main..HEAD --stat
git diff --stat origin/main...HEAD
```

Two signals outrank the commit subject:

- **`curated/` changes** move what advice the bot gives, so a guide edit is a
  visible answer change even when the subject says `docs`.
- **`eval/` changes** name the questions this drop is meant to answer better.
  Read the new case titles and the `expect_guidance` and `answer_terms` it sets.

Ignore refactors, dead code removal, test only changes, renumbering, and internal
cleanup. They ship, but they do not change an answer, so they do not belong in the
message. Say how many commits you left out.

Done when: for every bullet you plan to write, you can point at the hunk that
makes it true. No hunk, no bullet.

## 3. Push

```bash
git push origin main
```

Never `railway up`. It uploads the working tree and bypasses the commit.

No pre-push gate here. The operator already ran the loop in AGENTS.md, and the
pre-commit hook ran the mechanical checks.

Done when: the push is accepted. Report the pushed range and note that the deploy
for that commit is what testers are on. Whether the deployment went green
(SUCCESS, no `item sync failed`, `startup ingest finished errors=0`) is the
operator's check, so mention it as a reminder, not as something you verify.

## 4. Draft the message

Under 2000 characters, or split it into two numbered messages and say so. Short
drops get short messages.

```
**Drop, <date>** (<n> changes)

What changed
- ...
- ...

What you should see
- ...
- ...

Worth trying
1. "..."
2. "..."

Known rough edges
- ...
```

- **What changed**: 3 to 6 bullets, grouped by what a tester notices. Plain words.
  No file paths, no function names, no package names, no Go.
- **What you should see**: one line per change on how a bot answer differs now,
  phrased as before and after where you can. This is the part testers read, so
  spend the most care here. Include what should stop happening too, such as fewer
  refusals or no buy order prices.
- **Worth trying**: 2 or 3 prompts they can paste into Discord, chosen to hit the
  changed paths.
- **Known rough edges**: only real ones. Delete the section when there are none.

Omit any section with nothing in it.

### Voice

The message is posted from the operator's account, so it is written in the first
person singular: "I changed", "I added", "I tightened". Never "we", never "the
team", never "Sherpa has been updated" as if the bot wrote it. Address the readers
as "you" and keep it friendly and direct.

Keep it high level. Prefer "build questions now give the specific mod order
instead of a generic setup" over "the guidance lane now returns section level
chunks". A tester should be able to tell you whether the change worked without
knowing what a chunk or a lane is.

Do not claim an effect you cannot point at a diff hunk for. Do not include eval
numbers unless they were rerun for this drop.

Done when: every bullet traces to a hunk, no section is filler, and no line uses
"we".

## 5. Show it and stop

Print the draft in a fenced block ready to copy, the character count, and which
commits you left out and why. Then wait.

Never send it yourself. There is no webhook and no bot token for this in the
project, and the operator pastes it into Discord.

Reword on request and re-print. When it is approved, be done. Do not offer to
post it.
