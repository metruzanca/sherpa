package kb

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSearchDevstreamsEarliestFirst(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	if err := store.UpsertSource(ctx, SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki"}); err != nil {
		t.Fatal(err)
	}
	insert := func(title, overview, heading, text string) {
		doc := Document{
			SourceID: "wiki", ExternalID: title, Title: title,
			ContentHash: title, FactType: "mechanics",
		}
		chunks := []ChunkInput{
			{Heading: title + " > Overview", Text: overview, ContentHash: title + "-overview"},
			{Heading: heading, Text: text, ContentHash: heading},
		}
		if _, err := store.UpsertDocument(ctx, doc, chunks, [][]float32{{1, 0, 0}, {1, 0, 0}}); err != nil {
			t.Fatal(err)
		}
	}
	insert("Devstream 10", "Devstream #10 aired on March 1, 2023.", "Devstream 10 > Vor Rework", "We showed the Vor rework.")
	insert("Devstream 20", "Devstream #20 aired on April 1, 2024.", "Devstream 20 > Vor Rework", "More Vor rework follow-up.")
	insert("Serration", "Serration adds base damage.", "Serration > Stats", "Vor rework is not here.")

	hits, err := store.SearchDevstreams(ctx, "vor rework", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("expected two streams, got %d: %#v", len(hits), hits)
	}
	if hits[0].Stream != "Devstream 10" || hits[0].Date != "March 1, 2023" {
		t.Fatalf("unexpected first hit: %#v", hits[0])
	}
	if hits[1].Stream != "Devstream 20" {
		t.Fatalf("unexpected second hit: %#v", hits[1])
	}

	hits, err = store.SearchDevstreams(ctx, "nothing matches", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("expected no hits, got %#v", hits)
	}
}
