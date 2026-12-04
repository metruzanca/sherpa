package kb

import (
	"context"
	"path/filepath"
	"testing"
)

func TestTitlesMentioned(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.UpsertSource(ctx, SourceRecord{
		ID:   "wiki",
		Name: "Wiki",
		Kind: "mediawiki",
	}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Volt", "Shock", "Damage", "Damage 2.0", "Mirage/Prime", "Mod"} {
		doc := Document{
			SourceID:    "wiki",
			ExternalID:  title,
			URL:         "https://wiki.warframe.com/w/" + title,
			Title:       title,
			ContentHash: title,
		}
		chunks := []ChunkInput{{Heading: title, Text: title + " is a page.", ContentHash: title}}
		if _, err := store.UpsertDocument(ctx, doc, chunks, [][]float32{{1, 0, 0}}); err != nil {
			t.Fatal(err)
		}
	}

	got, err := store.TitlesMentioned(ctx, "How much damage does Volt's Shock deal?")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Damage 2.0", "Damage", "Shock", "Volt"}
	if len(got) != len(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("expected %v, got %v", want, got)
		}
	}

	got, err = store.TitlesMentioned(ctx, "What is the max range of Mirage Prime?")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "Mirage/Prime" {
		t.Fatalf("expected Mirage/Prime, got %v", got)
	}

	got, err = store.TitlesMentioned(ctx, "What are mods?")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "Mod" {
		t.Fatalf("expected Mod for plural question, got %v", got)
	}
}
