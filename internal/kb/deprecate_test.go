package kb

import (
	"context"
	"path/filepath"
	"testing"
)

func newDeprecationStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "deprecate.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ctx := context.Background()
	if err := store.UpsertSource(ctx, SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki"}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Damage 2.0", "Damage 2.0/Alloy Armor", "Damage"} {
		doc := Document{
			SourceID: "wiki", ExternalID: title, Title: title,
			ContentHash: title, FactType: "mechanics", Status: "active",
		}
		chunks := []ChunkInput{{Heading: title + " > Overview", Text: "old damage math", ContentHash: title}}
		if _, err := store.UpsertDocument(ctx, doc, chunks, [][]float32{{1, 0, 0}}); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func TestDeprecateDeletesChunksAndKeepsTombstone(t *testing.T) {
	store := newDeprecationStore(t)
	ctx := context.Background()

	count, err := store.Deprecate(ctx, "wiki", []Deprecation{{
		Title: "Damage 2.0", Prefix: true, ReplacedBy: "Damage",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("deprecated %d documents, want 2", count)
	}

	hits, err := store.Search(ctx, SearchOptions{Query: "old damage math", Role: "facts", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, hit := range hits {
		if hit.Title == "Damage 2.0" || hit.Title == "Damage 2.0/Alloy Armor" {
			t.Fatalf("deprecated document came back from search: %q", hit.Title)
		}
	}

	chunks := 0
	if err := store.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM chunks WHERE document_id IN (
			SELECT id FROM documents WHERE title LIKE 'Damage 2.0%'
		)`,
	).Scan(&chunks); err != nil {
		t.Fatal(err)
	}
	if chunks != 0 {
		t.Fatalf("deprecated documents still hold %d chunks", chunks)
	}

	var superseded string
	if err := store.db.QueryRowContext(ctx,
		`SELECT superseded_by FROM documents WHERE title = 'Damage 2.0'`,
	).Scan(&superseded); err != nil {
		t.Fatal(err)
	}
	if superseded != "Damage" {
		t.Fatalf("superseded_by = %q, want Damage", superseded)
	}
}

func TestReactivateLeavesDeprecatedAlone(t *testing.T) {
	store := newDeprecationStore(t)
	ctx := context.Background()

	if _, err := store.Deprecate(ctx, "wiki", []Deprecation{{Title: "Damage 2.0", Prefix: true}}); err != nil {
		t.Fatal(err)
	}
	if err := store.ReactivateDocument(ctx, "wiki", "Damage 2.0"); err != nil {
		t.Fatal(err)
	}

	var status string
	if err := store.db.QueryRowContext(ctx,
		`SELECT status FROM documents WHERE title = 'Damage 2.0'`,
	).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "deprecated" {
		t.Fatalf("status = %q, want deprecated", status)
	}
}

func TestUpsertOfArchivedDocumentStoresTombstone(t *testing.T) {
	store := newDeprecationStore(t)
	ctx := context.Background()

	doc := Document{
		SourceID: "wiki", ExternalID: "Damage 2.0", Title: "Damage 2.0",
		ContentHash: "changed", FactType: "mechanics", Status: "active",
		Archived: true, SupersededBy: "Damage",
	}
	chunks := []ChunkInput{{Heading: "Damage 2.0 > Overview", Text: "old damage math", ContentHash: "changed"}}
	written, err := store.UpsertDocument(ctx, doc, chunks, [][]float32{{1, 0, 0}})
	if err != nil {
		t.Fatal(err)
	}
	if !written {
		t.Fatal("expected the tombstone to be written")
	}

	hits, err := store.Search(ctx, SearchOptions{Query: "old damage math", Role: "facts", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, hit := range hits {
		if hit.Title == "Damage 2.0" {
			t.Fatal("archived document was indexed")
		}
	}
}

func TestDeprecatedMentionedMatchesWholeTitle(t *testing.T) {
	store := newDeprecationStore(t)
	ctx := context.Background()

	if _, err := store.Deprecate(ctx, "wiki", []Deprecation{{
		Title: "Damage 2.0", Prefix: true, ReplacedBy: "Damage",
	}}); err != nil {
		t.Fatal(err)
	}

	pages, err := store.DeprecatedMentioned(ctx, "how does damage 2.0 work?")
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].Title != "Damage 2.0" || pages[0].SupersededBy != "Damage" {
		t.Fatalf("unexpected deprecated pages: %#v", pages)
	}

	pages, err = store.DeprecatedMentioned(ctx, "what is damage")
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 0 {
		t.Fatalf("active Damage should not report a deprecated page: %#v", pages)
	}
}
