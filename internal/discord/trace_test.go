package discord

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/metruzanca/sherpa/internal/diagnose"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/retrieve"
)

func TestIsTraceReaction(t *testing.T) {
	if !isTraceReaction(&discordgo.Emoji{Name: traceEmoji}) {
		t.Fatal("expected the unicode question mark to match")
	}
	if isTraceReaction(&discordgo.Emoji{ID: "123", Name: traceEmoji}) {
		t.Fatal("a custom emoji with the same name must not match")
	}
	if isTraceReaction(&discordgo.Emoji{Name: "x"}) {
		t.Fatal("an unrelated emoji must not match")
	}
	if isTraceReaction(nil) {
		t.Fatal("a nil emoji must not match")
	}
}

func TestTraceEmbedKeepsWithinLimits(t *testing.T) {
	looked := make([]string, 0, 200)
	subjects := make([]diagnose.Subject, 0, 200)
	for i := 0; i < 200; i++ {
		looked = append(looked, strings.Repeat("x", 40))
		subjects = append(subjects, diagnose.Subject{Name: strings.Repeat("s", 40)})
	}
	record := traceRecord{
		Question: strings.Repeat("q", 600),
		Query:    strings.Repeat("e", 600),
		FactType: "items",
		Subjects: subjects,
		Trace: &retrieve.Trace{
			Guidance: []retrieve.TraceHit{
				{Title: strings.Repeat("g", 80), Heading: strings.Repeat("h", 80), Relevance: 0.02},
			},
			Facts: []retrieve.TraceHit{
				{Title: strings.Repeat("f", 80), Heading: strings.Repeat("h", 80), Score: 0.03},
			},
		},
		Warnings: []string{strings.Repeat("w", 400)},
		Verdict: diagnose.Verdict{
			Sentence: "The corpus covers Serration.",
			Looked:   looked,
			Missing:  []string{"Vinquibus"},
			Next:     "Compare the answer with the source below.",
			Source: &diagnose.Source{
				Title:   "Serration",
				Heading: "Stats",
				URL:     "https://wiki.warframe.com/w/Serration",
				Excerpt: strings.Repeat("e", 400),
				Used:    true,
			},
		},
	}
	embed := traceEmbed(record, true)
	if embed.Title != traceTitle {
		t.Fatalf("title = %q", embed.Title)
	}
	if embed.Footer == nil || !strings.Contains(embed.Footer.Text, "Debugging aid") {
		t.Fatalf("footer = %#v", embed.Footer)
	}
	if embedSize(embed) > 5900 {
		t.Fatalf("embed is too large: %d", embedSize(embed))
	}
	for _, field := range embed.Fields {
		if len([]rune(field.Value)) > 1024 {
			t.Fatalf("field %q is too long: %d", field.Name, len([]rune(field.Value)))
		}
	}
}

func TestTraceEmbedShowsSource(t *testing.T) {
	record := traceRecord{
		Verdict: diagnose.Verdict{
			Stage:    diagnose.Cited,
			Sentence: "The answer used Serration.",
			Next:     "Compare the answer with the source below.",
			Source: &diagnose.Source{
				Title:   "Serration",
				Heading: "Serration > Stats",
				URL:     "https://wiki.warframe.com/w/Serration",
				Excerpt: "Serration adds base damage to rifles.",
				Used:    true,
			},
		},
	}
	embed := traceEmbed(record, false)
	var source *discordgo.MessageEmbedField
	for _, field := range embed.Fields {
		if field.Name == "Source" {
			source = field
		}
	}
	if source == nil {
		t.Fatal("expected a Source field")
	}
	if !strings.Contains(source.Value, "wiki.warframe.com") || !strings.Contains(source.Value, "base damage") {
		t.Fatalf("source field = %q", source.Value)
	}
	if !strings.Contains(embed.Footer.Text, "Replay") {
		t.Fatalf("footer = %q", embed.Footer.Text)
	}
}

func TestTraceEmbedShowsModelTools(t *testing.T) {
	record := traceRecord{
		Question: "What does Serration do?",
		FactType: "items",
		Model:    true,
		Tools: []traceTool{{
			Name:       "search_facts",
			Round:      0,
			DurationMS: 120,
			Query:      "Serration",
			Lane:       "facts",
			Facts:      1,
			Sources:    []string{"Serration"},
		}},
		Verdict: diagnose.Verdict{Sentence: "The corpus covers Serration."},
	}
	embed := traceEmbed(record, true)
	var tools, run string
	for _, field := range embed.Fields {
		switch field.Name {
		case "Tools":
			tools = field.Value
		case "Run":
			run = field.Value
		}
	}
	if !strings.Contains(tools, "search_facts") || !strings.Contains(tools, "Serration") {
		t.Fatalf("tools field = %q", tools)
	}
	if !strings.Contains(run, "mode=model") {
		t.Fatalf("run field = %q", run)
	}
}

func TestReplaySubjects(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki"}); err != nil {
		t.Fatal(err)
	}
	doc := kb.Document{
		SourceID: "wiki", ExternalID: "serration", Title: "Serration",
		URL: "https://wiki.warframe.com/w/Serration", ContentHash: "hash", FactType: "items",
	}
	chunks := []kb.ChunkInput{{Heading: "Serration > Stats", Text: "Serration adds base damage.", ContentHash: "c"}}
	if _, err := store.UpsertDocument(ctx, doc, chunks, [][]float32{{1, 0, 0}}); err != nil {
		t.Fatal(err)
	}

	bot := &Bot{Store: store}
	trace := &retrieve.Trace{
		Mentioned: []string{"Serration", "Vinquibus"},
		Items:     []string{"Soma Prime"},
	}
	result := retrieve.Result{
		Facts: []kb.Chunk{{
			Title:   "Serration",
			Heading: "Serration > Stats",
			Text:    "Serration adds base damage.",
			URL:     "https://wiki.warframe.com/w/Serration",
		}},
		Items: []kb.Item{{
			Name:    "Soma Prime",
			WikiURL: "https://wiki.warframe.com/w/Soma_Prime",
		}},
	}
	subjects := bot.replaySubjects(ctx, trace, result)
	if len(subjects) != 3 {
		t.Fatalf("subjects = %#v", subjects)
	}
	byName := make(map[string]diagnose.Subject, len(subjects))
	for _, subject := range subjects {
		byName[subject.Name] = subject
	}
	if !byName["Serration"].InCorpus || !byName["Serration"].Retrieved {
		t.Fatalf("Serration = %#v", byName["Serration"])
	}
	if byName["Serration"].Excerpt == "" {
		t.Fatalf("expected a source excerpt, got %#v", byName["Serration"])
	}
	if byName["Vinquibus"].InCorpus {
		t.Fatalf("Vinquibus = %#v", byName["Vinquibus"])
	}
	if !byName["Soma Prime"].InCorpus || !byName["Soma Prime"].Retrieved {
		t.Fatalf("Soma Prime = %#v", byName["Soma Prime"])
	}
}

func TestSubjectsFromRetrievalNeedsNoStore(t *testing.T) {
	trace := &retrieve.Trace{Mentioned: []string{"Serration"}}
	result := retrieve.Result{
		Facts: []kb.Chunk{{
			Title:   "Serration",
			Heading: "Serration > Stats",
			Text:    "Serration adds base damage.",
			URL:     "https://wiki.warframe.com/w/Serration",
		}},
	}
	subjects := subjectsFromRetrieval(trace, result)
	if len(subjects) != 1 || !subjects[0].InCorpus || !subjects[0].Retrieved {
		t.Fatalf("subjects = %#v", subjects)
	}
}
