---
title: Ability Stat Stacking
audience: returning
patch: current
reviewed_at: 2026-12-04
fact_type: builds
priority: 8
related_pages:
  - Ability_Duration
  - Ability_Efficiency
  - Ability_Range
  - Ability_Strength
  - Arcane_Sculptor
  - Parasitic_Link
  - Intensify
---

# Ability Stat Stacking

## Strength, duration, range and efficiency all add on a 100% base

Every frame starts at 100% in each stat. Ability mods add their percentages into one pool for that stat, and the total multiplies the base value.

So Intensify at +30% and Blind Rage at +99% give 229% Ability Strength, not 1.3 x 1.99. A 60 second ability with +55% duration lasts 93 seconds. Stretch at +45% plus Overextended at +90% give 235% range.

Treat one stat as a single sum, then apply it once.

## Maximum duration is one sum of duration mods

For the highest possible Ability Duration from mods alone, add every positive duration mod into one pool and subtract the negatives. Narrow Minded, Primed Continuity, Constitution, Augur Message and Nira's Hatred are the usual stack. Arcanes and Archon Shards are separate sources, so leave them out when the question excludes them.

## A negative roll comes out of the same pool

A minus is not a separate multiplier. Narrow Minded at -66% range plus Stretch at +45% leaves you at 79% range, because 100 - 66 + 45 = 79.

This is why one big penalty is easy to fix and two stacked penalties are not. Read the net number in the Arsenal, not the individual cards.

## Efficiency is one formula, and 175% is the cap

Efficiency adds on 100% like the other stats, but the cost formula is not linear: final cost = base cost x max(200% - efficiency, 25%).

That cap is why 175% is the limit for normal casts, and anything above it does nothing. Streamline at +30% plus Fleeting Expertise at +60% reaches 190%, so the last 15% is wasted on a normal ability.

Channeled abilities are the exception, because they count efficiency above 175% when duration is under 100%.

## Arcane Sculptor sets efficiency to 175%, it does not add

Most cards say "+x% for y seconds" and join the pool. Sculptor is worded differently: on creating an object with an ability, casts have 175% Ability Efficiency for 12 seconds.

That is a set, not a bonus. At max rank it locks you at 175% whatever you had before, so a Blind Rage build sitting at 45% efficiency jumps to the cap while the object is out. A build already at or above 175% gains nothing, and a lower rank arcane can even lower you.

The benefit starts once the object exists, so the cast that creates it does not get it. Molt and Wil-O-Wisp are the exceptions, because they spawn instantly.

## Parasitic Link multiplies strength instead of adding

Normally a strength buff is another number in the pool. Nidus's Parasitic Link on an ally is not: the 25% bonus at rank 3 is scaled by your current strength first, then multiplies your strength again.

At 200% strength the bonus becomes 50%, and modified strength becomes 200% x 1.5, so 300% instead of 225%. The ally gets the same bonus, scaled by their own strength.

Only the ally strength buff works this way. Linking an enemy gives damage redirection, which is normal additive strength, capped at 90% at 180% strength.

## Read the card to tell a set from a bonus

A bonus says "+x%". Add it to the pool for that stat.

A set says "have", "locks at", or names a total, like Sculptor's 175%. It overwrites the pool for its duration, so more mods on that stat do nothing or can hurt.

A multiplier names another value. Parasitic Link is the known case. Do not assume a new ability multiplies until the wiki says so for that specific ability.
