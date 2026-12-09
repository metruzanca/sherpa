package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/llm"
	"github.com/metruzanca/sherpa/internal/riven"
)

type gradeRivenArgs struct {
	Weapon      string            `json:"weapon"`
	WeaponClass string            `json:"weapon_class"`
	Stats       []riven.StatInput `json:"stats"`
	Shape       string            `json:"shape"`
	Rank        *int              `json:"rank"`
	Curse       string            `json:"curse"`
}

type rivenPicksArgs struct {
	Weapon      string `json:"weapon"`
	Stat        string `json:"stat"`
	WeaponClass string `json:"weapon_class"`
	Side        string `json:"side"`
	Limit       int    `json:"limit"`
}

func gradeRivenTool() llm.Tool {
	return llm.Tool{
		Type: "function",
		Function: &llm.ToolFunction{
			Name:        "grade_riven",
			Description: "Grade the numeric rolls on a Warframe riven. Call this whenever the user gives a riven's weapon and stats, or asks whether a riven's rolls are high. It returns each stat's possible range, where the roll landed on the community -10% to +10% scale, and a letter grade, plus the community's recommended roll for the weapon. Grading measures roll quality only, never whether the stats suit the weapon. Values come from the deterministic riven coefficient table, not model memory.",
			Parameters: json.RawMessage(`{
				"type": "object",
				"properties": {
					"weapon": {
						"type": "string",
						"description": "Weapon name as the player says it, for example Felarx, Kuva Sobek, or Braton Prime."
					},
					"weapon_class": {
						"type": "string",
						"enum": ["rifle", "shotgun", "pistol", "archgun", "melee"],
						"description": "Optional. Pass only when the weapon name is ambiguous, for example the melee Vinquibus."
					},
					"stats": {
						"type": "array",
						"minItems": 2,
						"maxItems": 4,
						"items": {
							"type": "object",
							"properties": {
								"stat": {
									"type": "string",
									"description": "Stat as the card shows it, for example Critical Chance, Crita, CC, Damage to Grineer, or Viral."
								},
								"value": {
									"type": "string",
									"description": "Value exactly as shown, with its sign and unit, for example +267.2%, -31.7%, x1.45, 10.8s, or +30. Include the minus sign for a negative stat."
								}
							},
							"required": ["stat", "value"]
						}
					},
					"shape": {
						"type": "string",
						"enum": ["2p0n", "2p1n", "3p0n", "3p1n", "++", "++-", "+++", "+++-"],
						"description": "Optional. Pass it when the player gives the shape or lists fewer than all stats, for example 3p1n with only three positives."
					},
					"rank": {
						"type": "integer",
						"minimum": 0,
						"maximum": 8,
						"description": "Mod rank shown on the card, 0 to 8. Default 8 for a max-rank riven. This is not the riven's Mastery Rank requirement."
					},
					"curse": {
						"type": "string",
						"enum": ["size", "mild"],
						"description": "How to score the negative. Default size, as the site does: a bigger curse scores higher because it splices into a bigger stat. mild scores a smaller penalty higher."
					}
				},
				"required": ["weapon", "stats"]
			}`),
		},
	}
}

func rivenPicksTool() llm.Tool {
	return llm.Tool{
		Type: "function",
		Function: &llm.ToolFunction{
			Name:        "riven_picks",
			Description: "List the community's recommended riven rolls from the Rolls & Resources sheet, refreshed from the live sheet. Pass a weapon to get its recommended stat slots, preferred negative, and the sheet's notes. Pass a stat instead to get the weapon families the sheet recommends that stat for, best priority first. Use the weapon mode for what stats to want on a weapon's riven, and the stat mode for which weapons a stat is for. In weapon mode each slot lists tiers of acceptable stats, where every stat in a tier is an equal choice, and each later row is an alternative to the first. Present all of them. These are community recommendations, not game facts, and stat mode is sheet priority, not a damage ranking.",
			Parameters: json.RawMessage(`{
				"type": "object",
				"properties": {
					"weapon": {
						"type": "string",
						"description": "Weapon name as the player says it, for example Felarx, Kuva Sobek, or Braton Prime. Pass this or stat, not both."
					},
					"stat": {
						"type": "string",
						"description": "A riven stat instead of a weapon, for example Weakpoint Damage, WPD, Critical Chance, or Zoom. Returns the families the sheet recommends it for. Pass this or weapon, not both."
					},
					"weapon_class": {
						"type": "string",
						"enum": ["rifle", "shotgun", "pistol", "archgun", "melee"],
						"description": "Optional. Pass only when the weapon name is ambiguous, for example the melee Vinquibus, or to narrow a stat search to one class."
					},
					"side": {
						"type": "string",
						"enum": ["positive", "negative", "any"],
						"description": "Stat mode only. Which side of the riven to search. Default positive."
					},
					"limit": {
						"type": "integer",
						"minimum": 1,
						"maximum": 25,
						"description": "Stat mode only. Maximum families to return, default 15."
					}
				}
			}`),
		},
	}
}

func (a *Agent) runGradeRiven(ctx context.Context, args gradeRivenArgs) (string, []string) {
	if strings.TrimSpace(args.Weapon) == "" {
		return toolError("weapon is required"), nil
	}
	if len(args.Stats) == 0 {
		return toolError("at least one stat is required"), nil
	}
	if a.Rivens == nil {
		return toolError("riven grading is not available"), nil
	}
	weapon, candidates, err := a.resolveRivenWeapon(ctx, args.Weapon, args.WeaponClass)
	if err != nil {
		return toolJSON(map[string]any{"error": err.Error(), "candidates": candidates}), nil
	}
	if weapon.Unreleased {
		return toolJSON(map[string]any{"error": weapon.Name + " is not obtainable in game", "unreleased": true}), wikiURLs(weapon.WikiURL)
	}
	req := riven.GradeRequest{
		Weapon:  weapon,
		Stats:   args.Stats,
		Shape:   args.Shape,
		Curse:   riven.CurseScore(strings.ToLower(strings.TrimSpace(args.Curse))),
		RankSet: args.Rank != nil,
	}
	if args.Rank != nil {
		req.Rank = *args.Rank
	}
	report, err := a.Rivens.Grade(req)
	if err != nil {
		return toolError(err.Error()), nil
	}
	data, err := json.Marshal(report)
	if err != nil {
		return toolError("cannot encode riven grade"), nil
	}
	url := report.WeaponURL
	if url == "" {
		url = weapon.WikiURL
	}
	return string(data), wikiURLs(url)
}

func (a *Agent) runRivenPicks(ctx context.Context, args rivenPicksArgs) (string, []string) {
	hasWeapon := strings.TrimSpace(args.Weapon) != ""
	hasStat := strings.TrimSpace(args.Stat) != ""
	if hasWeapon == hasStat {
		return toolError("pass exactly one of weapon or stat"), nil
	}
	if a.Rivens == nil {
		return toolError("riven recommendations are not available"), nil
	}
	if hasStat {
		return a.runRivenStatWeapons(args)
	}
	weapon, candidates, err := a.resolveRivenWeapon(ctx, args.Weapon, args.WeaponClass)
	if err != nil {
		return toolJSON(map[string]any{"error": err.Error(), "candidates": candidates}), nil
	}
	if weapon.Unreleased {
		return toolJSON(map[string]any{"error": weapon.Name + " is not obtainable in game", "unreleased": true}), wikiURLs(weapon.WikiURL)
	}
	report, err := a.Rivens.Picks(riven.PicksRequest{Weapon: weapon})
	if err != nil {
		return toolError(err.Error()), nil
	}
	data, err := json.Marshal(report)
	if err != nil {
		return toolError("cannot encode riven recommendations"), nil
	}
	url := report.WeaponURL
	if url == "" {
		url = weapon.WikiURL
	}
	return string(data), wikiURLs(url)
}

func (a *Agent) runRivenStatWeapons(args rivenPicksArgs) (string, []string) {
	var class riven.Class
	if strings.TrimSpace(args.WeaponClass) != "" {
		parsed, ok := riven.ParseClass(args.WeaponClass)
		if !ok {
			return toolError("unknown weapon class " + args.WeaponClass), nil
		}
		class = parsed
	}
	report, err := a.Rivens.StatWeapons(riven.StatWeaponsRequest{
		Stat:  args.Stat,
		Class: class,
		Side:  args.Side,
		Limit: args.Limit,
	})
	if err != nil {
		return toolError(err.Error()), nil
	}
	data, err := json.Marshal(report)
	if err != nil {
		return toolError("cannot encode riven recommendations"), nil
	}
	return string(data), nil
}

func (a *Agent) resolveRivenWeapon(ctx context.Context, name, classRaw string) (riven.Weapon, []string, error) {
	var class riven.Class
	if strings.TrimSpace(classRaw) != "" {
		parsed, ok := riven.ParseClass(classRaw)
		if !ok {
			return riven.Weapon{}, nil, fmt.Errorf("unknown weapon class %q", classRaw)
		}
		class = parsed
	}
	query := riven.NormalizeName(name)
	var exact, partial []kb.Item
	if a.Items != nil {
		items, err := a.Items.QueryItems(ctx, kb.ItemQuery{Name: name, Limit: 25})
		if err == nil {
			for _, item := range items {
				if !isRivenWeaponCategory(item.Category) {
					continue
				}
				itemClass, ok := riven.ClassForItem(item.Category, item.ItemType)
				if !ok || (class != "" && itemClass != class) {
					continue
				}
				key := riven.NormalizeName(item.Name)
				switch {
				case key == query:
					exact = append(exact, item)
				case strings.Contains(key, query) || strings.Contains(query, key):
					partial = append(partial, item)
				}
			}
		}
	}
	static := riven.StaticWeapons(name, class)
	if len(exact) == 1 {
		return a.mergeRivenWeapon(exact[0], static, class)
	}
	if len(exact) > 1 {
		return riven.Weapon{}, itemNames(exact), fmt.Errorf("multiple weapons match %q", name)
	}
	if len(static) == 1 && len(partial) == 0 {
		return a.mergeRivenWeapon(kb.Item{}, static, class)
	}
	if len(partial) == 1 {
		return a.mergeRivenWeapon(partial[0], static, class)
	}
	if len(partial) > 1 {
		return riven.Weapon{}, itemNames(partial), fmt.Errorf("multiple weapons match %q", name)
	}
	if len(static) > 1 {
		out := make([]string, 0, len(static))
		for _, weapon := range static {
			out = append(out, weapon.Name)
		}
		return riven.Weapon{}, out, fmt.Errorf("multiple weapons match %q", name)
	}
	suggestions := riven.FamilySuggestions(name, 5)
	for _, item := range itemNames(exact) {
		suggestions = appendUniqueString(suggestions, item)
	}
	return riven.Weapon{}, suggestions, fmt.Errorf("no weapon found for %q", name)
}

func (a *Agent) mergeRivenWeapon(item kb.Item, static []riven.Weapon, class riven.Class) (riven.Weapon, []string, error) {
	name := item.Name
	if name == "" && len(static) == 1 {
		name = static[0].Name
	}
	weapon := riven.Weapon{
		Name:       name,
		Class:      class,
		WikiURL:    item.WikiURL,
		Unreleased: item.Unreleased,
	}
	if len(static) == 1 {
		weapon.Class = static[0].Class
		weapon.IPS = static[0].IPS
		weapon.Bow = static[0].Bow
		weapon.Family = static[0].Family
	}
	if weapon.Class == "" && item.Name != "" {
		if parsed, ok := riven.ClassForItem(item.Category, item.ItemType); ok {
			weapon.Class = parsed
		}
	}
	if weapon.Class == "" {
		return riven.Weapon{}, nil, fmt.Errorf("%s does not take a riven", name)
	}
	if class != "" && len(static) == 0 {
		weapon.Class = class
	}
	return weapon, nil, nil
}

func isRivenWeaponCategory(category string) bool {
	switch category {
	case "Primary", "Secondary", "Melee", "Arch-Gun":
		return true
	default:
		return false
	}
}

func itemNames(items []kb.Item) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Name)
	}
	return out
}

func appendUniqueString(list []string, value string) []string {
	if value == "" {
		return list
	}
	for _, item := range list {
		if item == value {
			return list
		}
	}
	return append(list, value)
}

func toolJSON(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return toolError("cannot encode result")
	}
	return string(data)
}

func wikiURLs(urls ...string) []string {
	out := make([]string, 0, len(urls))
	for _, url := range urls {
		if strings.HasPrefix(url, "https://wiki.warframe.com/") {
			out = append(out, url)
		}
	}
	return out
}

func (a *Agent) rivenRules() string {
	if a.Rivens == nil {
		return `
Riven rules:
- Riven grading and recommended rolls are unavailable right now. Do not recommend a stat, shape, splice, or negative from a guide or memory. Explain the mechanics only, and say the riven tool is unavailable. You may name the community Rolls & Resources sheet, but never link it.`
	}
	return `
Riven rules:
- For a riven card, call grade_riven with the weapon and every stat exactly as the card shows it, including the sign. Never compute a grade yourself.
- Grade only rivens rolled after 22 October 2026. A riven rolled before Hotfix 44.1.3 kept its old disposition values and cannot be graded against current ranges. If the user says it is older, or a value is outside the range, say it cannot be graded accurately instead of guessing.
- A grade says only where each stat landed in its range. It says nothing about whether the stats suit the weapon. A perfect roll of Zoom and Recoil is still a bad riven. Correct the user when they treat a high grade as a good riven.
- For what stats to want on a weapon, call riven_picks and lay out every option it gives. Every stat in a slot tier is an equal choice, not a ranking, and every later row is an alternative to the first. Do not present the first row or the first stat as the only answer.
- To find which weapons the sheet recommends a stat for, call riven_picks with stat and an optional side. Present the result as the sheet's priority order, never as a damage ranking, and say when only a few families list it.
- The sheet is community advice, not a rule. Call it the Rolls & Resources sheet in full, never just "the sheet", and never link it or use its name as the label for another link. Add one short line that riven advice has a lot of nuance, so it is worth hearing more than one opinion.
- When a roll is already good, tell the player to keep it and stop there. Only discuss locking when the player is rolling the riven or you are recommending a reroll. A lock freezes the shape and one stat, cuts the Kuva and time spent, lasts only while the cycle screen is open, and reduces how much of the roll is left to chance. Never tell someone to lock stats on a roll they are keeping, because there is nothing left to cycle.
- A negative that is not the sheet's pick is not automatically bad. If the player's build can compensate, say it may be fine and name the compensation. Example: negative magazine capacity with Primary Crux, because ammo efficiency makes each shot cost less ammo. Back the compensation with a source, not memory.
- For riven stat picks, these rules replace the general rule that guidance drives the recommendation. The guide teaches the rolling process; the stats come from riven_picks.
- The default curse score is size, matching the site: a bigger roll scores higher because it splices into a bigger stat. That does not make a big penalty harmless. Read the curse's stat name and the recommended negative.
- A specific rolled riven has no fixed market price. Do not quote one from the grade. Use get_price only for veiled or generic riven mods.
- The rank in grade_riven is the mod rank on the card, 0 to 8. It is not the riven's Mastery Rank requirement of 8 to 16.
- If the user attaches a riven screenshot, read the weapon, rank, and stats exactly as shown, then call grade_riven. If a value is unclear, ask for a clearer shot instead of guessing.
- Do not link the Rolls & Resources sheet. Link only https://wiki.warframe.com.
`
}
