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
	for i := 0; i < 200; i++ {
		looked = append(looked, strings.Repeat("x", 40))
	}
	embed := traceEmbed(diagnose.Verdict{
		Sentence: "The corpus covers Serration.",
		Looked:   looked,
		Missing:  []string{"Vinquibus"},
		Next:     "Check the prompt.",
	})
	if embed.Title != traceTitle {
		t.Fatalf("title = %q", embed.Title)
	}
	if embed.Footer == nil || embed.Footer.Text == "" {
		t.Fatal("expected a footer")
	}
	for _, field := range embed.Fields {
		if len([]rune(field.Value)) > 1024 {
			t.Fatalf("field %q is too long: %d", field.Name, len([]rune(field.Value)))
		}
	}
}

func TestTraceSubjects(t *testing.T) {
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
			Title: "Serration",
			URL:   "https://wiki.warframe.com/w/Serration",
		}},
		Items: []kb.Item{{
			Name:    "Soma Prime",
			WikiURL: "https://wiki.warframe.com/w/Soma_Prime",
		}},
	}
	subjects := bot.traceSubjects(ctx, trace, result)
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
	if byName["Vinquibus"].InCorpus {
		t.Fatalf("Vinquibus = %#v", byName["Vinquibus"])
	}
	if !byName["Soma Prime"].InCorpus || !byName["Soma Prime"].Retrieved {
		t.Fatalf("Soma Prime = %#v", byName["Soma Prime"])
	}
}
