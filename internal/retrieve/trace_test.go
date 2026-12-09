package retrieve

import (
	"context"
	"testing"

	"github.com/metruzanca/sherpa/internal/kb"
)

func TestIdentifyTraceRecordsSubjects(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "serration", URL: "https://wiki.warframe.com/w/Serration",
		Title: "Serration", ContentHash: "wiki-1", FactType: "items", Role: "facts",
	}, []kb.ChunkInput{
		{Heading: "Serration > Stats", Text: "Serration adds base damage to rifles."},
	})

	engine := New(store, fakeEmbedder{}, Config{FactLimit: 4})
	trace := &Trace{}
	if _, err := engine.Identify(ctx, "What does Serration do?", "items", trace); err != nil {
		t.Fatal(err)
	}

	if trace.Query != "What does Serration do?" {
		t.Fatalf("query = %q", trace.Query)
	}
	if trace.UseGuidance {
		t.Fatal("a pointed question should not use the guidance lane")
	}
	found := false
	for _, title := range trace.Mentioned {
		if title == "Serration" {
			found = true
		}
	}
	if !found {
		t.Fatalf("mentioned titles = %#v", trace.Mentioned)
	}
}

func TestSearchWithoutTraceStillWorks(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "serration", Title: "Serration",
		ContentHash: "wiki-1", FactType: "items", Role: "facts",
	}, []kb.ChunkInput{{Heading: "Serration > Stats", Text: "Serration adds base damage."}})

	engine := New(store, fakeEmbedder{}, Config{})
	if _, err := engine.SearchFacts(ctx, "what does Serration do", "items", 0); err != nil {
		t.Fatal(err)
	}
}
