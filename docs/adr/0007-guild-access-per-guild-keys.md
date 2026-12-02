# Guild access and per-guild OpenRouter keys

Sherpa is moving from a single clan server to a public bot. A public bot can be invited by anyone, and a single shared OpenRouter key would let any server spend the owner's credits. The bot therefore requires an allowlisted guild with its own OpenRouter key for every entry point, including `/lookup`, which does not call the model. The gate runs before any retrieval, history fetch, or model call.

Guild IDs and keys live in the `guilds` table and are managed with `sherpa guild add`, `sherpa guild list`, and `sherpa guild remove`. The bot reads the table on each attempt, so adding or rotating a key needs no restart. Keys are never logged, and only masked keys are printed.

The Discord bot has no global key fallback. Each request carries the guild's key through the context into the chat and embedding clients. All guilds share the same knowledge base, model, and guidance; only billing and rate limits are per guild.

An unauthorized guild, or a guild with no stored key, gets one generic message telling it to DM the configured contact. A key that OpenRouter rejects with 401, 402, or 403 gets a separate message for an authorized guild. Mention denials are rate limited per guild.

The bot does not auto-leave unauthorized guilds, so the denial message can be delivered. It logs unauthorized joins and attempts. Because keys are stored in SQLite, the database and its backups must stay private.
