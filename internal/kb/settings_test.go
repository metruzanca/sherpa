package kb

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSettingsRoundTrip(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	values, err := store.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != 0 {
		t.Fatalf("expected no settings, got %v", values)
	}

	if err := store.SaveSettings(ctx, map[string]string{"ingest.enabled": "false", "ingest.busy_minutes": "60"}); err != nil {
		t.Fatal(err)
	}
	values, err = store.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if values["ingest.enabled"] != "false" || values["ingest.busy_minutes"] != "60" {
		t.Fatalf("unexpected settings: %v", values)
	}

	if err := store.DeleteSettings(ctx, []string{"ingest.enabled"}); err != nil {
		t.Fatal(err)
	}
	values, err = store.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := values["ingest.enabled"]; ok {
		t.Fatalf("deleted setting still present: %v", values)
	}
}

func TestCheckpointRoundTrip(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if _, ok, err := store.Checkpoint(ctx, "ingest", "changes.cursor"); err != nil || ok {
		t.Fatalf("expected no checkpoint, ok=%v err=%v", ok, err)
	}
	if err := store.SaveCheckpoint(ctx, "ingest", "changes.cursor", "2026-12-11T18:24:20Z|755541"); err != nil {
		t.Fatal(err)
	}
	value, ok, err := store.Checkpoint(ctx, "ingest", "changes.cursor")
	if err != nil || !ok {
		t.Fatalf("checkpoint missing: ok=%v err=%v", ok, err)
	}
	if value != "2026-12-11T18:24:20Z|755541" {
		t.Fatalf("unexpected checkpoint: %q", value)
	}
}

func TestDocumentTitleSourcesOnlyActiveAndPrefersNews(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	for _, source := range []SourceRecord{
		{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"},
		{ID: "news", Name: "News", Kind: "mediawiki", Role: "news"},
	} {
		if err := store.UpsertSource(ctx, source); err != nil {
			t.Fatal(err)
		}
	}
	doc := Document{SourceID: "wiki", ExternalID: "serration", Title: "Serration", ContentHash: "serration", FactType: "items", Role: "facts"}
	chunks := []ChunkInput{{Heading: "Overview", Text: "Serration text", ContentHash: "serration"}}
	if _, err := store.UpsertDocument(ctx, doc, chunks, [][]float32{{1, 0, 0}}); err != nil {
		t.Fatal(err)
	}
	gone := Document{SourceID: "wiki", ExternalID: "old", Title: "Old Page", ContentHash: "old", FactType: "items", Role: "facts"}
	oldChunks := []ChunkInput{{Heading: "Overview", Text: "Old text", ContentHash: "old"}}
	if _, err := store.UpsertDocument(ctx, gone, oldChunks, [][]float32{{1, 0, 0}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Deprecate(ctx, "wiki", []Deprecation{{Title: "Old Page"}}); err != nil {
		t.Fatal(err)
	}
	for _, sourceID := range []string{"wiki", "news"} {
		role := "facts"
		if sourceID == "news" {
			role = "news"
		}
		dupe := Document{SourceID: sourceID, ExternalID: "update45", Title: "Update 45: Tau", ContentHash: sourceID, FactType: role, Role: role}
		dupeChunks := []ChunkInput{{Heading: "Overview", Text: sourceID + " text", ContentHash: sourceID}}
		if _, err := store.UpsertDocument(ctx, dupe, dupeChunks, [][]float32{{1, 0, 0}}); err != nil {
			t.Fatal(err)
		}
	}
	stale := Document{SourceID: "wiki", ExternalID: "stale", Title: "Stale Page", ContentHash: "stale", FactType: "items", Role: "facts"}
	staleChunks := []ChunkInput{{Heading: "Overview", Text: "Stale text", ContentHash: "stale"}}
	if _, err := store.UpsertDocument(ctx, stale, staleChunks, [][]float32{{1, 0, 0}}); err != nil {
		t.Fatal(err)
	}

	sources, err := store.DocumentTitleSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sources[NormalizeTitle("Serration")] != "wiki" {
		t.Fatalf("active title missing: %v", sources)
	}
	if got := sources[NormalizeTitle("Update 45: Tau")]; got != "news" {
		t.Fatalf("news should win a duplicate title, got %q", got)
	}

	// A full sweep retires the facts copy and the stale page. The change feed
	// must not see either as a known title and revive it.
	if _, err := store.MarkStale(ctx, "wiki", []string{"serration"}); err != nil {
		t.Fatal(err)
	}
	sources, err = store.DocumentTitleSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sources[NormalizeTitle("Old Page")]; ok {
		t.Fatalf("deprecated title should be omitted: %v", sources)
	}
	if _, ok := sources[NormalizeTitle("Stale Page")]; ok {
		t.Fatalf("stale title should be omitted: %v", sources)
	}
	if got := sources[NormalizeTitle("Update 45: Tau")]; got != "news" {
		t.Fatalf("stale facts copy should leave the news title, got %q", got)
	}
}
