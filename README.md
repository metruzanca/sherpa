# Sherpa

A Discord bot that answers game questions from a curated knowledge base, links its sources when useful, and talks like a knowledgeable clan veteran. Warframe is the first game. The core stays game-agnostic.

## Why

Warframe is bad at teaching modding. New players stack additive damage mods, use IPS mods where elemental mods are better, and copy builds that do not scale. Sherpa is meant to be the clan veteran who explains the trap in one sentence and gives the better option.

## How it works

- Sources have two roles. Facts come from the WARFRAME Wiki, including update pages, and live prices. Guidance comes from curated clan guides.
- A matched guide drives the answer: its order, emphasis, recommendations, and traps. The wiki supplies current numbers, drop locations, and patch changes.
- When a guide matches, its text expands the fact query, so the wiki pages it references are fetched even if the question did not name them.
- Retrieval is hybrid FTS5 plus sqlite-vec, merged with reciprocal rank fusion. Guidance and facts are retrieved in separate lanes.
- Answers follow guidance on approach and facts on details. If the two conflict, facts win and the bot says the guide may be outdated.
- If the corpus does not cover a game fact, Sherpa says it does not have a sourced answer. It does not guess from model memory.
- Citations are natural inline Markdown links, validated against retrieved facts.
- Prices are live warframe.market lookups through a `get_price` tool. The bot does not store or guess prices. Prices come from online and in-game buy orders only; sell orders are ignored.
- Item stats come from the WFCD `warframe-items` JSON, which is generated from Warframe's own data. A `query_item_stats` tool filters and ranks them by category, type, and stat. Item stats are never guessed from model memory.
- The `/lookup` slash command autocompletes item names and posts a stat card from the same WFCD item tables. Mod cards use the wiki mod image when WFCD provides one. It does not call the model.

## Writing a guide

Put Markdown files in `curated/warframe/`. The guide is the teaching layer, so write the order you want the bot to follow. The wiki is still the fact layer.

```markdown
---
title: Modding Weapons
audience: new
patch: current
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

`priority` breaks ties between guides. `reviewed_at` is passed to the model so it can judge whether a guide needs a patch check. `related_pages` is reserved for explicit fact anchors; the current slice uses the guide text to expand the fact query.

Links in a guide go to `https://wiki.warframe.com` and nowhere else. The Fandom wiki is retired and banned, and video links are banned because the bot cannot watch or cite them. `TestGuidesLinkToLiveWikiOnly` walks `curated/warframe` and fails the build on either.

Keep a guide under about 5,000 characters. Guidance over the `GUIDANCE_MAX_CHARS` budget is trimmed to an outline plus the matched section, so a guide that fits whole is retrieved whole. One idea per `##` heading, and phrase the heading as the answer.

Raw source material lives in `docs/source/`. It is never ingested; the curated adapter only walks `curated/warframe`.

Wiki coverage is controlled in `config/warframe.yaml` with `categories`, `max_pages`, and `exclude_patterns`. Start with `max_pages` low, run the eval, then raise it.

## Abbreviations

Common shorthand is expanded before retrieval, so the wiki search uses the full term. Add them to `config/warframe.yaml`:

```yaml
abbreviations:
  SP: Steel Path
  ESO: Elite Sanctuary Onslaught
```

Matching is case-insensitive and whole-word. `SP` will not expand inside `DPS` or `SPEAR`. Item stat shorthand such as `cd`, `cc`, and `sc` is handled by the item lookup tool, not this map.

## Setup

```bash
cp .env.example .env
# fill TOKEN, then authorize a guild with its own OpenRouter key
go build ./cmd/sherpa
```

Enable **Message Content Intent** in the Discord Developer Portal. Sherpa only answers mentions and replies to its own messages.

Invite the bot with both the `bot` and `applications.commands` scopes. The invite link printed at startup includes both. Set `DISCORD_GUILD_ID` to register slash commands in one guild for instant updates while developing. Leave it empty in production so global commands reach every authorized guild.

## Server access

The bot only answers in guilds that are authorized, have their own OpenRouter key, and give the member an allowed role. All three are required for every entry point, including `/lookup`, which does not call the model. `/about` is the one exception: it requires an authorized guild and key but skips the role allowlist, so members who have not been granted a role can still read what the bot does.

The guild owner and members with the Administrator permission always pass the role check. If no roles are configured, only they can use the bot.

```bash
# Add a guild and store its key. Prefer the env var so the key stays out of shell history.
SHERPA_GUILD_KEY=sk-or-v1-... ./sherpa guild add -guild <guild-id> -name "Server Name" -roles "<role-id>,<role-id>"

# Rotate a key by running add again. Omit -roles to keep the current roles.
SHERPA_GUILD_KEY=sk-or-v1-... ./sherpa guild add -guild <guild-id>

# Show authorized guilds. Keys are masked.
./sherpa guild list

# Revoke a guild.
./sherpa guild remove -guild <guild-id>
```

Unauthorized guilds, and authorized guilds without a key, get the same message: the server is not authorized, DM `ACCESS_CONTACT` on Discord to get it whitelisted. A guild with a key that OpenRouter rejects with 401, 402, or 403 gets a separate message telling the server owner to contact `ACCESS_CONTACT`. Members without an allowed role get a message asking a server admin to add one of their roles. Mention denials are limited to one per guild per 60 seconds, and per-user rate limits still apply.

Keys live in the SQLite database and are never logged. `sherpa backup` copies the database, so keep backups private. All authorized guilds share the same knowledge base and model. Only billing, rate limits, and role access are per guild.

The bot still joins a server when it is invited. Access is enforced when someone tries to use it, so the denial message can be delivered. Unauthorized joins and attempts are logged.

## Admin UI

Set `ADMIN_USERNAME` and `ADMIN_PASSWORD` to enable a small web UI at `/admin/` on `HEALTH_ADDR`. Both values are required. The UI is disabled when either is empty.

The UI lets you list guilds, add a guild and its OpenRouter key, rotate the key, configure allowed role IDs, and remove a guild. Keys are always shown masked. Sessions are signed HttpOnly cookies with CSRF protection.

- **Guilds** shows users, last use, and the last answer error for each server. The edit page has a **Test OpenRouter key** button and links to that server's users.
- **Usage** shows the tracked roster: total users and uses, active counts, per-guild usage, search, CSV export, and a **Forget** action that deletes one user record.
- **Status** shows database and Discord health, uptime, answer/error/denial/queue counters, corpus and item data freshness, recent ingestion runs, backups with an age warning and a **Back up now** button, and the deployed version, commit, and model.

Use it over HTTPS in production. On Railway, the public domain already terminates TLS. The UI uses the same password for signing sessions, so changing the password logs out existing sessions.

The bot also exposes `/readyz` on `HEALTH_ADDR`. It fails when the database is down, the Discord gateway is not ready, or item data has not been synced. `/healthz` stays a simple database liveness check, so Railway restarts are not triggered by a short gateway reconnect.

Role IDs are copied from Discord with Developer Mode enabled: Server Settings, Roles, right click the role, Copy Role ID. The bot does not fetch role names, so enter the numeric IDs separated by commas, spaces, or newlines.

Existing guilds start with no roles after the migration. Only their owner and administrators can use the bot until at least one role is added.

## Discord commands

- `/lookup item:<name>`: autocomplete the synced item list, then post a stat card. No model call.
- `/about`: post an embed with what the bot can do, its limits, and how to get access. It states plainly that the bot is strong on facts and weak on opinions, and that curated clan guides are where the opinions come from.

## Beta notices

While `BETA_MODE` is on, the bot records every authorized use in the `users` table: Discord ID, username, display name, guild, use count, and timestamps. Tracking always runs, so the roster is already there when beta ends. The notice itself only goes out in beta.

A user sees the notice once. Mentions and replies get it by DM, because Discord only allows ephemeral messages in slash command responses. Slash commands get it as an ephemeral follow-up after the normal reply. If a user has DMs closed, the mention notice is skipped silently.

The notice explains that answers come from a curated knowledge base plus the wiki and live market data, links the GitHub repository for guides and fixes, and asks users to DM `ACCESS_CONTACT` when an answer looks wrong.

Set `BETA_DISCLAIMER` to override the built-in text. Set `BETA_MODE=false` to stop the notices without losing the tracked roster.

The roster stores Discord IDs, usernames, display names, guild IDs, and use counts. It is never logged and never leaves the database. Delete one user from **Usage**, or keep the roster only as long as the beta needs it.

## CLI commands

```bash
# Run the bot
./sherpa

# Ingest the wiki and curated guidance
./sherpa ingest

# Ingest ten documents from one source
./sherpa ingest -source warframe-wiki -limit 10

# Sync structured item stats from WFCD
./sherpa sync-items

# Force a refresh even when the WFCD version is unchanged
./sherpa sync-items -force

# Run retrieval evaluation
./sherpa eval

# Generate answers too (also writes eval/results.json)
./sherpa eval -answers

# Ask one question through the same retrieval and agent path
./sherpa ask -question "How much platinum is Mirage Prime worth?"

# Override the report path
./sherpa eval -answers -output /tmp/results.json

# Back up the database
./sherpa backup

# Authorize a guild and rotate its key
./sherpa guild add -guild <guild-id> -name "Server Name" -roles "<role-id>,<role-id>"
./sherpa guild list
./sherpa guild remove -guild <guild-id>
```

The report is written to `eval/results.json` by default and is gitignored. It includes each question, answer, source hit, guidance hit, term hit, and invalid link count.

## Logging

Logs go to stdout. Local runs use text and Railway uses JSON automatically; set `LOG_FORMAT` to override. `LOG_LEVEL` defaults to `info`; set `debug` for per-request, retrieval-stage, and tool-call lines.

Each answered mention and slash lookup logs one line with the guild, channel, user, Discord message IDs, sources used, tool calls, tokens, and timings. Mention and reply lines include a `discord.com/channels` jump link that opens the original message. Read the message there instead of in the logs.

Message text, prompts, and API keys are never logged. Denials, queue drops, retrieval warnings, answer failures, and OpenRouter retries log at warn or error, so a problem is visible without debug mode.

Mentions share `CHAT_MAX_CONCURRENT` answer slots. A mention waits `CHAT_QUEUE_WAIT_SECONDS` (default 15) for a free slot, then gets a busy reply at most once per channel per 30 seconds, so a launch burst never looks like a silent failure. `/lookup` autocomplete is lightly throttled per user to keep keystrokes from starving answers on the single SQLite connection.

## Railway

- One service, one volume mounted at `/data`.
- Set `DB_PATH=/data/sherpa.db`.
- Set `TOKEN` and `GAME_PROFILE=/app/config/warframe.yaml`.
- Set `OPENROUTER_API_KEY` only for CLI ingestion and evaluation. The Discord bot uses each guild's key.
- Set `ADMIN_USERNAME` and `ADMIN_PASSWORD` to enable the admin UI at `/admin/` on the public domain. Use a long random password.
- The health endpoint is `/healthz` on `HEALTH_ADDR`. Use `/readyz` for an external monitor that should also catch a lost Discord gateway or missing item data.
- The admin status page shows the deployed commit. Railway supplies `RAILWAY_GIT_COMMIT_SHA`; local builds fall back to `-ldflags "-X main.commit=..."` or the Go VCS stamp.
- Run `sherpa ingest` inside the service after the first deploy.
- Authorize guilds from the admin UI, or from the service shell: `railway ssh`, then `/sherpa guild add -guild <id>`. The bot reads the database on the next request, so no restart is needed.
- The container syncs item stats on start, before the bot. The sync is version-checked, so restarts are cheap.

## Item stats data

Item stats come from [WFCD warframe-items](https://github.com/WFCD/warframe-items), MIT licensed, generated from Warframe's own data. The sync checks the current package version and a local parser data version, so a parser change that adds fields triggers one refresh even when the package version is unchanged. Mod images come from the WFCD `wikiaThumbnail` URL on `wiki.warframe.com`.

## Design docs

- `GLOSSARY.md`
- `docs/adr/0001-sqlite-with-sqlite-vec.md`
- `docs/adr/0002-game-facts-are-grounded-or-labeled.md`
- `docs/adr/0003-prices-are-live-lookups.md`
- `docs/adr/0004-correct-build-red-flags.md`
- `docs/adr/0005-curated-guidance-drives-teaching.md`
- `docs/adr/0006-refuse-ungrounded-game-answers.md`
- `docs/adr/0007-guild-access-per-guild-keys.md`
- `docs/adr/0008-admin-ui-and-role-access.md`
- `docs/adr/0009-beta-user-tracking-and-about.md`

## License

MIT. See `LICENSE`.

## AI disclosure

Sherpa was built predominantly with AI models. Nearly all of the code, the design docs, and this README were written by AI coding agents in OpenCode working from prompts, reviews, and corrections by a single human maintainer. The human decided what to build and what the trust model must guarantee, read and pushed back on the output, and ran it; the models wrote most of the lines. Commit messages record the design rationale in the same way; many were drafted by the model and edited by the maintainer.
