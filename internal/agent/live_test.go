package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/config"
	"github.com/metruzanca/sherpa/internal/llm"
	"github.com/metruzanca/sherpa/internal/worldstate"
)

type fakeVendorQuerier struct{}

func (fakeVendorQuerier) Vendor(ctx context.Context, vendor, item, platform string, now time.Time) (worldstate.VendorResult, error) {
	return worldstate.VendorResult{
		Name: vendor,
		URL:  "https://wiki.warframe.com/w/Eleanor",
		Offerings: []worldstate.Offering{{
			Name:     "Elemental Vice",
			Cost:     []worldstate.Cost{{Currency: "Standing", Amount: 50000}},
			RankName: "Pizza Party",
		}},
		Total:    1,
		Returned: 1,
	}, nil
}

type fakeWorldStateQuerier struct{}

func (fakeWorldStateQuerier) WorldState(ctx context.Context, topic, query, platform string, now time.Time) (worldstate.StateResult, error) {
	return worldstate.StateResult{
		Topic:     topic,
		Platform:  platform,
		FetchedAt: "2026-12-04T22:00:00Z",
		Data:      map[string]any{"state": "day", "time_left": "44m"},
	}, nil
}

func TestRunVendorTool(t *testing.T) {
	a := &Agent{Vendors: fakeVendorQuerier{}}
	content, urls := a.runTool(context.Background(), Request{Now: time.Now()}, llm.ToolCall{
		Function: llm.ToolCallFunction{
			Name:      "get_vendor",
			Arguments: `{"vendor":"Eleanor","item":"Elemental Vice"}`,
		},
	})
	if !strings.Contains(content, `"amount":50000`) || !strings.Contains(content, "Pizza Party") {
		t.Fatalf("unexpected vendor result %q", content)
	}
	if len(urls) != 1 || urls[0] != "https://wiki.warframe.com/w/Eleanor" {
		t.Fatalf("unexpected allowed URLs %v", urls)
	}
}

func TestRunVendorToolRequiresVendor(t *testing.T) {
	a := &Agent{Vendors: fakeVendorQuerier{}}
	content, _ := a.runTool(context.Background(), Request{}, llm.ToolCall{
		Function: llm.ToolCallFunction{Name: "get_vendor", Arguments: `{}`},
	})
	if !strings.Contains(content, `"error"`) {
		t.Fatalf("expected an error, got %q", content)
	}
}

func TestRunWorldStateTool(t *testing.T) {
	a := &Agent{Worldstate: fakeWorldStateQuerier{}}
	content, urls := a.runTool(context.Background(), Request{Now: time.Now()}, llm.ToolCall{
		Function: llm.ToolCallFunction{
			Name:      "get_world_state",
			Arguments: `{"topic":"cetus","platform":"pc"}`,
		},
	})
	if !strings.Contains(content, `"state":"day"`) || !strings.Contains(content, `"topic":"cetus"`) {
		t.Fatalf("unexpected world state result %q", content)
	}
	if len(urls) != 0 {
		t.Fatalf("world state should not add links: %v", urls)
	}
}

func TestRunWorldStateToolRequiresTopic(t *testing.T) {
	a := &Agent{Worldstate: fakeWorldStateQuerier{}}
	content, _ := a.runTool(context.Background(), Request{}, llm.ToolCall{
		Function: llm.ToolCallFunction{Name: "get_world_state", Arguments: `{}`},
	})
	if !strings.Contains(content, `"error"`) {
		t.Fatalf("expected an error, got %q", content)
	}
}

func TestLiveRulesGated(t *testing.T) {
	a := &Agent{
		MaxChars: 2000,
		Profile:  &config.Profile{Game: config.GameConfig{Name: "warframe"}},
	}
	prompt := a.systemPrompt(Request{Prompt: "test", Now: time.Now()})
	if strings.Contains(prompt, "Live state rules:") || strings.Contains(prompt, "Vendor rules:") {
		t.Fatalf("live rules should be gated off: %q", prompt)
	}

	a.Vendors = fakeVendorQuerier{}
	a.Worldstate = fakeWorldStateQuerier{}
	prompt = a.systemPrompt(Request{Prompt: "test", Now: time.Now()})
	for _, want := range []string{"Live state rules:", "Vendor rules:", "get_world_state", "get_vendor", "not proof of current stock", "Do not convert those to platinum"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("live rules are missing %q", want)
		}
	}
	for _, banned := range []string{"Vendor prices are in platinum", "Vendor prices are in the vendor's currency: platinum"} {
		if strings.Contains(prompt, banned) {
			t.Fatalf("live rules still say %q", banned)
		}
	}
}

func TestVendorToolSchema(t *testing.T) {
	tool := vendorTool()
	if tool.Function == nil || tool.Function.Name != "get_vendor" {
		t.Fatal("vendor tool schema is missing")
	}
	state := worldStateTool()
	if state.Function == nil || state.Function.Name != "get_world_state" {
		t.Fatal("world state tool schema is missing")
	}
}
