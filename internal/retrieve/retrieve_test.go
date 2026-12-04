package retrieve

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/kb"
)

type fakeEmbedder struct{}

func (fakeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	vectors := make([][]float32, len(texts))
	for i, text := range texts {
		lower := strings.ToLower(text)
		switch {
		case strings.Contains(lower, "platinum") || strings.Contains(lower, "currency"):
			vectors[i] = []float32{0, 0, 1}
		case strings.Contains(lower, "mod") || strings.Contains(lower, "rifle") ||
			strings.Contains(lower, "build") || strings.Contains(lower, "forma"):
			vectors[i] = []float32{1, 0, 0}
		default:
			vectors[i] = []float32{0, 1, 0}
		}
	}
	return vectors, nil
}

func (fakeEmbedder) Dimensions() int { return 3 }
func (fakeEmbedder) Model() string   { return "fake" }

type slowEmbedder struct{}

func (slowEmbedder) Embed(ctx context.Context, _ []string) ([][]float32, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(100 * time.Millisecond):
		return [][]float32{{1, 0, 0}}, nil
	}
}

func (slowEmbedder) Dimensions() int { return 3 }
func (slowEmbedder) Model() string   { return "slow" }

func newTestStore(t *testing.T) *kb.Store {
	t.Helper()
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func insertDoc(t *testing.T, store *kb.Store, doc kb.Document, chunks []kb.ChunkInput) {
	t.Helper()
	vectors := make([][]float32, len(chunks))
	for i := range chunks {
		vectors[i] = []float32{1, 0, 0}
	}
	if _, err := store.UpsertDocument(context.Background(), doc, chunks, vectors); err != nil {
		t.Fatal(err)
	}
}

func TestBestQuestionUsesGuidance(t *testing.T) {
	if !isAdviceQuery("in order whats the best ayatans", "mechanics") {
		t.Fatal("best questions should use the guidance lane")
	}
	if !isAdviceQuery("rank the ayatans by endo", "mechanics") {
		t.Fatal("ranking questions should use the guidance lane")
	}
	if !isAdviceQuery("how do I get lots of endo fast?", "mechanics") {
		t.Fatal("farming questions should use the guidance lane")
	}
	if isAdviceQuery("what is a warframe?", "mechanics") {
		t.Fatal("warframe must not match the farm marker")
	}
}

func TestLatestSubjectWords(t *testing.T) {
	got := latestSubjectWords("What did the latest Devshort reveal?")
	want := []string{"devshort"}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("latestSubjectWords = %v, want %v", got, want)
	}
	if !hasRecencyIntent("What did the most recent Devshort say?") {
		t.Fatal("expected most recent to count as recency")
	}
	if hasRecencyIntent("What is Serration?") {
		t.Fatal("did not expect recency intent")
	}
}

func TestRetrieveResolvesLatestNumberedTitle(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Devshort 122", "Devshort 123"} {
		insertDoc(t, store, kb.Document{
			SourceID: "wiki", ExternalID: title, URL: "https://wiki.warframe.com/w/" + title,
			Title: title, ContentHash: title, FactType: "mechanics", Role: "facts",
		}, []kb.ChunkInput{
			{Heading: title + " > Key Points", Text: "The stream covered Kuva and the Tau update."},
		})
	}
	engine := New(store, fakeEmbedder{}, Config{FactLimit: 3})
	result, err := engine.Retrieve(ctx, Options{Query: "What did the latest Devshort reveal?", FactType: "mechanics"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Facts) == 0 || result.Facts[0].Title != "Devshort 123" {
		t.Fatalf("latest Devshort did not resolve to 123: %#v", result.Facts)
	}
}

func TestRetrieveGuidanceDrivesFacts(t *testing.T) {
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
		{Heading: "Serration > Stats", Text: "Serration adds base damage to rifles and is additive with other base damage mods."},
	})
	insertDoc(t, store, kb.Document{
		SourceID: "clan", ExternalID: "modding-weapons", Title: "Modding Weapons",
		ContentHash: "guide-1", FactType: "builds", Role: "guidance", Priority: 10,
	}, []kb.ChunkInput{
		{Heading: "Modding Weapons > Start", Text: "Start with one base damage mod on a rifle, then add elemental damage."},
		{Heading: "Modding Weapons > Forma", Text: "Add Forma after the build is fixed, not before."},
	})

	engine := New(store, fakeEmbedder{}, Config{GuidanceLimit: 2, FactLimit: 4, GuidanceMaxChars: 5000})
	result, err := engine.Retrieve(ctx, Options{Query: "how should I mod a rifle", FactType: "builds"})
	if err != nil {
		t.Fatal(err)
	}

	if len(result.Guidance) != 1 {
		t.Fatalf("expected one guide, got %d", len(result.Guidance))
	}
	if result.Guidance[0].Title != "Modding Weapons" {
		t.Fatalf("unexpected guide title %q", result.Guidance[0].Title)
	}
	if !strings.Contains(result.Guidance[0].Text, "one base damage mod") || !strings.Contains(result.Guidance[0].Text, "Forma") {
		t.Fatalf("expected whole guide text, got %q", result.Guidance[0].Text)
	}
	if len(result.Facts) == 0 {
		t.Fatal("expected facts")
	}
	if result.Facts[0].Title != "Serration" {
		t.Fatalf("unexpected top fact %q", result.Facts[0].Title)
	}
	for _, fact := range result.Facts {
		if fact.Role == "guidance" {
			t.Fatalf("guidance leaked into facts: %#v", fact)
		}
	}
	if result.Weak {
		t.Fatal("expected a confident result")
	}
}

func TestRetrieveSkipsUnrelatedGuidance(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "clan", Name: "Clan", Kind: "curated_markdown", Role: "guidance"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "platinum", Title: "Platinum", ContentHash: "wiki-2", FactType: "items", Role: "facts",
	}, []kb.ChunkInput{{Heading: "Platinum", Text: "Platinum is the premium currency used in trades with other players."}})
	insertDoc(t, store, kb.Document{
		SourceID: "clan", ExternalID: "modding", Title: "Modding Weapons", ContentHash: "guide-2", FactType: "builds", Role: "guidance",
	}, []kb.ChunkInput{{Heading: "Modding Weapons", Text: "Start with one base damage mod and then add elemental damage to a rifle."}})

	engine := New(store, fakeEmbedder{}, Config{})
	result, err := engine.Retrieve(ctx, Options{Query: "what is platinum used for", FactType: "items"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Guidance) != 0 {
		t.Fatalf("unexpected guidance: %#v", result.Guidance)
	}
	if len(result.Facts) == 0 || result.Facts[0].Title != "Platinum" {
		t.Fatalf("expected platinum fact, got %#v", result.Facts)
	}
}

func TestBuildGuidanceTruncatesWithOutline(t *testing.T) {
	chunks := []kb.Chunk{
		{DocumentID: "guide", Ordinal: 0, Heading: "Guide > One", Title: "Guide", Text: strings.Repeat("one ", 20)},
		{DocumentID: "guide", Ordinal: 1, Heading: "Guide > Two", Title: "Guide", Text: strings.Repeat("two ", 20)},
		{DocumentID: "guide", Ordinal: 2, Heading: "Guide > Three", Title: "Guide", Text: strings.Repeat("three ", 20)},
	}
	guidance := buildGuidance(chunks, chunks[1], 120)
	if !guidance.Truncated {
		t.Fatal("expected truncation")
	}
	if !strings.Contains(guidance.Text, "Outline:") {
		t.Fatalf("expected outline, got %q", guidance.Text)
	}
	if !strings.Contains(guidance.Text, "Guide > Two") {
		t.Fatalf("expected headings, got %q", guidance.Text)
	}
	if !strings.Contains(guidance.Text, "two") {
		t.Fatalf("expected matched section, got %q", guidance.Text)
	}
	if len([]rune(guidance.Text)) > 120 {
		t.Fatalf("guidance exceeded cap: %d", len([]rune(guidance.Text)))
	}
}

func TestDetectQueryIntent(t *testing.T) {
	cases := []struct {
		query       string
		definition  bool
		acquisition bool
		subject     string
	}{
		{"What are mods?", true, false, "mods"},
		{"What is a Warframe?", true, false, "warframe"},
		{"What is Incarnon?", true, false, "incarnon"},
		{"What is The Steel Path?", true, false, "steel path"},
		{"What is a Kuva Lich?", true, false, "kuva lich"},
		{"What is Platinum used for?", true, false, "platinum"},
		{"What does Serration do?", true, false, "serration"},
		{"How does trading work?", true, false, "trading"},
		{"Where do you get Mirage Prime?", false, true, ""},
		{"How do I farm Forma?", false, true, ""},
		{"How should I mod a rifle?", false, false, ""},
	}
	for _, tc := range cases {
		got := detectQueryIntent(tc.query)
		if got.definition != tc.definition || got.acquisition != tc.acquisition || got.subject != tc.subject {
			t.Errorf("detectQueryIntent(%q) = %+v, want definition=%t acquisition=%t subject=%q",
				tc.query, got, tc.definition, tc.acquisition, tc.subject)
		}
	}
}

func TestPointedQuestionSkipsRelatedGuidance(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "clan", Name: "Clan", Kind: "curated_markdown", Role: "guidance"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "serration", Title: "Serration",
		ContentHash: "wiki-serration", FactType: "items", Role: "facts",
	}, []kb.ChunkInput{{Heading: "Serration > Stats", Text: "Serration adds base damage to rifles."}})
	insertDoc(t, store, kb.Document{
		SourceID: "clan", ExternalID: "modding-weapons", Title: "Modding Weapons",
		ContentHash: "guide-serration", FactType: "builds", Role: "guidance", Priority: 10,
	}, []kb.ChunkInput{{Heading: "Modding Weapons > Start", Text: "Serration is your base damage mod. Do not add Heavy Caliber."}})

	engine := New(store, fakeEmbedder{}, Config{})
	result, err := engine.Retrieve(ctx, Options{Query: "What does Serration do?", FactType: "items"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Guidance) != 0 {
		t.Fatalf("pointed question should skip guidance, got %#v", result.Guidance)
	}
	if len(result.Facts) == 0 || result.Facts[0].Title != "Serration" {
		t.Fatalf("expected Serration fact, got %#v", result.Facts)
	}
}

func TestIsAdviceQuery(t *testing.T) {
	cases := []struct {
		query    string
		factType string
		want     bool
	}{
		{"What does Serration do?", "items", false},
		{"What is a Warframe?", "mechanics", false},
		{"Where do you get Mirage Prime?", "items", false},
		{"How should I mod a rifle?", "builds", true},
		{"Why is Serration plus Heavy Caliber a bad idea?", "mechanics", true},
		{"Is Heavy Caliber worth it on this gun?", "mechanics", true},
	}
	for _, tc := range cases {
		if got := isAdviceQuery(tc.query, tc.factType); got != tc.want {
			t.Errorf("isAdviceQuery(%q, %q) = %t, want %t", tc.query, tc.factType, got, tc.want)
		}
	}
}

func TestExpandAcquisitionQuery(t *testing.T) {
	cases := map[string]string{
		"How to get Steel Path?":    "How to get Steel Path? unlock access",
		"How do I get Kuva Lich?":   "How do I get Kuva Lich? unlock access",
		"How to unlock Steel Path?": "How to unlock Steel Path?",
		"Where do I farm Forma?":    "Where do I farm Forma?",
		"Where do I get Forma?":     "Where do I get Forma?",
	}
	for input, want := range cases {
		if got := expandAcquisitionQuery(input, detectQueryIntent(input)); got != want {
			t.Errorf("expandAcquisitionQuery(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestRelatedTitles(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "clan", Name: "Clan", Kind: "curated_markdown", Role: "guidance"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "clan", ExternalID: "modding", Title: "Modding Weapons",
		ContentHash: "guide", FactType: "builds", Role: "guidance",
		RelatedPages: []string{"Damage", "Serration"},
	}, []kb.ChunkInput{{Heading: "Modding Weapons > Start", Text: "Start with one base damage mod."}})

	engine := New(store, fakeEmbedder{}, Config{})
	titles, warnings := engine.relatedTitles(ctx, []kb.Guidance{{
		DocumentID: kb.DocumentID("clan", "modding"),
		Title:      "Modding Weapons",
	}})
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if len(titles) != 2 || titles[0] != "Damage" || titles[1] != "Serration" {
		t.Fatalf("unexpected related titles: %#v", titles)
	}
}

func TestEmbeddingTimeoutFallsBackToText(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "serration", Title: "Serration",
		ContentHash: "serration", FactType: "items", Role: "facts",
	}, []kb.ChunkInput{{Heading: "Serration > Overview", Text: "Serration adds base damage to rifles."}})

	engine := New(store, slowEmbedder{}, Config{EmbeddingTimeout: 10 * time.Millisecond})
	result, err := engine.Retrieve(ctx, Options{Query: "serration", FactType: "items"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Facts) == 0 {
		t.Fatal("expected text search results after embedding timeout")
	}
	if len(result.Warnings) == 0 || !strings.Contains(result.Warnings[0], "embedding failed") {
		t.Fatalf("expected an embedding timeout warning, got %#v", result.Warnings)
	}
}

func TestRetrieveAttachesItemMentions(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.ReplaceItems(ctx, "test", 2, []kb.ItemRecord{
		{ID: "primed-streamline", Name: "Primed Streamline", Category: "Mods", ItemType: "Warframe Mod", Unreleased: true},
	}, "now"); err != nil {
		t.Fatal(err)
	}

	engine := New(store, fakeEmbedder{}, Config{DisableVector: true})
	result, err := engine.Retrieve(ctx, Options{
		Query:    "How to get Primed Streamline?",
		FactType: "items",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 {
		t.Fatalf("expected one item match, got %#v", result.Items)
	}
	if result.Items[0].Name != "Primed Streamline" || !result.Items[0].Unreleased {
		t.Fatalf("unexpected item match: %#v", result.Items[0])
	}
}
