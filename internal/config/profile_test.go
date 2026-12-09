package config

import (
	"strings"
	"testing"
)

const testProfile = `
game:
  name: warframe
  display_name: Warframe
  default_platform: pc
  crossplay: true
myth_items: [Keles, Kuva Keles]
abbreviations:
  SP: Steel Path
  ESO: Elite Sanctuary Onslaught
  SO: Sanctuary Onslaught
  MR: Mastery Rank
  max range: max range Maximization Ability Range
case_sensitive_abbreviations: [SO]
sources:
  - id: wiki
    name: Wiki
    kind: mediawiki
    role: facts
    base_url: https://wiki.warframe.com
    seed_pages: [Serration]
    table_pages: [Condition_Overload_(Mechanic)]
    tab_tables:
      Warframes: [Prime]
    seed_from_guidance: true
    authority:
      items:
        rank: 1
        cite: true
      builds:
        rank: 3
        cite: true
  - id: clan
    name: Clan
    kind: curated_markdown
    role: guidance
    path: ./curated
    authority:
      builds:
        rank: 1
        cite: false
`

func TestParseProfile(t *testing.T) {
	profile, err := ParseProfile([]byte(testProfile))
	if err != nil {
		t.Fatal(err)
	}
	if profile.Game.Name != "warframe" {
		t.Fatalf("unexpected game name %q", profile.Game.Name)
	}
	if len(profile.Sources) != 2 {
		t.Fatalf("expected 2 sources, got %d", len(profile.Sources))
	}
	if source, _ := profile.Source("wiki"); source.Role != "facts" {
		t.Fatalf("unexpected wiki role %q", source.Role)
	} else if len(source.TablePages) != 1 || source.TablePages[0] != "Condition_Overload_(Mechanic)" {
		t.Fatalf("unexpected table pages %#v", source.TablePages)
	} else if len(source.TabTables["Warframes"]) != 1 || source.TabTables["Warframes"][0] != "Prime" {
		t.Fatalf("unexpected tab tables %#v", source.TabTables)
	} else if !source.SeedFromGuidance {
		t.Fatal("expected seed_from_guidance to be true")
	}
	if source, _ := profile.Source("clan"); source.Role != "guidance" {
		t.Fatalf("unexpected clan role %q", source.Role)
	}
	authority, ok := profile.Authority("clan", "builds")
	if !ok || authority.Rank != 1 || authority.Cite {
		t.Fatalf("unexpected authority: %+v ok=%t", authority, ok)
	}
	if profile.CitationEnabled("wiki", "items") != true {
		t.Fatal("wiki items should cite")
	}
	if profile.CitationEnabled("clan", "builds") != false {
		t.Fatal("clan builds should not cite")
	}
	if profile.MaxAuthorityRank("builds") != 3 {
		t.Fatalf("unexpected max rank %d", profile.MaxAuthorityRank("builds"))
	}
}

func TestExpandAbbreviations(t *testing.T) {
	profile, err := ParseProfile([]byte(testProfile))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"how to get SP?":                       "how to get Steel Path?",
		"sp farm":                              "Steel Path farm",
		"DPS":                                  "DPS",
		"SPEAR":                                "SPEAR",
		"ESO":                                  "Elite Sanctuary Onslaught",
		"eso":                                  "Elite Sanctuary Onslaught",
		"SO":                                   "Sanctuary Onslaught",
		"so what do you think of my build now": "so what do you think of my build now",
		"also so he gets blast protection":     "also so he gets blast protection",
		"MR 10":                                "Mastery Rank 10",
		"https://example.com/SP":               "https://example.com/SP",
		"what is the max range?":               "what is the max range Maximization Ability Range?",
		"max range":                            "max range Maximization Ability Range",
		"max ranges":                           "max ranges",
	}
	for input, want := range cases {
		if got := profile.ExpandAbbreviations(input); got != want {
			t.Errorf("ExpandAbbreviations(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestIsMyth(t *testing.T) {
	profile, err := ParseProfile([]byte(testProfile))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		"What is the Keles?":        true,
		"best keles build":          true,
		"Kuva Keles vs Keles":       true,
		"is keles prime real":       true,
		"what is Serration":         false,
		"is the kellestar any good": false,
		"kelestar":                  false,
		"what is the Kuva Kohm":     false,
	}
	for text, want := range cases {
		if got := profile.IsMyth(text); got != want {
			t.Errorf("IsMyth(%q) = %t, want %t", text, got, want)
		}
	}
}

func TestNilProfileIsNotMyth(t *testing.T) {
	var profile *Profile
	if profile.IsMyth("what is keles") {
		t.Fatal("nil profile should not match a myth")
	}
}

func TestProfileAcceptsNewswireRole(t *testing.T) {
	profile := `
game:
  name: warframe
sources:
  - id: news
    name: Newswire
    kind: mediawiki
    role: news
    base_url: https://wiki.warframe.com
    categories: [Updates]
`
	if _, err := ParseProfile([]byte(profile)); err != nil {
		t.Fatal(err)
	}
}

func TestRejectsEmptyTabTable(t *testing.T) {
	bad := strings.Replace(testProfile, "      Warframes: [Prime]", "      Warframes: []", 1)
	if _, err := ParseProfile([]byte(bad)); err == nil {
		t.Fatal("expected an error for a tab table with no tabs")
	}
}

func TestRejectsUnmappedCaseSensitiveAbbreviation(t *testing.T) {
	bad := strings.Replace(testProfile, "case_sensitive_abbreviations: [SO]", "case_sensitive_abbreviations: [SO, ESO2]", 1)
	if _, err := ParseProfile([]byte(bad)); err == nil {
		t.Fatal("expected an error for a case-sensitive key with no mapping")
	}
}

// TestShippedProfileDoesNotExpandProse guards the real game profile against a
// shorthand key that is also an ordinary English word.
func TestShippedProfileDoesNotExpandProse(t *testing.T) {
	profile, err := LoadProfile("../../config/warframe.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cases := []string{
		"so what do you think of my build now",
		"he also has the warmth and ice arcanes so he gets blast protection",
	}
	for _, input := range cases {
		if got := profile.ExpandAbbreviations(input); got != input {
			t.Errorf("ExpandAbbreviations(%q) = %q, want it unchanged", input, got)
		}
	}
	if got := profile.ExpandAbbreviations("SO build"); got != "Sanctuary Onslaught build" {
		t.Errorf("ExpandAbbreviations(%q) = %q, want %q", "SO build", got, "Sanctuary Onslaught build")
	}
}

// TestShippedProfileMarksKelesAsMyth guards the in-world joke list. Removing an
// entry would silently turn a myth question back into a refusal.
func TestShippedProfileMarksKelesAsMyth(t *testing.T) {
	profile, err := LoadProfile("../../config/warframe.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, question := range []string{"what is the Keles", "is Kuva Keles good"} {
		if !profile.IsMyth(question) {
			t.Errorf("expected IsMyth(%q) to be true", question)
		}
	}
}

func TestDetectFactType(t *testing.T) {
	profile, err := ParseProfile([]byte(testProfile))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"How much platinum is Mirage Prime?":       "prices",
		"Where do I farm Forma?":                   "items",
		"Rate my Mirage Prime build":               "builds",
		"What does Serration do?":                  "mechanics",
		"Is Heavy Caliber worth it on this gun?":   "mechanics",
		"What is shield gating?":                   "builds",
		"How does shieldgate work?":                "builds",
		"How does catalyzing shields work?":        "builds",
		"How much does Mirage Prime cost?":         "prices",
		"What does Mirage Prime go for?":           "prices",
		"What is the value of Arcane Energize?":    "prices",
		"What is popular on the market right now?": "prices",
		"What items are selling a lot?":            "prices",
		"What are some popular trades?":            "prices",
		"How can I help improve Sherpa?":           "meta",
		"Do you learn from our conversations?":     "meta",
		"How does this bot work?":                  "meta",
		"What warframes do you have builds for?":   "meta",
		"Which Warframes do you have builds for?":  "meta",
		"How many warframes do you have builds?":   "meta",
		"What frames have builds?":                 "meta",
		"How many builds do you have?":             "meta",
		"Do you have a build for Mesa?":            "builds",
		"Do you have builds for Mesa?":             "meta",
		"Do you have any builds for Mesa?":         "meta",
	}
	for question, want := range cases {
		if got := profile.DetectFactType(question); got != want {
			t.Errorf("DetectFactType(%q) = %q, want %q", question, got, want)
		}
	}
}
