package kb

import (
	"context"
	"path/filepath"
	"testing"
)

func newswireTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ctx := context.Background()
	if err := store.UpsertSource(ctx, SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "news"}); err != nil {
		t.Fatal(err)
	}
	return store
}

func insertNewswireDoc(t *testing.T, store *Store, title, overview, heading, text string) {
	t.Helper()
	ctx := context.Background()
	doc := Document{
		SourceID: "wiki", ExternalID: title, Title: title,
		ContentHash: title, FactType: "news", Role: "news",
	}
	chunks := []ChunkInput{
		{Heading: title + " > Overview", Text: overview, ContentHash: title + "-overview"},
		{Heading: heading, Text: text, ContentHash: heading},
	}
	if _, err := store.UpsertDocument(ctx, doc, chunks, [][]float32{{1, 0, 0}, {1, 0, 0}}); err != nil {
		t.Fatal(err)
	}
}

func TestSearchNewswireDevstreamsEarliestFirst(t *testing.T) {
	store := newswireTestStore(t)
	insertNewswireDoc(t, store, "Devstream 10", "Devstream #10 aired on March 1, 2023.", "Devstream 10 > Vor Rework", "We showed the Vor rework.")
	insertNewswireDoc(t, store, "Devstream 20", "Devstream #20 aired on April 1, 2024.", "Devstream 20 > Vor Rework", "More Vor rework follow-up.")

	hits, err := store.SearchNewswire(context.Background(), "vor rework", "devstreams", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("expected two streams, got %d: %#v", len(hits), hits)
	}
	if hits[0].Title != "Devstream 10" || hits[0].Date != "March 1, 2023" {
		t.Fatalf("unexpected first hit: %#v", hits[0])
	}
	if hits[1].Title != "Devstream 20" {
		t.Fatalf("unexpected second hit: %#v", hits[1])
	}
}

func TestSearchNewswireUpdates(t *testing.T) {
	store := newswireTestStore(t)
	insertNewswireDoc(t, store, "Update 36: Jade Shadows", "Update 36: Jade Shadows is a WARFRAME update released in 12th June 2024.", "Update 36: Jade Shadows > What's In The Update", "New Warframe: Jade. New weapons and a quest.")

	hits, err := store.SearchNewswire(context.Background(), "Jade Shadows", "updates", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("expected one update, got %d: %#v", len(hits), hits)
	}
	if hits[0].Title != "Update 36: Jade Shadows" || hits[0].Kind != "update" || hits[0].Number != 36 {
		t.Fatalf("unexpected update hit: %#v", hits[0])
	}
	if hits[0].Date != "12th June 2024" {
		t.Fatalf("unexpected update date: %q", hits[0].Date)
	}
}

func TestSearchNewswireDevshortsLatest(t *testing.T) {
	store := newswireTestStore(t)
	insertNewswireDoc(t, store, "Devshort 122", "Devshort 122 stream went live November 3.", "Devshort 122 > Key Points", "A short look at cosmetics.")
	insertNewswireDoc(t, store, "Devshort 123", "Devshort 123 stream went live November 10th.", "Devshort 123 > Key Points", "Kuva and Tau were discussed.")

	hits, err := store.SearchNewswire(context.Background(), "latest Devshort", "devshorts", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Title != "Devshort 123" {
		t.Fatalf("latest Devshort should be 123, got %#v", hits)
	}
}

func TestSearchNewswireIgnoresFacts(t *testing.T) {
	store := newswireTestStore(t)
	ctx := context.Background()
	doc := Document{
		SourceID: "wiki", ExternalID: "Serration", Title: "Serration",
		ContentHash: "Serration", FactType: "mechanics", Role: "facts",
	}
	chunks := []ChunkInput{{Heading: "Serration > Overview", Text: "Vor rework is not here.", ContentHash: "Serration-overview"}}
	if _, err := store.UpsertDocument(ctx, doc, chunks, [][]float32{{1, 0, 0}}); err != nil {
		t.Fatal(err)
	}

	hits, err := store.SearchNewswire(ctx, "vor rework", "", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("facts documents must not reach the newswire, got %#v", hits)
	}
}

func TestNewswireNumber(t *testing.T) {
	cases := map[string]int{
		"Update 36: Jade Shadows": 36,
		"Update 9: Vor's Revenge": 9,
		"Devstream 186":           186,
		"Home Devstream 4":        4,
		"Devshort 123":            123,
		"Serration":               0,
	}
	for title, want := range cases {
		if got := newswireNumber(title); got != want {
			t.Errorf("newswireNumber(%q) = %d, want %d", title, got, want)
		}
	}
}
