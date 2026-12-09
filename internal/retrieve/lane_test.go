package retrieve

import (
	"context"
	"testing"

	"github.com/metruzanca/sherpa/internal/kb"
)

type countingEmbedder struct {
	calls int
}

func (c *countingEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	c.calls += len(texts)
	vectors := make([][]float32, len(texts))
	for i := range texts {
		vectors[i] = []float32{1, 0, 0}
	}
	return vectors, nil
}

func (c *countingEmbedder) Dimensions() int { return 3 }
func (c *countingEmbedder) Model() string   { return "counting" }

func seedLanes(t *testing.T) *Engine {
	t.Helper()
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
		{Heading: "Serration > Stats", Text: "Serration adds base damage to rifles."},
	})
	insertDoc(t, store, kb.Document{
		SourceID: "clan", ExternalID: "modding-weapons", Title: "Modding Weapons",
		ContentHash: "guide-1", FactType: "builds", Role: "guidance", Priority: 10,
	}, []kb.ChunkInput{
		{Heading: "Modding Weapons > Start", Text: "Start with one base damage mod on a rifle, then add elemental damage."},
	})
	return New(store, fakeEmbedder{}, Config{FactLimit: 6, GuidanceLimit: 2})
}

func TestSearchFactsSkipsGuidance(t *testing.T) {
	engine := seedLanes(t)
	result, err := engine.SearchFacts(context.Background(), "how do I build a rifle", "builds", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Guidance) != 0 {
		t.Fatalf("facts lane returned guidance: %#v", result.Guidance)
	}
	if len(result.Facts) == 0 {
		t.Fatal("facts lane returned no facts")
	}
}

func TestSearchGuidanceSkipsFacts(t *testing.T) {
	engine := seedLanes(t)
	result, err := engine.SearchGuidance(context.Background(), "how do I build a rifle", "builds", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Facts) != 0 {
		t.Fatalf("guidance lane returned facts: %#v", result.Facts)
	}
	if len(result.Guidance) == 0 {
		t.Fatal("guidance lane returned no guidance")
	}
}

func TestIdentifySkipsBothLanes(t *testing.T) {
	engine := seedLanes(t)
	result, err := engine.Identify(context.Background(), "Serration", "items", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Facts) != 0 || len(result.Guidance) != 0 {
		t.Fatalf("identify-only ran a retrieval lane: facts=%d guidance=%d", len(result.Facts), len(result.Guidance))
	}
}

func TestEmbeddingCacheSharesLanes(t *testing.T) {
	engine := seedLanes(t)
	counter := &countingEmbedder{}
	engine.Embedder = counter
	ctx := context.Background()
	if _, err := engine.SearchFacts(ctx, "how do I build a rifle", "builds", 3); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.SearchGuidance(ctx, "how do I build a rifle", "builds", 2); err != nil {
		t.Fatal(err)
	}
	if counter.calls != 1 {
		t.Fatalf("expected one embedding for both lanes, got %d", counter.calls)
	}
}
