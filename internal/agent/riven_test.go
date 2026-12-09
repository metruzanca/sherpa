package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/config"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/llm"
	"github.com/metruzanca/sherpa/internal/riven"
)

type fakeRivens struct {
	grade       riven.GradeRequest
	picks       riven.PicksRequest
	statWeapons riven.StatWeaponsRequest
}

func (f *fakeRivens) Grade(req riven.GradeRequest) (riven.GradeReport, error) {
	f.grade = req
	return riven.GradeReport{
		Weapon:  req.Weapon.Name,
		Class:   req.Weapon.Class,
		Shape:   "2p1n (++-)",
		ModRank: riven.MaxRank,
		Stats: []riven.StatReport{{
			Stat: "Damage", StatID: "damage", Shown: "+267.2%", Side: "positive",
			Range: "+236.4% to +288.9%", Roll: "+9.1%", Grade: "A+", Possible: true,
		}},
	}, nil
}

func (f *fakeRivens) Picks(req riven.PicksRequest) (riven.PicksReport, error) {
	f.picks = req
	return riven.PicksReport{
		Weapon: req.Weapon.Name,
		Class:  req.Weapon.Class,
		TopRoll: riven.TopRollReport{
			Positives: []string{"Multishot", "Viral", "Toxin"},
			Negative:  "Critical Chance",
		},
	}, nil
}

func (f *fakeRivens) StatWeapons(req riven.StatWeaponsRequest) (riven.StatWeaponsReport, error) {
	f.statWeapons = req
	return riven.StatWeaponsReport{
		Stat:   "Weakpoint Damage",
		StatID: "weakpointDamage",
		Side:   "positive",
		Count:  1,
		Total:  1,
		Weapons: []riven.StatWeaponReport{{
			Family: "Vadarya Prime", Class: riven.Rifle, Stat: "Weakpoint Damage",
			Side: "positive", Row: 1, Slot: 3, Tier: 1,
		}},
	}, nil
}

type rivenItems struct {
	items []kb.Item
}

func (f rivenItems) QueryItems(_ context.Context, _ kb.ItemQuery) ([]kb.Item, error) {
	return f.items, nil
}

func (f rivenItems) CountItems(_ context.Context, _ kb.ItemQuery) (int, error) {
	return len(f.items), nil
}

func somaPrime() kb.Item {
	return kb.Item{
		Name:     "Soma Prime",
		Category: "Primary",
		ItemType: "Rifle",
		WikiURL:  "https://wiki.warframe.com/w/Soma/Prime",
	}
}

func TestRivenToolsOffered(t *testing.T) {
	a := &Agent{Rivens: &fakeRivens{}}
	names := map[string]bool{}
	for _, tool := range a.tools(Request{}) {
		if tool.Function != nil {
			names[tool.Function.Name] = true
		}
	}
	if !names["grade_riven"] || !names["riven_picks"] {
		t.Fatalf("riven tools missing from %v", names)
	}
	for _, tool := range a.tools(Request{Myth: true}) {
		if tool.Function != nil && (tool.Function.Name == "grade_riven" || tool.Function.Name == "riven_picks") {
			t.Fatalf("myth request must not offer %s", tool.Function.Name)
		}
	}
}

func TestGradeRivenToolDispatch(t *testing.T) {
	fake := &fakeRivens{}
	a := &Agent{Items: rivenItems{items: []kb.Item{somaPrime()}}, Rivens: fake}
	content, urls := a.runTool(context.Background(), Request{}, llm.ToolCall{
		Function: llm.ToolCallFunction{
			Name:      "grade_riven",
			Arguments: `{"weapon":"Soma Prime","stats":[{"stat":"Damage","value":"+267.2%"},{"stat":"Electricity","value":"+138.7%"},{"stat":"Ammo Maximum","value":"-31.7%"}],"shape":"2p1n"}`,
		},
	})
	if !strings.Contains(content, `"grade":"A+"`) {
		t.Fatalf("unexpected riven grade %q", content)
	}
	if len(urls) != 1 || urls[0] != "https://wiki.warframe.com/w/Soma/Prime" {
		t.Fatalf("unexpected allowed URLs %q", urls)
	}
	if fake.grade.Weapon.Name != "Soma Prime" || fake.grade.Weapon.Class != riven.Rifle {
		t.Fatalf("weapon was not resolved: %+v", fake.grade.Weapon)
	}
	if fake.grade.Shape != "2p1n" || len(fake.grade.Stats) != 3 {
		t.Fatalf("request was not passed through: %+v", fake.grade)
	}
	if fake.grade.RankSet {
		t.Fatal("rank should be unset when omitted")
	}
}

func TestGradeRivenToolRank(t *testing.T) {
	fake := &fakeRivens{}
	a := &Agent{Items: rivenItems{items: []kb.Item{somaPrime()}}, Rivens: fake}
	_, _ = a.runTool(context.Background(), Request{}, llm.ToolCall{
		Function: llm.ToolCallFunction{
			Name:      "grade_riven",
			Arguments: `{"weapon":"Soma Prime","rank":0,"stats":[{"stat":"Damage","value":"+29.7%"},{"stat":"Electricity","value":"+15.4%"},{"stat":"Ammo Maximum","value":"-3.5%"}]}`,
		},
	})
	if !fake.grade.RankSet || fake.grade.Rank != 0 {
		t.Fatalf("rank 0 was not passed through: %+v", fake.grade)
	}
}

func TestRivenPicksToolDispatch(t *testing.T) {
	fake := &fakeRivens{}
	a := &Agent{Items: rivenItems{items: []kb.Item{somaPrime()}}, Rivens: fake}
	content, urls := a.runTool(context.Background(), Request{}, llm.ToolCall{
		Function: llm.ToolCallFunction{
			Name:      "riven_picks",
			Arguments: `{"weapon":"Soma Prime"}`,
		},
	})
	if !strings.Contains(content, "Multishot") {
		t.Fatalf("unexpected picks %q", content)
	}
	if len(urls) != 1 {
		t.Fatalf("unexpected allowed URLs %q", urls)
	}
	if fake.picks.Weapon.Name != "Soma Prime" {
		t.Fatalf("weapon was not resolved: %+v", fake.picks.Weapon)
	}
}

func TestRivenStatWeaponsDispatch(t *testing.T) {
	fake := &fakeRivens{}
	a := &Agent{Rivens: fake}
	content, urls := a.runTool(context.Background(), Request{}, llm.ToolCall{
		Function: llm.ToolCallFunction{
			Name:      "riven_picks",
			Arguments: `{"stat":"WPD","side":"positive","weapon_class":"rifle","limit":5}`,
		},
	})
	if !strings.Contains(content, "Vadarya Prime") {
		t.Fatalf("unexpected stat result %q", content)
	}
	if len(urls) != 0 {
		t.Fatalf("stat mode should not emit URLs, got %q", urls)
	}
	if fake.statWeapons.Stat != "WPD" || fake.statWeapons.Class != riven.Rifle ||
		fake.statWeapons.Side != "positive" || fake.statWeapons.Limit != 5 {
		t.Fatalf("stat request was not passed through: %+v", fake.statWeapons)
	}
}

func TestRivenPicksNeedsExactlyOneMode(t *testing.T) {
	a := &Agent{Rivens: &fakeRivens{}}
	for _, args := range []string{`{}`, `{"weapon":"Soma Prime","stat":"WPD"}`} {
		content, _ := a.runTool(context.Background(), Request{}, llm.ToolCall{
			Function: llm.ToolCallFunction{Name: "riven_picks", Arguments: args},
		})
		if !strings.Contains(content, "exactly one") {
			t.Fatalf("args %s should be rejected, got %q", args, content)
		}
	}
}

func TestRivenToolUnknownWeapon(t *testing.T) {
	a := &Agent{Rivens: &fakeRivens{}}
	content, _ := a.runTool(context.Background(), Request{}, llm.ToolCall{
		Function: llm.ToolCallFunction{
			Name:      "riven_picks",
			Arguments: `{"weapon":"Definitely Not A Weapon"}`,
		},
	})
	if !strings.Contains(content, "no weapon found") {
		t.Fatalf("unexpected unknown-weapon result %q", content)
	}
}

func TestRivenToolUnreleased(t *testing.T) {
	item := somaPrime()
	item.Unreleased = true
	a := &Agent{Items: rivenItems{items: []kb.Item{item}}, Rivens: &fakeRivens{}}
	content, _ := a.runTool(context.Background(), Request{}, llm.ToolCall{
		Function: llm.ToolCallFunction{
			Name:      "riven_picks",
			Arguments: `{"weapon":"Soma Prime"}`,
		},
	})
	if !strings.Contains(content, "not obtainable") {
		t.Fatalf("unexpected unreleased result %q", content)
	}
}

func TestRivenRulesPresent(t *testing.T) {
	a := &Agent{
		MaxChars: 2000,
		Profile:  &config.Profile{Game: config.GameConfig{Name: "warframe"}},
		Rivens:   &fakeRivens{},
	}
	prompt := a.systemPrompt(Request{Prompt: "test", Now: time.Now()})
	for _, want := range []string{
		"Riven rules:",
		"grade_riven",
		"22 October 2026",
		"every option",
		"keep it and stop there",
		"Only discuss locking",
		"Rolls & Resources sheet in full",
		"more than one opinion",
		"compensate",
		"priority order",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt is missing %q", want)
		}
	}
	if strings.Contains(prompt, "lock a stat as soon as it is good") {
		t.Fatal("prompt still tells the model to lock a finished roll")
	}
}

func TestRivenRulesWithoutService(t *testing.T) {
	a := &Agent{MaxChars: 2000, Profile: &config.Profile{Game: config.GameConfig{Name: "warframe"}}}
	prompt := a.systemPrompt(Request{Prompt: "test", Now: time.Now()})
	if !strings.Contains(prompt, "unavailable") {
		t.Fatal("prompt should say riven tools are unavailable without the service")
	}
	for _, forbidden := range []string{"call riven_picks", "call grade_riven"} {
		if strings.Contains(prompt, forbidden) {
			t.Fatalf("prompt should not tell the model to call unavailable tools: %q", forbidden)
		}
	}
}

func TestRivenToolErrorIsJSON(t *testing.T) {
	a := &Agent{Rivens: &fakeRivens{}}
	content, _ := a.runTool(context.Background(), Request{}, llm.ToolCall{
		Function: llm.ToolCallFunction{Name: "grade_riven", Arguments: `{"weapon":"","stats":[]}`},
	})
	var payload map[string]any
	if err := json.Unmarshal([]byte(content), &payload); err != nil {
		t.Fatalf("tool error is not JSON: %q", content)
	}
	if payload["error"] == nil {
		t.Fatalf("tool error is missing its message: %q", content)
	}
}
