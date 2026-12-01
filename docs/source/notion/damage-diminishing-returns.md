# Damage Diminishing Returns

Scraped from Notion: <https://app.notion.com/p/329ae8893cc84914b006043d9b13f36e>

## Raw page content

```
Demo weapon is Ambassador, since it has only 1 damage type, which makes the math
easy. Only mods are used here, but this applies to every source of base damage
(description generally "+x% Damage").

First base damage mod:

24 * (1 + 1.65) = 63.6

That is an increase of ~39.6 damage, which means we gained 165%.

Second base damage mod:

24 * (1 + 1.65 + 1.65) = 103.2

That is another ~39.6 damage added, which is 165% compared to BASE damage, but
compared to the previous modded value of 63.6 it is only an increase of ~62%.
Every subsequent addition of base damage has this problem.

Arcane Merciless at max stacks adds 360% damage, ~86.4 damage. Taking damage from
103.2 to 186.6 means the arcane actually adds +80% of modded damage.

Now swap Heavy Caliber for Primed Cryo Rounds, which adds 165% Cold:

24 * (1 + 1.65) * (1 + 1.65) = 168.54

Primed Cryo Rounds is an increase of 165% of modded damage, not of base damage.

## Conclusion

This is why you only ever see 1 or at most 2 sources of base damage on a weapon,
and why another elemental damage mod beats another base damage mod. Generally the
two sources are Serration/Galvanized Aptitude plus an arcane.

Important: elemental damage % mods are added together in the formula, so elemental
mods have this problem too. In fact all mods do, including fire rate, crit chance,
crit damage, status chance and others. Mods of the same type add together; different
types generally multiply.
```

