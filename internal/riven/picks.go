package riven

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// SourceInfo describes the recommended-rolls data in use.
type SourceInfo struct {
	Name         string    `json:"name"`
	Attribution  string    `json:"attribution"`
	FetchedAt    time.Time `json:"fetched_at"`
	Fallback     bool      `json:"fallback"`
	UnknownCodes []string  `json:"unknown_codes,omitempty"`
	Warnings     []string  `json:"warnings,omitempty"`
}

// Stale reports whether the data is older than a day.
func (s SourceInfo) Stale(now time.Time) bool {
	return !s.FetchedAt.IsZero() && now.Sub(s.FetchedAt) > 24*time.Hour
}

// Pick is one abbreviation from a sheet cell.
type Pick struct {
	Code string `json:"code,omitempty"`
	Stat string `json:"stat,omitempty"`
	Note string `json:"note,omitempty"`
	Mark string `json:"mark,omitempty"`
}

// Slot is a priority list: earlier tiers are preferred, picks inside one tier
// are equally good.
type Slot [][]Pick

// Row is one recommended roll for a family.
type Row struct {
	Positives [3]Slot
	Negative  Slot
	Notes     []string
}

// RawRow is a sheet row as stored, before class-dependent parsing.
type RawRow struct {
	Cells [5]string
	Notes []string
}

// Family is one weapon family's recommended rolls, best first.
type Family struct {
	Name string
	Rows []RawRow
}

// Dataset is a parsed recommended-rolls snapshot.
type Dataset struct {
	Families    map[string]*Family
	FamilyLower map[string]string
	Source      SourceInfo
}

// Family looks up a family name case-insensitively.
func (d *Dataset) Family(name string) (string, bool) {
	if d == nil {
		return "", false
	}
	if _, ok := d.Families[name]; ok {
		return name, true
	}
	canonical, ok := d.FamilyLower[normalizeFamilyKey(name)]
	return canonical, ok
}

var familyHeadPattern = regexp.MustCompile(`^\[(.+)\]\s*(?:\((Rifle|Melee)\))?$`)

// ParseSheet parses the Rolls & Resources main tab CSV.
func ParseSheet(data []byte, fetchedAt time.Time, fallback bool) (*Dataset, error) {
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("cannot read sheet CSV: %w", err)
	}
	header := -1
	for i, row := range rows {
		if len(row) > 0 && strings.EqualFold(strings.TrimSpace(row[0]), "Name") {
			header = i
			break
		}
	}
	if header < 0 {
		return nil, fmt.Errorf("sheet has no Name header; layout may have changed")
	}

	ds := &Dataset{
		Families:    map[string]*Family{},
		FamilyLower: map[string]string{},
		Source: SourceInfo{
			Name:        "Rolls & Resources sheet",
			Attribution: "Megrim, Valkyrial and Lia, based on the original by 44Bananas",
			FetchedAt:   fetchedAt,
			Fallback:    fallback,
		},
	}
	unknown := map[string]bool{}
	var warnings []string
	family := ""
	for i, row := range rows[header+1:] {
		line := header + 2 + i
		first := strings.TrimSpace(field(row, 0))
		if first != "" {
			if match := familyHeadPattern.FindStringSubmatch(first); match != nil {
				family = strings.TrimSpace(match[1])
				if match[2] == "Melee" {
					family += " (melee)"
				}
			} else {
				warnings = appendWarning(warnings, fmt.Sprintf("line %d: skipped row with unexpected first cell %q", line, first))
				continue
			}
		}
		if family == "" {
			continue
		}
		positiveCells := make([]string, 0, 5)
		for col := 1; col <= 5; col++ {
			if cell := strings.TrimSpace(field(row, col)); cell != "" {
				positiveCells = append(positiveCells, cell)
			}
		}
		if len(positiveCells) == 0 {
			continue
		}
		if len(positiveCells) > 3 {
			warnings = appendWarning(warnings, fmt.Sprintf("%s: row has %d positive slots; only the first 3 are used", family, len(positiveCells)))
		}
		for len(positiveCells) < 3 {
			positiveCells = append(positiveCells, "")
		}
		notes := make([]string, 0, len(row))
		for col := 7; col < len(row); col++ {
			if note := strings.TrimSpace(row[col]); note != "" {
				notes = append(notes, note)
			}
		}
		raw := RawRow{
			Cells: [5]string{
				positiveCells[0], positiveCells[1], positiveCells[2],
				strings.TrimSpace(field(row, 6)),
				strings.Join(notes, " | "),
			},
			Notes: notes,
		}
		entry := ds.Families[family]
		if entry == nil {
			entry = &Family{Name: family}
			ds.Families[family] = entry
			ds.FamilyLower[normalizeFamilyKey(family)] = family
		}
		entry.Rows = append(entry.Rows, raw)
		// Validate codes with a gun class. EFF resolves differently on melee,
		// but every code still resolves to a real stat.
		parsed := ParseRow(raw, Rifle)
		for _, slot := range []Slot{parsed.Positives[0], parsed.Positives[1], parsed.Positives[2], parsed.Negative} {
			for _, tier := range slot {
				for _, pick := range tier {
					if pick.Stat == "" && pick.Code != "" {
						unknown[pick.Code] = true
					}
				}
			}
		}
	}
	if len(ds.Families) == 0 {
		return nil, fmt.Errorf("sheet has no recommended-roll rows")
	}
	for code := range unknown {
		ds.Source.UnknownCodes = append(ds.Source.UnknownCodes, code)
	}
	sortStrings(ds.Source.UnknownCodes)
	ds.Source.Warnings = warnings
	return ds, nil
}

func field(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return row[i]
}

func appendWarning(list []string, warning string) []string {
	for _, existing := range list {
		if existing == warning {
			return list
		}
	}
	if len(list) >= 20 {
		return list
	}
	return append(list, warning)
}

func sortStrings(list []string) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j] < list[j-1]; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

// ParseRow parses one raw row for a class.
func ParseRow(raw RawRow, cls Class) Row {
	var row Row
	for i := 0; i < 3; i++ {
		row.Positives[i] = ParseSlot(raw.Cells[i], cls)
	}
	row.Negative = ParseSlot(raw.Cells[3], cls)
	row.Notes = raw.Notes
	return row
}

// ParseSlot parses "COR / VIR > CC / FR" into priority tiers.
func ParseSlot(cell string, cls Class) Slot {
	var slot Slot
	for _, tierText := range splitTop(cell, ">") {
		var tier []Pick
		for _, text := range splitTop(tierText, "/,") {
			words := strings.Fields(text)
			if len(words) > 1 {
				all := true
				var picks []Pick
				for _, word := range words {
					pick := ParsePick(word, cls)
					if pick.Stat == "" {
						all = false
						break
					}
					picks = append(picks, pick)
				}
				if all {
					tier = append(tier, picks...)
					continue
				}
			}
			tier = append(tier, ParsePick(text, cls))
		}
		if len(tier) > 0 {
			slot = append(slot, tier)
		}
	}
	return slot
}

func splitTop(s string, separators string) []string {
	var out []string
	depth := 0
	current := strings.Builder{}
	for _, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		}
		if depth == 0 && strings.ContainsRune(separators, r) {
			out = append(out, strings.TrimSpace(current.String()))
			current.Reset()
			continue
		}
		current.WriteRune(r)
	}
	out = append(out, strings.TrimSpace(current.String()))
	filtered := out[:0]
	for _, item := range out {
		if item != "" {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

var pickPattern = regexp.MustCompile(`^([A-Za-z]+)\s*(?:\(([^)]*)\))?\s*(\**)$`)

// ParsePick parses "ELEC(infl)*" into its parts.
func ParsePick(text string, cls Class) Pick {
	match := pickPattern.FindStringSubmatch(strings.TrimSpace(text))
	if match == nil {
		return Pick{Code: strings.TrimSpace(text)}
	}
	code := strings.ToUpper(match[1])
	return Pick{
		Code: code,
		Stat: statForCode(code, cls),
		Note: strings.TrimSpace(match[2]),
		Mark: match[3],
	}
}

var abbreviations = map[string]string{
	"MS": "multishot", "DMG": "damage", "CC": "critChance", "CD": "critDamage",
	"WPC": "weakpointCrit", "WPD": "weakpointDamage", "SDMG": "statusDamage",
	"SC": "statusChance", "SD": "statusDuration", "FR": "fireRate", "AS": "fireRate",
	"RNG": "range", "PT": "punchThrough", "RLS": "reloadSpeed",
	"HDMG": "meleeDamageOnHeavy", "WUP": "heavyWindup", "SLAM": "slamDamage",
	"IC": "initialCombo", "CCC": "additionalCombo", "FIN": "finisher", "SLIDE": "slideCrit",
	"TOX": "toxin", "ELEC": "electricity", "HEAT": "heat", "COLD": "cold",
	"COR": "corrosive", "VIR": "viral", "VIRAL": "viral", "GAS": "gas",
	"BLAST": "blast", "RAD": "radiation", "MAG": "magnetic",
	"IMP": "impact", "PUNC": "puncture", "SL": "slash",
	"MC": "magazine", "PFS": "projectileSpeed", "REC": "recoil", "Z": "zoom",
	"AMMO": "ammoMax", "DTG": "grineer", "DTC": "corpus", "DTI": "infested",
	"PARRY": "parryAngle", "RWH": "reloadWhileHolstered",
	"ANY": "any", "NONE": "none", "BANE": "bane",
}

func statForCode(code string, cls Class) string {
	if code == "EFF" {
		if cls == Melee {
			return "heavyEfficiency"
		}
		return "ammoEfficiency"
	}
	return abbreviations[code]
}

// Pool is what a weapon's riven can roll.
type Pool struct {
	Positive []string
	Negative []string
}

// Pools computes the positive and negative pools from the class and IPS code.
func Pools(cls Class, ips string) Pool {
	var pool Pool
	for _, stat := range Stats {
		if stat.Spliced {
			continue
		}
		if _, ok := stat.Base[cls]; !ok {
			continue
		}
		can := WeaponCanRoll(stat, ips)
		if can == "n" || can == "v" {
			continue
		}
		if PolarityFor(stat, cls) != PolarityNegOnly {
			pool.Positive = append(pool.Positive, stat.ID)
		}
		if PolarityFor(stat, cls) != PolarityPosOnly {
			pool.Negative = append(pool.Negative, stat.ID)
		}
	}
	return pool
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func isSpliced(id string) bool {
	stat := StatByID[id]
	return stat != nil && stat.Spliced
}

func plannable(pick Pick, pool Pool, cls Class, negative bool) bool {
	if pick.Stat == "" || pick.Stat == "any" || pick.Stat == "none" {
		return false
	}
	if pick.Stat == "bane" {
		for _, id := range []string{"grineer", "corpus", "infested"} {
			if contains(pool.Positive, id) {
				return true
			}
		}
		return false
	}
	if negative {
		return contains(pool.Negative, pick.Stat)
	}
	if contains(pool.Positive, pick.Stat) {
		return true
	}
	stat := StatByID[pick.Stat]
	if stat != nil && stat.Spliced {
		_, ok := stat.Base[cls]
		return ok
	}
	return false
}

var variantNamePattern = regexp.MustCompile(`\b[A-Z][a-z]+\b`)

func forWeapon(pick Pick, weapon string) bool {
	names := variantNamePattern.FindAllString(pick.Note, -1)
	filtered := names[:0]
	for _, name := range names {
		if name != "Inc" {
			filtered = append(filtered, name)
		}
	}
	if len(filtered) == 0 || weapon == "" {
		return true
	}
	for _, name := range filtered {
		if strings.Contains(weapon, name) {
			return true
		}
	}
	return false
}

// Choice is one selected pick in a top roll.
type Choice struct {
	Stat string
	Pick Pick
}

// TopRoll picks the first fitting pick in each slot.
func TopRoll(row Row, pool Pool, cls Class, weapon string) (positives []Choice, negative Choice) {
	taken := map[string]bool{}
	for _, slot := range row.Positives {
		var chosen Choice
		for _, tier := range slot {
			for _, pick := range tier {
				if pick.Stat == "any" {
					chosen = Choice{Stat: "any", Pick: pick}
					goto done
				}
				if pick.Stat == "none" {
					chosen = Choice{Stat: "none", Pick: pick}
					goto done
				}
				if pick.Stat == "bane" {
					if plannable(pick, pool, cls, false) {
						chosen = Choice{Stat: "bane", Pick: pick}
						goto done
					}
					continue
				}
				if !plannable(pick, pool, cls, false) || !forWeapon(pick, weapon) {
					continue
				}
				if taken[pick.Stat] || (isSpliced(pick.Stat) && anySpliced(taken)) {
					continue
				}
				chosen = Choice{Stat: pick.Stat, Pick: pick}
				taken[pick.Stat] = true
				goto done
			}
		}
	done:
		positives = append(positives, chosen)
	}
	for _, tier := range row.Negative {
		for _, pick := range tier {
			if pick.Stat == "none" {
				negative = Choice{Stat: "none", Pick: pick}
				break
			}
			if pick.Stat == "any" {
				negative = Choice{Stat: "any", Pick: pick}
				break
			}
			if pick.Stat == "bane" && plannable(pick, pool, cls, true) {
				negative = Choice{Stat: "bane", Pick: pick}
				break
			}
			if !plannable(pick, pool, cls, true) || !forWeapon(pick, weapon) || taken[pick.Stat] {
				continue
			}
			negative = Choice{Stat: pick.Stat, Pick: pick}
			taken[pick.Stat] = true
			break
		}
		if negative.Stat != "" {
			break
		}
	}
	return positives, negative
}

func anySpliced(taken map[string]bool) bool {
	for id := range taken {
		if isSpliced(id) {
			return true
		}
	}
	return false
}

// Fit is how the community rates a stat on a weapon.
type Fit struct {
	Kind string
	Pick Pick
}

// CommunityFit finds a stat in the sheet's rows: top, listed, or a splice
// parent of a listed spliced stat.
func CommunityFit(rows []Row, statID string, negative bool, weapon string) *Fit {
	var best *Fit
	for _, row := range rows {
		slots := []Slot{row.Positives[0], row.Positives[1], row.Positives[2]}
		if negative {
			slots = []Slot{row.Negative}
		}
		for _, slot := range slots {
			for tierIndex, tier := range slot {
				for _, pick := range tier {
					if pick.Stat != statID || !forWeapon(pick, weapon) {
						continue
					}
					kind := "listed"
					if tierIndex == 0 {
						kind = "top"
					}
					if best == nil || (kind == "top" && best.Kind != "top") {
						best = &Fit{Kind: kind, Pick: pick}
					}
				}
			}
		}
	}
	if best != nil {
		return best
	}
	for _, row := range rows {
		for _, slot := range row.Positives {
			for _, tier := range slot {
				for _, pick := range tier {
					stat := StatByID[pick.Stat]
					if stat == nil || !stat.Spliced || !forWeapon(pick, weapon) {
						continue
					}
					for _, pair := range stat.From {
						for _, id := range pair {
							if id == statID {
								return &Fit{Kind: "parent", Pick: pick}
							}
						}
					}
				}
			}
		}
	}
	return nil
}

// StatHit is one family's best listing of a stat in the sheet. Row, slot, and
// tier are 1-based. A negative hit has no positive slot.
type StatHit struct {
	Family string
	Class  Class
	Side   Sign
	Row    int
	Slot   int
	Tier   int
	Note   string
	Notes  []string
}

// BestStatHit returns the highest-priority listing of a stat in one family's
// rows. Earlier rows and tiers win; the slot only breaks ties.
func BestStatHit(family string, cls Class, rows []Row, statID string, negative bool) (StatHit, bool) {
	var best StatHit
	found := false
	for rowIndex, row := range rows {
		slots := row.Positives
		slotOffset := 1
		side := Positive
		if negative {
			slots = [3]Slot{row.Negative}
			slotOffset = 0
			side = Negative
		}
		for slotIndex, slot := range slots {
			for tierIndex, tier := range slot {
				for _, pick := range tier {
					if pick.Stat != statID {
						continue
					}
					hit := StatHit{
						Family: family,
						Class:  cls,
						Side:   side,
						Row:    rowIndex + 1,
						Slot:   slotIndex + slotOffset,
						Tier:   tierIndex + 1,
						Note:   pick.Note,
						Notes:  row.Notes,
					}
					if !found || betterStatHit(hit, best) {
						best = hit
						found = true
					}
				}
			}
		}
	}
	return best, found
}

func betterStatHit(a, b StatHit) bool {
	if a.Row != b.Row {
		return a.Row < b.Row
	}
	if a.Tier != b.Tier {
		return a.Tier < b.Tier
	}
	return a.Slot < b.Slot
}

// NoteText turns a sheet note into words.
func NoteText(note string) string {
	switch strings.ToLower(note) {
	case "infl":
		return "for Melee Influence"
	case "inc":
		return "for Incarnon mode"
	case "0%":
		return "the weapon has none"
	default:
		return note
	}
}
