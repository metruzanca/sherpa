# User-installable app and `/ask`

Sherpa can be installed to a Discord user account as well as to a guild. A user-installed app only reaches the bot through slash commands, so the bot registers a global `/ask question:<text>` command that runs the same identity pre-work, retrieval, memory, and agent path as mentions and replies. The other commands stay guild-only.

The `/ask` command supports both installation contexts and all three interaction contexts: guild channels, the bot DM, and private channels. Guild-scoped command registration for local development strips the global-only context fields, so user install requires global registration with `DISCORD_GUILD_ID` empty.

Answers in a guild where only the user install is active, and in private channels, are ephemeral. A guild-installed bot keeps public answers so ratings and trace reactions keep working, and a bot DM answer stays visible to the user.

A DM has no guild key. Instead of falling back to a global key, the bot finds an authorized guild where the invoking user is an allowed member and uses that guild's key and role check. If no authorized guild grants the user access, the command returns a denial message. This preserves the per-guild billing and role gate while letting a user run `/ask` from anywhere.

The admin guilds page and startup output both show the user install link. The Discord developer portal still needs User Install enabled in the app's installation settings, and the app-level install link must use the `applications.commands` scope with `integration_type=1`.
