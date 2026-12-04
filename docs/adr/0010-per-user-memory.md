# Per-user context memory

Sherpa answers each mention from the question alone, and a reply keeps only its reply chain. That is precise, but it makes the user repeat durable context: their platform, their main, their mastery rank, or what they are working toward. A guide should remember the player across conversations without turning into an ungrounded chatbot.

Memory has two parts. **Facts** are short durable statements about the user, such as "plays on PS5" or "mains Mesa". **Recent turns** are the last few user and assistant messages, so a follow-up question has something to refer to when it is not a reply. Both are stored per Discord user ID and apply across every server the bot is in, because the person is the same. Guild and channel are stored on each turn for debugging, not used to scope the prompt.

Facts are captured through a `remember` tool on the model's normal answer call. There is no second extraction call, so memory adds no latency or billing when the model does not use it. The model is told to save only durable personal context, never game facts, prices, questions, or guesses. One message may make at most three memory changes. A `forget` tool removes one exact fact when the user asks. Recent turns are captured automatically after a successful answer, deduplicated by Discord message ID so a gateway redelivery cannot double-save.

The prompt injects facts as a `<user_memory>` block and recent turns as chat history. The block is escaped, and the rules say it is personal context, never a source of game facts. FACTS, GUIDANCE, and item data always win. A reply chain wins over stored turns, so the precise chain is not duplicated. Facts still load on a reply.

Recent turns also reach retrieval. On a follow-up, the engine pulls the titles named in the last few turns, drops ones the current question already names, and adds them to the fact query with a lift below the current question's own titles. A coverage pass then fetches the section that answers the question for each named title, so a third named mod or a carried-over subject is not crowded out by See Also rows. Self-contained questions skip the conversation context entirely.

The caps are deliberately small: eight facts, 200 characters each and 1,000 in total, plus six messages capped at 1,500 characters. Old facts and turns are evicted oldest first. The context budget subtracts the memory block, so retrieval does not grow past `CHAT_MAX_CONTEXT_CHARS`. Every cap is configurable, and `MEMORY_ENABLED=false` turns the feature off.

Because memory is global, an answer in one server can be shaped by something the user said in another. The rules forbid revealing memory unprompted, which keeps the common case quiet, but a user can still see their own context echoed in a different community. Per-server memory is the switch if that becomes a problem. `/memory` lets a user view or clear their facts and turns. Deleting a user from the admin UI purges both tables, so the roster and the memory leave together.

Memory is not a claim about the game. It is a note about the person. That keeps the grounding rule intact: a stored fact cannot make an answer sourced.
