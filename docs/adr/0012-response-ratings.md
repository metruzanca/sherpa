# Response ratings

Sherpa can be wrong in ways the logs do not show. A guided answer can be well grounded and still unhelpful, and the people reading it are the only ones who know. Ratings give the maintainer a short list of answers to review without adding another question to the prompt.

Every answer ends with a message that carries a thumbs up and a thumbs down reaction added by the bot. The bot adds them itself so the affordance is visible: a user sees the two reactions and learns that voting is possible. The reactions go on the final message only, so a split answer still has one place to vote and the link points at the end of the conversation.

The final message is recorded in `response_ratings` before the reactions are added. The row carries the message ID, guild, channel, full Discord link, the vote, the voter, and timestamps. A reaction on any other message is ignored, so error replies, denials, and beta notices never become rating rows. The bot ignores its own seed reactions.

One row is kept per answer, keyed by message ID. The newest vote wins; changing from thumbs up to thumbs down moves the answer between piles. Removing a reaction does not clear a stored vote, because the useful signal is the vote itself and reaction removal is hard to tell apart from a misclick.

The admin page at `/admin/ratings` lists voted answers in two piles, helpful and not helpful, newest first. Each row shows the text of the final message and links to it in Discord, so review starts from the actual reply without opening Discord just to identify it. Only the final message text is stored; the rest of a split answer is left in `user_turns`.

`RATINGS_ENABLED` gates the feature and is on by default. When it is off, the bot does not request the reaction intent, does not add reactions, and does not read or write ratings. Existing rows stay visible in the admin UI. Seeding reactions needs the Add Reactions permission, which the invite link includes; a guild that invited an older build must grant it on the bot's role or votes cannot be cast.
