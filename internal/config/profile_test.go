package config

import "testing"

const testProfile = `
game:
  name: warframe
  display_name: Warframe
  default_platform: pc
  crossplay: true
abbreviations:
  SP: Steel Path
  ESO: Elite Sanctuary Onslaught
  SO: Sanctuary Onslaught
  MR: Mastery Rank
  max range: max range Maximization Ability Range
sources:
  - id: wiki
    name: Wiki
    kind: mediawiki
    role: facts
    base_url: https://wiki.warframe.com
    seed_pages: [Serration]
    table_pages: [Condition_Overload_(Mechanic)]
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
		"how to get SP?":         "how to get Steel Path?",
		"sp farm":                "Steel Path farm",
		"DPS":                    "DPS",
		"SPEAR":                  "SPEAR",
		"ESO":                    "Elite Sanctuary Onslaught",
		"SO":                     "Sanctuary Onslaught",
		"MR 10":                  "Mastery Rank 10",
		"https://example.com/SP": "https://example.com/SP",
		"what is the max range?": "what is the max range Maximization Ability Range?",
		"max range":              "max range Maximization Ability Range",
		"max ranges":             "max ranges",
	}
	for input, want := range cases {
		if got := profile.ExpandAbbreviations(input); got != want {
			t.Errorf("ExpandAbbreviations(%q) = %q, want %q", input, got, want)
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
	}
	for question, want := range cases {
		if got := profile.DetectFactType(question); got != want {
			t.Errorf("DetectFactType(%q) = %q, want %q", question, got, want)
		}
	}
}
