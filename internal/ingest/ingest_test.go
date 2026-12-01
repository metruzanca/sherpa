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
