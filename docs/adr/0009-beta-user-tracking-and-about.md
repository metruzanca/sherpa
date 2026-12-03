# Beta user tracking and `/about`

The beta needs two things a public bot does not: a record of who actually used it, so they can be reached, and a way to explain its limits without waiting for a question.

Every authorized use is recorded in the `users` table: Discord ID, username, display name, the guild, a use count, first and last seen, and when the beta notice was sent. Tracking runs regardless of `BETA_MODE`, so the roster survives the end of beta. The notice is gated by `BETA_MODE`.

The notice goes out once per user. `ClaimDisclaimer` is a single conditional `UPDATE`, so two concurrent first messages cannot both send it. Slash commands get the notice as an ephemeral follow-up after the real response, which Discord allows because the interaction is still open. Mentions and replies cannot be ephemeral, so they get a DM. DM failure is logged at debug and dropped, because the alternative is a public channel post for a first-time user. A DM never blocks the answer.

The notice itself explains the source mix in plain terms: a curated knowledge base plus the wiki and live market data. It links the repository for guides and fixes and asks users to DM `ACCESS_CONTACT` when an answer looks wrong, because steering the bot takes ongoing curation.

`/about` is a slash command that posts an embed with capabilities, limits, and access contact. It requires an authorized guild and key but skips the role allowlist. It uses no model, no key, and no guild data, so role-less members and members who were just denied a command can read it. The `Access` field names `ACCESS_CONTACT`.

The description sets expectations in one line: the bot is a wiki bot, strong on facts and weak on opinions, so a niche pick that is secretly great may not get its due. The `Opinions` field explains the exception. Curated clan guides supply the recommendations, and coverage grows as guides are added. That keeps the promise honest: opinions exist only where a guide exists.

The game name in the embed comes from the active profile, so the core stays game-agnostic. Unauthorized guilds still get the normal access message, and `/about` reaches them only when commands are registered globally.
