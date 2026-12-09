package riven

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// Weapon is one weapon's riven facts.
type Weapon struct {
	Name       string
	Class      Class
	Bow        bool
	IPS        string
	Family     string
	WikiURL    string
	Unreleased bool
}

type staticWeapon struct {
	Name  string `json:"name"`
	Class Class  `json:"class"`
	Bow   bool   `json:"bow"`
	IPS   string `json:"ips"`
}

//go:embed assets/weapons.json
var weaponsJSON []byte

//go:embed assets/families.json
var familiesJSON []byte

var (
	staticWeapons []staticWeapon
	weaponExact   = map[string]int{}
	weaponNorm    = map[string][]int{}
	familyOf      = map[string]string{}
	familyOfNorm  = map[string]string{}
	familyClass   = map[string]Class{}
)

func init() {
	if err := json.Unmarshal(weaponsJSON, &staticWeapons); err != nil {
		panic("riven: cannot parse embedded weapons: " + err.Error())
	}
	for i, weapon := range staticWeapons {
		weaponExact[weapon.Name] = i
		key := NormalizeName(weapon.Name)
		weaponNorm[key] = append(weaponNorm[key], i)
	}
	if err := json.Unmarshal(familiesJSON, &familyOf); err != nil {
		panic("riven: cannot parse embedded families: " + err.Error())
	}
	for weapon, family := range familyOf {
		familyOfNorm[normalizeFamilyKey(weapon)] = family
	}
	for _, weapon := range staticWeapons {
		family := familyForName(weapon.Name)
		if family == "" {
			family = weapon.Name
		}
		// A variant can be classed differently from its base weapon. Prefer the
		// weapon whose name is the family, so Bubonico stays a shotgun.
		if _, ok := familyClass[family]; !ok || weapon.Name == family {
			familyClass[family] = weapon.Class
		}
	}
}

// FamilyClass returns the riven class for a sheet family name.
func FamilyClass(name string) (Class, bool) {
	cls, ok := familyClass[name]
	return cls, ok
}

var nonWordPattern = regexp.MustCompile(`[^a-z0-9&() ]+`)

// NormalizeName lowercases and flattens a weapon name for matching.
func NormalizeName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "&", " and ")
	s = strings.ReplaceAll(s, "-", " ")
	s = strings.ReplaceAll(s, "_", " ")
	s = nonWordPattern.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}

func normalizeFamilyKey(raw string) string {
	return NormalizeName(strings.ReplaceAll(raw, " (melee)", " melee "))
}

// StaticWeapons returns the embedded catalog matches for a name.
func StaticWeapons(name string, cls Class) []Weapon {
	var indexes []int
	if i, ok := weaponExact[name]; ok {
		indexes = []int{i}
	} else {
		indexes = weaponNorm[NormalizeName(name)]
	}
	out := make([]Weapon, 0, len(indexes))
	seen := map[string]bool{}
	for _, i := range indexes {
		sw := staticWeapons[i]
		if cls != "" && sw.Class != cls {
			continue
		}
		if seen[sw.Name] {
			continue
		}
		seen[sw.Name] = true
		out = append(out, Weapon{
			Name:   sw.Name,
			Class:  sw.Class,
			Bow:    sw.Bow,
			IPS:    sw.IPS,
			Family: familyForName(sw.Name),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func familyForName(name string) string {
	if family, ok := familyOf[name]; ok {
		return family
	}
	if family, ok := familyOfNorm[normalizeFamilyKey(name)]; ok {
		return family
	}
	return ""
}

// FamilySuggestions returns the embedded weapon names closest to a query.
func FamilySuggestions(name string, limit int) []string {
	key := NormalizeName(name)
	type match struct {
		name  string
		score int
	}
	var matches []match
	for _, weapon := range staticWeapons {
		n := NormalizeName(weapon.Name)
		score := 0
		switch {
		case n == key:
			score = 3
		case strings.HasPrefix(n, key) || strings.HasPrefix(key, n):
			score = 2
		case strings.Contains(n, key) || strings.Contains(key, n):
			score = 1
		default:
			continue
		}
		matches = append(matches, match{weapon.Name, score})
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].name < matches[j].name
	})
	if limit <= 0 || limit > len(matches) {
		limit = len(matches)
	}
	out := make([]string, 0, limit)
	for _, m := range matches[:limit] {
		out = append(out, m.name)
	}
	return out
}

// ClassForItem maps a WFCD category and type to a riven class.
func ClassForItem(category, itemType string) (Class, bool) {
	switch strings.TrimSpace(category) {
	case "Arch-Gun":
		return Archgun, true
	case "Melee":
		return Melee, true
	case "Secondary":
		return Pistol, true
	case "Primary":
		switch strings.ToLower(strings.TrimSpace(itemType)) {
		case "shotgun":
			return Shotgun, true
		case "pistol":
			return Pistol, true
		default:
			return Rifle, true
		}
	default:
		return "", false
	}
}

// ResolveFamily maps a weapon to its sheet family. It uses the embedded family
// map first, then exact and fuzzy matches against the live sheet.
func ResolveFamily(weapon string, ds *Dataset) (string, bool) {
	if ds == nil {
		return "", false
	}
	candidates := []string{}
	if family := familyForName(weapon); family != "" {
		candidates = append(candidates, family)
	}
	candidates = append(candidates, weapon)
	if strings.HasSuffix(weapon, " (melee)") {
		candidates = append(candidates, strings.TrimSuffix(weapon, " (melee)"))
	}
	for _, suffix := range []string{" (Zaw)", " (Kitgun)"} {
		if strings.HasSuffix(weapon, suffix) {
			candidates = append(candidates, strings.TrimSuffix(weapon, suffix))
		}
	}
	for _, candidate := range candidates {
		if family, ok := ds.Family(candidate); ok {
			return family, true
		}
	}
	// Strip common variant affixes and try again.
	base := stripVariantAffixes(weapon)
	if base != weapon {
		if family, ok := ds.Family(base); ok {
			return family, true
		}
	}
	// Longest sheet family that appears as whole words in the weapon name.
	key := " " + NormalizeName(weapon) + " "
	best := ""
	for lower, canonical := range ds.FamilyLower {
		if len(lower) < 3 {
			continue
		}
		if strings.Contains(key, " "+lower+" ") && len(canonical) > len(best) {
			best = canonical
		}
	}
	if best != "" {
		return best, true
	}
	return "", false
}

var variantAffixes = []string{
	"Kuva ", "Tenet ", "Coda ", "Prisma ", "Prime ", "Wraith ", "Vandal ",
	"Dex ", "Vaykor ", "Telcor ", "Sancti ", "Synoid ", "Rakta ", "Secura ",
}

func stripVariantAffixes(name string) string {
	out := strings.TrimSpace(name)
	for _, prefix := range variantAffixes {
		if len(out) > len(prefix) && strings.HasPrefix(strings.ToLower(out), strings.ToLower(prefix)) {
			out = strings.TrimSpace(out[len(prefix):])
		}
	}
	for _, suffix := range []string{" Prime", " Wraith", " Vandal", " Prisma"} {
		if strings.HasSuffix(strings.ToLower(out), strings.ToLower(suffix)) {
			out = strings.TrimSpace(out[:len(out)-len(suffix)])
		}
	}
	return out
}
