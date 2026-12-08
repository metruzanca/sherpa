package retrieve

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/config"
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
	if !isAdviceQuery("where to farm morphics", "mechanics") {
		t.Fatal("where to farm questions should use the guidance lane")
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

func TestRetrieveMetaKeepsGuidanceOnly(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "clan", Name: "Clan", Kind: "curated_markdown", Role: "guidance"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "sherpa", URL: "https://wiki.warframe.com/w/Sherpa",
		Title: "Sherpa", ContentHash: "wiki-1", FactType: "mechanics", Role: "facts",
	}, []kb.ChunkInput{
		{Heading: "Sherpa > Overview", Text: "Sherpa is a Warframe character and this page is unrelated to the bot."},
	})
	insertDoc(t, store, kb.Document{
		SourceID: "clan", ExternalID: "how-sherpa-works", Title: "How Sherpa Works and Improves",
		URL:         "https://github.com/metruzanca/sherpa/tree/main/curated/warframe",
		ContentHash: "guide-meta", FactType: "meta", Role: "guidance", Priority: 2,
	}, []kb.ChunkInput{
		{Heading: "How Sherpa Works and Improves > Rate an answer", Text: "Answers carry a thumbs up and a thumbs down reaction, and the vote is reviewed by a person."},
	})

	engine := New(store, fakeEmbedder{}, Config{GuidanceLimit: 2, FactLimit: 4, GuidanceMaxChars: 5000})
	result, err := engine.Retrieve(ctx, Options{Query: "How can I help improve Sherpa?", FactType: "meta"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Guidance) != 1 || result.Guidance[0].Title != "How Sherpa Works and Improves" {
		t.Fatalf("expected the meta guide, got %#v", result.Guidance)
	}
	if len(result.Facts) != 0 {
		t.Fatalf("meta questions must not carry facts, got %#v", result.Facts)
	}
	if result.Weak {
		t.Fatal("expected a confident result")
	}
}

func TestRetrieveFollowUpKeepsAdviceGuidance(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "clan", Name: "Clan", Kind: "curated_markdown", Role: "guidance"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "clan", ExternalID: "steel-path-farming", Title: "Steel Path Farming",
		ContentHash: "guide-3", FactType: "builds", Role: "guidance", Priority: 8,
	}, []kb.ChunkInput{
		{Heading: "Steel Path Farming > Bulk", Text: "A lot of resources come from Steel Path, where every drop chance doubles."},
	})

	engine := New(store, fakeEmbedder{}, Config{GuidanceLimit: 2, FactLimit: 4, GuidanceMaxChars: 5000})
	result, err := engine.Retrieve(ctx, Options{
		Query:    "trying to get a lot of it fast",
		FactType: "mechanics",
		Context:  []string{"where to farm morphics"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Guidance) != 1 || result.Guidance[0].Title != "Steel Path Farming" {
		t.Fatalf("follow-up dropped the advice lane, got %#v", result.Guidance)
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
		trigger     bool
		subject     string
	}{
		{"What are mods?", true, false, false, "mods"},
		{"What is a Warframe?", true, false, false, "warframe"},
		{"What is Incarnon?", true, false, false, "incarnon"},
		{"What is The Steel Path?", true, false, false, "steel path"},
		{"What is a Kuva Lich?", true, false, false, "kuva lich"},
		{"What is Platinum used for?", true, false, false, "platinum"},
		{"What does Serration do?", true, false, false, "serration"},
		{"How does trading work?", true, false, false, "trading"},
		{"Where do you get Mirage Prime?", false, true, false, ""},
		{"How do I farm Forma?", false, true, false, ""},
		{"How do you get Primed Continuity?", false, true, false, ""},
		{"How to obtain a Kuva Lich?", false, true, false, ""},
		{"How should I mod a rifle?", false, false, false, ""},
		{"How do you proc Arcane Sculptor on Gauss?", false, false, true, ""},
		{"What triggers Arcane Energize?", false, false, true, ""},
	}
	for _, tc := range cases {
		got := detectQueryIntent(tc.query)
		if got.definition != tc.definition || got.acquisition != tc.acquisition || got.trigger != tc.trigger || got.subject != tc.subject {
			t.Errorf("detectQueryIntent(%q) = %+v, want definition=%t acquisition=%t trigger=%t subject=%q",
				tc.query, got, tc.definition, tc.acquisition, tc.trigger, tc.subject)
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

func TestContextTitlesReadsNewestTurnFirst(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Redline", "Molt Efficiency"} {
		insertDoc(t, store, kb.Document{
			SourceID: "wiki", ExternalID: strings.ToLower(title), URL: "https://wiki.warframe.com/w/" + strings.ReplaceAll(title, " ", "_"),
			Title: title, ContentHash: title, FactType: "mechanics", Role: "facts",
		}, []kb.ChunkInput{{Heading: title + " > Overview", Text: title + " overview text."}})
	}

	engine := New(store, nil, Config{})
	titles, err := engine.contextTitles(ctx, []string{
		"Redline lasts 30 seconds at max rank.",
		"How much longer if Molt Efficiency is active?",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(titles) != 2 || titles[0] != "Molt Efficiency" || titles[1] != "Redline" {
		t.Fatalf("unexpected context titles: %#v", titles)
	}
}

func TestContextTitlesCapsEachTurn(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Alpha", "Bravo", "Charlie", "Delta"} {
		insertDoc(t, store, kb.Document{
			SourceID: "wiki", ExternalID: title, URL: "https://wiki.warframe.com/w/" + title,
			Title: title, ContentHash: title, FactType: "mechanics", Role: "facts",
		}, []kb.ChunkInput{{Heading: title + " > Overview", Text: title + " overview text."}})
	}

	engine := New(store, nil, Config{})
	titles, err := engine.contextTitles(ctx, []string{"Alpha Bravo Charlie Delta"})
	if err != nil {
		t.Fatal(err)
	}
	if len(titles) != maxTurnTitles {
		t.Fatalf("expected %d titles, got %#v", maxTurnTitles, titles)
	}
	for _, title := range titles {
		if title == "Delta" {
			t.Fatalf("per-turn cap ignored: %#v", titles)
		}
	}
}

func TestTitleFactLimitGrowsWithNamedSubjects(t *testing.T) {
	cases := []struct {
		limit, named, max, want int
	}{
		{4, 0, 6, 4},
		{4, 2, 6, 4},
		{4, 3, 6, 4},
		{4, 5, 6, 6},
		{4, 20, 6, 6},
	}
	for _, tc := range cases {
		if got := titleFactLimit(tc.limit, tc.named, tc.max); got != tc.want {
			t.Fatalf("titleFactLimit(%d, %d, %d) = %d, want %d", tc.limit, tc.named, tc.max, got, tc.want)
		}
	}
}

func TestRetrieveCarriesContextSubject(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "redline", URL: "https://wiki.warframe.com/w/Redline",
		Title: "Redline", ContentHash: "redline", FactType: "mechanics", Role: "facts",
	}, []kb.ChunkInput{
		{Heading: "Redline > Overview", Text: "Duration : 15 / 20 / 25 / 30 s (duration). Push Gauss' battery beyond the redline."},
	})
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "molt-efficiency", URL: "https://wiki.warframe.com/w/Molt_Efficiency",
		Title: "Molt Efficiency", ContentHash: "molt", FactType: "mechanics", Role: "facts",
	}, []kb.ChunkInput{
		{Heading: "Molt Efficiency > Effect", Text: "Grants 6% Ability Duration per second while shields are active, capping at 36%."},
	})

	engine := New(store, nil, Config{DisableVector: true, FactLimit: 4, PointedFactLimit: 4})
	question := Options{Query: "How much longer if Molt Efficiency is active?", FactType: "mechanics"}

	without, err := engine.Retrieve(ctx, question)
	if err != nil {
		t.Fatal(err)
	}
	if kb.HasDocument(without.Facts, "Redline") {
		t.Fatalf("expected the follow-up alone to miss Redline, got %#v", without.Facts)
	}

	question.Context = []string{"Redline lasts 30 seconds at max rank."}
	with, err := engine.Retrieve(ctx, question)
	if err != nil {
		t.Fatal(err)
	}
	if !kb.HasDocument(with.Facts, "Redline") {
		t.Fatalf("expected context to bring Redline back, got %#v", with.Facts)
	}
	if !kb.HasDocument(with.Facts, "Molt Efficiency") {
		t.Fatalf("expected the current question to keep Molt Efficiency, got %#v", with.Facts)
	}
}

func TestDropTitleSubsets(t *testing.T) {
	got := dropTitleSubsets([]string{"Primed Continuity", "Molt Efficiency", "Narrow Minded", "Continuity", "Molt"})
	want := []string{"Primed Continuity", "Molt Efficiency", "Narrow Minded"}
	if len(got) != len(want) {
		t.Fatalf("dropTitleSubsets = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("dropTitleSubsets = %#v, want %#v", got, want)
		}
	}
}

func TestSubjectChunkPrefersStatsSection(t *testing.T) {
	chunks := []kb.Chunk{
		{Heading: "Alpha > See Also", Text: "pointer"},
		{Heading: "Alpha > Patch History", Text: "log"},
		{Heading: "Alpha > Overview", Text: "numbers"},
	}
	chunk, ok := subjectChunk(chunks, intentSections(false))
	if !ok || chunk.Text != "numbers" {
		t.Fatalf("expected the overview chunk, got %#v", chunk)
	}
}

func TestRetrieveCoversEveryNamedSubject(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Alpha", "Beta", "Gamma"} {
		insertDoc(t, store, kb.Document{
			SourceID: "wiki", ExternalID: strings.ToLower(title), URL: "https://wiki.warframe.com/w/" + title,
			Title: title, ContentHash: title, FactType: "mechanics", Role: "facts",
		}, []kb.ChunkInput{
			{Heading: title + " > See Also", Text: "Alpha Beta Gamma cross references."},
			{Heading: title + " > Overview", Text: title + " has a max duration of 30 seconds."},
		})
	}

	engine := New(store, nil, Config{DisableVector: true, FactLimit: 2, PointedFactLimit: 1})
	result, err := engine.Retrieve(ctx, Options{
		Query:    "What about Alpha, Beta and Gamma?",
		FactType: "mechanics",
	})
	if err != nil {
		t.Fatal(err)
	}
	corpus := ""
	for _, fact := range result.Facts {
		corpus += fact.Text
	}
	for _, title := range []string{"Alpha", "Beta", "Gamma"} {
		if !strings.Contains(corpus, title+" has a max duration") {
			t.Fatalf("missing the %s overview, got %#v", title, result.Facts)
		}
	}
}

func TestRetrieveAddsValidObjectsForTriggerQuestion(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "arcane-sculptor", URL: "https://wiki.warframe.com/w/Arcane_Sculptor",
		Title: "Arcane Sculptor", ContentHash: "sculptor", FactType: "mechanics", Role: "facts",
	}, []kb.ChunkInput{
		{Heading: "Arcane Sculptor > Overview", Text: "Arcane Sculptor locks Ability Efficiency when creating an object."},
		{Heading: "Arcane Sculptor > Notes > Valid Objects", Text: "Atlas Tectonics, Frost Snow Globe, Volt Electric Shield."},
	})
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "gauss", URL: "https://wiki.warframe.com/w/Gauss",
		Title: "Gauss", ContentHash: "gauss", FactType: "mechanics", Role: "facts",
	}, []kb.ChunkInput{{Heading: "Gauss > Overview", Text: "Gauss is a speed Warframe."}})

	engine := New(store, nil, Config{DisableVector: true, FactLimit: 4, PointedFactLimit: 2})
	result, err := engine.Retrieve(ctx, Options{
		Query:    "How do you proc Arcane Sculptor on Gauss?",
		FactType: "mechanics",
	})
	if err != nil {
		t.Fatal(err)
	}
	corpus := ""
	for _, fact := range result.Facts {
		corpus += fact.Text
	}
	if !strings.Contains(corpus, "Atlas Tectonics") {
		t.Fatalf("missing the valid objects chunk, got %#v", result.Facts)
	}
}

func TestRetrieveContextDoesNotOutrankCurrentSubject(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "shock", URL: "https://wiki.warframe.com/w/Shock",
		Title: "Shock", ContentHash: "shock", FactType: "mechanics", Role: "facts",
	}, []kb.ChunkInput{
		{Heading: "Shock > Overview", Text: "Shock deals 200 Electricity damage and chains to nearby enemies."},
	})
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "redline", URL: "https://wiki.warframe.com/w/Redline",
		Title: "Redline", ContentHash: "redline", FactType: "mechanics", Role: "facts",
	}, []kb.ChunkInput{
		{Heading: "Redline > Overview", Text: "Redline lasts 30 seconds and boosts fire rate."},
	})

	engine := New(store, nil, Config{DisableVector: true, FactLimit: 4, PointedFactLimit: 4})
	result, err := engine.Retrieve(ctx, Options{
		Query:    "How much damage does Shock deal?",
		FactType: "mechanics",
		Context:  []string{"Redline lasts 30 seconds at max rank."},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Facts) == 0 || result.Facts[0].Title != "Shock" {
		t.Fatalf("expected Shock to stay on top, got %#v", result.Facts)
	}
}

func TestRetrieveMythUsesOnlyItsGuide(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, &config.Profile{
		Game:      config.GameConfig{Name: "warframe"},
		MythItems: []string{"Keles"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "clan", Name: "Clan", Kind: "curated_markdown", Role: "guidance"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "clan", ExternalID: "keles.md", Title: "Keles and Kuva Keles",
		ContentHash: "keles", FactType: "myth", Role: "guidance", Priority: 9,
	}, []kb.ChunkInput{
		{Heading: "Keles is a Grineer quad-barrel burst rifle", Text: "Keles is a Grineer primary that fires four rounds at once and drops in the Plains of Eidolon."},
	})
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	insertDoc(t, store, kb.Document{
		SourceID: "wiki", ExternalID: "Keles", Title: "Keles", URL: "https://wiki.warframe.com/w/Keles",
		ContentHash: "wiki-keles", FactType: "mechanics", Role: "facts",
	}, []kb.ChunkInput{
		{Heading: "Keles > Debunk", Text: "Keles is not a real weapon. It is a joke."},
	})

	// A definition question is mechanics, not advice, so this also proves the
	// myth check forces the guidance lane instead of relying on a build marker.
	engine := New(store, fakeEmbedder{}, Config{FactLimit: 3, GuidanceMinScore: 0.001})
	result, err := engine.Retrieve(ctx, Options{Query: "What is Keles?", FactType: "mechanics"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Myth {
		t.Fatal("expected the query to be marked as a myth")
	}
	if len(result.Guidance) == 0 || result.Guidance[0].Title != "Keles and Kuva Keles" {
		t.Fatalf("myth guide was not retrieved: %#v", result.Guidance)
	}
	if len(result.Facts) != 0 {
		t.Fatalf("myth retrieval should not return facts: %#v", result.Facts)
	}
	if len(result.Items) != 0 {
		t.Fatalf("myth retrieval should not return items: %#v", result.Items)
	}
}

func TestBuildGuidanceCarriesBuildMarker(t *testing.T) {
	chunks := []kb.Chunk{{
		DocumentID: "clan-guided:gauss",
		Title:      "Gauss Thermal Transfer Build",
		Text:       "Cast cold, then heat.",
		Build:      true,
		Credit:     "Kyaii",
	}}
	guidance := buildGuidance(chunks, chunks[0], 5000)
	if !guidance.Build {
		t.Fatal("guidance lost the build marker")
	}
	if guidance.Credit != "Kyaii" {
		t.Fatalf("guidance lost the credit: %#v", guidance)
	}
}

func TestDropInactiveFactsRemovesDeprecated(t *testing.T) {
	facts := []kb.Chunk{
		{Title: "Damage 2.0", Status: "deprecated"},
		{Title: "Damage 2.0/Alloy Armor", Status: "stale"},
		{Title: "Damage", Status: "active"},
		{Title: "Unstamped"},
	}
	kept := dropInactiveFacts(facts)
	if len(kept) != 2 {
		t.Fatalf("kept %d facts, want 2: %#v", len(kept), kept)
	}
	if kept[0].Title != "Damage" || kept[1].Title != "Unstamped" {
		t.Fatalf("unexpected facts kept: %#v", kept)
	}
}
