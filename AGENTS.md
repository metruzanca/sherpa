# Sherpa agent guide

Sherpa is a Discord bot that answers game questions from a curated knowledge base. Warframe is the first game. The core is game-agnostic.

## Commands

```bash
go build ./...
go test ./...
go vet ./...
go run ./cmd/sherpa help
go run ./cmd/sherpa sync-items
go run ./cmd/sherpa eval
```

## Deploys

- Sherpa runs on Railway. Never run `sherpa ingest` against a local database.
- The Railway service ingests incrementally on startup when `INGEST_ON_START=true`. It checks page revisions and only re-fetches changed pages.
- When a wiki source sets `seed_from_guidance: true`, every `related_pages` entry in a curated guide becomes a wiki seed automatically.
- Manual fallback: `railway ssh -s sherpa /sherpa ingest`.
- Run `/sherpa eval -answers -strict` after prompt or guide changes.
- After deploy, check the startup ingest and eval logs. Roll back if ingestion reports errors or the eval fails.

## Architecture

- `cmd/sherpa`: CLI entrypoint. Runs the bot, ingestion, eval, and backup.
- `internal/config`: environment config and the game profile.
- `internal/kb`: SQLite store, migrations, FTS5, sqlite-vec, hybrid search.
- `internal/retrieve`: two-lane retrieval, guidance expansion, fact query expansion.
- `internal/ingest`: chunking and the ingestion pipeline.
- `internal/items`: WFCD item stats sync and parsing.
- `internal/source`: the adapter interface.
- `internal/sources/mediawiki`: generic MediaWiki adapter.
- `internal/sources/curated`: Markdown guidance adapter.
- `internal/llm`: OpenRouter chat and embeddings clients.
- `internal/agent`: prompt assembly, grounding rules, citation validation.
- `internal/discord`: mention, reply, and slash command adapter.
- `internal/admin`: guild admin UI, login, and session handling.
- `internal/eval`: golden-set runner.

## Rules

- Never import `discordgo` from `agent`, `kb`, `ingest`, or `source`.
- Never put Warframe-specific logic in the core. Put it in a profile, an adapter, or `internal/sources/warframe` when one exists.
- Sources have a role. Facts are current details. Guidance is how the clan teaches. Never let guidance override current facts on numbers, drop locations, or patch changes.
- A matched guide drives structure, emphasis, and recommendation. Facts fill in current details.
- Game facts must come from retrieved chunks or a live tool. If the corpus does not cover a game fact, refuse. Do not use model knowledge.
- Live prices come only from the `get_price` tool. Never guess, cache in the prompt, or use model memory for a price. Price from buy orders only; sell orders are ignored.
- Item stats come only from the WFCD `warframe-items` data and the `query_item_stats` tool. Never guess stats from model memory.
- Named items always get a deterministic WFCD lookup before the model answers. Do not rely on the model to choose the tool for item questions.
- An item WFCD marks unreleased is not obtainable. Answer that plainly, name no source, and never recommend it.
- Item data syncs from WFCD on container start and is version-checked. Do not vendor a snapshot.
- Item images come only from WFCD `wikiaThumbnail` URLs on `wiki.warframe.com`.
- Common game abbreviations live in the game profile and are expanded before retrieval. Do not hardcode them in the core.
- Validate every emitted link against retrieved fact URLs, or public guide URLs.
- Link only `https://wiki.warframe.com`. The Fandom wiki is retired and banned, and video links are banned because the bot cannot cite them. `TestGuidesLinkToLiveWikiOnly` fails the build if either appears under `curated/`.
- Chat triggers only on mentions and replies to the bot.
- Every Discord entry point must check guild access first: mentions, replies, slash commands, and autocomplete. Require an authorized guild, a per-guild OpenRouter key, and an allowed member role.
- `/about` keeps the guild and key check but skips the role allowlist. It exposes no guild data, and role-less members need it most.
- Guild owners and members with the Administrator permission bypass the role allowlist. With no roles configured, only they can use the bot.
- Use the guild's OpenRouter key for chat and embeddings. The Discord bot never falls back to a global key.
- Unauthorized guilds get only the access message. An authorized guild whose key OpenRouter rejects with 401, 402, or 403 gets the key-error message. Members without an allowed role get the role message. Never reveal key status to an unauthorized guild.
- Never log or print a full OpenRouter key. Mask it in the CLI and admin UI.
- The admin UI is disabled unless `ADMIN_USERNAME` and `ADMIN_PASSWORD` are both set. Keep CSRF protection and signed session cookies. Serve it over HTTPS.
- Slash lookups read the WFCD item tables directly. Never route them through the LLM.
- Use `github.com/charmbracelet/log`. Never log message text, prompts, or API keys.
- SQLite migrations are append-only. Add a new entry, never edit a shipped one.
- Keep the bot small. Prefer removing features over adding them.
- Guidance and replies stay simple. Give the minimum knowledge that makes the build work, then stop. Elaborate defensive setups are level cap tech, not the default.

## Testing

- Prefer pure functions and `t.TempDir()` databases.
- Do not call live Discord, the wiki, or OpenRouter in tests.
- Use fakes for `llm.Embedder` and `source.Adapter`.
- Run `gofmt -w`, `go build ./...`, `go test ./...`, and `go vet ./...` before finishing.
