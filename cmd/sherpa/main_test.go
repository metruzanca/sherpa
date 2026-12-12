package main

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/kb"
)

func TestSplitList(t *testing.T) {
	got := splitList(" 123,456 789,, ")
	want := []string{"123", "456", "789"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitList = %v, want %v", got, want)
	}
}

func TestSplitTitlesKeepsSpaces(t *testing.T) {
	got := splitTitles(" Nataruk Build, GunCO ,,")
	want := []string{"Nataruk Build", "GunCO"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitTitles = %v, want %v", got, want)
	}
}

func TestParseItemFilter(t *testing.T) {
	got, err := parseItemFilter("crit_chance>=22.5")
	if err != nil {
		t.Fatal(err)
	}
	want := kb.ItemFilter{Stat: "crit_chance", Op: ">=", Value: 22.5}
	if got != want {
		t.Fatalf("parseItemFilter = %#v, want %#v", got, want)
	}
	if _, err := parseItemFilter("crit_chance"); err == nil {
		t.Fatal("expected an error for a filter without an operator")
	}
	if _, err := parseItemFilter("crit_chance>=high"); err == nil {
		t.Fatal("expected an error for a non-numeric value")
	}
}

func TestItemFilterFlags(t *testing.T) {
	var flags itemFilterFlags
	if err := flags.Set("status_chance>30"); err != nil {
		t.Fatal(err)
	}
	if err := flags.Set("crit_multiplier=3"); err != nil {
		t.Fatal(err)
	}
	if len(flags) != 2 || flags[0].Stat != "status_chance" || flags[1].Value != 3 {
		t.Fatalf("unexpected filters: %#v", flags)
	}
}

func TestRefreshDuration(t *testing.T) {
	cases := []struct {
		hours int
		want  time.Duration
	}{
		{-1, 24 * time.Hour},
		{0, 24 * time.Hour},
		{6, 6 * time.Hour},
		{24, 24 * time.Hour},
	}
	for _, tc := range cases {
		if got := refreshDuration(tc.hours); got != tc.want {
			t.Fatalf("refreshDuration(%d) = %s, want %s", tc.hours, got, tc.want)
		}
	}
}

func TestKnowledgeSearcherPageHidesNewswire(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	for _, source := range []kb.SourceRecord{
		{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"},
		{ID: "news", Name: "News", Kind: "mediawiki", Role: "news"},
	} {
		if err := store.UpsertSource(ctx, source); err != nil {
			t.Fatal(err)
		}
	}
	insert := func(sourceID, title, role string) {
		doc := kb.Document{SourceID: sourceID, ExternalID: title, Title: title, ContentHash: title, FactType: role, Role: role}
		chunks := []kb.ChunkInput{{Heading: title + " > Overview", Text: title + " text", ContentHash: title}}
		if _, err := store.UpsertDocument(ctx, doc, chunks, [][]float32{{1, 0, 0}}); err != nil {
			t.Fatal(err)
		}
	}
	insert("wiki", "Serration", "facts")
	insert("news", "Update 33", "news")

	searcher := &knowledgeSearcher{store: store}
	if chunks, err := searcher.Page(ctx, "Update 33", ""); err != nil || len(chunks) != 0 {
		t.Fatalf("news page should be hidden, got %d chunks err=%v", len(chunks), err)
	}
	if chunks, err := searcher.Page(ctx, "Update 33", "news"); err != nil || len(chunks) != 0 {
		t.Fatalf("news role should still be hidden from read_page, got %d chunks err=%v", len(chunks), err)
	}
	if chunks, err := searcher.Page(ctx, "Serration", ""); err != nil || len(chunks) != 1 {
		t.Fatalf("facts page should be readable, got %d chunks err=%v", len(chunks), err)
	}
}

func TestMergeSeedsDedupesNormalizedTitles(t *testing.T) {
	got := mergeSeeds(
		[]string{"Condition_Overload_(Mechanic)", "Serration"},
		[]string{"condition overload (mechanic)", " Galvanized_Aptitude "},
	)
	want := []string{"Condition_Overload_(Mechanic)", "Serration", "Galvanized_Aptitude"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mergeSeeds = %#v, want %#v", got, want)
	}
}

func TestAnsweredEvalBlock(t *testing.T) {
	if message, blocked := answeredEvalBlock(10, false, 4); blocked || message != "" {
		t.Fatalf("small run blocked: %q", message)
	}
	message, blocked := answeredEvalBlock(183, false, 4)
	if !blocked {
		t.Fatal("full answered run was not blocked")
	}
	if !strings.Contains(message, "183") || !strings.Contains(message, "-full") {
		t.Fatalf("message = %q", message)
	}
	if _, blocked := answeredEvalBlock(183, true, 4); blocked {
		t.Fatal("confirmed full run was blocked")
	}
	if message, _ := answeredEvalBlock(183, false, 0); !strings.Contains(message, "1098") {
		t.Fatalf("expected the default round estimate, got %q", message)
	}
}

func TestDefaultEvalOutput(t *testing.T) {
	if got := defaultEvalOutput(false); got != "./eval/results.json" {
		t.Fatalf("auto report = %q", got)
	}
	if got := defaultEvalOutput(true); got != "./eval/results-answers.json" {
		t.Fatalf("answered report = %q", got)
	}
}

func TestFilterRatings(t *testing.T) {
	ratings := []kb.ResponseRating{
		{MessageID: "1", Vote: "down"},
		{MessageID: "2", Vote: "up"},
		{MessageID: "3", Vote: "down"},
	}
	if got := filterRatings(ratings, ""); len(got) != 3 {
		t.Fatalf("no filter kept %d ratings", len(got))
	}
	down := filterRatings(ratings, "DOWN")
	if len(down) != 2 || down[0].MessageID != "1" || down[1].MessageID != "3" {
		t.Fatalf("down filter = %#v", down)
	}
	if got := filterRatings(ratings, "up"); len(got) != 1 || got[0].MessageID != "2" {
		t.Fatalf("up filter = %#v", got)
	}
}

func TestAnsweredQuestionCount(t *testing.T) {
	cases := []struct {
		total, limit, want int
	}{
		{0, 0, 0},
		{183, 0, 183},
		{183, 25, 25},
		{10, 25, 10},
		{25, 25, 25},
	}
	for _, tc := range cases {
		if got := answeredQuestionCount(tc.total, tc.limit); got != tc.want {
			t.Fatalf("answeredQuestionCount(%d, %d) = %d, want %d", tc.total, tc.limit, got, tc.want)
		}
	}
}
