# Live vendor catalogs and world state are lookups, not ingested documents

Cycles, rotations, vendor stock, and reset timers change during the day. A page ingested this morning can be wrong this evening, and a rotating vendor's current selection is not stable enough to store as a fact. Sherpa answers these questions from live tools instead.

The vendor catalog comes from the wiki's `Module:Vendors/data`. The module is a Lua table literal with currencies, rank requirements, prices, and restock cadence for every NPC vendor. Sherpa parses the table with a restricted literal parser that rejects code, so a remote page cannot execute Lua. The parsed catalog is cached in memory and refreshed on a timer. It is not added to the Knowledge Base.

Live state comes from `api.warframestat.us`. It supplies cycles, resets, the Void Trader and Varzia windows, Darvo's daily deal, Steel Path, Archon Hunt, Nightwave, the 1999 calendar, fissures, sortie, arbitration, invasions, Archimedea, Simaris, and events. The response is cached briefly per platform and served stale for a short window when the API is down.

The catalog is not proof of stock. It lists what a vendor can sell and how often the stock changes. For Acrithis and Eleanor, Sherpa gives the pool and the reset time, not the current selection. Event vendors remain unavailable until live state says the event is running. Baro Ki'Teer and Darvo are live-only and are read from world state.

Prices from a vendor stay in that vendor's currency. A Standing, ducat, credit, or event-currency price is never converted to platinum or compared with warframe.market. The In-Game Market and Darvo quote platinum directly.

The consequence is that vendor and world-state answers depend on two public services. Both are cached, both have stale fallbacks, and both fail closed with a plain "not available" answer rather than a guess. Neither service is called from unit tests.
