package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/llm"
)

type fakeSearcher struct {
	factCalls     int
	guidanceCalls int
	pageCalls     int
	lastQuery     string
	build         bool
}

func (f *fakeSearcher) SearchFacts(_ context.Context, query, _ string, _ int) (SearchResult, error) {
	f.factCalls++
	f.lastQuery = query
	return SearchResult{Facts: []kb.Chunk{{
		Title:    "Serration",
		URL:      "https://wiki.warframe.com/w/Serration",
		FactType: "items",
		Heading:  "Serration > Stats",
		Text:     "Serration adds 165% base damage to rifles.",
	}}}, nil
}

func (f *fakeSearcher) SearchGuidance(_ context.Context, _, _ string, _ int) (SearchResult, error) {
	f.guidanceCalls++
	return SearchResult{Guidance: []kb.Guidance{{
		Title:    "Modding Weapons",
		SourceID: "clan",
		Text:     "Start with one base damage mod on a rifle.",
		Build:    f.build,
	}}}, nil
}

func (f *fakeSearcher) Page(_ context.Context, title, _ string) ([]kb.Chunk, error) {
	f.pageCalls++
	return []kb.Chunk{{
		Title:    title,
		URL:      "https://wiki.warframe.com/w/" + strings.ReplaceAll(title, " ", "_"),
		FactType: "items",
		Heading:  title + " > Overview",
		Text:     "The full page text.",
	}}, nil
}

func TestModelRetrievalSearchesBeforeAnswering(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		switch calls {
		case 1:
			// The model answers from memory. The agent must send it back to
			// search before accepting a game fact.
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Serration is a damage mod."},"finish_reason":"stop"}]}`)
		case 2:
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"search_facts","arguments":"{\"query\":\"Serration\"}"}}]},"finish_reason":"tool_calls"}]}`)
		default:
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Serration adds [165% base damage](https://wiki.warframe.com/w/Serration) to rifles."},"finish_reason":"stop"}]}`)
		}
	}))
	defer server.Close()

	searcher := &fakeSearcher{}
	a := &Agent{
		Client:    &llm.ChatClient{APIKey: "test", Model: "test", BaseURL: server.URL},
		MaxChars:  4000,
		MaxRounds: 4,
		Searcher:  searcher,
	}
	resp, err := a.Ask(context.Background(), Request{
		Prompt:         "What does Serration do?",
		FactType:       "items",
		CollectSources: true,
		Now:            time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if searcher.factCalls < 1 {
		t.Fatalf("expected a fact search, got %d", searcher.factCalls)
	}
	if !strings.Contains(resp.Text, "https://wiki.warframe.com/w/Serration") {
		t.Fatalf("searched source was not citation-allowed: %q", resp.Text)
	}
	if !resp.Searched {
		t.Fatal("response did not record the search")
	}
	if len(resp.Sources) != 1 || resp.Sources[0] != "Serration" {
		t.Fatalf("response sources = %v, want [Serration]", resp.Sources)
	}
	if len(resp.Retrieved) == 0 {
		t.Fatal("response did not record retrieved text")
	}
	var event *ToolEvent
	for i := range resp.ToolEvents {
		if resp.ToolEvents[i].Name == "search_facts" {
			event = &resp.ToolEvents[i]
		}
	}
	if event == nil {
		t.Fatal("response did not record the search tool event")
	}
	if event.Query != "Serration" || event.Facts != 1 || len(event.Sources) != 1 || event.Sources[0].Title != "Serration" {
		t.Fatalf("tool event = %+v", event)
	}
}

func TestModelRetrievalNudgesForGuidance(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		switch calls {
		case 1:
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Serration adds damage."},"finish_reason":"stop"}]}`)
		case 2:
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"search_facts","arguments":"{\"query\":\"Serration\"}"}}]},"finish_reason":"tool_calls"}]}`)
		case 3:
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Serration adds damage."},"finish_reason":"stop"}]}`)
		case 4:
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_2","type":"function","function":{"name":"search_guidance","arguments":"{\"query\":\"how to mod a rifle\"}"}}]},"finish_reason":"tool_calls"}]}`)
		default:
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Start with one base damage mod."},"finish_reason":"stop"}]}`)
		}
	}))
	defer server.Close()

	searcher := &fakeSearcher{}
	a := &Agent{
		Client:    &llm.ChatClient{APIKey: "test", Model: "test", BaseURL: server.URL},
		MaxChars:  4000,
		MaxRounds: 6,
		Searcher:  searcher,
	}
	_, err := a.Ask(context.Background(), Request{
		Prompt:            "How should I mod a rifle?",
		FactType:          "builds",
		GuidanceSuggested: true,
		Now:               time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if searcher.guidanceCalls < 1 {
		t.Fatalf("expected the advice nudge to run a guidance search, got %d", searcher.guidanceCalls)
	}
}

func TestModelRetrievalAllowsGuidanceSearch(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"search_guidance","arguments":"{\"query\":\"how to mod a rifle\"}"}}]},"finish_reason":"tool_calls"}]}`)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Start with one base damage mod."},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	searcher := &fakeSearcher{}
	a := &Agent{
		Client:   &llm.ChatClient{APIKey: "test", Model: "test", BaseURL: server.URL},
		MaxChars: 4000,
		Searcher: searcher,
	}
	resp, err := a.Ask(context.Background(), Request{
		Prompt:   "How should I mod a rifle?",
		FactType: "builds",
		Now:      time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if searcher.guidanceCalls < 1 {
		t.Fatalf("expected a guidance search, got %d", searcher.guidanceCalls)
	}
	if strings.TrimSpace(resp.Text) == "" {
		t.Fatal("guidance search produced no answer")
	}
}

func TestGuidanceBuildNoteRequiresBuildIntent(t *testing.T) {
	searcher := &fakeSearcher{build: true}
	a := &Agent{Searcher: searcher}

	factContent, _, _ := a.runSearchWithMeta(context.Background(), Request{
		Prompt: "what does the umbral set bonus do",
	}, "guidance", `{"query":"umbral set bonus"}`)
	var fact struct {
		Note string `json:"note"`
	}
	if err := json.Unmarshal([]byte(factContent), &fact); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fact.Note, "not evidence for a mechanic") {
		t.Fatalf("fact guidance note = %q, want the no-build note", fact.Note)
	}

	adviceContent, _, _ := a.runSearchWithMeta(context.Background(), Request{
		Prompt:            "how should I mod a rifle",
		GuidanceSuggested: true,
	}, "guidance", `{"query":"how to mod a rifle"}`)
	var advice struct {
		Note string `json:"note"`
	}
	if err := json.Unmarshal([]byte(adviceContent), &advice); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(advice.Note, "Give its mods") {
		t.Fatalf("advice guidance note = %q, want the build note", advice.Note)
	}

	statContent, _, _ := a.runSearchWithMeta(context.Background(), Request{
		Prompt:            "base damage of Phantasma?",
		GuidanceSuggested: true,
	}, "guidance", `{"query":"base damage of Phantasma"}`)
	var stat struct {
		Note string `json:"note"`
	}
	if err := json.Unmarshal([]byte(statContent), &stat); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stat.Note, "Give its mods") {
		t.Fatalf("stat guidance note = %q, must not push a build", stat.Note)
	}
}

func TestReadPageToolReturnsPage(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		switch calls {
		case 1:
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"search_facts","arguments":"{\"query\":\"Serration\"}"}}]},"finish_reason":"tool_calls"}]}`)
		case 2:
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_2","type":"function","function":{"name":"read_page","arguments":"{\"title\":\"Serration\"}"}}]},"finish_reason":"tool_calls"}]}`)
		default:
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Serration adds base damage."},"finish_reason":"stop"}]}`)
		}
	}))
	defer server.Close()

	searcher := &fakeSearcher{}
	a := &Agent{
		Client:   &llm.ChatClient{APIKey: "test", Model: "test", BaseURL: server.URL},
		MaxChars: 4000,
		Searcher: searcher,
	}
	resp, err := a.Ask(context.Background(), Request{
		Prompt:   "Tell me about Serration.",
		FactType: "items",
		Now:      time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if searcher.pageCalls != 1 {
		t.Fatalf("expected one page read, got %d", searcher.pageCalls)
	}
	if !strings.Contains(resp.Text, "base damage") {
		t.Fatalf("unexpected answer: %q", resp.Text)
	}
}

func TestModelRetrievalRefusesWithoutSearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Serration is a damage mod."},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	a := &Agent{
		Client:    &llm.ChatClient{APIKey: "test", Model: "test", BaseURL: server.URL},
		MaxChars:  4000,
		MaxRounds: 3,
		Searcher:  &fakeSearcher{},
	}
	resp, err := a.Ask(context.Background(), Request{
		Prompt:   "What does Serration do?",
		FactType: "items",
		Now:      time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !resp.Refused || resp.RefusalReason != "no-search" {
		t.Fatalf("expected a no-search refusal, got refused=%v reason=%q text=%q", resp.Refused, resp.RefusalReason, resp.Text)
	}
}

func TestSearchToolsAreAlwaysAvailable(t *testing.T) {
	searcher := &fakeSearcher{}
	a := &Agent{Searcher: searcher, MaxChars: 4000}
	if tools := a.tools(Request{}); !containsTool(tools, "search_facts") {
		t.Fatal("search_facts should always be offered")
	}
}

func TestModelRetrievalPromptTellsTheModelToSearch(t *testing.T) {
	a := &Agent{
		Searcher: &fakeSearcher{},
		MaxChars: 4000,
		Profile:  nil,
	}
	prompt := a.systemPrompt(Request{Prompt: "What does Serration do?", Now: time.Now()})
	for _, want := range []string{
		"knowledge base is not preloaded",
		"call search_facts",
		"search_guidance",
		"read_page",
		"Answer the question that was asked, then stop",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt is missing %q", want)
		}
	}
}

func TestSearchToolRejectsEmptyQuery(t *testing.T) {
	a := &Agent{Searcher: &fakeSearcher{}, MaxChars: 4000}
	content, _ := a.runTool(context.Background(), Request{FactType: "items"}, llm.ToolCall{
		Function: llm.ToolCallFunction{Name: "search_facts", Arguments: `{"query":""}`},
	})
	if !toolFailed(content) {
		t.Fatalf("expected an error result, got %q", content)
	}
}

func containsTool(tools []llm.Tool, name string) bool {
	for _, tool := range tools {
		if tool.Function != nil && tool.Function.Name == name {
			return true
		}
	}
	return false
}

type countingNewswire struct {
	calls int
}

func (f *countingNewswire) SearchNewswire(_ context.Context, _, _ string, _ int) ([]kb.NewswireHit, error) {
	f.calls++
	return []kb.NewswireHit{{
		Title:   "Update 36: Jade Shadows",
		Kind:    "updates",
		Heading: "Update 36: Jade Shadows > What's In The Update",
		Text:    "New Warframe: Jade.",
		URL:     "https://wiki.warframe.com/w/Update_36",
	}}, nil
}

func TestNewswireSearchCountsAsRetrieval(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"search_newswire","arguments":"{\"query\":\"Jade Shadows\"}"}}]},"finish_reason":"tool_calls"}]}`)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"Update 36 added [Jade](https://wiki.warframe.com/w/Update_36)."},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()

	news := &countingNewswire{}
	a := &Agent{
		Client:   &llm.ChatClient{APIKey: "test", Model: "test", BaseURL: server.URL},
		MaxChars: 4000,
		Newswire: news,
	}
	resp, err := a.Ask(context.Background(), Request{
		Prompt:   "What changed in Update 36: Jade Shadows?",
		FactType: "mechanics",
		Now:      time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Refused {
		t.Fatalf("newswire answer was refused: %+v", resp)
	}
	if !resp.Searched {
		t.Fatal("a newswire search should count as a search")
	}
	if news.calls != 1 {
		t.Fatalf("newswire calls = %d", news.calls)
	}
	var event *ToolEvent
	for i := range resp.ToolEvents {
		if resp.ToolEvents[i].Name == "search_newswire" {
			event = &resp.ToolEvents[i]
		}
	}
	if event == nil || event.Lane != "newswire" || len(event.Sources) != 1 {
		t.Fatalf("tool event = %+v", event)
	}
	if event.Sources[0].Title != "Update 36: Jade Shadows" {
		t.Fatalf("source = %+v", event.Sources[0])
	}
	if !strings.Contains(resp.Text, "https://wiki.warframe.com/w/Update_36") {
		t.Fatalf("newswire link was stripped: %q", resp.Text)
	}
}

func TestEverySearchToolIsRegistered(t *testing.T) {
	a := &Agent{Searcher: &fakeSearcher{}, Newswire: &countingNewswire{}}
	for _, tool := range a.tools(Request{Prompt: "What changed in Update 36: Jade Shadows?"}) {
		name := tool.Function.Name
		if strings.HasPrefix(name, "search_") && !isRetrievalTool(name) {
			t.Fatalf("%s is offered as a search tool but is not registered as retrieval", name)
		}
	}
	for _, name := range []string{"search_facts", "search_guidance", "search_newswire"} {
		if !isRetrievalTool(name) {
			t.Fatalf("%s is not registered as retrieval", name)
		}
	}
}
