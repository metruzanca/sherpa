package kb

import (
	"context"
	"path/filepath"
	"testing"
)

func TestLatestNumberedTitle(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	if err := store.UpsertSource(ctx, SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki"}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Devshort 9", "Devshort 123", "Devshort 100", "Serration"} {
		doc := Document{
			SourceID: "wiki", ExternalID: title, Title: title,
			ContentHash: title, FactType: "mechanics",
		}
		chunks := []ChunkInput{{Heading: title + " > Key Points", Text: "text", ContentHash: title}}
		if _, err := store.UpsertDocument(ctx, doc, chunks, [][]float32{{1, 0, 0}}); err != nil {
			t.Fatal(err)
		}
	}
	title, ok, err := store.LatestNumberedTitle(ctx, "devshort")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || title != "Devshort 123" {
		t.Fatalf("LatestNumberedTitle = %q, %v; want Devshort 123", title, ok)
	}
	if _, ok, _ := store.LatestNumberedTitle(ctx, "serration"); ok {
		t.Fatal("expected no numbered title for Serration")
	}
}

func TestStoreUpsertAndSearch(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.UpsertSource(ctx, SourceRecord{
		ID:      "wiki",
		Name:    "Wiki",
		Kind:    "mediawiki",
		BaseURL: "https://wiki.warframe.com",
	}); err != nil {
		t.Fatal(err)
	}

	doc := Document{
		SourceID:    "wiki",
		ExternalID:  "1",
		URL:         "https://wiki.warframe.com/w/Serration",
		Title:       "Serration",
		ContentHash: "hash-1",
		FactType:    "items",
	}
	chunks := []ChunkInput{
		{Heading: "Serration > Stats", Text: "Serration adds base damage to rifles.", ContentHash: "c1"},
		{Heading: "Serration > Drop", Text: "Serration drops from early enemies.", ContentHash: "c2"},
	}
	vectors := [][]float32{{1, 0, 0}, {0, 1, 0}}

	changed, err := store.UpsertDocument(ctx, doc, chunks, vectors)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected document to be written")
	}

	documents, chunkCount, err := store.Counts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if documents != 1 || chunkCount != 2 {
		t.Fatalf("expected 1 document and 2 chunks, got %d and %d", documents, chunkCount)
	}

	results, err := store.Search(ctx, SearchOptions{Query: "Serration", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("expected text search results")
	}
	if results[0].Title != "Serration" {
		t.Fatalf("unexpected top title %q", results[0].Title)
	}

	results, err = store.Search(ctx, SearchOptions{Vector: []float32{0.9, 0.1, 0}, Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("expected vector search results")
	}
	if results[0].Heading != "Serration > Stats" {
		t.Fatalf("unexpected top vector heading %q", results[0].Heading)
	}

	changed, err = store.UpsertDocument(ctx, doc, chunks, vectors)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("expected unchanged document to be skipped")
	}

	doc.ContentHash = "hash-2"
	changed, err = store.UpsertDocument(ctx, doc, chunks, vectors)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected changed document to be written")
	}
	documents, chunkCount, err = store.Counts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if documents != 1 || chunkCount != 2 {
		t.Fatalf("expected replacement to keep 1 document and 2 chunks, got %d and %d", documents, chunkCount)
	}
}

func TestSearchRoleFilter(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "roles.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	for _, source := range []SourceRecord{
		{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"},
		{ID: "clan", Name: "Clan", Kind: "curated_markdown", Role: "guidance"},
	} {
		if err := store.UpsertSource(ctx, source); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := store.UpsertDocument(ctx, Document{
		SourceID: "wiki", ExternalID: "serration", Title: "Serration",
		ContentHash: "facts", FactType: "items", Role: "facts",
	}, []ChunkInput{{Heading: "Serration", Text: "Serration adds base damage to rifles."}},
		[][]float32{{1, 0, 0}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertDocument(ctx, Document{
		SourceID: "clan", ExternalID: "modding", Title: "Modding Weapons",
		ContentHash: "guidance", FactType: "builds", Role: "guidance",
	}, []ChunkInput{{Heading: "Modding Weapons", Text: "Start with one base damage mod."}},
		[][]float32{{0, 1, 0}}); err != nil {
		t.Fatal(err)
	}

	guidance, err := store.Search(ctx, SearchOptions{Query: "base damage", Role: "guidance", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(guidance) != 1 || guidance[0].Title != "Modding Weapons" {
		t.Fatalf("expected only guidance, got %#v", guidance)
	}

	facts, err := store.Search(ctx, SearchOptions{Query: "base damage", Role: "facts", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 || facts[0].Title != "Serration" {
		t.Fatalf("expected only facts, got %#v", facts)
	}
}

func TestDocumentRelatedPages(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "related.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	if err := store.UpsertSource(ctx, SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	doc := Document{
		SourceID: "wiki", ExternalID: "heavy-caliber", Title: "Heavy Caliber",
		ContentHash: "hc", FactType: "items", Role: "facts",
		RelatedPages: []string{"Serration", "Damage"},
	}
	if _, err := store.UpsertDocument(ctx, doc, []ChunkInput{
		{Heading: "Heavy Caliber > Overview", Text: "Heavy Caliber adds base damage to primaries."},
	}, [][]float32{{1, 0, 0}}); err != nil {
		t.Fatal(err)
	}

	pages, err := store.DocumentRelatedPages(ctx, DocumentID("wiki", "heavy-caliber"))
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || pages[0] != "Serration" || pages[1] != "Damage" {
		t.Fatalf("unexpected related pages: %#v", pages)
	}
}

func TestDocumentChunks(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "chunks.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	if err := store.UpsertSource(ctx, SourceRecord{ID: "clan", Name: "Clan", Kind: "curated_markdown", Role: "guidance"}); err != nil {
		t.Fatal(err)
	}
	doc := Document{
		SourceID: "clan", ExternalID: "guide", Title: "Guide",
		ContentHash: "guide", FactType: "builds", Role: "guidance", Audience: "new", Priority: 7,
		Build: true, Credit: "Kyaii",
	}
	if _, err := store.UpsertDocument(ctx, doc, []ChunkInput{
		{Heading: "Guide > One", Text: "First section."},
		{Heading: "Guide > Two", Text: "Second section."},
	}, [][]float32{{1, 0, 0}, {0, 1, 0}}); err != nil {
		t.Fatal(err)
	}
	chunks, err := store.DocumentChunks(ctx, DocumentID("clan", "guide"))
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 2 {
		t.Fatalf("expected 2 chunks, got %d", len(chunks))
	}
	if chunks[0].Ordinal != 0 || chunks[1].Ordinal != 1 {
		t.Fatalf("unexpected order: %#v", chunks)
	}
	if chunks[0].Audience != "new" || chunks[0].Priority != 7 {
		t.Fatalf("missing document metadata: %#v", chunks[0])
	}
	if !chunks[0].Build {
		t.Fatal("missing build marker")
	}
	if chunks[0].Credit != "Kyaii" {
		t.Fatalf("missing credit: %#v", chunks[0])
	}
}

func TestDocumentStatesIncludesExtractorVersion(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx := context.Background()
	if err := store.UpsertSource(ctx, SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertDocument(ctx, Document{
		SourceID:         "wiki",
		ExternalID:       "1",
		Title:            "Serration",
		Revision:         "42",
		ExtractorVersion: "v1",
		ContentHash:      "hash",
	}, []ChunkInput{{Heading: "Serration", Text: "Serration adds base damage."}}, [][]float32{{1, 0, 0}}); err != nil {
		t.Fatal(err)
	}

	states, err := store.DocumentStates(ctx, "wiki")
	if err != nil {
		t.Fatal(err)
	}
	state, ok := states["1"]
	if !ok {
		t.Fatalf("missing document state: %#v", states)
	}
	if state.Revision != "42" || state.ExtractorVersion != "v1" || state.Status != "active" {
		t.Fatalf("unexpected document state: %+v", state)
	}
}

func TestGuildErrorsMigrationIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	store, err := Open(path, 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`DELETE FROM schema_migrations WHERE version = 9`); err != nil {
		store.Close()
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = Open(path, 3, nil)
	if err != nil {
		t.Fatalf("reopening with existing guild error columns failed: %v", err)
	}
	defer store.Close()
}

func TestItemReleaseMigrationRepairsMissingColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	store, err := Open(path, 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`ALTER TABLE items DROP COLUMN unreleased`); err != nil {
		store.Close()
		t.Fatalf("cannot simulate old schema: %v", err)
	}
	if _, err := store.db.Exec(`DELETE FROM schema_migrations WHERE version = 10`); err != nil {
		store.Close()
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = Open(path, 3, nil)
	if err != nil {
		t.Fatalf("reopening with the missing item release column failed: %v", err)
	}
	defer store.Close()

	var count int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('items') WHERE name = 'unreleased'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("item release migration did not restore the unreleased column")
	}
}

func TestBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	store, err := Open(path, 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	backup := filepath.Join(t.TempDir(), "backup.db")
	if err := store.Backup(context.Background(), backup); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(backup, 3, nil); err != nil {
		t.Fatalf("backup is not a valid database: %v", err)
	}
}
