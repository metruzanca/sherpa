package agent

import (
	"strings"
	"testing"

	"github.com/metruzanca/sherpa/internal/kb"
)

func TestGroundingBlocksUntestedLoadout(t *testing.T) {
	a := &Agent{}
	req := Request{
		Prompt: "whats a good general use build for a burston prime?",
		Items:  []kb.Item{{Name: "Burston Prime", Category: "Primary"}},
		Guidance: []kb.Guidance{{
			Title: "Modding Weapons",
			Text:  "The standard gun build works on almost everything. Serration, Galvanized Chamber, and Galvanized Aptitude are strong.",
		}},
		Facts: []kb.Chunk{{
			Title: "Burston Prime",
			Text:  "Crit Chance: 18.00%. Crit Multiplier: 1.80x. Status Chance: 30.00%.",
		}},
	}
	answer := "Serration, Galvanized Chamber, Point Strike, Vital Sense, Galvanized Aptitude, Hunter Munitions."
	allowed := map[string]bool{"https://wiki.warframe.com/w/Burston_Prime": true}

	issue := a.groundingIssues(req, answer, "", testNames(), allowed)
	if !issue.untestedLoadout {
		t.Fatalf("untested loadout was allowed: %#v", issue)
	}
	if issue.buildItem != "Burston Prime" {
		t.Fatalf("wrong build item %q", issue.buildItem)
	}
	if issue.reason() != "untested-loadout" {
		t.Fatalf("wrong reason %q", issue.reason())
	}
	if !strings.Contains(issue.refusal(), "tested Burston Prime build") {
		t.Fatalf("refusal does not name the item: %q", issue.refusal())
	}
	for _, want := range []string{"Point Strike", "Vital Sense", "Hunter Munitions"} {
		found := false
		for _, name := range issue.unsourced {
			if name.Name == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing unsourced name %q: %#v", want, issue.unsourced)
		}
	}
}

func TestGroundingAllowsGuidedLoadout(t *testing.T) {
	a := &Agent{}
	req := Request{
		Prompt: "how should i build vitrica?",
		Items:  []kb.Item{{Name: "Vitrica", Category: "Melee"}},
		Guidance: []kb.Guidance{{
			Title: "Melee Builds",
			Text:  "## Vitrica is a hybrid, not a status-only weapon\n\nBuild it hybrid with Condition Overload, Blood Rush, Weeping Wounds, and Melee Influence.",
		}},
		Facts: []kb.Chunk{{Title: "Vitrica", Text: "Vitrica has 23% crit chance."}},
	}
	answer := "Build it hybrid with Condition Overload, Blood Rush, Weeping Wounds, and Melee Influence."
	issue := a.groundingIssues(req, answer, "", testNames(), nil)
	if issue.any() {
		t.Fatalf("guided loadout was blocked: %#v", issue)
	}
}

func TestGroundingAllowsTestedBuild(t *testing.T) {
	a := &Agent{}
	req := Request{
		Prompt: "how do i build gauss for thermal transfer?",
		Items:  []kb.Item{{Name: "Gauss", Category: "Warframes"}},
		Guidance: []kb.Guidance{{
			Title: "Gauss Thermal Transfer Build",
			Build: true,
			Text:  "Serration, Galvanized Chamber, Point Strike, Vital Sense.",
		}},
	}
	answer := "Serration, Galvanized Chamber, Point Strike, Vital Sense."
	issue := a.groundingIssues(req, answer, "", testNames(), nil)
	if issue.any() {
		t.Fatalf("tested build was blocked: %#v", issue)
	}
}

func TestGroundingRequiresLinkForStat(t *testing.T) {
	a := &Agent{}
	req := Request{
		Prompt: "what is the burston prime status chance?",
		Facts: []kb.Chunk{{
			Title: "Burston Prime",
			URL:   "https://wiki.warframe.com/w/Burston_Prime",
			Text:  "Status Chance: 30.00%.",
		}},
	}
	allowed := map[string]bool{"https://wiki.warframe.com/w/Burston_Prime": true}
	answer := "The Burston Prime has 30% status chance."
	issue := a.groundingIssues(req, answer, "", testNames(), allowed)
	if !issue.uncitedStat {
		t.Fatalf("uncited stat was allowed: %#v", issue)
	}

	linked := "The Burston Prime has [30% status chance](https://wiki.warframe.com/w/Burston_Prime)."
	issue = a.groundingIssues(req, linked, "", testNames(), allowed)
	if issue.uncitedStat {
		t.Fatalf("cited stat was blocked: %#v", issue)
	}
}

func TestGroundingIgnoresAssistantHistory(t *testing.T) {
	a := &Agent{}
	req := Request{
		Prompt: "is that mod good on burston prime?",
		Items:  []kb.Item{{Name: "Burston Prime", Category: "Primary"}},
		Facts:  []kb.Chunk{{Title: "Burston Prime", Text: "Crit Chance: 18.00%."}},
		History: []Turn{{
			Role:    "assistant",
			Content: "Use Hunter Munitions for Slash.",
		}},
	}
	answer := "Hunter Munitions is fine on it."
	issue := a.groundingIssues(req, answer, "", testNames(), nil)
	if len(issue.unsourced) == 0 {
		t.Fatalf("an assistant turn was treated as a source: %#v", issue)
	}
}

func TestGroundingSkipsRefusal(t *testing.T) {
	a := &Agent{}
	req := Request{
		Prompt: "whats a good build for a burston prime?",
		Items:  []kb.Item{{Name: "Burston Prime", Category: "Primary"}},
	}
	answer := "I don't have a tested Burston Prime build, so I won't guess one. Its base crit is 18%."
	issue := a.groundingIssues(req, answer, "", testNames(), nil)
	if issue.any() {
		t.Fatalf("refusal was blocked: %#v", issue)
	}
}

func TestRefuseBeforeModel(t *testing.T) {
	a := &Agent{}
	if _, refuse := a.refuseBeforeModel(Request{Prompt: "What is the Glorp Rifle?"}); !refuse {
		t.Fatal("unsourceable game question was not refused")
	}
	if _, refuse := a.refuseBeforeModel(Request{Prompt: "hello"}); refuse {
		t.Fatal("social prompt was refused")
	}
	if _, refuse := a.refuseBeforeModel(Request{Prompt: "what colour should i paint my frame"}); refuse {
		t.Fatal("fashion prompt was refused")
	}
	if _, refuse := a.refuseBeforeModel(Request{Prompt: "what is armor", Facts: []kb.Chunk{{Title: "Armor"}}}); refuse {
		t.Fatal("sourced question was refused")
	}
	if _, refuse := a.refuseBeforeModel(Request{Prompt: "what is the Glorp Rifle?", AllowPrice: true}); refuse {
		t.Fatal("price request was refused")
	}
}
