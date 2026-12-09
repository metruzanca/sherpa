---
title: Damage Types and Status Effects
audience: new
patch: current
reviewed_at: 2026-12-07
fact_type: mechanics
priority: 10
related_pages:
  - Damage
  - Status_Effect
  - Damage/Heat_Damage
  - Damage/Viral_Damage
  - Damage/Corrosive_Damage
---

# Damage Types and Status Effects

## Physical damage cannot be added, only boosted

Impact, Puncture and Slash are the physical types, called IPS. A weapon cannot gain one from a mod. A physical mod only raises the share the weapon already has, so a 90% Puncture mod on a 60% Puncture weapon adds much less than 90%.

Elemental mods are the opposite. A primary element applies at full value even when the weapon has none of it. That is why elemental mods are the flexible choice for raw damage.

## The four primary elements combine into six secondary elements

Heat, Cold, Electricity and Toxin are the primary elements. Two of them combine into one secondary element.

| Secondary | Combination |
| --- | --- |
| Blast | Heat + Cold |
| Corrosive | Toxin + Electricity |
| Gas | Heat + Toxin |
| Magnetic | Cold + Electricity |
| Radiation | Heat + Electricity |
| Viral | Cold + Toxin |

Once two primaries combine, neither is dealt on its own and neither status can proc. A Blast weapon does not also burn or slow.

## Elements combine by mod order, top left to bottom right

The first two primary elements in slot order combine, then the next two. Slot order runs top left, down the left column, then the right column, so where you place a mod changes the result.

To get Viral plus Heat, put Cold and Toxin in the earliest slots and Heat after them. Put Heat first and you get Blast plus Toxin instead.

A third mod of an element already in a combo boosts that combo, not a new instance.

## A weapon's innate element sits at the end of the order

Innate elemental damage counts as a slot after every mod, so it combines with the last uncombined element. An equipped mod of the same element pulls the innate element earlier.

A weapon with an innate secondary element, like an Ogris with Blast, keeps it. Basic elemental mods never merge into that innate secondary.

## Slash, Impact and Puncture status

Slash procs Bleed: 35% of base damage per second for 6 seconds as damage that ignores armor, after a 1 second delay. It has no stack limit, which is why a Slash build keeps scaling.

Impact staggers, and raises the Parazon finisher health threshold by 8% per stack to 80% at 5 stacks for 6 seconds.

Puncture weakens the target: 40% less damage dealt and +5% crit chance received on the first stack, up to 80% and +25% at 5 stacks for 6 seconds.

## Heat burns and strips armor, Toxin bypasses shields

Heat procs Ignite: 50% of base damage per second for 6 seconds after a 1 second delay, panics the target for 4 seconds, and strips up to 50% of its armor.

Heat procs combine into one damage tick. Each new proc adds damage and refreshes every stack already on the target, so the burn has no stack limit while you reapply inside its 6 second duration. One Heat mod is worth a slot beside Corrosive.

Toxin procs Poison, a damage over time that bypasses shields and hits health directly. That is why Toxin is the Corpus answer.

Electricity procs Tesla Chain, stunning the target for 3 seconds and damaging enemies within 3 meters. Cold procs Freeze: 50% slow and +0.1 crit multiplier, up to 90% slow and +0.5 at 10 stacks, then a 3 second full freeze with +1.0 crit multiplier.

## Viral, Corrosive and Magnetic multiply what they hit

Viral adds +100% damage to health for 6 seconds, up to +325% at 10 stacks. It is the default element because health is what most enemies have left once armor is gone.

Corrosive reduces armor by 26% per stack, up to 80% at 10 stacks for 8 seconds. Each stack has its own timer.

Magnetic adds +100% damage to shields and Overguard, up to +325% at 10 stacks, and stops natural shield regen. When shields or Overguard break it deals Electricity damage equal to 3% of the target's maximum per stack, up to 30%.

## Blast, Gas and Radiation have specific uses

Blast detonates for 30% of base damage after 1.5 seconds. At 10 stacks or on death all stacks fire at once and deal 300% to enemies within 5 meters.

Gas makes a 3 meter cloud dealing 50% of base damage per second for 6 seconds, up to 10 stacks and a 6 meter radius. Its damage scales with the number of enemies packed together, so it suits chokepoints.

Radiation makes enemies attack their allies with +100% damage, up to +550% at 10 stacks for 12 seconds. It is the crowd control element, not a damage element.

## Build Viral plus Heat unless the enemy says otherwise

Viral plus Heat is the fallback on almost any gun. Viral multiplies health damage and Heat strips armor and adds a DoT, so the pair works across factions.

Switch when the enemy has an obvious answer: Corrosive plus Heat for armored Grineer at high level, Toxin or Magnetic for Corpus shields and Overguard, and Slash when the weapon already deals mostly Slash.
