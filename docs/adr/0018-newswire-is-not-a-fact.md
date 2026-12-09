# Newswire is not a fact

A current-state question reached `Update 33`, a 2023 page that describes the Duviri starting path that the same page later records as removed. The page was correct as a record and wrong as a fact about the live game. The old corpus treated every wiki page as a mechanics fact with the same authority, so an update page could outrank `Awakening` and `Vor's Prize` for a new-player question.

Updates, Devstreams, and Devshorts are dated records of the development process. They are useful when the question names them, and harmful when they answer a current-state question. They now live in a `warframe-newswire` source with role `news`. The facts lanes select role `facts`, and the guidance lane selects role `guidance`, so the newswire is invisible to `search_facts`, the corpus check, and the subject coverage passes without any new filter SQL. The agent reaches it only through `search_newswire`, which covers updates, Devstreams, and Devshorts and keeps the earliest-first ordering for "first mentioned" Devstream questions. `read_page` drops news chunks when the model does not name a role, so an exact title cannot bypass the tool.

The tradeoff is that patch-note and announcement questions now need the tool and must be labeled as dated or unconfirmed. That is the point. A shipped update is a record of what changed in that update. A Devstream or Devshort is developer process, and a named future update is unconfirmed until its page says it shipped. The prompt forbids giving newswire material a drop source, price, build, or recommendation.

Lower authority was rejected because relevance can still put a stale update page above a canonical one, and the authority boost is not a filter. Deprecation was rejected because the wiki has not retired these pages, and a retired notice on a named update would be false. A later confirmed-news tool can sit beside the newswire, but current-state answers stay on the facts corpus.

Renumbered from ADR 0017 so every decision has a unique number.
