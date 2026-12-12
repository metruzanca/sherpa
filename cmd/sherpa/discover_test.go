package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/config"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/settings"
	"github.com/metruzanca/sherpa/internal/sources/mediawiki"
)

func testProfile() *config.Profile {
	return &config.Profile{Sources: []config.SourceConfig{
		{
			ID:                 "wiki",
			Kind:               "mediawiki",
			Role:               "facts",
			Categories:         []string{"Mods"},
			ExcludePatterns:    []string{"/Quotes"},
			DiscoveryTemplates: []string{"ModBox", "ArcaneBox", "WeaponInfoboxAutomatic"},
		},
		{
			ID:         "news",
			Kind:       "mediawiki",
			Role:       "news",
			Categories: []string{"Updates"},
		},
	}}
}

func testDiscoveryValues() settings.Ingest {
	return settings.Ingest{
		Enabled:      true,
		BusyMinutes:  1440,
		QuietMinutes: 1440,
		BusyPages:    5,
		QuietCycles:  3,
		RefreshHours: 24,
		MaxPerCycle:  100,
		MinBytes:     500,
		LookbackDays: 7,
	}
}

type fakeWiki struct {
	events []string
	pages  map[string]string
	leads  map[string]string
}

func (f fakeWiki) handler(t *testing.T) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Query().Get("list") == "recentchanges":
			fmt.Fprintf(w, `{"query":{"recentchanges":[%s]}}`, strings.Join(f.events, ","))
		case r.URL.Query().Get("prop") == "info|categories":
			titles := strings.Split(r.URL.Query().Get("titles"), "|")
			var pages []string
			for _, title := range titles {
				if page, ok := f.pages[title]; ok {
					pages = append(pages, page)
				} else {
					pages = append(pages, fmt.Sprintf(`{"title":%q,"length":100}`, title))
				}
			}
			fmt.Fprintf(w, `{"query":{"pages":[%s]}}`, strings.Join(pages, ","))
		case r.URL.Query().Get("prop") == "revisions":
			titles := strings.Split(r.URL.Query().Get("titles"), "|")
			var pages []string
			for _, title := range titles {
				if lead, ok := f.leads[title]; ok {
					pages = append(pages, fmt.Sprintf(`{"title":%q,"revisions":[{"slots":{"main":{"content":%q}}}]}`, title, lead))
				} else {
					pages = append(pages, fmt.Sprintf(`{"title":%q,"missing":true}`, title))
				}
			}
			fmt.Fprintf(w, `{"query":{"pages":[%s]}}`, strings.Join(pages, ","))
		default:
			t.Errorf("unexpected request: %s", r.URL.RawQuery)
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	})
}

func TestDiscoverRoutesByCategoryAndSkipsNoise(t *testing.T) {
	ctx := context.Background()
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	known := kb.Document{SourceID: "wiki", ExternalID: "known", Title: "Known Page", ContentHash: "known", FactType: "items", Role: "facts"}
	if _, err := store.UpsertDocument(ctx, known, []kb.ChunkInput{{Heading: "Overview", Text: "Known text", ContentHash: "known"}}, [][]float32{{1, 0, 0}}); err != nil {
		t.Fatal(err)
	}

	wiki := fakeWiki{
		events: []string{
			`{"type":"new","title":"New Mod","timestamp":"2026-12-11T01:00:00Z","rcid":1}`,
			`{"type":"new","title":"New Update","timestamp":"2026-12-11T01:01:00Z","rcid":2}`,
			`{"type":"new","title":"Redirect Page","timestamp":"2026-12-11T01:02:00Z","rcid":3}`,
			`{"type":"new","title":"Short Page","timestamp":"2026-12-11T01:03:00Z","rcid":4}`,
			`{"type":"new","title":"Cosmetic","timestamp":"2026-12-11T01:04:00Z","rcid":5}`,
			`{"type":"edit","title":"Known Page","timestamp":"2026-12-11T01:05:00Z","rcid":6}`,
			`{"type":"new","title":"X/Quotes","timestamp":"2026-12-11T01:06:00Z","rcid":7}`,
			`{"type":"new","title":"Both","timestamp":"2026-12-11T01:07:00Z","rcid":8}`,
		},
		pages: map[string]string{
			"New Mod":       `{"title":"New Mod","length":1000,"categories":[{"title":"Category:Mods"}]}`,
			"New Update":    `{"title":"New Update","length":1000,"categories":[{"title":"Category:Updates"}]}`,
			"Redirect Page": `{"title":"Redirect Page","redirect":true,"length":1000}`,
			"Short Page":    `{"title":"Short Page","length":10}`,
			"Cosmetic":      `{"title":"Cosmetic","length":1000,"categories":[{"title":"Category:Cosmetics"}]}`,
			"Known Page":    `{"title":"Known Page","length":100}`,
			"X/Quotes":      `{"title":"X/Quotes","length":1000,"categories":[{"title":"Category:Mods"}]}`,
			"Both":          `{"title":"Both","length":1000,"categories":[{"title":"Category:Updates"},{"title":"Category:Mods"}]}`,
		},
	}
	server := httptest.NewServer(wiki.handler(t))
	defer server.Close()
	client := mediawiki.New(server.URL, "test", nil)
	client.HTTP = server.Client()

	since := mediawiki.ChangeCursor{Timestamp: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)}
	result, err := discoverWikiChanges(ctx, testProfile(), store, client, since, time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC), false, testDiscoveryValues(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Refs["wiki"]; len(got) != 2 || got[0] != "New Mod" || got[1] != "Known Page" {
		t.Fatalf("facts refs = %v", got)
	}
	if got := result.Refs["news"]; len(got) != 2 || got[0] != "New Update" || got[1] != "Both" {
		t.Fatalf("news refs = %v", got)
	}
	if result.SkippedRedirect != 1 || result.SkippedShort != 1 || result.SkippedUnmatched != 2 {
		t.Fatalf("skip counts = %+v", result)
	}
	if len(result.Unmatched) != 2 || !strings.Contains(result.Unmatched[0], "Cosmetic") || !strings.Contains(result.Unmatched[1], "X/Quotes") {
		t.Fatalf("unmatched titles = %v", result.Unmatched)
	}
	if !result.Next.After(since) {
		t.Fatalf("cursor did not advance: %+v", result.Next)
	}
}

func TestDiscoverUsesLeadTemplateForNewItems(t *testing.T) {
	ctx := context.Background()
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	wiki := fakeWiki{
		events: []string{
			`{"type":"new","title":"Kinbound Hornet Strike","timestamp":"2026-12-11T01:00:00Z","rcid":1}`,
			`{"type":"new","title":"Rainwalker Syandana Set","timestamp":"2026-12-11T01:01:00Z","rcid":2}`,
		},
		pages: map[string]string{
			"Kinbound Hornet Strike":  `{"title":"Kinbound Hornet Strike","length":1000}`,
			"Rainwalker Syandana Set": `{"title":"Rainwalker Syandana Set","length":1000}`,
		},
		leads: map[string]string{
			"Kinbound Hornet Strike":  `{{ModBox|}} is a mod.`,
			"Rainwalker Syandana Set": `{{Skinbox|...}} is a cosmetic.`,
		},
	}
	server := httptest.NewServer(wiki.handler(t))
	defer server.Close()
	client := mediawiki.New(server.URL, "test", nil)
	client.HTTP = server.Client()

	since := mediawiki.ChangeCursor{Timestamp: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)}
	result, err := discoverWikiChanges(ctx, testProfile(), store, client, since, time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC), false, testDiscoveryValues(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Refs["wiki"]; len(got) != 1 || got[0] != "Kinbound Hornet Strike" {
		t.Fatalf("refs = %v", got)
	}
	if result.TemplateMatched != 1 {
		t.Fatalf("template matches = %d", result.TemplateMatched)
	}
	if got := result.DynamicRefs["wiki"]; len(got) != 1 || got[0] != "Kinbound Hornet Strike" {
		t.Fatalf("dynamic refs = %v", got)
	}
	if len(result.Unmatched) != 1 || !strings.Contains(result.Unmatched[0], "Rainwalker") {
		t.Fatalf("unmatched = %v", result.Unmatched)
	}
}

func TestDiscoverCapsTitlesAndKeepsBacklog(t *testing.T) {
	ctx := context.Background()
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	wiki := fakeWiki{
		events: []string{
			`{"type":"new","title":"First","timestamp":"2026-12-11T01:00:00Z","rcid":1}`,
			`{"type":"new","title":"Second","timestamp":"2026-12-11T01:01:00Z","rcid":2}`,
		},
		pages: map[string]string{
			"First":  `{"title":"First","length":1000,"categories":[{"title":"Category:Mods"}]}`,
			"Second": `{"title":"Second","length":1000,"categories":[{"title":"Category:Mods"}]}`,
		},
	}
	server := httptest.NewServer(wiki.handler(t))
	defer server.Close()
	client := mediawiki.New(server.URL, "test", nil)
	client.HTTP = server.Client()

	values := testDiscoveryValues()
	values.MaxPerCycle = 1
	since := mediawiki.ChangeCursor{Timestamp: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)}
	result, err := discoverWikiChanges(ctx, testProfile(), store, client, since, time.Date(2026, 12, 11, 2, 0, 0, 0, time.UTC), false, values, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Refs["wiki"]; len(got) != 1 || got[0] != "First" {
		t.Fatalf("refs = %v", got)
	}
	if result.Backlog == 0 {
		t.Fatal("expected backlog")
	}
	want := mediawiki.ChangeCursor{Timestamp: time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC), RCID: 1}
	if result.Next != want {
		t.Fatalf("cursor = %+v, want %+v", result.Next, want)
	}
}

func TestTitleMatchesSource(t *testing.T) {
	src := config.SourceConfig{ID: "wiki", Categories: []string{"Mods"}, SeedPages: []string{"Serration"}}
	if !titleMatchesSource(kb.NormalizeTitle("Serration"), nil, src, nil) {
		t.Fatal("seed did not match")
	}
	if !titleMatchesSource(kb.NormalizeTitle("New Mod"), []string{"mods"}, src, nil) {
		t.Fatal("category did not match")
	}
	if titleMatchesSource(kb.NormalizeTitle("Cosmetic"), []string{"cosmetics"}, src, nil) {
		t.Fatal("unrelated category matched")
	}
	if titleMatchesSource(kb.NormalizeTitle("New Mod"), []string{"mods"}, config.SourceConfig{Categories: []string{"Mods"}, ExcludePatterns: []string{"new"}}, nil) {
		t.Fatal("excluded title matched")
	}
}
