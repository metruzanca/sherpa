---
title: Damage Scaling
audience: returning
patch: current
reviewed_at: 2026-12-07
fact_type: mechanics
priority: 10
related_pages:
  - Critical_Hit
  - Status_Effect
  - Damage_over_Time
  - Bane_of_Grineer
---

# Damage Scaling

## Different stats multiply, the same stat adds

A weapon has a few separate damage stages: base damage, elemental damage, multishot, critical hits, and faction bonus. Mods inside one stage add to each other. Mods in different stages multiply.

So Serration at +165% and Heavy Caliber at +165% give +330% base damage, which is 4.3x. Serration and a 90% Heat mod give 2.65 x 1.9, which is 5.03x. The second pairing is bigger from the same two slots.

Read the card. If two mods name the same stat, they add. If they name different stages, they multiply.

## Diminishing returns make the third copy of a stat the worst

Every copy of the same additive stat adds the same raw amount, but a smaller share of what you already have. On a 140 damage weapon:

| Build | Damage | Gain over the last step |
| --- | --- | --- |
| Base | 140 | none |
| One +100% | 280 | +100% |
| Two +100% | 420 | +50% |
| Three +100% | 560 | +33% |
| Two +100% and 90% Heat | 798 | +90% over the two-mod build |

From the same two-mod base of 420, the third damage mod adds 33% and a 90% Heat mod adds 90%. The slot is worth nearly three times more when it goes into a stage you have not filled.

## Judge an upgrade by relative change, not raw damage

Slots are scarce, so the question is always what a mod gains over the slot it replaces. Compare final numbers, not the card text.

A mod that takes 560 to 700 adds 140 raw damage, which sounds large. It is a 25% gain. A mod that takes 560 to 670 adds 110 raw, which is 19.6%. The smaller raw number can be the better buy depending on the slot.

Do the division on the numbers in the Arsenal after the swap, not before.

## Crit chance above 100% buys higher crit tiers

Past 100% crit chance every hit crits, and the excess becomes a chance at a stronger crit. The tiers run yellow, orange, red, then red with one to three exclamation marks, and the tier keeps rising past the visible ones.

The multiplier for a tier is `1 + tier x (total crit damage - 1)`. At a 4.4x crit multiplier, tier 1 is 4.4x, tier 2 is 7.8x, tier 3 is 11.2x, and tier 4 is 14.6x.

Each tier is worth less than the one before it, for the same reason as any additive stack. Pushing crit chance from 300% to 400% buys 30% more damage, not another 4.4x.

## Status weighting decides which proc you get

The chance that a proc is a given type equals that type's share of total damage. A weapon with 25 Impact, 50 Puncture and 75 Slash has a 16.7%, 33.3% and 50% split, so half its procs are Slash.

This is how you control procs without a mod. Adding Heat shifts weight toward Heat, and a big elemental mod can drown out the physical procs you wanted.

Watch for this with damage buffs that add an element. A large Viral bonus can skew a status weapon away from the procs its build depends on.

## Beam weapons turn multishot into status damage

Continuous weapons do not fire extra pellets. Additional beams merge into one tick whose damage and status chance are the sum of the beams, so multishot multiplies status chance and then multiplies every damage-over-time proc again. Crit chance stays at one beam's value.

That is why multishot is worth more on a beam than on a rifle, and why status damage mods scale the same tick a third time. Forced procs apply after the merge, so they miss the double benefit. A low status chance on the card is not disqualifying on a beam; multishot raises the merged tick's status chance.

## Faction mods double dip on damage over time
A faction damage mod, like Bane of Grineer, multiplies the hit and multiplies the proc again. On a 100 damage weapon with +30% Bane, the hit deals 130, and the Slash proc deals 130 x 0.35 x 1.3 per tick.

That is the faction modifier applied twice, which is why a 30% card is worth more than 30% on a Slash or Heat build. It is also the reason faction mods show up in high level setups that ignore them elsewhere.

Enemy vulnerability effects like Viral do not double dip. They raise the hit, and the proc follows the bigger hit.

## Gas scales quadratically with enemy density

A Gas cloud damages every enemy inside it, and each enemy can carry its own cloud. Hitting 5 enemies makes 5 clouds each hitting 5 targets, which is 25 damage instances. Hitting 10 makes 100.

That is not a flat multiplier, it is the square of the crowd. Gas is strong in a choke point and weak against a single target, which is why it looks broken in one mission and useless in the next.

## Check the whole build before swapping one mod

Add the new mod to the Arsenal, read the final damage number, and compare it to the build you had. A raw increase on the card is not a damage increase if it lands in a stage you already filled.

If the swap only changes a card number you cannot see in the Arsenal, it is not worth a slot. Base damage, multishot and elemental all show up in the same damage figure.
