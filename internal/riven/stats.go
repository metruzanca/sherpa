// Package riven grades Warframe riven rolls and serves the community's
// recommended rolls.
//
// The grading math is a Go port of the Riven Grader in
// https://github.com/Tome-Wyrm/riven-calculator-site at commit 38bd18e,
// updated 2026-12-06. The stat coefficients follow the Warframe wiki's Riven
// Mods tables after Hotfix 44.1.3, when Riven Disposition was removed and every
// weapon became a 1.2x multiplier.
//
// Recommended rolls come from the Rolls & Resources sheet by Megrim, Valkyrial
// and Lia, based on the original by 44Bananas:
// https://docs.google.com/spreadsheets/d/1OQGKpWXeoPaN0Cy7mTvVZMRcwvZXgIC3EO1AIRAkwDg
// The sheet is refreshed at runtime with an embedded fallback.
//
// A grade measures only where each roll landed in its range. It says nothing
// about whether the stats suit the weapon.
package riven

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// Class is a riven weapon class.
type Class string

// Riven weapon classes.
const (
	Rifle   Class = "rifle"
	Shotgun Class = "shotgun"
	Pistol  Class = "pistol"
	Archgun Class = "archgun"
	Melee   Class = "melee"
)

// Classes is every riven weapon class in table order.
var Classes = []Class{Rifle, Shotgun, Pistol, Archgun, Melee}

// ParseClass reads a class name.
func ParseClass(raw string) (Class, bool) {
	switch Class(strings.ToLower(strings.TrimSpace(raw))) {
	case Rifle:
		return Rifle, true
	case Shotgun:
		return Shotgun, true
	case Pistol:
		return Pistol, true
	case Archgun:
		return Archgun, true
	case Melee:
		return Melee, true
	default:
		return "", false
	}
}

// Shape is a riven shape: the count of positives and negatives.
type Shape string

// Shapes, named by the game's symbol form.
const (
	Shape2P0N Shape = "++"
	Shape2P1N Shape = "++-"
	Shape3P0N Shape = "+++"
	Shape3P1N Shape = "+++-"
)

// ShapeOrder is every shape in display order.
var ShapeOrder = []Shape{Shape2P0N, Shape2P1N, Shape3P0N, Shape3P1N}

// ShapeInfo is one shape's multiplier.
type ShapeInfo struct {
	Positives int
	Negatives int
	Bonus     float64
	Malus     float64
	HasMalus  bool
}

var shapeInfo = map[Shape]ShapeInfo{
	Shape2P0N: {Positives: 2, Negatives: 0, Bonus: 0.99},
	Shape2P1N: {Positives: 2, Negatives: 1, Bonus: 1.2375, Malus: -0.495, HasMalus: true},
	Shape3P0N: {Positives: 3, Negatives: 0, Bonus: 0.75},
	Shape3P1N: {Positives: 3, Negatives: 1, Bonus: 0.9375, Malus: -0.75, HasMalus: true},
}

// ShapeName is the guide's 2p1n form.
func ShapeName(s Shape) string {
	switch s {
	case Shape2P0N:
		return "2p0n"
	case Shape2P1N:
		return "2p1n"
	case Shape3P0N:
		return "3p0n"
	case Shape3P1N:
		return "3p1n"
	default:
		return string(s)
	}
}

// ShapeLabel is "2p1n (++-)".
func ShapeLabel(s Shape) string { return ShapeName(s) + " (" + string(s) + ")" }

// ParseShape accepts both "2p1n" and "++-".
func ParseShape(raw string) (Shape, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "2p0n", "++", "2p":
		return Shape2P0N, true
	case "2p1n", "++-", "2p1", "2p-":
		return Shape2P1N, true
	case "3p0n", "+++", "3p":
		return Shape3P0N, true
	case "3p1n", "+++-", "3p1", "3p-":
		return Shape3P1N, true
	default:
		return "", false
	}
}

// ShapeFor returns the shape with these counts, if one exists.
func ShapeFor(positives, negatives int) (Shape, bool) {
	for _, s := range ShapeOrder {
		info := shapeInfo[s]
		if info.Positives == positives && info.Negatives == negatives {
			return s, true
		}
	}
	return "", false
}

// Sign is a stat's side on the riven.
type Sign string

// Stat sides.
const (
	Positive Sign = "+"
	Negative Sign = "-"
)

// Unit is how a raw value is shown on the card.
type Unit string

// Display units.
const (
	UnitPct    Unit = "pct"
	UnitPctNeg Unit = "pctNeg"
	UnitMult   Unit = "mult"
	UnitSec    Unit = "sec"
	UnitM      Unit = "m"
	UnitFlat   Unit = "flat"
)

// Polarity says which side a stat can roll on.
type Polarity string

// Stat polarities.
const (
	PolarityBoth    Polarity = "both"
	PolarityPosOnly Polarity = "posOnly"
	PolarityNegOnly Polarity = "negOnly"
)

// Stat is one riven stat coefficient.
type Stat struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	MeleeName     string            `json:"meleeName,omitempty"`
	Prefix        string            `json:"prefix,omitempty"`
	Suffix        string            `json:"suffix,omitempty"`
	Base          map[Class]float64 `json:"b"`
	Unit          Unit              `json:"unit"`
	Polarity      Polarity          `json:"polarity"`
	MeleePolarity Polarity          `json:"meleePolarity,omitempty"`
	Spliced       bool              `json:"spliced"`
	From          [][]string        `json:"from,omitempty"`
}

// Disposition is the post-Hotfix 44.1.3 multiplier shared by every weapon.
const Disposition = 1.2

// MaxRank is the highest riven mod rank.
const MaxRank = 8

//go:embed assets/stats.json
var statsJSON []byte

// Stats is the ordinary then spliced stat table.
var Stats []*Stat

// StatByID looks up a stat by its internal id.
var StatByID = map[string]*Stat{}

var (
	statByLowerName = map[string]*Stat{}
	statByPrefix    = map[string][]*Stat{}
	statBySuffix    = map[string][]*Stat{}
)

func init() {
	if err := json.Unmarshal(statsJSON, &Stats); err != nil {
		panic("riven: cannot parse embedded stats: " + err.Error())
	}
	for _, stat := range Stats {
		StatByID[stat.ID] = stat
		addStatIndex(statByLowerName, stat.Name, stat)
		if stat.MeleeName != "" {
			addStatIndex(statByLowerName, stat.MeleeName, stat)
		}
		if stat.Prefix != "" {
			statByPrefix[normalizeWord(stat.Prefix)] = appendUnique(statByPrefix[normalizeWord(stat.Prefix)], stat)
		}
		if stat.Suffix != "" {
			statBySuffix[normalizeWord(stat.Suffix)] = appendUnique(statBySuffix[normalizeWord(stat.Suffix)], stat)
		}
	}
}

func addStatIndex(index map[string]*Stat, name string, stat *Stat) {
	key := normalizeWord(name)
	if key == "" {
		return
	}
	index[key] = stat
}

func appendUnique(list []*Stat, stat *Stat) []*Stat {
	for _, item := range list {
		if item.ID == stat.ID {
			return list
		}
	}
	return append(list, stat)
}

func normalizeWord(raw string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(raw))), " ")
}

// PolarityFor returns the stat's polarity on a class.
func PolarityFor(stat *Stat, cls Class) Polarity {
	if cls == Melee && stat.MeleePolarity != "" {
		return stat.MeleePolarity
	}
	return stat.Polarity
}

// StatName is the card's name for the stat on this class.
func StatName(stat *Stat, cls Class) string {
	if cls == Melee && stat.MeleeName != "" {
		return stat.MeleeName
	}
	return stat.Name
}

// Format shows a display value the way the game does.
func Format(stat *Stat, display float64) string {
	if stat.Unit == UnitMult {
		return fmt.Sprintf("x%.2f", display)
	}
	sign := "+"
	if display < 0 {
		sign = "-"
	}
	unit := ""
	switch stat.Unit {
	case UnitPct, UnitPctNeg:
		unit = "%"
	case UnitSec:
		unit = "s"
	case UnitM:
		unit = "m"
	}
	return fmt.Sprintf("%s%.1f%s", sign, abs(display), unit)
}

// FactionEquivalent shows a faction multiplier as the percent it acts like.
func FactionEquivalent(display float64) string {
	sign := "+"
	if display < 1 {
		sign = "-"
	}
	return fmt.Sprintf("%s%.1f%%", sign, abs((display-1)*100))
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
