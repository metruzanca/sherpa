package eval

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/retrieve"
)

func TestWriteReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "report.json")
	answer := "Serration is the rifle base damage mod. [Serration](https://wiki.warframe.com/w/Serration)"
	summary := Summary{
		Questions: 1,
		Results: []Result{{
			ID:     "serration-what",
			Answer: answer,
		}},
	}
	if err := WriteReport(path, summary); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Summary Summary `json:"summary"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Summary.Results) != 1 {
		t.Fatalf("expected one result, got %d", len(report.Summary.Results))
	}
	if report.Summary.Results[0].Answer != answer {
		t.Fatalf("unexpected answer %q", report.Summary.Results[0].Answer)
	}
}

func TestGoldenSetParses(t *testing.T) {
	set, err := Load("../../eval/warframe.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Questions) < 20 {
		t.Fatalf("expected the full golden set, got %d questions", len(set.Questions))
	}
}

type fakeEmbedder struct{}

func (fakeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	vectors := make([][]float32, len(texts))
	for i := range texts {
		vectors[i] = []float32{1, 0, 0}
	}
	return vectors, nil
}

func (fakeEmbedder) Dimensions() int { return 3 }
func (fakeEmbedder) Model() string   { return "fake" }

func newEvalStore(t *testing.T) *kb.Store {
	t.Helper()
	store, err := kb.Open(filepath.Join(t.TempDir(), "eval.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestRunKeepsOrderAcrossConcurrency(t *testing.T) {
	store := newEvalStore(t)
	ctx := context.Background()
	if err := store.UpsertSource(ctx, kb.SourceRecord{ID: "wiki", Name: "Wiki", Kind: "mediawiki", Role: "facts"}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Alpha", "Bravo", "Charlie"} {
		if _, err := store.UpsertDocument(ctx, kb.Document{
			SourceID: "wiki", ExternalID: title, Title: title, ContentHash: title,
			FactType: "mechanics", Role: "facts",
		}, []kb.ChunkInput{
			{Heading: title + " > Overview", Text: strings.ToLower(title) + " is a page about the thing."},
		}, [][]float32{{1, 0, 0}}); err != nil {
			t.Fatal(err)
		}
	}

	questions := make([]Question, 0, 3)
	for i, title := range []string{"Alpha", "Bravo", "Charlie"} {
		questions = append(questions, Question{
			ID:            "q" + string(rune('0'+i)),
			Question:      strings.ToLower(title),
			FactType:      "mechanics",
			ExpectSources: []string{title},
			ExpectTerms:   []string{strings.ToLower(title)},
		})
	}
	set := &GoldenSet{Questions: questions}
	engine := retrieve.New(store, fakeEmbedder{}, retrieve.Config{FactLimit: 3})

	sequential, err := Run(ctx, engine, nil, set, RunOptions{Concurrency: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	parallel, err := Run(ctx, engine, nil, set, RunOptions{Concurrency: 4}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Timing differs by definition; compare everything else.
	sequential.DurationMS, parallel.DurationMS = 0, 0
	sequential.WallMS, parallel.WallMS = 0, 0
	for i := range sequential.Results {
		sequential.Results[i].DurationMS = 0
		parallel.Results[i].DurationMS = 0
	}
	if !reflect.DeepEqual(sequential, parallel) {
		t.Fatalf("concurrency changed the summary\nserial: %+v\nparallel: %+v", sequential, parallel)
	}
	for i, result := range parallel.Results {
		if result.ID != questions[i].ID {
			t.Fatalf("result %d is %q, want %q", i, result.ID, questions[i].ID)
		}
	}
	if parallel.Questions != 3 || parallel.SourceHits != 3 || parallel.TermsHit != 3 {
		t.Fatalf("unexpected summary %+v", parallel)
	}
}

func TestRunEmptySet(t *testing.T) {
	summary, err := Run(context.Background(), nil, nil, &GoldenSet{}, RunOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Questions != 0 {
		t.Fatalf("expected no work, got %d questions", summary.Questions)
	}
}

func TestMatchesTitleAndKnowledgeTool(t *testing.T) {
	if !matchesTitle([]string{"Serration", "Primed Streamline"}, "serration") {
		t.Fatal("title match should ignore case")
	}
	if matchesTitle([]string{"Serration"}, "Heavy Caliber") {
		t.Fatal("unmatched title reported a hit")
	}
	if !isKnowledgeTool("search_facts") || !isKnowledgeTool("read_page") {
		t.Fatal("search tools should count as knowledge tools")
	}
	if isKnowledgeTool("query_item_stats") {
		t.Fatal("the item tool is not a knowledge search")
	}
}

func TestAggregateSumsMetrics(t *testing.T) {
	var summary Summary
	aggregate(&summary, Question{}, Result{
		DurationMS: 10, ModelCalls: 2,
		PromptTokens: 5, CompletionTokens: 3, TotalTokens: 8,
	}, true)
	if summary.DurationMS != 10 || summary.ModelCalls != 2 || summary.TotalTokens != 8 {
		t.Fatalf("summary = %+v", summary)
	}
}

func TestCoreQuestions(t *testing.T) {
	all := []Question{
		{ID: "core"},
		{ID: "corpus", CorpusOnly: true},
		{ID: "core-2"},
	}
	core := CoreQuestions(all)
	if len(core) != 2 || core[0].ID != "core" || core[1].ID != "core-2" {
		t.Fatalf("core = %#v", core)
	}
}

func TestLoadRejectsDuplicateIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "eval.yaml")
	data := "questions:\n  - id: same\n    question: one\n  - id: same\n    question: two\n"
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadRejectsEmptyQuestion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "eval.yaml")
	data := "questions:\n  - id: blank\n    question: \"  \"\n"
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "no question text") {
		t.Fatalf("err = %v", err)
	}
}

func TestGoldenSetIsWellFormed(t *testing.T) {
	set, err := Load("../../eval/warframe.yaml")
	if err != nil {
		t.Fatal(err)
	}
	core := CoreQuestions(set.Questions)
	if len(core) == 0 {
		t.Fatal("golden set has no core questions")
	}
	if len(core) == len(set.Questions) {
		t.Fatal("golden set has no corpus-only questions")
	}
}
