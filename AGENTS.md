# Sherpa agent guide

Sherpa is a Discord bot that answers game questions from a curated knowledge base. Warframe is the first game; the core is game-agnostic. Facts are current details from the wiki and live tools. Guidance is how the project teaches. Facts win on numbers, drops, and patches.

This is a one-person project. Keep the bot small, prefer removing features, and spend effort on guidance before code.

## Workflow

Every change follows one loop. Do not commit or push before it is green locally.

1. `gofmt -w` the files you touched.
2. `go build ./...`, `go test ./...`, `go vet ./...`.
3. `go run ./cmd/sherpa ingest`.
4. `go run ./cmd/sherpa eval -changed main -strict`.
5. Commit with a conventional commit.

An answer or retrieval change starts from a failing eval case: add or update the case, watch it fail, then make it pass. The eval is the spec for this repo.

The repo ships `.githooks/pre-commit`, which runs the mechanical checks. Install it once per clone with `git config core.hooksPath .githooks`.

Recent bad answers are the best spec for the next change. Read them with `go run ./cmd/sherpa ratings -vote down -limit 20`, or add `-json` for a report.

`-changed main` selects only the questions the diff can affect and prints why. A curated guide change runs the questions that expect that guide, a test, admin, dashboard, or Discord change runs none, and a core change (`internal/retrieve`, `internal/kb`, `internal/agent`, `internal/llm`, `internal/ingest`, `internal/sources`, the game profile) runs all. `-id`, `-fact-type`, and `-guidance` select by hand. A filtered run does not write a report unless you pass `-output`. The default is `eval/results.json` for the corpus check, or `eval/results-answers.json` with `-answers`, so the two reports never overwrite each other.

Before a release, and after any change to the model, the prompt, or the tools, run the full set with answers and review the report:

```sh
go run ./cmd/sherpa eval -answers -full -strict
```

`-full` confirms the spend. An answered run over 25 questions refuses without it, because a full set can make hundreds of model calls.

Eval defaults to one question at a time. Raise `-concurrency` only when no other run is using the same OpenRouter account; overlapping runs can trip a 402 as easily as a depleted balance.

Without `-answers`, eval is a cheap corpus check: it runs `SearchFacts` and `SearchGuidance` and grades what those lanes return. With `-answers`, it runs the agent and grades the sources it actually searched. The answered run selects core questions by default; `-all` adds the corpus-only ones. Use the corpus check per change and the answered run before a release.

Do not commit with source or guidance failures. `-answers` checks answer terms, length, forbidden terms, item hits, tool use, and links; `-strict` gates sources and guidance only, so read the report.

Changes limited to the admin UI (`internal/admin`), the public dashboard (`internal/dashboard`), or the Discord surface (`internal/discord`) skip steps 3 and 4. They do not touch retrieval, the corpus, or guidance; `gofmt`, build, test, and vet still apply.

Push to `main` is the deploy. Railway watches the repository and builds the pushed commit; there is no other deploy path. Never `railway up`, because it uploads the working tree and bypasses the commit.

A deploy is green when all three hold:

- The deployment for that commit reaches SUCCESS.
- The logs contain no `item sync failed`.
- `startup ingest finished` reports `errors=0`, and `changed` is consistent with what changed.

Check this in Railway, normally the dashboard or the Railway MCP; use the CLI only when debugging. The admin page shows the running commit, which confirms the deploy matches the push.

If startup ingest fails, wait for it to release the ingest lock, then run `ingest` inside the service, or roll back in Railway. A rollback is temporary: revert the commit and push the fix. Run `sherpa backup` before deploying a migration.

## Ingestion

- Local ingestion writes `./data/sherpa.db` and exists for development and evals. Evals never run on Railway.
- Startup ingest runs after the health check is up, in its own goroutine on its own database connection. It holds `DB_PATH.ingest.lock`, so the bot keeps answering from the old corpus while new chunks are written, and a second ingest refuses to start.
- Two schedules share that lock. A full category sweep checks page revisions and refreshes stale and deprecated documents. A RecentChanges feed polls `list=recentchanges`, filters new pages through the configured categories and seeds, and ingests only the changed refs. The feed skips the stale sweep, so it cannot retire the rest of the corpus.
- New item pages often appear before the wiki adds their category. The feed reads the lead wikitext and accepts a page when it transcludes one of the source's `discovery_templates` (`ModBox`, `WeaponInfoboxAutomatic`, `ArcaneBox`, `WarframeInfobox`, and similar). Template-matched titles are stored as dynamic seeds in `source_checkpoints` and merged into the full sweep, so they stay active and keep getting revision checks. Other uncategorized pages still wait for the wiki.
- Both default to once a day: `INGEST_REFRESH_HOURS=24`, `INGEST_CHANGES_BUSY_MINUTES=1440`. Lower the busy interval during a release. The change feed can back off from the busy interval to the quiet interval after `INGEST_CHANGES_QUIET_CYCLES` quiet checks; a busy cycle resets it.
- `internal/settings` holds the live cadence. Environment values are the defaults; the admin `/admin/ingest` page writes overrides to the `settings` table and wakes the scheduler without a restart. The cursor, current interval, and quiet streak live in `source_checkpoints`.
- The change feed handles new pages, edits to existing documents, and move targets. Deletes and stale documents are left to the full sweep. A new page must match a configured category, seed, or discovery template; other uncategorized pages wait until the wiki categorizes them.
- When a wiki source sets `seed_from_guidance: true`, every `related_pages` entry in a curated guide becomes a wiki seed automatically.
- Pages in the wiki's `Category:Archived` are retired at ingest: their chunks and vectors are deleted, their refs are skipped, and `deprecated_pages` in the profile covers pages the category misses and names the replacement. An archived page is never a source. A question that names one gets a title-only notice, never its text.
- Railway volumes are not mounted during pre-deploy, so ingest cannot run in a pre-deploy command. Item sync runs in the entrypoint before the bot.

## Architecture

- `cmd/sherpa` is the entrypoint for the bot, ingest, eval, and backup. `internal/config` holds environment config and the game profile.
- Data: `internal/kb` (SQLite, FTS5, sqlite-vec, hybrid search), `internal/ingest`, `internal/retrieve`, `internal/items`, `internal/riven`, `internal/source`, `internal/sources/*`.
- Model: `internal/llm` (OpenRouter chat and embeddings), `internal/agent` (prompt assembly, grounding, citation validation), `internal/exemplar` (style examples loaded from `curated/exemplars/`).
- Surfaces: `internal/discord`, `internal/admin`, `internal/dashboard`, `internal/eval`.
- Decisions live in `docs/adr/`. Read the relevant one before changing retrieval, grounding, access, or the build, and add one for a hard-to-reverse choice.
- The admin UI is a gothic app. Edit `internal/admin/app.gth`, run `go generate ./internal/admin`, and commit the generated `*_gothic.go` and `*_gothic.js`. Pin gothic in `go.mod`; never use a local `replace`, because Railway builds the pushed repo. Admin models must not name a field `Error`, because gothic lowers `.Error` selectors to JavaScript `.message`.
- The public dashboard at `/` is served by `internal/dashboard` and requires no login. It renders aggregate counts only. Never expose message text, user or guild ids, or links there.

## Rules

- Never import `discordgo` from `agent`, `kb`, `ingest`, or `source`.
- Keep Warframe specifics in the profile, an adapter, or `internal/sources/warframe`, never in the core.
- A curated guide for one specific, tested loadout sets `build: true` in frontmatter. General teaching guides leave it off, so the prompt can tell a tested build from a starting point.
- A matched guide drives structure, emphasis, and recommendation. Facts fill in current numbers, drops, and patches. Guidance never overrides facts.
- Exemplars live in `curated/exemplars/warframe/`, one YAML file per intent, loaded by `internal/exemplar`. They teach answer shape and voice only, never facts: the block carries its own no-reuse rule, and an exemplar is never a source. Cap three pairs per intent, keep each answer under 400 runes, and add one only when an eval case proves it helps or holds steady. Delete the ones that stop earning the slot.
- Game facts come only from retrieved chunks or a live tool. If the corpus does not cover a fact, refuse. Model knowledge is not a source.
- Updates, Devstreams, and Devshorts are newswire, not facts. They live in a source with role `news`, are reachable only through `search_newswire`, and must never answer a current-state question. Treat streams and future updates as unconfirmed.
- Retrieval is model-driven. The bot resolves identity before the model (abbreviations, the WFCD item lookup, myth, retired pages), then the agent calls `search_facts`, `search_guidance`, and `read_page`. A game answer that never searched is refused, and the allowed URL set is the union of the search results. There is no pre-retrieved pack and no second mode.
- The in-world running jokes are lore, listed in `myth_items` in the game profile. A myth question is answered only from its `fact_type: myth` guide, never from WFCD or the wiki, and the item tool is withheld so a lookup miss cannot become a refusal. Keep the list short and explicit. This is the only exception to the refusal rule.
- Riven grades come only from `grade_riven`, which assumes the 1.2x disposition after Hotfix 44.1.3 (22 October 2026). A riven rolled before then cannot be graded on current ranges. A grade is roll quality only and never says the stats suit the weapon. Recommended rolls come from the live Rolls & Resources sheet, with an embedded fallback; they are community advice, not game facts. Name the sheet and never link it. Never quote a specific rolled riven's price from its grade.
- Live prices come only from `get_price`, `get_price_history`, and `get_market_activity`. Sell orders (the Sellers tab) are the only price source; the tools do not return a buy side, so never quote buy orders, flips, or price margins. Prices must respect rank, subtype, Ayatan star count, charges, and bulk per-trade pricing. Never guess, cache in the prompt, or use model memory.
- Per-user memory is personal context only: platform, main, goals, playstyle. It never counts as a game fact and never overrides FACTS or GUIDANCE. Durable facts are saved with the `remember` tool, recent turns are stored automatically, and both are capped. `/memory` shows and clears them. Deleting a user purges their memory.
- Item stats come only from WFCD `warframe-items` via `query_item_stats`, and every named item gets its deterministic WFCD lookup before the model answers.
- Item stats belong to an attack mode. The base block is the default fire's aggregate, and each named attack is its own form; name the mode a number came from and never blend forms. WFCD has no "which mode matters" field, so that choice lives in the Incarnons guide, never in a guess.
- An item WFCD marks unreleased is not obtainable. Say so plainly, name no source, and never recommend it.
- Item data syncs from WFCD at container start and is version-checked. Do not vendor a snapshot. Images come only from WFCD `wikiaThumbnail` URLs on `wiki.warframe.com`.
- Common abbreviations live in the game profile and expand before retrieval.
- Validate every emitted link against retrieved fact URLs or public guide URLs, and link only `https://wiki.warframe.com`. Fandom and video links are banned; `TestGuidesLinkToLiveWikiOnly` enforces it under `curated/`.
- Every Discord entry point checks guild access first: mentions, replies, slash commands, autocomplete. Chat triggers only on mentions and replies to the bot. Images come from the current message and, on a mention, from the message it replies to; a mention drops that message's text, links, and history. Require an authorized guild, a per-guild OpenRouter key, and an allowed member role. `/about` keeps the guild and key check but skips the role allowlist.
- Guild owners and Administrators bypass the role allowlist. With no roles configured, only they can use the bot.
- Use the guild's OpenRouter key for chat and embeddings, and never fall back to a global key. Unauthorized guilds get only the access message. An authorized guild whose key OpenRouter rejects with 401, 402, or 403 gets the key error. Members without an allowed role get the role message. Never reveal key status to an unauthorized guild.
- Never log or print a full OpenRouter key. Mask it in the CLI and admin UI. Use `github.com/charmbracelet/log`, and never log message text, prompts, or keys.
- The admin UI is disabled unless `ADMIN_USERNAME` and `ADMIN_PASSWORD` are both set. Keep CSRF protection and signed session cookies. Serve it over HTTPS.
- Slash lookups read the WFCD item tables directly, never through the LLM.
- SQLite migrations are append-only. Add a new entry, never edit a shipped one.
- Guidance and replies stay simple: the minimum knowledge that makes the build work, then stop. Elaborate defensive setups are level cap tech, not the default.

## Testing

- Prefer pure functions and `t.TempDir()` databases.
- Do not call live Discord, the wiki, or OpenRouter in tests. Use fakes for `llm.Embedder` and `source.Adapter`.
