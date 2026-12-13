package items

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/metruzanca/sherpa/internal/kb"
)

func decodeItem(t *testing.T, raw string) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var item map[string]any
	if err := decoder.Decode(&item); err != nil {
		t.Fatal(err)
	}
	return item
}

func statValue(record kb.ItemRecord, form, key string) (float64, bool) {
	for _, stat := range record.Stats {
		if stat.Form == form && stat.Key == key {
			return stat.Value, true
		}
	}
	return 0, false
}

func TestParseWeaponForms(t *testing.T) {
	record, ok := parseItem(decodeItem(t, `{
		"uniqueName": "/Lotus/Weapons/Tenno/Rifle/SomaPrime",
		"name": "Soma Prime",
		"category": "Primary",
		"type": "Rifle",
		"masteryReq": 7,
		"criticalChance": 0.30000001,
		"criticalMultiplier": 3,
		"procChance": 0.10000002,
		"fireRate": 15.000001,
		"magazineSize": 200,
		"reloadTime": 3,
		"totalDamage": 12,
		"multishot": 1,
		"accuracy": 9.090909,
		"damage": {"total": 12, "impact": 1.2, "slash": 6, "puncture": 4.8},
		"wikiaUrl": "https://wiki.warframe.com/w/Soma/Prime",
		"attacks": [
			{"name":"Fully Spooled","speed":15,"crit_chance":30,"crit_mult":3,"status_chance":10,"damage":{"impact":1.2,"slash":6,"puncture":4.8}},
			{"name":"Incarnon Form","speed":7,"crit_chance":10,"crit_mult":3.4,"status_chance":3,"damage":{"impact":1.08,"slash":11.88,"puncture":5.04}}
		]
	}`))
	if !ok {
		t.Fatal("expected the item to parse")
	}
	if record.Category != "Primary" || record.ItemType != "Rifle" {
		t.Fatalf("unexpected identity: %+v", record)
	}
	if record.MasteryRank == nil || *record.MasteryRank != 7 {
		t.Fatalf("unexpected mastery rank: %v", record.MasteryRank)
	}
	if value, ok := statValue(record, "", "crit_chance"); !ok || value != 30 {
		t.Fatalf("unexpected base crit chance: %v %v", value, ok)
	}
	if value, ok := statValue(record, "", "crit_multiplier"); !ok || value != 3 {
		t.Fatalf("unexpected base crit multiplier: %v %v", value, ok)
	}
	if value, ok := statValue(record, "", "damage_slash"); !ok || value != 6 {
		t.Fatalf("unexpected base slash damage: %v %v", value, ok)
	}
	if value, ok := statValue(record, "", "damage_impact"); !ok || value != 1.2 {
		t.Fatalf("unexpected base impact damage: %v %v", value, ok)
	}
	if value, ok := statValue(record, "Incarnon Form", "crit_multiplier"); !ok || value != 3.4 {
		t.Fatalf("unexpected Incarnon crit multiplier: %v %v", value, ok)
	}
	if value, ok := statValue(record, "Fully Spooled", "damage_slash"); !ok || value != 6 {
		t.Fatalf("unexpected slash damage: %v %v", value, ok)
	}
	if value, ok := statValue(record, "Fully Spooled", "total_damage"); !ok || value != 12 {
		t.Fatalf("unexpected form total damage: %v %v", value, ok)
	}
	if record.WikiURL != "https://wiki.warframe.com/w/Soma/Prime" {
		t.Fatalf("unexpected wiki URL %q", record.WikiURL)
	}
}

func TestParseWeaponBaseDamageSplit(t *testing.T) {
	record, dbError := parseItem(decodeItem(t, `{
		"uniqueName": "/Lotus/Weapons/Tenno/LongGuns/RevenantShotgun/RevenantShotgun",
		"name": "Phantasma",
		"category": "Primary",
		"type": "Shotgun",
		"masteryReq": 9,
		"criticalChance": 0.03,
		"criticalMultiplier": 1.5,
		"procChance": 0.222,
		"fireRate": 12,
		"magazineSize": 11,
		"reloadTime": 0.5,
		"totalDamage": 15,
		"multishot": 6,
		"damage": {"total": 15, "impact": 5, "radiation": 10},
		"attacks": [
			{"name":"Beam","speed":12,"crit_chance":3,"crit_mult":1.5,"status_chance":22.2,"damage":{"impact":5,"radiation":10}},
			{"name":"Plasma Bomb Impact","speed":2,"crit_chance":3,"crit_mult":1.5,"status_chance":37,"damage":{"impact":15}},
			{"name":"Plasma Bomb Explosion","speed":2,"crit_chance":3,"crit_mult":1.5,"status_chance":37,"damage":{"radiation":73}}
		]
	}`))
	if !dbError {
		t.Fatal("expected the item to parse")
	}
	for key, want := range map[string]float64{
		"damage_impact": 5, "damage_radiation": 10, "crit_chance": 3, "total_damage": 15,
	} {
		value, ok := statValue(record, "", key)
		if !ok || value != want {
			t.Errorf("base stat %s = %v, want %v", key, value, want)
		}
	}
	if value, ok := statValue(record, "Plasma Bomb Explosion", "damage_radiation"); !ok || value != 73 {
		t.Fatalf("unexpected alt-fire radiation: %v %v", value, ok)
	}
}

// WFCD's item-level damage follows the charged shot for charge weapons, so the
// base block inherits the charged mode without any attack matching.
func TestParseWeaponBaseDamageFollowsItemSummary(t *testing.T) {
	record, ok := parseItem(decodeItem(t, `{
		"uniqueName": "/Lotus/Weapons/Tenno/Bows/HuntingBow",
		"name": "Cernos",
		"category": "Primary",
		"type": "Bow",
		"procChance": 0.2,
		"damage": {"total": 180, "impact": 90, "slash": 90},
		"attacks": [
			{"name":"Uncharged Shot","speed":1,"crit_chance":10,"crit_mult":2,"status_chance":10,"damage":{"impact":20}},
			{"name":"Charged Shot","speed":1,"crit_chance":20,"crit_mult":2,"status_chance":20,"damage":{"impact":90,"slash":90}}
		]
	}`))
	if !ok {
		t.Fatal("expected the item to parse")
	}
	if value, ok := statValue(record, "", "damage_slash"); !ok || value != 90 {
		t.Fatalf("expected the charged shot damage as the base: %v %v", value, ok)
	}
	if value, ok := statValue(record, "", "status_chance"); !ok || value != 20 {
		t.Fatalf("expected the charged shot status as the base: %v %v", value, ok)
	}
}

// Angstrum's item-level damage is the sum of its impact and explosion
// instances, and its third attack is the Incarnon form. The base block must
// report the whole charged shot, not the first attack's half.
func TestParseWeaponBaseDamageCombinesInstances(t *testing.T) {
	record, ok := parseItem(decodeItem(t, `{
		"uniqueName": "/Lotus/Weapons/Corpus/Pistols/CrpHandRL/CorpusHandRocketLauncher",
		"name": "Angstrum",
		"category": "Secondary",
		"type": "Pistol",
		"totalDamage": 450,
		"trigger": "Charge",
		"criticalChance": 0.16,
		"criticalMultiplier": 2,
		"procChance": 0.22,
		"fireRate": 2,
		"damage": {"total": 450, "blast": 450},
		"attacks": [
			{"name":"Single Rocket Impact","speed":2,"crit_chance":16,"crit_mult":2,"status_chance":22,"charge_time":0.5,"damage":{"blast":200}},
			{"name":"Single Rocket Explosion","speed":2,"crit_chance":16,"crit_mult":2,"status_chance":22,"charge_time":0.5,"damage":{"blast":250}},
			{"name":"Incarnon Form","speed":6,"crit_chance":18,"crit_mult":1.8,"status_chance":18,"damage":{"heat":30}}
		]
	}`))
	if !ok {
		t.Fatal("expected the item to parse")
	}
	for key, want := range map[string]float64{
		"damage_blast": 450, "total_damage": 450, "crit_chance": 16,
	} {
		value, ok := statValue(record, "", key)
		if !ok || value != want {
			t.Errorf("base stat %s = %v, want %v", key, value, want)
		}
	}
	if value, ok := statValue(record, "", "damage_impact"); ok {
		t.Errorf("base block must not splice in one attack instance, got impact %v", value)
	}
	if value, ok := statValue(record, "Incarnon Form", "damage_heat"); !ok || value != 30 {
		t.Fatalf("unexpected Incarnon heat: %v %v", value, ok)
	}
}

// Akarius is the same shape with two damage types: the item total carries the
// detonation, so dropping the splice must not drop the blast component.
func TestParseWeaponBaseDamageKeepsEveryComponent(t *testing.T) {
	record, ok := parseItem(decodeItem(t, `{
		"uniqueName": "/Lotus/Weapons/Tenno/Pistols/TnAkarius/TnAkariusPistol",
		"name": "Akarius",
		"category": "Secondary",
		"type": "Pistol",
		"totalDamage": 487,
		"criticalChance": 0.06,
		"criticalMultiplier": 1.8,
		"procChance": 0.28,
		"fireRate": 4.2484,
		"damage": {"total": 487, "impact": 68, "blast": 419},
		"attacks": [
			{"name":"Rocket Impact","speed":4.2484,"crit_chance":6,"crit_mult":1.8,"status_chance":28,"damage":{"impact":68}},
			{"name":"Rocket Detonation","speed":4.2484,"crit_chance":6,"crit_mult":1.8,"status_chance":28,"damage":{"blast":419}}
		]
	}`))
	if !ok {
		t.Fatal("expected the item to parse")
	}
	for key, want := range map[string]float64{
		"damage_impact": 68, "damage_blast": 419, "total_damage": 487,
	} {
		value, ok := statValue(record, "", key)
		if !ok || value != want {
			t.Errorf("base stat %s = %v, want %v", key, value, want)
		}
	}
}

func TestParseWarframe(t *testing.T) {
	record, ok := parseItem(decodeItem(t, `{
		"uniqueName": "/Lotus/Powersuits/Rhino/RhinoPrime",
		"name": "Rhino Prime",
		"category": "Warframes",
		"type": "Warframe",
		"masteryReq": 0,
		"health": 270,
		"shield": 455,
		"armor": 290,
		"power": 100,
		"sprint": 1,
		"wikiaUrl": "https://wiki.warframe.com/w/Rhino%2FPrime"
	}`))
	if !ok {
		t.Fatal("expected the warframe to parse")
	}
	for key, want := range map[string]float64{
		"health": 270, "shield": 455, "armor": 290, "energy": 100, "sprint_speed": 1,
	} {
		value, ok := statValue(record, "", key)
		if !ok || value != want {
			t.Errorf("stat %s = %v, want %v", key, value, want)
		}
	}
}

func TestParseModMaxRank(t *testing.T) {
	record, ok := parseItem(decodeItem(t, `{
		"uniqueName": "/Lotus/Upgrades/Mods/Shotgun/WeaponCritChanceMod",
		"name": "Critical Deceleration",
		"category": "Mods",
		"type": "Shotgun Mod",
		"rarity": "Rare",
		"polarity": "madurai",
		"baseDrain": 4,
		"fusionLimit": 5,
		"tradable": true,
		"wikiaThumbnail": "https://wiki.warframe.com/images/CriticalDecelerationMod.png?f7885",
		"levelStats": [
			{"stats":["+33.3% Critical Chance","-3.3% Fire Rate"]},
			{"stats":["+200% Critical Chance","-20% Fire Rate"]}
		],
		"wikiaUrl": "https://wiki.warframe.com/w/Critical_Deceleration"
	}`))
	if !ok {
		t.Fatal("expected the mod to parse")
	}
	if len(record.Effects) != 2 || record.Effects[0] != "+200% Critical Chance" || record.Effects[1] != "-20% Fire Rate" {
		t.Fatalf("unexpected max-rank effects: %#v", record.Effects)
	}
	if value, ok := statValue(record, "", "max_rank"); !ok || value != 5 {
		t.Fatalf("unexpected max rank: %v %v", value, ok)
	}
	if value, ok := statValue(record, "", "base_drain"); !ok || value != 4 {
		t.Fatalf("unexpected base drain: %v %v", value, ok)
	}
	if value, ok := statValue(record, "", "mod_crit_chance"); !ok || value != 200 {
		t.Fatalf("unexpected mod crit chance: %v %v", value, ok)
	}
	if value, ok := statValue(record, "", "mod_fire_rate"); !ok || value != -20 {
		t.Fatalf("unexpected mod fire rate: %v %v", value, ok)
	}
	if record.ImageURL != "https://wiki.warframe.com/images/CriticalDecelerationMod.png" {
		t.Fatalf("unexpected image URL %q", record.ImageURL)
	}
}

func TestParseArcaneKeepsEffectText(t *testing.T) {
	record, ok := parseItem(decodeItem(t, `{
		"uniqueName": "/Lotus/Upgrades/CosmeticEnhancers/Utility/AbilityEfficiencyOnAbilityObjectCreation",
		"name": "Arcane Sculptor",
		"category": "Arcanes",
		"type": "Warframe Arcane",
		"rarity": "Rare",
		"codexSecret": true,
		"tradable": true,
		"wikiaUrl": "https://wiki.warframe.com/w/Arcane_Sculptor",
		"levelStats": [
			{"stats":["On creating an object with abilities: casts have 125% Ability Efficiency for 12s."]},
			{"stats":["On creating an object with abilities: casts have 135% Ability Efficiency for 12s."]},
			{"stats":["On creating an object with abilities: casts have 145% Ability Efficiency for 12s."]},
			{"stats":["On creating an object with abilities: casts have 155% Ability Efficiency for 12s. \n+1 Arcane Revive"]},
			{"stats":["On creating an object with abilities: casts have 165% Ability Efficiency for 12s. \n+1 Arcane Revive"]},
			{"stats":["On creating an object with abilities: casts have 175% Ability Efficiency for 12s. \n+1 Arcane Revive"]}
		]
	}`))
	if !ok {
		t.Fatal("expected the arcane to parse")
	}
	if record.Category != "Arcanes" || record.ItemType != "Warframe Arcane" {
		t.Fatalf("unexpected identity: %+v", record)
	}
	if len(record.Effects) == 0 || !strings.Contains(record.Effects[0], "175% Ability Efficiency") {
		t.Fatalf("unexpected max-rank effects: %#v", record.Effects)
	}
	if value, ok := statValue(record, "", "max_rank"); !ok || value != 5 {
		t.Fatalf("unexpected max rank: %v %v", value, ok)
	}
	if _, ok := statValue(record, "", "mod_ability_efficiency"); ok {
		t.Fatal("arcane effects must not be parsed as additive mod stats")
	}
}

func TestWikiThumbnail(t *testing.T) {
	cases := map[string]string{
		"https://wiki.warframe.com/images/PrimedConvulsionMod.png?72f2e": "https://wiki.warframe.com/images/PrimedConvulsionMod.png",
		"https://wiki.warframe.com/images/PrimedFlowMod.png#hash":        "https://wiki.warframe.com/images/PrimedFlowMod.png",
		"https://warframe.fandom.com/images/SerrationMod.png":            "",
		"": "",
	}
	for input, want := range cases {
		if got := wikiThumbnail(map[string]any{"wikiaThumbnail": input}); got != want {
			t.Errorf("wikiThumbnail(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestWikiURLRejectsFandom(t *testing.T) {
	if got := wikiURL(map[string]any{"wikiaUrl": "https://warframe.fandom.com/wiki/Serration"}); got != "https://wiki.warframe.com/w/Serration" {
		t.Fatalf("unexpected normalized URL %q", got)
	}
	if got := wikiURL(map[string]any{"wikiaUrl": "https://example.com/Serration"}); got != "" {
		t.Fatalf("expected an empty URL for a non-wiki host, got %q", got)
	}
}

func TestParseItemSkipsHiddenWithoutWiki(t *testing.T) {
	if _, ok := parseItem(decodeItem(t, `{
		"uniqueName": "/Lotus/Upgrades/Mods/Shotgun/Expert/WeaponCritChanceModExpert",
		"name": "Primed Blunderbuss",
		"category": "Mods",
		"type": "Shotgun Mod",
		"codexSecret": true,
		"wikiaUrl": null
	}`)); ok {
		t.Fatal("expected a hidden item without a wiki page to be skipped")
	}
	if _, ok := parseItem(decodeItem(t, `{
		"uniqueName": "/Lotus/Weapons/Tenno/Rifle/DeraVandal",
		"name": "Dera Vandal",
		"category": "Primary",
		"type": "Rifle",
		"codexSecret": true,
		"wikiaUrl": "https://wiki.warframe.com/w/Dera_Vandal"
	}`)); !ok {
		t.Fatal("expected a hidden item with a wiki page to parse")
	}
}

func TestParseUnreleasedMod(t *testing.T) {
	record, ok := parseItem(decodeItem(t, `{
		"uniqueName": "/Lotus/Upgrades/Mods/Warframe/Expert/AvatarAbilityEfficiencyModExpert",
		"name": "Primed Streamline",
		"category": "Mods",
		"type": "Warframe Mod",
		"rarity": "Legendary",
		"codexSecret": true,
		"baseDrain": 4,
		"fusionLimit": 10,
		"tradable": true,
		"transmutable": false,
		"releaseDate": "0000-00-00",
		"introduced": {"name": "TBA", "date": "0000-00-00"},
		"wikiaUrl": "https://wiki.warframe.com/w/Primed_Streamline",
		"wikiaThumbnail": "https://wiki.warframe.com/images/PrimedStreamlineMod.png?6706a",
		"levelStats": [
			{"stats":["+5% Ability Efficiency"]},
			{"stats":["+55% Ability Efficiency"]}
		]
	}`))
	if !ok {
		t.Fatal("expected the mod to parse")
	}
	if !record.Unreleased {
		t.Fatal("expected Primed Streamline to be marked unreleased")
	}
	if value, ok := statValue(record, "", "mod_ability_efficiency"); !ok || value != 55 {
		t.Fatalf("unexpected ability efficiency: %v %v", value, ok)
	}
}

func TestUnreleasedItem(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"zero release date", `{"releaseDate":"0000-00-00"}`, true},
		{"tba introduction", `{"introduced":{"name":"TBA"}}`, true},
		{"released", `{"releaseDate":"2012-10-25","introduced":{"name":"Vanilla","date":"2012-10-25"}}`, false},
		{"no release data", `{}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := unreleasedItem(decodeItem(t, tc.raw)); got != tc.want {
				t.Fatalf("unreleasedItem = %v, want %v", got, tc.want)
			}
		})
	}
}
