package riven

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// CurseScore says how a negative is scored.
type CurseScore string

// Curse scoring modes.
const (
	CurseSize CurseScore = "size"
	CurseMild CurseScore = "mild"
)

// Config controls the riven service.
type Config struct {
	SheetURL    string
	Client      *http.Client
	Interval    time.Duration
	MinFamilies int
	Now         func() time.Time
}

// Service grades rivens and serves recommended rolls.
type Service struct {
	loader *Loader
	now    func() time.Time
}

// NewService builds the service and parses the embedded fallback.
func NewService(cfg Config) (*Service, error) {
	loader, err := NewLoader(LoaderConfig{
		URL:         cfg.SheetURL,
		Client:      cfg.Client,
		Interval:    cfg.Interval,
		MinFamilies: cfg.MinFamilies,
		Now:         cfg.Now,
	})
	if err != nil {
		return nil, err
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Service{loader: loader, now: now}, nil
}

// Start refreshes the sheet in the background.
func (s *Service) Start(ctx context.Context) {
	if s != nil && s.loader != nil {
		s.loader.Start(ctx)
	}
}

// StatInput is one stat line from a riven card.
type StatInput struct {
	Stat  string `json:"stat"`
	Value string `json:"value"`
}

// GradeRequest is a riven card to grade.
type GradeRequest struct {
	Weapon  Weapon
	Stats   []StatInput
	Shape   string
	Rank    int
	RankSet bool
	Curse   CurseScore
}

// PicksRequest asks for a weapon's recommended rolls.
type PicksRequest struct {
	Weapon Weapon
}

type parsedStat struct {
	stat  *Stat
	shown float64
	sign  Sign
	raw   StatInput
}

// SourceReport is the provenance of the recommended-rolls snapshot.
type SourceReport struct {
	Name         string    `json:"name"`
	Attribution  string    `json:"attribution"`
	FetchedAt    time.Time `json:"fetched_at"`
	Fallback     bool      `json:"fallback"`
	Stale        bool      `json:"stale"`
	UnknownCodes []string  `json:"unknown_codes,omitempty"`
}

// ScoreReport is a roll and its letter.
type ScoreReport struct {
	Roll  string `json:"roll"`
	Grade string `json:"grade"`
}

// StatReport is one graded stat.
type StatReport struct {
	Stat          string   `json:"stat"`
	StatID        string   `json:"stat_id"`
	Shown         string   `json:"shown"`
	Equivalent    string   `json:"equivalent,omitempty"`
	Side          string   `json:"side"`
	Range         string   `json:"range"`
	Roll          string   `json:"roll,omitempty"`
	Grade         string   `json:"grade,omitempty"`
	Possible      bool     `json:"possible"`
	Rollable      string   `json:"rollable"`
	Community     string   `json:"community,omitempty"`
	CommunityNote string   `json:"community_note,omitempty"`
	SplicesInto   []string `json:"splices_into,omitempty"`
}

// SpliceReport is what a parent stat can splice into.
type SpliceReport struct {
	Stat      string   `json:"stat"`
	From      []string `json:"from"`
	Value     string   `json:"value"`
	Grade     string   `json:"grade"`
	AtLeast   bool     `json:"at_least"`
	Community string   `json:"community,omitempty"`
}

// TopRollReport is the sheet's first recommended roll for the weapon.
type TopRollReport struct {
	Positives []string `json:"positives"`
	Negative  string   `json:"negative"`
	Notes     []string `json:"notes,omitempty"`
}

// ComparisonReport compares the card with the sheet's top roll.
type ComparisonReport struct {
	Matched         []string `json:"matched"`
	Missing         []string `json:"missing"`
	Extra           []string `json:"extra"`
	NegativeMatches *bool    `json:"negative_matches"`
	Note            string   `json:"note"`
}

// PicksSummary is the recommendation slice inside a grade.
type PicksSummary struct {
	Source     SourceReport     `json:"source"`
	TopRoll    TopRollReport    `json:"top_roll"`
	Comparison ComparisonReport `json:"comparison"`
	Note       string           `json:"note"`
}

// GradeReport is the full answer for one riven card.
type GradeReport struct {
	Weapon       string         `json:"weapon"`
	WeaponURL    string         `json:"weapon_url,omitempty"`
	Class        Class          `json:"class"`
	Family       string         `json:"family,omitempty"`
	Shape        string         `json:"shape"`
	ModRank      int            `json:"mod_rank"`
	CurseScoring string         `json:"curse_scoring"`
	Assumption   string         `json:"assumption"`
	Stats        []StatReport   `json:"stats"`
	Average      *ScoreReport   `json:"average,omitempty"`
	Splices      []SpliceReport `json:"splices,omitempty"`
	Recommended  *PicksSummary  `json:"recommended,omitempty"`
	Warnings     []string       `json:"warnings,omitempty"`
	Note         string         `json:"note"`
}

// PickReport is one parsed pick.
type PickReport struct {
	Code string `json:"code,omitempty"`
	Stat string `json:"stat,omitempty"`
	Name string `json:"name,omitempty"`
	Note string `json:"note,omitempty"`
	Mark string `json:"mark,omitempty"`
}

// SlotReport is one priority list.
type SlotReport struct {
	Tiers [][]PickReport `json:"tiers"`
}

// RowReport is one recommended roll.
type RowReport struct {
	Positives [3]SlotReport `json:"positives"`
	Negative  SlotReport    `json:"negative"`
	Notes     []string      `json:"notes,omitempty"`
}

// PicksReport is the full answer for one weapon's recommendations.
type PicksReport struct {
	Weapon    string        `json:"weapon"`
	WeaponURL string        `json:"weapon_url,omitempty"`
	Class     Class         `json:"class"`
	Family    string        `json:"family,omitempty"`
	Source    SourceReport  `json:"source"`
	Rows      []RowReport   `json:"rows"`
	TopRoll   TopRollReport `json:"top_roll"`
	Warnings  []string      `json:"warnings,omitempty"`
	Note      string        `json:"note"`
}

// StatWeaponsRequest asks which families the sheet recommends a stat for.
type StatWeaponsRequest struct {
	Stat  string
	Class Class
	Side  string
	Limit int
}

// StatWeaponReport is one family's best listing of a stat.
type StatWeaponReport struct {
	Family string   `json:"family"`
	Class  Class    `json:"class"`
	Stat   string   `json:"stat"`
	Side   string   `json:"side"`
	Row    int      `json:"row"`
	Slot   int      `json:"slot,omitempty"`
	Tier   int      `json:"tier"`
	Note   string   `json:"note,omitempty"`
	Notes  []string `json:"notes,omitempty"`
}

// StatWeaponsReport is the reverse lookup answer.
type StatWeaponsReport struct {
	Stat     string             `json:"stat"`
	StatID   string             `json:"stat_id"`
	Side     string             `json:"side"`
	Count    int                `json:"count"`
	Total    int                `json:"total"`
	Weapons  []StatWeaponReport `json:"weapons"`
	Source   SourceReport       `json:"source"`
	Warnings []string           `json:"warnings,omitempty"`
	Note     string             `json:"note"`
}

const statWeaponsNote = "These are the weapon families the Rolls & Resources sheet lists this stat for, ordered by the sheet's pick priority. The sheet does not measure how much damage the stat adds, so this is not a damage ranking."

const gradeAssumption = "Ranges assume a riven rolled after Hotfix 44.1.3 (22 October 2026), when Riven Disposition was removed and every weapon became 1.2x."

const gradeNote = "A grade measures only where each roll landed in its range. It does not say the stats suit the weapon. Compare the stat names with the recommended roll."

const picksNote = "The sheet's rows are ordered by usability. Its first row is the top roll; later rows are alternatives. Every stat in a slot tier is an acceptable choice, not a fallback order. Recommendations are community advice, not a rule."

// Grade grades one riven card.
func (s *Service) Grade(req GradeRequest) (GradeReport, error) {
	if req.Weapon.Class == "" {
		return GradeReport{}, fmt.Errorf("weapon class is missing")
	}
	if len(req.Stats) == 0 {
		return GradeReport{}, fmt.Errorf("at least one stat is required")
	}
	rank := MaxRank
	if req.RankSet {
		rank = req.Rank
	}
	if rank < 0 || rank > MaxRank {
		return GradeReport{}, fmt.Errorf("rank must be 0 to %d", MaxRank)
	}
	curse := req.Curse
	if curse == "" {
		curse = CurseSize
	}
	if curse != CurseSize && curse != CurseMild {
		return GradeReport{}, fmt.Errorf("curse must be size or mild")
	}

	parsed := make([]parsedStat, 0, len(req.Stats))
	seen := map[string]bool{}
	for _, input := range req.Stats {
		stat, suggestions, err := ResolveStat(input.Stat, req.Weapon.Class)
		if err != nil {
			if len(suggestions) > 0 {
				return GradeReport{}, fmt.Errorf("%v; did you mean %s", err, strings.Join(suggestions, ", "))
			}
			return GradeReport{}, err
		}
		if seen[stat.ID] {
			return GradeReport{}, fmt.Errorf("%s is listed twice", StatName(stat, req.Weapon.Class))
		}
		seen[stat.ID] = true
		shown, ok := ParseShown(input.Value)
		if !ok {
			return GradeReport{}, fmt.Errorf("cannot read the value %q for %s", input.Value, StatName(stat, req.Weapon.Class))
		}
		shown = NormalizeValue(stat, shown)
		parsed = append(parsed, parsedStat{
			stat:  stat,
			shown: shown,
			sign:  InferSign(stat, req.Weapon.Class, shown),
			raw:   input,
		})
	}

	var shape Shape
	var info ShapeInfo
	if req.Shape != "" {
		parsedShape, ok := ParseShape(req.Shape)
		if !ok {
			return GradeReport{}, fmt.Errorf("unknown shape %q", req.Shape)
		}
		shape = parsedShape
		info = shapeInfo[shape]
		positives, negatives := countSides(parsed)
		if positives > info.Positives || negatives > info.Negatives {
			return GradeReport{}, fmt.Errorf("%d positives and %d negatives do not fit the %s shape", positives, negatives, ShapeName(shape))
		}
	} else {
		positives, negatives := countSides(parsed)
		parsedShape, ok := ShapeFor(positives, negatives)
		if !ok {
			return GradeReport{}, fmt.Errorf("%d positive and %d negative: a riven has 2 or 3 positives and at most 1 negative", positives, negatives)
		}
		shape = parsedShape
		info = shapeInfo[shape]
	}

	var warnings []string
	slots := info.Positives + info.Negatives
	if len(parsed) < slots {
		warnings = appendWarning(warnings, fmt.Sprintf("%d stat slots are not listed and are not graded", slots-len(parsed)))
	}
	if info.Negatives == 0 && req.Shape == "" {
		other := Shape3P1N
		if info.Positives == 2 {
			other = Shape2P1N
		}
		warnings = appendWarning(warnings, fmt.Sprintf("no negative was listed, so the shape is graded as %s; if the riven is %s, pass the shape", ShapeName(shape), ShapeName(other)))
	}

	ds := s.loader.Current()
	rows, family := s.rowsFor(req.Weapon, ds)
	statReports := make([]StatReport, 0, len(parsed))
	var scores []float64
	impossible := false
	parsedRolls := map[string]Roll{}
	for _, item := range parsed {
		stat := item.stat
		curseStat := item.sign == Negative
		report := StatReport{
			Stat:     StatName(stat, req.Weapon.Class),
			StatID:   stat.ID,
			Shown:    Format(stat, item.shown),
			Side:     sideText(item.sign),
			Rollable: RollableLabel(WeaponCanRoll(stat, req.Weapon.IPS)),
		}
		if stat.Unit == UnitMult {
			report.Equivalent = FactionEquivalent(item.shown)
		}
		if _, ok := stat.Base[req.Weapon.Class]; !ok {
			report.Possible = false
			report.Roll = "not a " + string(req.Weapon.Class) + " stat"
			warnings = appendWarning(warnings, fmt.Sprintf("%s is not a %s stat", report.Stat, req.Weapon.Class))
			impossible = true
			statReports = append(statReports, report)
			continue
		}
		canRoll := CanRoll(stat, req.Weapon.Class, shape, item.sign)
		if !canRoll {
			report.Possible = false
			report.Roll = "cannot be " + sideText(item.sign)
			warnings = appendWarning(warnings, fmt.Sprintf("%s cannot be %s on a %s riven", report.Stat, sideText(item.sign), ShapeName(shape)))
			impossible = true
			statReports = append(statReports, report)
			continue
		}
		valueRange, err := Range(stat, req.Weapon.Class, shape, item.sign, rank)
		if err != nil {
			return GradeReport{}, err
		}
		report.Range = Format(stat, valueRange.At0) + " to " + Format(stat, valueRange.At1)
		roll, err := GradeRoll(stat, req.Weapon.Class, shape, item.sign, item.shown, rank)
		if err != nil {
			return GradeReport{}, err
		}
		if !roll.Possible {
			report.Possible = false
			report.Roll = "outside the range"
			warnings = appendWarning(warnings, fmt.Sprintf("%s %s is outside %s at mod rank %d; check the value, the rank, or the riven's age", report.Shown, report.Stat, report.Range, rank))
			impossible = true
		} else {
			report.Possible = true
			mild := curseStat && curse == CurseMild
			lo := RollScore(roll.Lo, mild)
			hi := RollScore(roll.Hi, mild)
			if lo > hi {
				lo, hi = hi, lo
			}
			report.Roll = ScoreText(lo, hi)
			report.Grade = GradeText(lo, hi)
			scores = append(scores, (lo+hi)/2)
			parsedRolls[stat.ID] = roll
		}
		if fit := CommunityFit(rows, stat.ID, curseStat, req.Weapon.Name); fit != nil {
			report.Community = communityText(fit, req.Weapon.Class, curseStat)
			report.CommunityNote = NoteText(fit.Pick.Note)
		}
		for _, spliced := range SplicedStatsFor(stat.ID, req.Weapon.Class) {
			if seen[spliced.ID] {
				continue
			}
			report.SplicesInto = append(report.SplicesInto, StatName(spliced, req.Weapon.Class))
		}
		letter := WeaponCanRoll(stat, req.Weapon.IPS)
		if letter == "n" || letter == "?" {
			word := "cannot"
			if letter == "?" {
				word = "may not"
			}
			warnings = appendWarning(warnings, fmt.Sprintf("the weapon data says %s %s roll on %s; a real riven is better evidence", report.Stat, word, req.Weapon.Name))
		}
		if letter == "v" {
			warnings = appendWarning(warnings, fmt.Sprintf("%s is vintage on %s: it no longer rolls and a cycle will not bring it back", report.Stat, req.Weapon.Name))
		}
		statReports = append(statReports, report)
	}

	report := GradeReport{
		Weapon:       req.Weapon.Name,
		WeaponURL:    req.Weapon.WikiURL,
		Class:        req.Weapon.Class,
		Family:       family,
		Shape:        ShapeLabel(shape),
		ModRank:      rank,
		CurseScoring: string(curse),
		Assumption:   gradeAssumption,
		Stats:        statReports,
		Warnings:     warnings,
		Note:         gradeNote,
	}
	if len(scores) > 0 {
		avg := 0.0
		for _, score := range scores {
			avg += score
		}
		avg /= float64(len(scores))
		report.Average = &ScoreReport{Roll: signedPercent(avg), Grade: LetterGrade(avg)}
	}
	report.Splices = s.spliceReports(parsed, parsedRolls, seen, req.Weapon, shape, rank, rows)
	if impossible {
		report.Warnings = appendWarning(report.Warnings, "If this riven was rolled before 22 October 2026, its old disposition values cannot be graded by current ranges.")
	}
	if len(rows) > 0 {
		report.Recommended = s.summary(req.Weapon, rows, ds, parsed, seen)
	} else if ds != nil {
		report.Warnings = appendWarning(report.Warnings, "The recommended-rolls sheet has no row for this weapon.")
	}
	if ds != nil {
		source := sourceReport(ds.Source, s.now())
		if len(source.UnknownCodes) > 0 {
			report.Warnings = appendWarning(report.Warnings, "The sheet uses codes I do not know: "+strings.Join(source.UnknownCodes, ", "))
		}
		if source.Fallback {
			report.Warnings = appendWarning(report.Warnings, "Recommended rolls are the embedded copy from "+FallbackSheetDate+".")
		}
	}
	return report, nil
}

func countSides(parsed []parsedStat) (int, int) {
	positives, negatives := 0, 0
	for _, item := range parsed {
		if item.sign == Negative {
			negatives++
		} else {
			positives++
		}
	}
	return positives, negatives
}

func sideText(sign Sign) string {
	if sign == Negative {
		return "negative"
	}
	return "positive"
}

func communityText(fit *Fit, cls Class, negative bool) string {
	if fit == nil {
		return "not listed"
	}
	switch fit.Kind {
	case "top":
		if negative {
			return "top curse"
		}
		return "top pick"
	case "listed":
		if negative {
			return "listed curse"
		}
		return "listed"
	case "parent":
		if stat := StatByID[fit.Pick.Stat]; stat != nil {
			return "splices into " + StatName(stat, cls)
		}
		return "splice parent"
	default:
		return fit.Kind
	}
}

func (s *Service) rowsFor(weapon Weapon, ds *Dataset) ([]Row, string) {
	if ds == nil {
		return nil, ""
	}
	family, ok := ResolveFamily(weapon.Name, ds)
	if !ok {
		return nil, ""
	}
	entry := ds.Families[family]
	if entry == nil {
		return nil, ""
	}
	rows := make([]Row, 0, len(entry.Rows))
	for _, raw := range entry.Rows {
		rows = append(rows, ParseRow(raw, weapon.Class))
	}
	return rows, family
}

func (s *Service) spliceReports(parsed []parsedStat, rolls map[string]Roll, present map[string]bool, weapon Weapon, shape Shape, rank int, rows []Row) []SpliceReport {
	var out []SpliceReport
	added := map[string]bool{}
	for _, item := range parsed {
		for _, spliced := range SplicedStatsFor(item.stat.ID, weapon.Class) {
			if present[spliced.ID] || added[spliced.ID] {
				continue
			}
			own, ok := rolls[item.stat.ID]
			if !ok {
				continue
			}
			var partners []Roll
			var partnerNames []string
			for _, partnerID := range PartnersOf(spliced, item.stat.ID) {
				partner, ok := findParsed(parsed, partnerID)
				if !ok {
					continue
				}
				partnerRoll, ok := rolls[partnerID]
				if !ok || !CanRoll(partner.stat, weapon.Class, shape, partner.sign) {
					continue
				}
				partners = append(partners, partnerRoll)
				partnerNames = append(partnerNames, StatName(partner.stat, weapon.Class))
			}
			best := BetterRoll(own, partners)
			_, _, value, err := SplicedValue(spliced, weapon.Class, shape, best, rank)
			if err != nil {
				continue
			}
			atLeast := len(partners) == 0
			if atLeast {
				value = "At least " + value
			}
			from := []string{StatName(item.stat, weapon.Class)}
			from = append(from, partnerNames...)
			report := SpliceReport{
				Stat:    StatName(spliced, weapon.Class),
				From:    from,
				Value:   value,
				Grade:   GradeText(RollScore(best.Lo, false), RollScore(best.Hi, false)),
				AtLeast: atLeast,
			}
			if fit := CommunityFit(rows, spliced.ID, false, weapon.Name); fit != nil {
				report.Community = communityText(fit, weapon.Class, false)
			}
			out = append(out, report)
			added[spliced.ID] = true
		}
	}
	return out
}

func findParsed(parsed []parsedStat, id string) (parsedStat, bool) {
	for _, item := range parsed {
		if item.stat.ID == id {
			return item, true
		}
	}
	return parsedStat{}, false
}

func (s *Service) summary(weapon Weapon, rows []Row, ds *Dataset, parsed []parsedStat, present map[string]bool) *PicksSummary {
	pool := Pools(weapon.Class, weapon.IPS)
	topRow := rows[0]
	positives, negative := TopRoll(topRow, pool, weapon.Class, weapon.Name)
	return &PicksSummary{
		Source:     sourceReport(ds.Source, s.now()),
		TopRoll:    topRollReport(positives, negative, weapon.Class, topRow.Notes),
		Comparison: compare(parsed, present, positives, negative, weapon.Class),
		Note:       "Compared with the sheet's first recommended row. This is advice, not a grade.",
	}
}

func topRollReport(positives []Choice, negative Choice, cls Class, notes []string) TopRollReport {
	report := TopRollReport{Notes: notes}
	for _, choice := range positives {
		report.Positives = append(report.Positives, choiceText(choice, cls))
	}
	report.Negative = choiceText(negative, cls)
	return report
}

func choiceText(choice Choice, cls Class) string {
	switch choice.Stat {
	case "any":
		return "Any"
	case "none":
		return "None"
	case "bane":
		return "Any faction damage"
	case "":
		return "None"
	default:
		if stat := StatByID[choice.Stat]; stat != nil {
			return StatName(stat, cls)
		}
		return choice.Stat
	}
}

func compare(parsed []parsedStat, present map[string]bool, positives []Choice, negative Choice, cls Class) ComparisonReport {
	rivenPositive := map[string]bool{}
	for _, item := range parsed {
		if item.sign == Positive {
			rivenPositive[item.stat.ID] = true
		}
	}
	matched := []string{}
	missing := []string{}
	topIDs := map[string]bool{}
	topParents := map[string]bool{}
	for _, choice := range positives {
		switch choice.Stat {
		case "", "none", "any":
			continue
		case "bane":
			found := false
			for _, id := range []string{"grineer", "corpus", "infested", "orokin", "scaldra", "techrot"} {
				if rivenPositive[id] {
					matched = appendUniqueString(matched, displayID(id, cls))
					found = true
				}
			}
			if !found {
				missing = append(missing, "Any faction damage")
			}
			continue
		default:
			topIDs[choice.Stat] = true
			if stat := StatByID[choice.Stat]; stat != nil && stat.Spliced {
				// A spliced pick counts when both parents are on the riven,
				// whichever side they rolled.
				formed := false
				for _, pair := range stat.From {
					for _, id := range pair {
						topParents[id] = true
					}
					if len(pair) == 2 && present[pair[0]] && present[pair[1]] {
						formed = true
					}
				}
				if formed || rivenPositive[choice.Stat] {
					matched = appendUniqueString(matched, displayID(choice.Stat, cls))
				} else {
					missing = append(missing, displayID(choice.Stat, cls))
				}
				continue
			}
			if rivenPositive[choice.Stat] {
				matched = appendUniqueString(matched, displayID(choice.Stat, cls))
			} else {
				missing = append(missing, displayID(choice.Stat, cls))
			}
		}
	}
	extra := []string{}
	for id := range rivenPositive {
		if topIDs[id] || topParents[id] {
			continue
		}
		extra = append(extra, displayID(id, cls))
	}
	sortStrings(extra)
	var negativeMatches *bool
	switch negative.Stat {
	case "", "any":
		negativeMatches = nil
	case "none":
		value := !hasNegative(parsed)
		negativeMatches = &value
	case "bane":
		value := false
		for _, item := range parsed {
			if item.sign == Negative && isFactionStat(item.stat.ID) {
				value = true
				break
			}
		}
		negativeMatches = &value
	default:
		value := false
		for _, item := range parsed {
			if item.sign == Negative && item.stat.ID == negative.Stat {
				value = true
				break
			}
		}
		negativeMatches = &value
	}
	return ComparisonReport{
		Matched:         matched,
		Missing:         missing,
		Extra:           extra,
		NegativeMatches: negativeMatches,
		Note:            "The first recommended row has more slots than a smaller riven, so a missing pick may not fit the card.",
	}
}

func displayID(id string, cls Class) string {
	if stat := StatByID[id]; stat != nil {
		return StatName(stat, cls)
	}
	return id
}

func hasNegative(parsed []parsedStat) bool {
	for _, item := range parsed {
		if item.sign == Negative {
			return true
		}
	}
	return false
}

func isFactionStat(id string) bool {
	switch id {
	case "grineer", "corpus", "infested", "orokin", "scaldra", "techrot":
		return true
	default:
		return false
	}
}

func sourceReport(source SourceInfo, now time.Time) SourceReport {
	return SourceReport{
		Name:         source.Name,
		Attribution:  source.Attribution,
		FetchedAt:    source.FetchedAt,
		Fallback:     source.Fallback,
		Stale:        source.Stale(now),
		UnknownCodes: source.UnknownCodes,
	}
}

// Picks returns a weapon's recommended rolls.
func (s *Service) Picks(req PicksRequest) (PicksReport, error) {
	if req.Weapon.Class == "" {
		return PicksReport{}, fmt.Errorf("weapon class is missing")
	}
	ds := s.loader.Current()
	report := PicksReport{
		Weapon:    req.Weapon.Name,
		WeaponURL: req.Weapon.WikiURL,
		Class:     req.Weapon.Class,
		Note:      picksNote,
	}
	if ds == nil {
		report.Warnings = append(report.Warnings, "Recommended rolls are not available.")
		return report, nil
	}
	report.Source = sourceReport(ds.Source, s.now())
	family, ok := ResolveFamily(req.Weapon.Name, ds)
	if !ok {
		report.Warnings = append(report.Warnings, "The recommended-rolls sheet has no row for this weapon.")
		return report, nil
	}
	report.Family = family
	entry := ds.Families[family]
	if entry == nil || len(entry.Rows) == 0 {
		report.Warnings = append(report.Warnings, "The recommended-rolls sheet has an empty row for this weapon.")
		return report, nil
	}
	rows := make([]Row, 0, len(entry.Rows))
	for _, raw := range entry.Rows {
		rows = append(rows, ParseRow(raw, req.Weapon.Class))
	}
	for _, row := range rows {
		report.Rows = append(report.Rows, rowReport(row, req.Weapon.Class))
	}
	pool := Pools(req.Weapon.Class, req.Weapon.IPS)
	positives, negative := TopRoll(rows[0], pool, req.Weapon.Class, req.Weapon.Name)
	report.TopRoll = topRollReport(positives, negative, req.Weapon.Class, rows[0].Notes)
	if req.Weapon.IPS == "" {
		report.Warnings = append(report.Warnings, "The weapon's IPS data is missing, so the top roll is not filtered for physical stats it cannot roll.")
	}
	if len(report.Source.UnknownCodes) > 0 {
		report.Warnings = append(report.Warnings, "The sheet uses codes I do not know: "+strings.Join(report.Source.UnknownCodes, ", "))
	}
	if report.Source.Fallback {
		report.Warnings = append(report.Warnings, "Recommended rolls are the embedded copy from "+FallbackSheetDate+".")
	}
	return report, nil
}

// StatWeapons returns the families the sheet recommends a stat for.
func (s *Service) StatWeapons(req StatWeaponsRequest) (StatWeaponsReport, error) {
	side := strings.ToLower(strings.TrimSpace(req.Side))
	if side == "" {
		side = "positive"
	}
	if side != "positive" && side != "negative" && side != "any" {
		return StatWeaponsReport{}, fmt.Errorf("side must be positive, negative, or any")
	}
	if req.Class == "" {
		switch cleanStatInput(req.Stat) {
		case "eff", "efficiency":
			return StatWeaponsReport{}, fmt.Errorf("efficiency is ambiguous; pass weapon_class to choose ammo efficiency or heavy attack efficiency")
		}
	}
	stat, suggestions, err := ResolveStat(req.Stat, req.Class)
	if err != nil {
		if len(suggestions) > 0 {
			return StatWeaponsReport{}, fmt.Errorf("%v; did you mean %s", err, strings.Join(suggestions, ", "))
		}
		return StatWeaponsReport{}, err
	}
	if req.Class != "" {
		if _, ok := stat.Base[req.Class]; !ok {
			return StatWeaponsReport{}, fmt.Errorf("%s is not a %s stat", StatName(stat, req.Class), req.Class)
		}
	}
	report := StatWeaponsReport{
		Stat:   StatName(stat, req.Class),
		StatID: stat.ID,
		Side:   side,
		Note:   statWeaponsNote,
	}
	ds := s.loader.Current()
	if ds == nil {
		report.Warnings = append(report.Warnings, "Recommended rolls are not available.")
		return report, nil
	}
	report.Source = sourceReport(ds.Source, s.now())

	families := make([]string, 0, len(ds.Families))
	for family := range ds.Families {
		families = append(families, family)
	}
	sort.Strings(families)

	wantPositive := side != "negative"
	wantNegative := side != "positive"
	var hits []StatWeaponReport
	skipped := 0
	for _, family := range families {
		entry := ds.Families[family]
		if entry == nil || len(entry.Rows) == 0 {
			continue
		}
		class, ok := FamilyClass(family)
		if !ok {
			if req.Class == "" {
				skipped++
				continue
			}
			class = req.Class
		}
		if req.Class != "" && class != req.Class {
			continue
		}
		if _, ok := stat.Base[class]; !ok {
			continue
		}
		rows := make([]Row, 0, len(entry.Rows))
		for _, raw := range entry.Rows {
			rows = append(rows, ParseRow(raw, class))
		}
		if wantPositive {
			if hit, ok := BestStatHit(family, class, rows, stat.ID, false); ok {
				hits = append(hits, statWeaponReport(stat, hit))
			}
		}
		if wantNegative {
			if hit, ok := BestStatHit(family, class, rows, stat.ID, true); ok {
				hits = append(hits, statWeaponReport(stat, hit))
			}
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		return statWeaponLess(hits[i], hits[j])
	})

	report.Total = len(hits)
	limit := req.Limit
	if limit <= 0 {
		limit = 15
	}
	if limit > 25 {
		limit = 25
	}
	if len(hits) > limit {
		hits = hits[:limit]
	}
	report.Weapons = hits
	report.Count = len(hits)
	if report.Weapons == nil {
		report.Weapons = []StatWeaponReport{}
	}
	if skipped > 0 {
		report.Warnings = append(report.Warnings, fmt.Sprintf("%d families were skipped because their weapon class is unknown.", skipped))
	}
	if len(report.Source.UnknownCodes) > 0 {
		report.Warnings = append(report.Warnings, "The sheet uses codes I do not know: "+strings.Join(report.Source.UnknownCodes, ", "))
	}
	if report.Source.Fallback {
		report.Warnings = append(report.Warnings, "Recommended rolls are the embedded copy from "+FallbackSheetDate+".")
	}
	return report, nil
}

func statWeaponReport(stat *Stat, hit StatHit) StatWeaponReport {
	return StatWeaponReport{
		Family: hit.Family,
		Class:  hit.Class,
		Stat:   StatName(stat, hit.Class),
		Side:   sideText(hit.Side),
		Row:    hit.Row,
		Slot:   hit.Slot,
		Tier:   hit.Tier,
		Note:   hit.Note,
		Notes:  hit.Notes,
	}
}

func statWeaponLess(a, b StatWeaponReport) bool {
	if a.Row != b.Row {
		return a.Row < b.Row
	}
	if a.Tier != b.Tier {
		return a.Tier < b.Tier
	}
	if a.Slot != b.Slot {
		return a.Slot < b.Slot
	}
	if a.Family != b.Family {
		return a.Family < b.Family
	}
	return a.Side < b.Side
}

func rowReport(row Row, cls Class) RowReport {
	report := RowReport{Negative: slotReport(row.Negative, cls), Notes: row.Notes}
	for i := 0; i < 3; i++ {
		report.Positives[i] = slotReport(row.Positives[i], cls)
	}
	return report
}

func slotReport(slot Slot, cls Class) SlotReport {
	report := SlotReport{}
	for _, tier := range slot {
		picks := make([]PickReport, 0, len(tier))
		for _, pick := range tier {
			picks = append(picks, PickReport{
				Code: pick.Code,
				Stat: pick.Stat,
				Name: choiceText(Choice{Stat: pick.Stat}, cls),
				Note: pick.Note,
				Mark: pick.Mark,
			})
		}
		report.Tiers = append(report.Tiers, picks)
	}
	return report
}
