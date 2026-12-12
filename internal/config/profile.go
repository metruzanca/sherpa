package config

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// Profile is the configuration for one game deployment.
type Profile struct {
	Game                       GameConfig        `yaml:"game"`
	Abbreviations              map[string]string `yaml:"abbreviations"`
	CaseSensitiveAbbreviations []string          `yaml:"case_sensitive_abbreviations"`
	// MythItems are the in-world running jokes. They are in-world lore, not game
	// facts, so a question that names one is answered from its curated guide.
	MythItems         []string       `yaml:"myth_items"`
	Sources           []SourceConfig `yaml:"sources"`
	abbreviationRules []abbreviationRule
}

type abbreviationRule struct {
	pattern   *regexp.Regexp
	expansion string
	// phrase is true when the key contains whitespace and must be matched
	// across the whole query rather than one word at a time.
	phrase bool
}

// GameConfig names the game and its defaults.
type GameConfig struct {
	Name            string `yaml:"name"`
	DisplayName     string `yaml:"display_name"`
	DefaultPlatform string `yaml:"default_platform"`
	Crossplay       bool   `yaml:"crossplay"`
}

// SourceConfig describes one upstream source and its authority.
type SourceConfig struct {
	ID                  string              `yaml:"id"`
	Name                string              `yaml:"name"`
	Kind                string              `yaml:"kind"`
	Role                string              `yaml:"role"`
	BaseURL             string              `yaml:"base_url"`
	UserAgent           string              `yaml:"user_agent"`
	Path                string              `yaml:"path"`
	SeedPages           []string            `yaml:"seed_pages"`
	Categories          []string            `yaml:"categories"`
	RecursiveCategories []string            `yaml:"recursive_categories"`
	MaxPages            int                 `yaml:"max_pages"`
	ExcludePatterns     []string            `yaml:"exclude_patterns"`
	DeprecatedPages     []DeprecatedPage    `yaml:"deprecated_pages"`
	TablePages          []string            `yaml:"table_pages"`
	TabTables           map[string][]string `yaml:"tab_tables"`
	// DiscoveryTemplates names infobox templates that identify a content item
	// before the wiki adds its category. They are matched against a new page's
	// lead wikitext.
	DiscoveryTemplates []string             `yaml:"discovery_templates"`
	SeedFromGuidance   bool                 `yaml:"seed_from_guidance"`
	FactTypes          map[string]string    `yaml:"fact_types"`
	DefaultFactType    string               `yaml:"default_fact_type"`
	Live               bool                 `yaml:"live"`
	Authority          map[string]Authority `yaml:"authority"`
}

// DeprecatedPage retires a page and everything under it, by title prefix. The
// adapter's archived category covers most pages; this is the override for the
// ones it misses and for naming the replacement.
type DeprecatedPage struct {
	Title      string `yaml:"title"`
	ReplacedBy string `yaml:"replaced_by"`
}

// Authority is a source's rank inside one fact type. Rank 1 is best.
type Authority struct {
	Rank int  `yaml:"rank"`
	Cite bool `yaml:"cite"`
}

// LoadProfile reads and validates a game profile.
func LoadProfile(path string) (*Profile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read game profile: %w", err)
	}
	profile, err := ParseProfile(data)
	if err != nil {
		return nil, fmt.Errorf("cannot parse game profile %s: %w", path, err)
	}
	return profile, nil
}

// ParseProfile parses and validates a game profile.
func ParseProfile(data []byte) (*Profile, error) {
	var profile Profile
	if err := yaml.Unmarshal(data, &profile); err != nil {
		return nil, err
	}
	if err := profile.Validate(); err != nil {
		return nil, err
	}
	return &profile, nil
}

// Validate checks the profile's required fields.
func (p *Profile) Validate() error {
	if strings.TrimSpace(p.Game.Name) == "" {
		return fmt.Errorf("game.name is required")
	}
	if len(p.Sources) == 0 {
		return fmt.Errorf("at least one source is required")
	}
	seen := make(map[string]bool, len(p.Sources))
	for i := range p.Sources {
		s := &p.Sources[i]
		s.ID = strings.TrimSpace(s.ID)
		s.Name = strings.TrimSpace(s.Name)
		s.Kind = strings.TrimSpace(s.Kind)
		if s.ID == "" {
			return fmt.Errorf("source %d has no id", i)
		}
		if seen[s.ID] {
			return fmt.Errorf("duplicate source id %q", s.ID)
		}
		seen[s.ID] = true
		if s.Kind == "" {
			return fmt.Errorf("source %q has no kind", s.ID)
		}
		s.Role = strings.ToLower(strings.TrimSpace(s.Role))
		if s.Role == "" {
			s.Role = "facts"
		}
		if s.Role != "facts" && s.Role != "guidance" && s.Role != "news" {
			return fmt.Errorf("source %q has unknown role %q", s.ID, s.Role)
		}
		for _, page := range s.TablePages {
			if strings.TrimSpace(page) == "" {
				return fmt.Errorf("source %q has an empty table page", s.ID)
			}
		}
		for page, tabs := range s.TabTables {
			if strings.TrimSpace(page) == "" {
				return fmt.Errorf("source %q has a tab table with no page", s.ID)
			}
			if len(tabs) == 0 {
				return fmt.Errorf("source %q tab table %q has no tabs", s.ID, page)
			}
			for _, tab := range tabs {
				if strings.TrimSpace(tab) == "" {
					return fmt.Errorf("source %q tab table %q has an empty tab", s.ID, page)
				}
			}
		}
		for _, template := range s.DiscoveryTemplates {
			if strings.TrimSpace(template) == "" {
				return fmt.Errorf("source %q has an empty discovery template", s.ID)
			}
		}
		for factType, authority := range s.Authority {
			if strings.TrimSpace(factType) == "" {
				return fmt.Errorf("source %q has an empty fact type", s.ID)
			}
			if authority.Rank < 1 {
				return fmt.Errorf("source %q fact type %q has rank below 1", s.ID, factType)
			}
		}
	}
	for key, value := range p.Abbreviations {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("abbreviation has an empty key")
		}
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("abbreviation %q has an empty expansion", key)
		}
	}
	for _, key := range p.CaseSensitiveAbbreviations {
		key = strings.TrimSpace(key)
		if key == "" {
			return fmt.Errorf("case-sensitive abbreviation has an empty key")
		}
		if _, ok := p.Abbreviations[key]; !ok {
			return fmt.Errorf("case-sensitive abbreviation %q has no mapping", key)
		}
	}
	for _, item := range p.MythItems {
		if strings.TrimSpace(item) == "" {
			return fmt.Errorf("myth item has an empty name")
		}
	}
	p.buildAbbreviations()
	return nil
}

// IsMyth reports whether text names one of the in-world joke subjects.
// Matching is whole-word and case-insensitive, so "Keles" matches "what is the
// keles build" but not "kelestar".
func (p *Profile) IsMyth(text string) bool {
	if p == nil {
		return false
	}
	lower := strings.ToLower(text)
	for _, item := range p.MythItems {
		if hasTerm(lower, strings.ToLower(strings.TrimSpace(item))) {
			return true
		}
	}
	return false
}

// buildAbbreviations compiles the profile's shorthand into whole-word,
// case-insensitive replacements. Keys with spaces match across the query.
// A key listed in case_sensitive_abbreviations only matches in capitals, so
// short keys that are also English words do not fire inside ordinary prose.
func (p *Profile) buildAbbreviations() {
	p.abbreviationRules = p.abbreviationRules[:0]
	caseSensitive := make(map[string]bool, len(p.CaseSensitiveAbbreviations))
	for _, key := range p.CaseSensitiveAbbreviations {
		caseSensitive[strings.TrimSpace(key)] = true
	}
	type entry struct {
		key       string
		expansion string
	}
	entries := make([]entry, 0, len(p.Abbreviations))
	for key, expansion := range p.Abbreviations {
		key = strings.TrimSpace(key)
		expansion = strings.TrimSpace(expansion)
		if key == "" || expansion == "" {
			continue
		}
		entries = append(entries, entry{key: key, expansion: expansion})
	}
	sort.Slice(entries, func(i, j int) bool { return len(entries[i].key) > len(entries[j].key) })
	for _, item := range entries {
		flags := "(?i)"
		if caseSensitive[item.key] {
			flags = ""
		}
		p.abbreviationRules = append(p.abbreviationRules, abbreviationRule{
			pattern:   regexp.MustCompile(flags + `\b` + regexp.QuoteMeta(item.key) + `\b`),
			expansion: item.expansion,
			phrase:    strings.ContainsAny(item.key, " \t"),
		})
	}
}

// ExpandAbbreviations replaces known shorthand with the full term. It works on
// whole words and skips URL tokens, so links are not corrupted. Multi-word keys
// are matched across the whole query, which lets the profile steer retrieval
// without changing single-word shorthand behavior.
func (p *Profile) ExpandAbbreviations(text string) string {
	if p == nil || len(p.abbreviationRules) == 0 {
		return text
	}
	for _, rule := range p.abbreviationRules {
		if rule.phrase {
			text = rule.pattern.ReplaceAllString(text, rule.expansion)
		}
	}
	fields := strings.Fields(text)
	for i, field := range fields {
		if strings.Contains(field, "://") {
			continue
		}
		for _, rule := range p.abbreviationRules {
			if !rule.phrase {
				field = rule.pattern.ReplaceAllString(field, rule.expansion)
			}
		}
		fields[i] = field
	}
	return strings.Join(fields, " ")
}

// Source finds a source by ID.
func (p *Profile) Source(id string) (SourceConfig, bool) {
	for _, source := range p.Sources {
		if source.ID == id {
			return source, true
		}
	}
	return SourceConfig{}, false
}

// Authority finds a source's authority inside one fact type.
func (p *Profile) Authority(sourceID, factType string) (Authority, bool) {
	source, ok := p.Source(sourceID)
	if !ok {
		return Authority{}, false
	}
	authority, ok := source.Authority[factType]
	return authority, ok
}

// MaxAuthorityRank is the worst rank used for a fact type. It is used to
// normalize authority boosts.
func (p *Profile) MaxAuthorityRank(factType string) int {
	maxRank := 0
	for _, source := range p.Sources {
		if authority, ok := source.Authority[factType]; ok && authority.Rank > maxRank {
			maxRank = authority.Rank
		}
	}
	return maxRank
}

// CitationEnabled reports whether a source's links should be shown for a fact
// type.
func (p *Profile) CitationEnabled(sourceID, factType string) bool {
	authority, ok := p.Authority(sourceID, factType)
	return ok && authority.Cite
}

// DetectFactType guesses the fact type from the question. It is deliberately
// cheap; the profile can replace it with a model later.
func (p *Profile) DetectFactType(text string) string {
	lower := strings.ToLower(text)
	// Questions about the bot itself are meta, not game questions. The markers
	// are phrases so an ordinary game question cannot trip them, and sherpa is
	// unambiguous in a server that runs one bot.
	metaWords := []string{
		"sherpa",
		"this bot", "the bot",
		"your answers", "your answer", "your sources", "your knowledge",
		"do you learn", "learn from", "your training",
		"your ratings", "vote on",
		"how are you built", "how do you work",
		"help improve", "make you better", "write a guide",
		"curated guide",
		// Coverage questions ask what the bot has, not for one specific
		// build. A plural "builds" routes to meta, while "do you have a
		// build for Mesa" stays in the builds lane, where the build itself
		// is the answer.
		"warframes do you have", "frames do you have",
		"warframes have builds", "frames have builds",
		"warframes with builds", "frames with builds",
		"builds do you have", "builds have you",
		"do you have builds", "do you have any builds",
		"how many builds", "list your builds", "your builds",
		"build coverage",
	}
	for _, word := range metaWords {
		if hasTerm(lower, word) {
			return "meta"
		}
	}
	if strings.Contains(lower, "worth") && !strings.Contains(lower, "worth it") {
		return "prices"
	}
	priceWords := []string{"price", "prices", "platinum", "how much", "sell", "selling", "buy", "buying", "trade", "trades", "trading", "market", "cost", "going for", "go for", "value", "popular", "demand", "flip", "flipping", "movers"}
	for _, word := range priceWords {
		if hasTerm(lower, word) {
			return "prices"
		}
	}
	strongBuildWords := []string{"build", "builds", "dps", "modding", "mods", "elemental", "ips", "multishot", "crit", "polarity", "gating", "shieldgate", "catalyzing"}
	for _, word := range strongBuildWords {
		if hasTerm(lower, word) {
			return "builds"
		}
	}
	itemWords := []string{"where", "drop", "farm", "blueprint", "prime", "relic", "resource", "component", "parts"}
	for _, word := range itemWords {
		if hasTerm(lower, word) {
			return "items"
		}
	}
	weakBuildWords := []string{"mod", "damage", "status", "damage type"}
	for _, word := range weakBuildWords {
		if hasTerm(lower, word) {
			return "builds"
		}
	}
	return "mechanics"
}

func hasTerm(text, term string) bool {
	if strings.Contains(term, " ") {
		return strings.Contains(text, term)
	}
	for _, field := range strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if field == term {
			return true
		}
	}
	return false
}
