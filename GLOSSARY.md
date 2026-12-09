# Sherpa

Sherpa is a Discord bot that answers game questions from a curated knowledge base, cites its sources when useful, and gives opinionated recommendations.

## Language

**Game Profile**:
The binding between one Sherpa deployment and the single game it serves.
_Avoid_: game config, bot config

**Knowledge Base**:
The curated corpus of Sources a deployment may answer from.
_Avoid_: index, dataset, corpus

**Fact Type**:
A category of game knowledge with its own source authority, such as items, mechanics, prices, builds, or meta.
_Avoid_: fact domain, topic

**Source**:
An upstream provider of game information, such as a wiki, price site, patch notes, guide, or video.
_Avoid_: site, resource

**Source Authority**:
A Source's rank inside one Fact Type.
_Avoid_: trust level, priority

**Source Role**:
Whether a Source supplies facts or guidance. Facts are current details. Guidance is how the project teaches a topic.
_Avoid_: source type, tier

**Source Tier**:
A global trust rank used only as a tiebreaker when Sources have equal authority in a Fact Type.
_Avoid_: trust level, priority

**Document**:
One ingested page, article, patch note, or video transcript from a Source.
_Avoid_: page, record, item

**Chunk**:
A retrievable slice of a Document, carrying its section or timestamp location.
_Avoid_: fragment, passage, segment

**Item Alias**:
A known name for the same game item across the wiki, the market, and player speech.
_Avoid_: synonym, nickname

**Claim**:
A statement about the game that can be judged against the Knowledge Base.
_Avoid_: fact, assertion

**Fact Check**:
A reply that judges whether a Claim is supported, contradicted, or unresolved by the Knowledge Base.
_Avoid_: verification, truth check

**Citation**:
A link from an answer back to the Source location that supports it, included when the link exists and helps the reader verify the claim.
_Avoid_: reference, source link

**Grounded Answer**:
An answer whose game facts come from retrieved Chunks or a Live Fact.
_Avoid_: RAG answer

**No-Source Reply**:
A reply that states Sherpa cannot back up a game fact from the Knowledge Base and does not guess.
_Avoid_: fallback, guess, hallucination

**Live Fact**:
A fact whose value changes continuously and is fetched at answer time, such as a price.
_Avoid_: realtime fact, dynamic fact

**Stored Fact**:
A fact stable enough to ingest into the Knowledge Base.
_Avoid_: static fact

**Recommendation**:
Sherpa's opinionated advice for what the player should do, kept separate from cited game facts and often drawn from Curated Guidance.
_Avoid_: suggestion, take

**Curated Guidance**:
Opinionated teaching material written or approved by the maintainers, used to shape how Sherpa explains a topic.
_Avoid_: opinion, house style

**Build Principle**:
A curated rule about how a game system scales, used to judge whether a build choice is sound.
_Avoid_: rule, formula

**Build Red Flag**:
A build choice that looks effective but violates a Build Principle and usually wastes a slot or a multiplier.
_Avoid_: noob trap, trap

**Build Critique**:
An answer that evaluates a build, names any Build Red Flags, explains why, and offers a better option.
_Avoid_: build review, roast

**Ingestion Run**:
One execution of the pipeline that turns Source content into Documents, Chunks, and vectors.
_Avoid_: import, scrape, crawl

**Source Adapter**:
The component that knows how to read one kind of Source and turn it into Documents.
_Avoid_: scraper, connector

**Plugin**:
An external Source Adapter loaded as a separate process.
_Avoid_: extension, addon

**Curated Build**:
A build reviewed and approved by the community, as opposed to an arbitrary public build.
_Avoid_: user build, Overframe build

**Tested Build**:
A Curated Build tagged `build: true`, with exact mods and a play loop, presented as a verified loadout.
_Avoid_: meta build, best build

**Item-Level Guidance**:
Curated Guidance that names a specific item and the mods or steps for that item, as opposed to a general pattern.
_Avoid_: weapon guide, specific guide

**Grounding Check**:
The deterministic pass that compares an answer's item names, loadout, and stat numbers against the retrieved sources, retries once, then returns a No-Source Reply if they still do not match.
_Avoid_: citation check, hallucination filter

**Retrieval**:
How a request reaches the Knowledge Base: resolve identity before the model, then let the agent search with `search_facts`, `search_guidance`, and `read_page`. A game question must search before it is answered.
_Avoid_: retrieval mode, RAG mode, agentic RAG

**Identity Pre-work**:
The deterministic resolution before the model runs: abbreviations, the WFCD item lookup, myth detection, and retired pages.
_Avoid_: pre-retrieval, context pack

**Knowledge Search**:
One search-tool call. It merges the model's query with the original question, so a paraphrase cannot lose the page the question reaches.
_Avoid_: lookup, query

**User Memory**:
The durable personal context Sherpa keeps for one Discord user across servers.
_Avoid_: profile, history, context

**User Fact**:
One short statement a user shares about themselves, such as platform or main, stored in User Memory.
_Avoid_: preference, note, attribute

**Recent Turns**:
The last few messages exchanged with a user, kept so a follow-up has context without a reply chain.
_Avoid_: transcript, log, chat history

**Patch**:
A game version whose changes can invalidate older knowledge.
_Avoid_: update, version
