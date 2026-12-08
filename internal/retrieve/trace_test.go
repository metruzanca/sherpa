package retrieve

import (
	"context"
	"testing"

	"github.com/metruzanca/sherpa/internal/kb"
)

func TestRetrieveTraceRecordsLanes(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "clan", Name: "Clan", Kind: "curated_markdown", Role: "guidance"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "serration", URL: "https://wiki.warframe.com/w/Serration",
		Title: "Serration", ContentHash: "wiki-1", FactType: "items", Role: "facts",
	}, []kb.ChunkInput{
		{Heading: "Serration > Stats", Text: "Serration adds base damage to rifles and is additive with other base damage mods."},
	})
	insertDoc(t, store, kb.Document{
		SourceID: "clan", ExternalID: "modding-weapons", Title: "Modding Weapons",
		ContentHash: "guide-1", FactType: "builds", Role: "guidance", Priority: 10,
	}, []kb.ChunkInput{
		{Heading: "Modding Weapons > Start", Text: "Start with one base damage mod on a rifle, then add elemental damage."},
	})

	engine := New(store, fakeEmbedder{}, Config{GuidanceLimit: 2, FactLimit: 4, GuidanceMaxChars: 5000})
	trace := &Trace{}
	if _, err := engine.Retrieve(ctx, Options{
		Query:    "how should I mod a rifle",
		FactType: "builds",
		Trace:    trace,
	}); err != nil {
		t.Fatal(err)
	}

	if trace.Query != "how should I mod a rifle" {
		t.Fatalf("query = %q", trace.Query)
	}
	if !trace.UseGuidance {
		t.Fatal("expected the guidance lane to run")
	}
	if !trace.Embedded {
		t.Fatal("expected the query to be embedded")
	}
	if trace.FactQuery == "" {
		t.Fatal("expected the fact query to be recorded")
	}
	if len(trace.Guidance) == 0 || trace.Guidance[0].Title != "Modding Weapons" {
		t.Fatalf("guidance trace = %#v", trace.Guidance)
	}
	if len(trace.Facts) == 0 || trace.Facts[0].Title != "Serration" {
		t.Fatalf("fact trace = %#v", trace.Facts)
	}
	if trace.Weak {
		t.Fatal("expected a confident trace")
	}
}

func TestRetrieveWithoutTraceStillWorks(t *testing.T) {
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
	if _, err := engine.Retrieve(ctx, Options{Query: "what does Serration do", FactType: "items"}); err != nil {
		t.Fatal(err)
	}
}
