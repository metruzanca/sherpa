package kb

import (
	"context"
	"path/filepath"
	"testing"
)

func TestCorpusCovers(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.UpsertSource(ctx, SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki"}); err != nil {
		t.Fatal(err)
	}
	doc := Document{
		SourceID:    "wiki",
		ExternalID:  "serration",
		URL:         "https://wiki.warframe.com/w/Serration",
		Title:       "Serration",
		ContentHash: "hash",
		FactType:    "items",
	}
	chunks := []ChunkInput{{
		Heading:     "Serration > Stats",
		Text:        "Serration adds base damage to rifles.",
		ContentHash: "chunk",
	}}
	if _, err := store.UpsertDocument(ctx, doc, chunks, [][]float32{{1, 0, 0}}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		term string
		want bool
	}{
		{"Serration", true},
		{"serration", true},
		{"base damage", true},
		{"rifles", true},
		{"Vinquibus", false},
		{"", false},
	}
	for _, tc := range cases {
		got, err := store.CorpusCovers(ctx, tc.term)
		if err != nil {
			t.Fatalf("CorpusCovers(%q): %v", tc.term, err)
		}
		if got != tc.want {
			t.Fatalf("CorpusCovers(%q) = %v, want %v", tc.term, got, tc.want)
		}
	}
}

func TestFtsAllQueryJoinsWithAnd(t *testing.T) {
	got := ftsAllQuery("base damage to rifles")
	want := `"base" AND "damage" AND "rifles"`
	if got != want {
		t.Fatalf("ftsAllQuery = %q, want %q", got, want)
	}
}
