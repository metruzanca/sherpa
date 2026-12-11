package ingest

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/metruzanca/sherpa/internal/config"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/source"
)

type fakeAdapter struct {
	docs map[string]source.Document
	refs []string
}

func (f *fakeAdapter) ID() string { return "fake" }

func (f *fakeAdapter) List(context.Context) ([]string, error) {
	return f.refs, nil
}

func (f *fakeAdapter) Fetch(_ context.Context, ref string) (source.Document, error) {
	return f.docs[ref], nil
}

type revisionAdapter struct {
	fakeAdapter
	revisions  map[string]source.PageRevision
	version    string
	fetchCount int
}

func (f *revisionAdapter) Revisions(context.Context, []string) (map[string]source.PageRevision, error) {
	return f.revisions, nil
}

func (f *revisionAdapter) ExtractorVersion(string) string { return f.version }
func (f *revisionAdapter) LegacyExtractorVersion() string { return "v0" }

func (f *revisionAdapter) Fetch(ctx context.Context, ref string) (source.Document, error) {
	f.fetchCount++
	doc := f.docs[ref]
	doc.ExtractorVersion = f.version
	return doc, nil
}

type fakeEmbedder struct{}

func (f *fakeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	vectors := make([][]float32, len(texts))
	for i := range texts {
		vectors[i] = []float32{1, 0, 0}
	}
	return vectors, nil
}

func (f *fakeEmbedder) Dimensions() int { return 3 }
func (f *fakeEmbedder) Model() string   { return "fake" }

func TestIngesterUsesRefsAndKeepsMissing(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	adapter := &fakeAdapter{
		refs: []string{"a", "b"},
		docs: map[string]source.Document{
			"a": {
				ExternalID: "a", Title: "A", Revision: "1",
				Sections: []source.Section{{Heading: "Overview", Text: "A first text that is long enough to produce one chunk for the test."}},
			},
			"b": {
				ExternalID: "b", Title: "B", Revision: "1",
				Sections: []source.Section{{Heading: "Overview", Text: "B first text that is long enough to produce one chunk for the test."}},
			},
		},
	}
	base := Ingester{
		Store: store, Embedder: &fakeEmbedder{}, Adapter: adapter,
		SourceID: "fake", Source: config.SourceConfig{ID: "fake", Name: "Fake", Kind: "fake"},
		MaxChars: 2200,
	}
	if _, err := base.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	adapter.docs["a"] = source.Document{
		ExternalID: "a", Title: "A", Revision: "2",
		Sections: []source.Section{{Heading: "Overview", Text: "A second text that changed and is long enough to produce one chunk."}},
	}
	adapter.refs = []string{"b"}
	incremental := base
	incremental.Refs = []string{"a"}
	incremental.KeepMissing = true
	stats, err := incremental.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Seen != 1 || stats.Changed != 1 {
		t.Fatalf("incremental stats = %+v", stats)
	}
	_, status, ok, err := store.DocumentState(context.Background(), "fake", "b")
	if err != nil || !ok {
		t.Fatalf("missing b state: ok=%v err=%v", ok, err)
	}
	if status != "active" {
		t.Fatalf("b was marked %s by an incremental run", status)
	}
}

func TestIngesterRunAndSkipUnchanged(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	adapter := &fakeAdapter{
		refs: []string{"serration"},
		docs: map[string]source.Document{
			"serration": {
				ExternalID: "1",
				URL:        "https://wiki.warframe.com/w/Serration",
				Title:      "Serration",
				Revision:   "1",
				FactType:   "items",
				Sections: []source.Section{
					{Heading: "Stats", Text: "Serration adds base damage to primary weapons and is additive with other base damage mods."},
					{Heading: "Notes", Text: "Serration damage is applied before other damage types, so elemental mods benefit from it."},
				},
			},
		},
	}

	ingester := &Ingester{
		Store:    store,
		Embedder: &fakeEmbedder{},
		Adapter:  adapter,
		SourceID: "fake",
		Source: config.SourceConfig{
			ID:   "fake",
			Name: "Fake",
			Kind: "fake",
			Authority: map[string]config.Authority{
				"items": {Rank: 1, Cite: true},
			},
		},
		MaxChars: 2200,
	}

	stats, err := ingester.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Seen != 1 || stats.Changed != 1 || stats.Chunks != 2 || stats.Errors != 0 {
		t.Fatalf("unexpected first run stats: %+v", stats)
	}

	documents, chunks, err := store.Counts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if documents != 1 || chunks != 2 {
		t.Fatalf("expected 1 document and 2 chunks, got %d and %d", documents, chunks)
	}

	stats, err = ingester.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Changed != 0 || stats.Chunks != 0 {
		t.Fatalf("expected unchanged run to skip, got %+v", stats)
	}

	adapter.docs["serration"] = source.Document{
		ExternalID: "1",
		URL:        "https://wiki.warframe.com/w/Serration",
		Title:      "Serration",
		Revision:   "2",
		FactType:   "items",
		Sections: []source.Section{
			{Heading: "Stats", Text: "Serration adds base damage to primary weapons. This text changed in a later revision."},
		},
	}
	stats, err = ingester.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Changed != 1 || stats.Chunks != 1 {
		t.Fatalf("expected changed run to write one chunk, got %+v", stats)
	}

	adapter.refs = nil
	stats, err = ingester.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Errors != 0 {
		t.Fatalf("expected stale sweep run to succeed, got %+v", stats)
	}
	documents, chunks, err = store.Counts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if documents != 0 || chunks != 0 {
		t.Fatalf("expected stale documents to be excluded, got %d documents and %d chunks", documents, chunks)
	}

	adapter.refs = []string{"serration"}
	stats, err = ingester.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Changed != 0 {
		t.Fatalf("expected reappearing unchanged document to skip content write, got %+v", stats)
	}
	documents, chunks, err = store.Counts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if documents != 1 || chunks != 1 {
		t.Fatalf("expected reappearing document to be active again, got %d documents and %d chunks", documents, chunks)
	}
}

func TestIngesterSkipsUnchangedRevisions(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	adapter := &revisionAdapter{
		fakeAdapter: fakeAdapter{
			refs: []string{"serration"},
			docs: map[string]source.Document{
				"serration": {
					ExternalID: "1",
					URL:        "https://wiki.warframe.com/w/Serration",
					Title:      "Serration",
					Revision:   "1",
					FactType:   "items",
					Sections: []source.Section{
						{Heading: "Stats", Text: "Serration adds base damage to primary weapons and is additive with other base damage mods."},
					},
				},
			},
		},
		revisions: map[string]source.PageRevision{
			"serration": {ExternalID: "1", Revision: "1", Title: "Serration"},
		},
		version: "v1",
	}
	ingester := &Ingester{
		Store:    store,
		Embedder: &fakeEmbedder{},
		Adapter:  adapter,
		SourceID: "fake",
		Source:   config.SourceConfig{ID: "fake", Name: "Fake", Kind: "fake"},
		MaxChars: 2200,
	}

	stats, err := ingester.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Changed != 1 || stats.Skipped != 0 || adapter.fetchCount != 1 {
		t.Fatalf("unexpected first run: stats=%+v fetches=%d", stats, adapter.fetchCount)
	}

	stats, err = ingester.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Changed != 0 || stats.Skipped != 1 || adapter.fetchCount != 1 {
		t.Fatalf("unchanged revision should skip fetch: stats=%+v fetches=%d", stats, adapter.fetchCount)
	}

	adapter.revisions["serration"] = source.PageRevision{ExternalID: "1", Revision: "2", Title: "Serration"}
	doc := adapter.docs["serration"]
	doc.Revision = "2"
	adapter.docs["serration"] = doc
	stats, err = ingester.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Changed != 1 || adapter.fetchCount != 2 {
		t.Fatalf("changed revision should fetch: stats=%+v fetches=%d", stats, adapter.fetchCount)
	}

	adapter.version = "v2"
	stats, err = ingester.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Changed != 1 || adapter.fetchCount != 3 {
		t.Fatalf("extractor version change should fetch: stats=%+v fetches=%d", stats, adapter.fetchCount)
	}

	adapter.refs = nil
	if _, err := ingester.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	adapter.refs = []string{"serration"}
	stats, err = ingester.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Skipped != 1 || adapter.fetchCount != 3 {
		t.Fatalf("stale unchanged document should reactivate without fetch: stats=%+v fetches=%d", stats, adapter.fetchCount)
	}
	documents, _, err := store.Counts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if documents != 1 {
		t.Fatalf("expected reactivated document, got %d", documents)
	}
}
