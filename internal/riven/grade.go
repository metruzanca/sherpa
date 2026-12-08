package riven

import (
	"fmt"
	"math"
)

// FingerprintToU turns a 30-bit riven fingerprint value into its roll quality.
// It exists for reproducing in-game values in tests.
func FingerprintToU(value float64) float64 {
	return value / math.Pow(2, 30)
}

// RawValue is the modifier before display conversion.
func RawValue(stat *Stat, cls Class, shape Shape, sign Sign, u float64, rank int) (float32, error) {
	b, ok := stat.Base[cls]
	if !ok {
		return 0, fmt.Errorf("%s cannot roll on %s", stat.ID, cls)
	}
	info, ok := shapeInfo[shape]
	if !ok {
		return 0, fmt.Errorf("unknown shape %q", shape)
	}
	level := info.Bonus
	if sign == Negative {
		if !info.HasMalus {
			return 0, fmt.Errorf("%s has no negative", shape)
		}
		level = info.Malus
	}
	width := float32(0.9 + 0.2*u)
	v := float32(b * 10)
	v = float32(float64(v) * float64(rank+1))
	v = float32(float64(v) * Disposition)
	v = float32(float64(v) * level)
	v = float32(float64(v) * float64(width))
	return v, nil
}

// ToDisplay converts a raw value to the number the game shows.
func ToDisplay(stat *Stat, v float32) float64 {
	switch stat.Unit {
	case UnitPct:
		return float64(v) * 100
	case UnitPctNeg:
		return -float64(v) * 100
	case UnitMult:
		return 1 + float64(v)
	default:
		return float64(v)
	}
}

// DisplayValue is the displayed value for a roll.
func DisplayValue(stat *Stat, cls Class, shape Shape, sign Sign, u float64, rank int) (float64, error) {
	v, err := RawValue(stat, cls, shape, sign, u, rank)
	if err != nil {
		return 0, err
	}
	return ToDisplay(stat, v), nil
}

// ValueRange is a stat's display range at the worst and best roll.
type ValueRange struct {
	At0 float64
	At1 float64
	Lo  float64
	Hi  float64
}

// Range returns the display values at u=0 and u=1, plus them in numeric order.
func Range(stat *Stat, cls Class, shape Shape, sign Sign, rank int) (ValueRange, error) {
	at0, err := DisplayValue(stat, cls, shape, sign, 0, rank)
	if err != nil {
		return ValueRange{}, err
	}
	at1, err := DisplayValue(stat, cls, shape, sign, 1, rank)
	if err != nil {
		return ValueRange{}, err
	}
	return ValueRange{At0: at0, At1: at1, Lo: math.Min(at0, at1), Hi: math.Max(at0, at1)}, nil
}

// SolveU returns the u that produces a display value. Outside [0, 1] means
// the value is unreachable.
func SolveU(stat *Stat, cls Class, shape Shape, sign Sign, target float64, rank int) (float64, error) {
	r, err := Range(stat, cls, shape, sign, rank)
	if err != nil {
		return 0, err
	}
	if r.At1 == r.At0 {
		return 0, fmt.Errorf("%s has no roll range", stat.ID)
	}
	return (target - r.At0) / (r.At1 - r.At0), nil
}

// Roll is the back-solved roll interval for a shown value.
type Roll struct {
	Lo       float64
	Hi       float64
	Mid      float64
	Possible bool
}

// GradeRoll back-solves the roll from a displayed value. The game rounds to
// one decimal, faction multipliers to two, so the shown value pins u to a
// small interval rather than a point.
func GradeRoll(stat *Stat, cls Class, shape Shape, sign Sign, shown float64, rank int) (Roll, error) {
	half := 0.05
	if stat.Unit == UnitMult {
		half = 0.005
	}
	a, err := SolveU(stat, cls, shape, sign, shown-half, rank)
	if err != nil {
		return Roll{}, err
	}
	b, err := SolveU(stat, cls, shape, sign, shown+half, rank)
	if err != nil {
		return Roll{}, err
	}
	if a > b {
		a, b = b, a
	}
	possible := b >= 0 && a <= 1
	return Roll{
		Lo:       clamp01(a),
		Hi:       clamp01(b),
		Mid:      (clamp01(a) + clamp01(b)) / 2,
		Possible: possible,
	}, nil
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// Community letter grades on the +/-10% scale.
var Grades = []struct {
	Min   float64
	Label string
}{
	{9.5, "S"}, {7.5, "A+"}, {5.5, "A"}, {3.5, "A-"}, {1.5, "B+"},
	{-1.5, "B"}, {-3.5, "B-"}, {-5.5, "C+"}, {-7.5, "C"}, {-9.5, "C-"},
}

// RollScore maps u to the +/-10% scale. With mild, a smaller curse scores
// higher (1-u). Otherwise a bigger curse scores higher (u).
func RollScore(u float64, mild bool) float64 {
	if mild {
		u = 1 - u
	}
	return (u - 0.5) * 20
}

// LetterGrade returns the letter for a score.
func LetterGrade(score float64) string {
	for _, grade := range Grades {
		if score >= grade.Min-1e-9 {
			return grade.Label
		}
	}
	return "F"
}

// CanRoll reports whether a stat can appear with sign on a shape for a class.
func CanRoll(stat *Stat, cls Class, shape Shape, sign Sign) bool {
	if _, ok := stat.Base[cls]; !ok {
		return false
	}
	polarity := PolarityFor(stat, cls)
	if sign == Positive {
		return polarity != PolarityNegOnly
	}
	info, ok := shapeInfo[shape]
	return ok && info.HasMalus && polarity != PolarityPosOnly
}

// InferSign picks the side whose display values are on the same side of zero
// as the target. Weapon Recoil buffs display negative, so this cannot just be
// the target's sign.
func InferSign(stat *Stat, cls Class, target float64) Sign {
	polarity := PolarityFor(stat, cls)
	if polarity == PolarityPosOnly {
		return Positive
	}
	if polarity == PolarityNegOnly {
		return Negative
	}
	zero := 0.0
	if stat.Unit == UnitMult {
		zero = 1
	}
	if _, ok := stat.Base[cls]; !ok {
		if target < zero {
			return Negative
		}
		return Positive
	}
	plus, err := DisplayValue(stat, cls, Shape2P0N, Positive, 0.5, MaxRank)
	if err != nil {
		if target < zero {
			return Negative
		}
		return Positive
	}
	if (target-zero >= 0) == (plus-zero >= 0) {
		return Positive
	}
	return Negative
}

// Entry is one stat with a shown value, used to fit a shape.
type Entry struct {
	Stat  *Stat
	Shown float64
}

// FittingShapes returns the shapes that fit these known values plus blank
// stats whose sign is unknown.
func FittingShapes(entries []Entry, blanks int, cls Class, rank int) []Shape {
	signed := make([]struct {
		entry Entry
		sign  Sign
	}, 0, len(entries))
	pos := 0
	for _, entry := range entries {
		sign := InferSign(entry.Stat, cls, entry.Shown)
		if sign == Positive {
			pos++
		}
		signed = append(signed, struct {
			entry Entry
			sign  Sign
		}{entry, sign})
	}
	var out []Shape
	for blankNeg := 0; blankNeg <= blanks; blankNeg++ {
		shape, ok := ShapeFor(pos+blanks-blankNeg, len(signed)-pos+blankNeg)
		if !ok {
			continue
		}
		seen := false
		for _, existing := range out {
			if existing == shape {
				seen = true
				break
			}
		}
		if seen {
			continue
		}
		fits := true
		for _, item := range signed {
			if !CanRoll(item.entry.Stat, cls, shape, item.sign) {
				fits = false
				break
			}
			roll, err := GradeRoll(item.entry.Stat, cls, shape, item.sign, item.entry.Shown, rank)
			if err != nil || !roll.Possible {
				fits = false
				break
			}
		}
		if fits {
			out = append(out, shape)
		}
	}
	return out
}

// IPSIndex maps the physical and vintage stats to their letter in a weapon's
// IPS code.
var IPSIndex = map[string]int{
	"impact": 0, "puncture": 1, "slash": 2,
	"zoom": 3, "recoil": 4, "ammoMax": 5, "magazine": 6, "projectileSpeed": 7,
}

// WeaponCanRoll reads a weapon's IPS code for the stats that depend on it.
// The letters are y (yes), n (no), ? (may not), v (vintage).
func WeaponCanRoll(stat *Stat, ips string) string {
	i, ok := IPSIndex[stat.ID]
	if !ok || ips == "" || i >= len(ips) {
		return "y"
	}
	switch ips[i] {
	case 'y', 'n', '?', 'v':
		return string(ips[i])
	default:
		return "y"
	}
}

// RollableLabel turns a can-roll letter into words.
func RollableLabel(letter string) string {
	switch letter {
	case "n":
		return "no"
	case "?":
		return "may not"
	case "v":
		return "vintage"
	default:
		return "yes"
	}
}

// ScoreText formats a score interval: "+9.1%" or "+8.9% to +9.2%".
func ScoreText(lo, hi float64) string {
	if hi-lo < 0.1 {
		return signedPercent((lo + hi) / 2)
	}
	return signedPercent(lo) + " to " + signedPercent(hi)
}

// GradeText returns one letter, or both when the interval straddles a boundary.
func GradeText(lo, hi float64) string {
	a, b := LetterGrade(lo), LetterGrade(hi)
	if a == b {
		return a
	}
	return a + " / " + b
}

func signedPercent(v float64) string {
	sign := "+"
	if v < 0 {
		sign = "-"
	}
	return fmt.Sprintf("%s%.1f%%", sign, abs(v))
}

// BetterRoll returns the higher roll of own and others by lo+hi. On a tie the
// earlier one stays.
func BetterRoll(own Roll, others []Roll) Roll {
	best := own
	for _, other := range others {
		if other.Lo+other.Hi > best.Lo+best.Hi {
			best = other
		}
	}
	return best
}

// SplicedStatsFor returns the spliced stats a parent can feed on this class.
func SplicedStatsFor(parentID string, cls Class) []*Stat {
	var out []*Stat
	for _, stat := range Stats {
		if !stat.Spliced {
			continue
		}
		if _, ok := stat.Base[cls]; !ok {
			continue
		}
		for _, pair := range stat.From {
			for _, id := range pair {
				if id == parentID {
					out = append(out, stat)
					goto next
				}
			}
		}
	next:
	}
	return out
}

// PartnersOf returns the other parents in each recipe that includes parentID.
func PartnersOf(stat *Stat, parentID string) []string {
	var out []string
	for _, pair := range stat.From {
		has := false
		for _, id := range pair {
			if id == parentID {
				has = true
				break
			}
		}
		if !has {
			continue
		}
		for _, id := range pair {
			if id != parentID {
				out = appendUniqueString(out, id)
			}
		}
	}
	return out
}

func appendUniqueString(list []string, value string) []string {
	for _, item := range list {
		if item == value {
			return list
		}
	}
	return append(list, value)
}

// SplicedValue shows what a spliced stat displays when it keeps a parent roll.
func SplicedValue(stat *Stat, cls Class, shape Shape, roll Roll, rank int) (lo, hi float64, text string, err error) {
	lo, err = DisplayValue(stat, cls, shape, Positive, roll.Lo, rank)
	if err != nil {
		return 0, 0, "", err
	}
	hi, err = DisplayValue(stat, cls, shape, Positive, roll.Hi, rank)
	if err != nil {
		return 0, 0, "", err
	}
	width := 0.1
	if stat.Unit == UnitMult {
		width = 0.01
	}
	if math.Abs(hi-lo) < width {
		text = Format(stat, (lo+hi)/2)
	} else {
		text = Format(stat, lo) + " to " + Format(stat, hi)
	}
	return lo, hi, text, nil
}
