package riven

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// aliases are the sheet's abbreviations plus common card shorthands.
var statAliases = map[string]string{
	"ms": "multishot", "multishot": "multishot",
	"dmg": "damage", "damage": "damage",
	"cc": "critChance", "crit chance": "critChance", "critical chance": "critChance",
	"cd": "critDamage", "crit damage": "critDamage", "critical damage": "critDamage",
	"wpc": "weakpointCrit", "weakpoint crit": "weakpointCrit", "weakpoint critical chance": "weakpointCrit",
	"wpd": "weakpointDamage", "weakpoint damage": "weakpointDamage",
	"sdmg": "statusDamage", "status damage": "statusDamage",
	"sc": "statusChance", "status chance": "statusChance",
	"sd": "statusDuration", "status duration": "statusDuration",
	"fr": "fireRate", "fire rate": "fireRate",
	"as": "fireRate", "attack speed": "fireRate",
	"rng": "range", "range": "range",
	"pt": "punchThrough", "punch through": "punchThrough",
	"rls": "reloadSpeed", "reload speed": "reloadSpeed",
	"hdmg": "meleeDamageOnHeavy", "melee damage on heavy attack": "meleeDamageOnHeavy",
	"wup": "heavyWindup", "heavy attack wind up speed": "heavyWindup",
	"slam": "slamDamage", "slam attack damage": "slamDamage",
	"ic": "initialCombo", "initial combo": "initialCombo",
	"ccc": "additionalCombo", "additional combo count chance": "additionalCombo",
	"fin": "finisher", "finisher damage": "finisher",
	"slide": "slideCrit", "slide attack critical chance": "slideCrit",
	"tox": "toxin", "toxin": "toxin",
	"elec": "electricity", "electric": "electricity", "electricity": "electricity",
	"heat": "heat", "fire": "heat",
	"cold": "cold", "cryo": "cold",
	"cor": "corrosive", "corrosive": "corrosive",
	"vir": "viral", "viral": "viral",
	"gas":   "gas",
	"blast": "blast",
	"rad":   "radiation", "radiation": "radiation",
	"mag": "magnetic", "magnetic": "magnetic",
	"imp": "impact", "impact": "impact",
	"punc": "puncture", "puncture": "puncture",
	"sl": "slash", "slash": "slash",
	"mc": "magazine", "magazine": "magazine", "magazine capacity": "magazine",
	"pfs": "projectileSpeed", "projectile speed": "projectileSpeed",
	"rec": "recoil", "recoil": "recoil", "weapon recoil": "recoil",
	"z": "zoom", "zoom": "zoom",
	"ammo": "ammoMax", "ammo max": "ammoMax", "ammo maximum": "ammoMax",
	"dtg": "grineer", "damage to grineer": "grineer", "grineer": "grineer",
	"dtc": "corpus", "damage to corpus": "corpus", "corpus": "corpus",
	"dti": "infested", "damage to infested": "infested", "infested": "infested",
	"parry": "parryAngle", "parry angle": "parryAngle",
	"rwh": "reloadWhileHolstered", "reload while holstered": "reloadWhileHolstered",
	"heavy attack efficiency":    "heavyEfficiency",
	"heavy efficiency":           "heavyEfficiency",
	"combo duration":             "comboDuration",
	"chance to gain combo count": "chanceToGainCombo",
	"ammo efficiency":            "ammoEfficiency",
	"damage to orokin":           "orokin", "orokin": "orokin",
	"damage to scaldra": "scaldra", "scaldra": "scaldra",
	"damage to techrot": "techrot", "techrot": "techrot",
}

func init() {
	for _, stat := range Stats {
		key := normalizeWord(stat.Name)
		if _, exists := statAliases[key]; !exists {
			statAliases[key] = stat.ID
		}
		if stat.MeleeName != "" {
			key = normalizeWord(stat.MeleeName)
			if _, exists := statAliases[key]; !exists {
				statAliases[key] = stat.ID
			}
		}
	}
}

var baneAliases = map[string]bool{
	"bane": true, "faction": true, "faction damage": true,
	"damage to faction": true, "damage to faction (any)": true,
}

// ResolveStat maps a card name, abbreviation, or riven prefix/suffix to a
// stat. It returns suggestions when the name is unknown or ambiguous.
func ResolveStat(raw string, cls Class) (*Stat, []string, error) {
	input := cleanStatInput(raw)
	if input == "" {
		return nil, nil, fmt.Errorf("stat name is empty")
	}
	if baneAliases[input] {
		return nil, []string{"Damage to Grineer", "Damage to Corpus", "Damage to Infested"}, fmt.Errorf("faction damage is ambiguous; name the faction")
	}
	if input == "eff" {
		if cls == Melee {
			return StatByID["heavyEfficiency"], nil, nil
		}
		return StatByID["ammoEfficiency"], nil, nil
	}
	if id, ok := statAliases[input]; ok {
		if stat := StatByID[id]; stat != nil {
			return stat, nil, nil
		}
	}
	if stat := statByLowerName[input]; stat != nil {
		return stat, nil, nil
	}
	if stat := byPrefixSuffix(input); stat != nil {
		return stat, nil, nil
	}
	if input == "any" || input == "none" {
		return nil, nil, fmt.Errorf("%q is a recommendation, not a riven stat", raw)
	}
	return nil, statSuggestions(input, cls), fmt.Errorf("unknown stat %q", raw)
}

func cleanStatInput(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimLeft(s, "+-")
	s = strings.Trim(s, " .,:;()[]")
	s = strings.ReplaceAll(s, "_", " ")
	return strings.Join(strings.Fields(s), " ")
}

func byPrefixSuffix(input string) *Stat {
	tokens := strings.FieldsFunc(input, func(r rune) bool {
		return r == '-' || r == '/' || r == ' ' || r == '_'
	})
	if len(tokens) == 0 {
		return nil
	}
	var common map[string]bool
	for _, token := range tokens {
		candidates := map[string]bool{}
		if stat := statByLowerName[token]; stat != nil {
			candidates[stat.ID] = true
		}
		for _, stat := range statByPrefix[token] {
			candidates[stat.ID] = true
		}
		for _, stat := range statBySuffix[token] {
			candidates[stat.ID] = true
		}
		if len(candidates) == 0 {
			return nil
		}
		if common == nil {
			common = candidates
			continue
		}
		for id := range common {
			if !candidates[id] {
				delete(common, id)
			}
		}
	}
	if len(common) != 1 {
		return nil
	}
	for id := range common {
		return StatByID[id]
	}
	return nil
}

func statSuggestions(input string, cls Class) []string {
	key := cleanStatInput(input)
	type match struct {
		name  string
		score int
	}
	var matches []match
	seen := map[string]bool{}
	add := func(name string, score int) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		matches = append(matches, match{name, score})
	}
	for alias, id := range statAliases {
		stat := StatByID[id]
		if stat == nil {
			continue
		}
		if _, ok := stat.Base[cls]; !ok && cls != "" {
			continue
		}
		switch {
		case alias == key:
			add(StatName(stat, cls), 3)
		case strings.HasPrefix(alias, key) || strings.HasPrefix(key, alias):
			add(StatName(stat, cls), 2)
		case strings.Contains(alias, key) || strings.Contains(key, alias):
			add(StatName(stat, cls), 1)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].name < matches[j].name
	})
	if len(matches) > 6 {
		matches = matches[:6]
	}
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		out = append(out, match.name)
	}
	return out
}

var shownPattern = regexp.MustCompile(`[+-]?\d+(?:[.,]\d+)?`)

// ParseShown pulls the number out of a card value such as "+267.2%", "-31.7",
// "x1.45", or "10.8s".
func ParseShown(raw string) (float64, bool) {
	match := shownPattern.FindString(strings.ReplaceAll(raw, ",", "."))
	if match == "" {
		return 0, false
	}
	var value float64
	if _, err := fmt.Sscanf(match, "%f", &value); err != nil {
		return 0, false
	}
	return value, true
}

// NormalizeValue puts a typed value in the stat's display unit. For faction
// stats, a value up to 3 is read as a multiplier (1.45), a larger value as a
// percent (+45 becomes 1.45).
func NormalizeValue(stat *Stat, value float64) float64 {
	if stat.Unit != UnitMult {
		return value
	}
	if value >= -3 && value <= 3 {
		if value == 0 {
			return 1
		}
		return value
	}
	return 1 + value/100
}
