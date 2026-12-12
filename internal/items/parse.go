package items

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/metruzanca/sherpa/internal/kb"
)

var modEffectPattern = regexp.MustCompile(`^\s*([+-]?\d+(?:\.\d+)?)%\s+(.+?)\s*$`)

func parseItem(raw map[string]any) (kb.ItemRecord, bool) {
	id := str(raw, "uniqueName")
	name := str(raw, "name")
	if id == "" || name == "" {
		return kb.ItemRecord{}, false
	}
	// Hidden entries with no wiki page are unreleased or datamined items.
	if boolean(raw, "codexSecret") && str(raw, "wikiaUrl") == "" {
		return kb.ItemRecord{}, false
	}
	record := kb.ItemRecord{
		ID:         id,
		Name:       name,
		Category:   str(raw, "category"),
		ItemType:   str(raw, "type"),
		Rarity:     str(raw, "rarity"),
		Tradable:   boolean(raw, "tradable"),
		WikiURL:    wikiURL(raw),
		ImageURL:   wikiThumbnail(raw),
		Unreleased: unreleasedItem(raw),
	}
	if rank, ok := num(raw, "masteryReq"); ok {
		value := int(rank)
		record.MasteryRank = &value
	}
	switch record.Category {
	case "Mods":
		parseMod(raw, &record)
	case "Arcanes":
		parseArcane(raw, &record)
	case "Warframes":
		parseWarframe(raw, &record)
	default:
		parseWeapon(raw, &record)
	}
	record.Stats = uniqueStats(record.Stats)
	return record, true
}

func parseWeapon(raw map[string]any, record *kb.ItemRecord) {
	add := statAdder(record)
	if value, ok := num(raw, "criticalChance"); ok {
		add("", "crit_chance", value*100, formatPercent(value*100), "%")
	}
	if value, ok := num(raw, "criticalMultiplier"); ok {
		add("", "crit_multiplier", value, formatMultiplier(value), "x")
	}
	if value, ok := num(raw, "procChance"); ok {
		add("", "status_chance", value*100, formatPercent(value*100), "%")
	}
	if value, ok := num(raw, "fireRate"); ok {
		add("", "fire_rate", value, formatNumber(value), "attacks/sec")
	}
	if value, ok := num(raw, "magazineSize"); ok {
		add("", "magazine_size", value, formatNumber(value), "")
	}
	if value, ok := num(raw, "reloadTime"); ok {
		add("", "reload_time", value, formatNumber(value), "s")
	}
	if value, ok := num(raw, "totalDamage"); ok {
		add("", "total_damage", value, formatNumber(value), "")
	}
	if value, ok := num(raw, "multishot"); ok {
		add("", "multishot", value, formatNumber(value), "")
	}
	if value, ok := num(raw, "accuracy"); ok {
		add("", "accuracy", value, formatNumber(value), "")
	}
	if rank, ok := num(raw, "masteryReq"); ok {
		add("", "mastery_rank", rank, formatNumber(rank), "")
	}
	attacks := mapList(raw, "attacks")
	for _, attack := range attacks {
		addAttackStats(add, attackForm(attack), attack)
	}
	// The default attack is the weapon's primary fire. Store it as the base
	// form too, so a plain stats query includes its damage split instead of
	// only the item-level summary. The item-level stats were added first, so
	// uniqueStats keeps them when both describe the same key.
	if index := defaultAttackIndex(raw, attacks); index >= 0 {
		addAttackStats(add, "", attacks[index])
	}
}

// defaultAttackIndex picks the attack that describes the primary fire. WFCD
// lists the normal attack first, but for charge weapons the item-level damage
// follows the charged shot, so prefer an exact damage match when there is one.
func defaultAttackIndex(raw map[string]any, attacks []map[string]any) int {
	if len(attacks) == 0 {
		return -1
	}
	want := damageValues(raw["damage"])
	if len(want) > 0 {
		for i, attack := range attacks {
			if damageEqual(want, damageValues(attack["damage"])) {
				return i
			}
		}
	}
	return 0
}

func attackForm(attack map[string]any) string {
	form := str(attack, "name")
	if form == "" {
		return "Attack"
	}
	return form
}

func addAttackStats(add func(form, key string, value float64, raw, unit string), form string, attack map[string]any) {
	if value, ok := num(attack, "crit_chance"); ok {
		add(form, "crit_chance", value, formatPercent(value), "%")
	}
	if value, ok := num(attack, "crit_mult"); ok {
		add(form, "crit_multiplier", value, formatMultiplier(value), "x")
	}
	if value, ok := num(attack, "status_chance"); ok {
		add(form, "status_chance", value, formatPercent(value), "%")
	}
	if value, ok := num(attack, "speed"); ok {
		add(form, "fire_rate", value, formatNumber(value), "attacks/sec")
	}
	damage, ok := attack["damage"].(map[string]any)
	if !ok {
		return
	}
	total := 0.0
	for key, value := range damage {
		amount, ok := toFloat(value)
		if !ok {
			continue
		}
		add(form, "damage_"+normalizeKey(key), amount, formatNumber(amount), "")
		total += amount
	}
	if total > 0 {
		add(form, "total_damage", total, formatNumber(total), "")
	}
}

// damageValues returns the non-zero damage components of a WFCD damage map.
// The item-level total is a derived value, not a damage type, so it is skipped.
func damageValues(raw any) map[string]float64 {
	damage, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	values := make(map[string]float64, len(damage))
	for key, value := range damage {
		if key == "total" {
			continue
		}
		amount, ok := toFloat(value)
		if !ok || amount == 0 {
			continue
		}
		values[normalizeKey(key)] = math.Round(amount*10000) / 10000
	}
	return values
}

func damageEqual(a, b map[string]float64) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

func parseWarframe(raw map[string]any, record *kb.ItemRecord) {
	add := statAdder(record)
	for source, key := range map[string]string{
		"health": "health",
		"shield": "shield",
		"armor":  "armor",
		"power":  "energy",
	} {
		if value, ok := num(raw, source); ok {
			add("", key, value, formatNumber(value), "")
		}
	}
	sprint, ok := num(raw, "sprintSpeed")
	if !ok {
		sprint, ok = num(raw, "sprint")
	}
	if ok {
		add("", "sprint_speed", sprint, formatNumber(sprint), "")
	}
	if rank, ok := num(raw, "masteryReq"); ok {
		add("", "mastery_rank", rank, formatNumber(rank), "")
	}
}

func parseMod(raw map[string]any, record *kb.ItemRecord) {
	add := statAdder(record)
	if value, ok := num(raw, "baseDrain"); ok {
		add("", "base_drain", value, formatNumber(value), "")
	}
	if value, ok := num(raw, "fusionLimit"); ok {
		add("", "max_rank", value, formatNumber(value), "")
	}
	levels := mapList(raw, "levelStats")
	if len(levels) == 0 {
		return
	}
	for _, effect := range stringList(levels[len(levels)-1], "stats") {
		record.Effects = append(record.Effects, effect)
		if key, value, ok := parseModEffect(effect); ok {
			add("", "mod_"+key, value, effect, "")
		}
	}
}

// parseArcane keeps the max-rank effect text but does not turn it into mod
// stats. An arcane can set a stat to a value instead of adding to it, so
// treating its percentage as a mod bonus would give the wrong total.
func parseArcane(raw map[string]any, record *kb.ItemRecord) {
	levels := mapList(raw, "levelStats")
	if len(levels) == 0 {
		return
	}
	for _, effect := range stringList(levels[len(levels)-1], "stats") {
		effect = strings.TrimSpace(effect)
		if effect == "" {
			continue
		}
		record.Effects = append(record.Effects, effect)
	}
	add := statAdder(record)
	add("", "max_rank", float64(len(levels)-1), formatNumber(float64(len(levels)-1)), "")
}

func parseModEffect(text string) (string, float64, bool) {
	match := modEffectPattern.FindStringSubmatch(text)
	if match == nil {
		return "", 0, false
	}
	value, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return "", 0, false
	}
	key := modStatKey(match[2])
	if key == "" {
		return "", 0, false
	}
	return key, value, true
}

func modStatKey(label string) string {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "critical chance":
		return "crit_chance"
	case "critical damage":
		return "crit_damage"
	case "fire rate":
		return "fire_rate"
	case "status chance":
		return "status_chance"
	case "multishot":
		return "multishot"
	case "damage":
		return "damage"
	case "sprint speed":
		return "sprint_speed"
	case "health":
		return "health"
	case "shield":
		return "shield"
	case "armor":
		return "armor"
	case "energy":
		return "energy"
	case "ability strength":
		return "ability_strength"
	case "ability duration":
		return "ability_duration"
	case "ability efficiency":
		return "ability_efficiency"
	case "ability range":
		return "ability_range"
	default:
		return ""
	}
}

func statAdder(record *kb.ItemRecord) func(form, key string, value float64, raw, unit string) {
	return func(form, key string, value float64, raw, unit string) {
		record.Stats = append(record.Stats, kb.ItemStat{
			Form:  form,
			Key:   key,
			Value: math.Round(value*10000) / 10000,
			Raw:   raw,
			Unit:  unit,
		})
	}
}

func uniqueStats(stats []kb.ItemStat) []kb.ItemStat {
	seen := make(map[string]bool, len(stats))
	out := stats[:0]
	for _, stat := range stats {
		key := stat.Form + "\x00" + stat.Key
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, stat)
	}
	return out
}

// unreleasedItem reports whether WFCD marks the item as never released. WFCD
// has no obtainability flag, so the only signal is a TBA introduction, which
// carries a zero release date. Examples are Primed Streamline and Primed
// Electrified Barrel, both China-only mods that never shipped globally.
func unreleasedItem(raw map[string]any) bool {
	if str(raw, "releaseDate") == "0000-00-00" {
		return true
	}
	introduced, ok := raw["introduced"].(map[string]any)
	if !ok {
		return false
	}
	return strings.EqualFold(str(introduced, "name"), "TBA")
}

func wikiURL(raw map[string]any) string {
	rawURL := str(raw, "wikiaUrl")
	if rawURL == "" {
		return ""
	}
	rawURL = strings.Replace(rawURL, "https://warframe.fandom.com/wiki/", "https://wiki.warframe.com/w/", 1)
	if !strings.HasPrefix(rawURL, "https://wiki.warframe.com/") {
		return ""
	}
	return rawURL
}

func wikiThumbnail(raw map[string]any) string {
	url := str(raw, "wikiaThumbnail")
	if url == "" {
		return ""
	}
	if index := strings.IndexAny(url, "?#"); index >= 0 {
		url = url[:index]
	}
	if !strings.HasPrefix(url, "https://wiki.warframe.com/") {
		return ""
	}
	return url
}

func num(m map[string]any, key string) (float64, bool) {
	value, ok := m[key]
	if !ok {
		return 0, false
	}
	return toFloat(value)
}

func toFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	default:
		return 0, false
	}
}

func str(m map[string]any, key string) string {
	if value, ok := m[key].(string); ok {
		return strings.TrimSpace(value)
	}
	return ""
}

func boolean(m map[string]any, key string) bool {
	if value, ok := m[key].(bool); ok {
		return value
	}
	return false
}

func mapList(m map[string]any, key string) []map[string]any {
	raw, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, entry := range raw {
		if object, ok := entry.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}

func stringList(m map[string]any, key string) []string {
	raw, ok := m[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		if text, ok := entry.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func normalizeKey(key string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(key) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0:
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

func formatNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func formatPercent(value float64) string {
	return strconv.FormatFloat(value, 'f', 2, 64) + "%"
}

func formatMultiplier(value float64) string {
	return fmt.Sprintf("%.2fx", value)
}
