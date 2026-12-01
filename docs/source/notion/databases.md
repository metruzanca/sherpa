# Mod databases

Scraped from Notion databases on 2026-12-01. The pages in this directory link to
these instead of listing them as text, so the lists are captured separately here.

## Mods (corrupted + nightmare)

Data source: "Mods" (`collection://8d489b16-0696-41fd-9bb0-3b26904520f8`)

The Corrupted and Nightmare tables on "What Mods to Farm" are both filtered views
of this one database.

| Name | Tags |
| --- | --- |
| Anemic Agility | corrupted, pistol |
| Blind Rage | corrupted, warframe |
| Catalyzing Shields | corrupted, warframe |
| Corrupt Charge | corrupted, melee |
| Creeping Bullseye | corrupted, pistol |
| Critical Deceleration | corrupted, shotgun |
| Critical Delay | corrupted, rifle |
| Fleeting Expertise | corrupted, warframe |
| Narrow Minded | corrupted, warframe |
| Overextended | corrupted, warframe |
| Transient Fortitude | corrupted, warframe |
| Vile Acceleration | corrupted, rifle |
| Vile Precision | corrupted, rifle |
| Animal Instinct | nightmare |
| Blaze | nightmare |
| Chilling Reload | nightmare |
| Constitution | nightmare |
| Focus Energy | nightmare |
| Hammer Shot | nightmare |
| Lethal Torrent | nightmare |
| Shred | nightmare |

The database also has a `Wiki Page` column with one link per row. They all point
at the retired Fandom wiki, so every one of them needs rewriting to
`wiki.warframe.com/w/` before use. One is also wrong: Shred links to `wiki/Blaze`.

## Warframe Elemental Mods

Data source: `collection://7691ae2b-b4c2-454f-8481-64f1999e13b8`

The 90% and 60/60 elemental mods by weapon type and element, with the farm for
each.

| Weapon | Element | Mod | Class | Drop |
| --- | --- | --- | --- | --- |
| Primary | Cold | Cryo Rounds | 90% | Most enemies |
| Primary | Cold | Rime Rounds | 60/60 | Tier 2 Spy |
| Primary | Electric | High Voltage | 60/60 | Hive and Baro |
| Primary | Heat | Hellfire | 90% | Most enemies |
| Primary | Heat | Thermite Rounds | 60/60 | Tier 3 Spy |
| Primary | Toxin | Infected Clip | 90% | Most enemies |
| Primary | Toxin | Malignant Force | 60/60 | Corrupted Vor |
| Shotgun | Cold | Charged Shell | 90% | Most enemies |
| Shotgun | Cold | Frigid Blast | 60/60 | Tier 3 Spy |
| Shotgun | Electric | Shell Shock | 60/60 | Hive and Baro |
| Shotgun | Heat | Incendiary Coat | 90% | Most enemies |
| Shotgun | Heat | Scattering Inferno | 60/60 | Tier 2 Spy |
| Shotgun | Toxin | Contagious Spread | 90% | Most enemies |
| Shotgun | Toxin | Toxic Barrage | 60/60 | Corrupted Vor |
| Secondary | Cold | Deep Freeze | 90% | Most enemies |
| Secondary | Cold | Frostbite | 60/60 | Tier 3 Spy |
| Secondary | Electric | Convulsion | 90% | Most enemies |
| Secondary | Electric | Jolt | 60/60 | Baro |
| Secondary | Heat | Heated Charge | 90% | Most enemies |
| Secondary | Heat | Scorch | 60/60 | Tier 3 Spy |
| Secondary | Toxin | Pathogen Rounds | 90% | Most enemies |
| Secondary | Toxin | Pistol Pestilence | 60/60 | Corrupted Vor |
| Melee | Cold | North Wind | 90% | Most enemies |
| Melee | Cold | Vicious Frost | 60/60 | Tier 1 Spy |
| Melee | Electric | Shocking Touch | 90% | Most enemies |
| Melee | Electric | Voltaic Strike | 60/60 | Baro |
| Melee | Heat | Molten Impact | 90% | Most enemies |
| Melee | Heat | Volcanic Edge | 60/60 | Tier 1 Spy |
| Melee | Toxin | Fever Strike | 90% | Most enemies |
| Melee | Toxin | Virulent Scourge | 60/60 | Corrupted Vor |

Data errors in the source, fix before using:

- "Convultion" should be Convulsion.
- Stormbringer is listed as Shotgun/Cold 90%. Stormbringer is Electric. It looks
  like a row was entered with the wrong element, and no Shotgun Electric 90% mod
  exists in this table.
- No shotgun Toxin 90% ("Contagious Spread" is present, which is correct) and no
  shotgun Electric 90% is listed at all.

## Warframe Progenitor Recommendations

Data source: `collection://67d06f90-0d72-46ab-aebb-214347065b79`

Effectively empty. Three rows, two with no name, and one "Kuva Nukor" tagged
Magnetic. Nothing usable.
