# Source: Notion guide scrape

Raw baseline scraped from the "Metru's Warframe Guide" Notion workspace on
2026-12-01. This is **input material, not ingested content**. Nothing in this
directory is read by `sherpa ingest`; the curated adapter only walks
`curated/warframe/`.

Purpose: preserve what the clan already teaches so the curated guides in
`curated/warframe/` can be rewritten from it rather than reinvented.

Two edits were applied to the raw text on the way in:

- Every `warframe.fandom.com/wiki/` link was rewritten to `wiki.warframe.com/w/`.
  The Fandom wiki is retired and is banned in this repo.
- Video embeds and clip links were removed. The bot cannot watch them, and they
  cannot be cited.

Known data errors are marked inline where they occur rather than silently fixed,
so the rewrite can see what changed.

Rules when promoting this material into `curated/warframe/`:

- The wiki stays the fact layer. Anything numeric, any drop location, any mod stat,
  gets re-checked against `wiki.warframe.com` before it ships as guidance.
- Anything marked WIP or DRAFT stays out.
- Content is rewritten for retrieval, not copied. One idea per `##` heading.
- Outdated claims are dropped, not carried forward.

## Inventory

| File | Source page | State |
| --- | --- | --- |
| `root.md` | Metru's Warframe Guide | index page |
| `gear-progression.md` | Gear Progression | best page in the tree, wiki-cited, verified 2026-11-29 |
| `warframe-guide-to-damage.md` | Warframe Guide to Damage | usable, core teaching |
| `operator-focus-recommendations.md` | Operator Focus Recommendations | usable, all five schools |
| `damage-diminishing-returns.md` | Damage Diminishing Returns | usable, has the worked math |
| `weapon-recommendations.md` | Weapon Recommendations | usable, MR-gated lists, two MR errors marked |
| `what-mods-to-farm.md` | What Mods to Farm | half written, five empty sections |
| `kuva-weapon-guide.md` | Kuva Weapon Guide | WIP marker, but the farm steps are real |
| `galvanized-mods.md` | Galvanized Mods | usable, short |
| `unlocking-steel-path.md` | Unlocking Steel Path | usable checklist, superseded by gear-progression |
| `special-damage-mods.md` | Special Damage Mods | bare checklist, no explanations |
| `tenet-weapon-guide.md` | Tenet Weapon Guide | prerequisites only |
| `new-player-traps.md` | New Player Traps | one trap written of many promised |
| `easy-mastery.md` | Easy Mastery | table only, no reasoning |
| `gun-condition-overload.md` | Gun Condition Overload | DRAFT |
| `databases.md` | mod/progenitor databases | mod lists the pages link to |

Empty or unusable, kept only to record that they were checked:

| File | Source page | Why |
| --- | --- | --- |
| `myth-busting-incarnons.md` | Myth Busting: Incarnons | argument was entirely in clips, left out on purpose |
| `level-cap.md` | Level Cap | one video, no text |
| `recommended-settings.md` | Recommended Settings | one table row, FOV 90 |

Not scraped: the Mods WIP database, Builds, Fashionframe, Arcanes collections,
MR Crafting Tree, Clan Dojo Guide, Faction Agnostic, Crush Steel Path with budget
builds.
