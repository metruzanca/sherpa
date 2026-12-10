// Package eval runs retrieval and answer checks against a golden set.
package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/metruzanca/sherpa/internal/agent"
	"github.com/metruzanca/sherpa/internal/config"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/retrieve"
	"gopkg.in/yaml.v3"
)

// GoldenSet is a list of evaluation questions.
type GoldenSet struct {
	Questions []Question `yaml:"questions"`
}

// Question is one evaluation case.
type Question struct {
	ID             string   `yaml:"id"`
	Question       string   `yaml:"question"`
	FactType       string   `yaml:"fact_type"`
	Context        []string `yaml:"context"`
	ExpectSources  []string `yaml:"expect_sources"`
	ExpectGuidance []string `yaml:"expect_guidance"`
	ExpectTerms    []string `yaml:"expect_terms"`
	AnswerTerms    []string `yaml:"answer_terms"`
	ExpectItems    []string `yaml:"expect_items"`
	ExpectTool     bool     `yaml:"expect_tool"`
	MaxChars       int      `yaml:"max_chars"`
	ForbidTerms    []string `yaml:"forbid_terms"`
	ForbidSources  []string `yaml:"forbid_sources"`
	// CorpusOnly keeps a question in the cheap corpus check but out of the
	// answered run by default. Use it for page breadth and duplicate behavior.
	CorpusOnly bool `yaml:"corpus_only"`
}

// Result is one evaluated question.
type Result struct {
	ID               string   `json:"id"`
	Question         string   `json:"question"`
	SourceHit        bool     `json:"source_hit"`
	GuidanceExpected bool     `json:"guidance_expected"`
	GuidanceHit      bool     `json:"guidance_hit"`
	TermsHit         int      `json:"terms_hit"`
	TermsTotal       int      `json:"terms_total"`
	AnswerHit        bool     `json:"answer_hit"`
	AnswerTooLong    bool     `json:"answer_too_long,omitempty"`
	ForbiddenTerms   []string `json:"forbidden_terms,omitempty"`
	ForbiddenSources []string `json:"forbidden_sources,omitempty"`
	ItemHits         int      `json:"item_hits,omitempty"`
	ItemTotal        int      `json:"item_total,omitempty"`
	ToolExpected     bool     `json:"tool_expected,omitempty"`
	ToolHit          bool     `json:"tool_hit,omitempty"`
	Refused          bool     `json:"refused,omitempty"`
	InvalidLinks     int      `json:"invalid_links"`
	DurationMS       int64    `json:"duration_ms,omitempty"`
	ModelCalls       int      `json:"model_calls,omitempty"`
	PromptTokens     int      `json:"prompt_tokens,omitempty"`
	CompletionTokens int      `json:"completion_tokens,omitempty"`
	TotalTokens      int      `json:"total_tokens,omitempty"`
	Answer           string   `json:"answer"`
	TopTitles        []string `json:"top_titles"`
	GuidanceTitles   []string `json:"guidance_titles"`
}

// Summary aggregates a run.
type Summary struct {
	Questions         int      `json:"questions"`
	SourceHits        int      `json:"source_hits"`
	GuidanceQuestions int      `json:"guidance_questions"`
	GuidanceHits      int      `json:"guidance_hits"`
	TermsHit          int      `json:"terms_hit"`
	TermsTotal        int      `json:"terms_total"`
	Answers           int      `json:"answers"`
	AnswerHits        int      `json:"answer_hits"`
	LengthChecks      int      `json:"length_checks"`
	LengthHits        int      `json:"length_hits"`
	ForbiddenHits     int      `json:"forbidden_hits"`
	ForbiddenSources  int      `json:"forbidden_sources"`
	ItemExpected      int      `json:"item_expected"`
	ItemHits          int      `json:"item_hits"`
	ToolChecks        int      `json:"tool_checks"`
	ToolHits          int      `json:"tool_hits"`
	Refusals          int      `json:"refusals"`
	InvalidLinks      int      `json:"invalid_links"`
	WallMS            int64    `json:"wall_ms"`
	DurationMS        int64    `json:"duration_ms"`
	ModelCalls        int      `json:"model_calls"`
	PromptTokens      int      `json:"prompt_tokens"`
	CompletionTokens  int      `json:"completion_tokens"`
	TotalTokens       int      `json:"total_tokens"`
	Results           []Result `json:"results"`
}

// Load reads a golden set.
func Load(path string) (*GoldenSet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read eval set: %w", err)
	}
	var set GoldenSet
	if err := yaml.Unmarshal(data, &set); err != nil {
		return nil, fmt.Errorf("cannot parse eval set: %w", err)
	}
	if len(set.Questions) == 0 {
		return nil, fmt.Errorf("eval set has no questions")
	}
	seen := make(map[string]bool, len(set.Questions))
	for i := range set.Questions {
		question := &set.Questions[i]
		question.ID = strings.TrimSpace(question.ID)
		question.Question = strings.TrimSpace(question.Question)
		if question.ID == "" {
			return nil, fmt.Errorf("eval question %d has no id", i+1)
		}
		if question.Question == "" {
			return nil, fmt.Errorf("eval question %q has no question text", question.ID)
		}
		if seen[question.ID] {
			return nil, fmt.Errorf("duplicate eval question id %q", question.ID)
		}
		seen[question.ID] = true
	}
	return &set, nil
}

// CoreQuestions returns the questions an answered run selects by default:
// everything not marked corpus-only.
func CoreQuestions(questions []Question) []Question {
	core := make([]Question, 0, len(questions))
	for _, question := range questions {
		if !question.CorpusOnly {
			core = append(core, question)
		}
	}
	return core
}

// RunOptions controls one run.
type RunOptions struct {
	// Limit caps the number of questions. Zero runs every question.
	Limit int
	// Concurrency is the number of questions evaluated at once. Zero runs one.
	Concurrency int
}

// Run evaluates every question. When ai is non-nil it also generates answers.
func Run(ctx context.Context, retriever *retrieve.Engine, profile *config.Profile, set *GoldenSet, opts RunOptions, ai *agent.Agent) (Summary, error) {
	questions := set.Questions
	if opts.Limit > 0 && len(questions) > opts.Limit {
		questions = questions[:opts.Limit]
	}
	if len(questions) == 0 {
		return Summary{}, nil
	}
	// Ask writes the default back into the agent, so settle it before workers
	// share the agent.
	if ai != nil && ai.MaxChars <= 0 {
		ai.MaxChars = 16000
	}

	workers := opts.Concurrency
	if workers < 1 {
		workers = 1
	}
	if workers > len(questions) {
		workers = len(questions)
	}

	started := time.Now()
	results := make([]Result, len(questions))
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var firstErr error
	var firstErrID string
	var errOnce sync.Once

	jobs := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				result, err := evaluate(runCtx, retriever, profile, questions[i], ai)
				results[i] = result
				if err != nil {
					// Keep the first failure in time, not the first by index.
					// Canceling in-flight questions turns their errors into
					// context canceled, which would otherwise hide a 402.
					errOnce.Do(func() {
						firstErr = err
						firstErrID = questions[i].ID
					})
					cancel()
					return
				}
			}
		}()
	}
	for i := range questions {
		select {
		case jobs <- i:
		case <-runCtx.Done():
		}
		if runCtx.Err() != nil {
			break
		}
	}
	close(jobs)
	wg.Wait()

	if firstErr != nil {
		return Summary{}, fmt.Errorf("cannot evaluate %q: %w", firstErrID, firstErr)
	}

	var summary Summary
	summary.WallMS = time.Since(started).Milliseconds()
	for i, question := range questions {
		aggregate(&summary, question, results[i], ai != nil)
	}
	return summary, nil
}

// evaluate retrieves and optionally answers one question. It owns no shared
// state, so workers can run it concurrently.
func evaluate(ctx context.Context, retriever *retrieve.Engine, profile *config.Profile, question Question, ai *agent.Agent) (Result, error) {
	started := time.Now()
	query := question.Question
	if profile != nil {
		query = profile.ExpandAbbreviations(query)
	}
	factType := question.FactType
	if factType == "" && profile != nil {
		factType = profile.DetectFactType(query)
	}

	var retrieved retrieve.Result
	var err error
	if ai != nil {
		// The agent owns retrieval, so only resolve identity here.
		retrieved, err = retriever.Identify(ctx, query, factType, nil)
	} else {
		// Corpus check: run the same two lanes the search tools use.
		retrieved, err = retriever.SearchFacts(ctx, query, factType, 0)
		var guidance retrieve.Result
		if err == nil {
			guidance, err = retriever.SearchGuidance(ctx, query, factType, 0)
			retrieved.Guidance = guidance.Guidance
		}
	}
	if err != nil {
		return Result{}, fmt.Errorf("cannot retrieve: %w", err)
	}

	result := Result{
		ID:               question.ID,
		Question:         question.Question,
		SourceHit:        len(question.ExpectSources) == 0,
		GuidanceExpected: len(question.ExpectGuidance) > 0,
		TermsTotal:       len(question.ExpectTerms),
		ItemTotal:        len(question.ExpectItems),
		ToolExpected:     question.ExpectTool,
	}
	for _, want := range question.ExpectSources {
		if kb.HasDocument(retrieved.Facts, want) {
			result.SourceHit = true
			break
		}
	}
	for _, want := range question.ExpectGuidance {
		if hasGuidance(retrieved.Guidance, want) {
			result.GuidanceHit = true
			break
		}
	}
	for _, banned := range question.ForbidSources {
		if kb.HasDocument(retrieved.Facts, banned) {
			result.ForbiddenSources = append(result.ForbiddenSources, banned)
		}
	}

	combined := make([]string, 0, len(retrieved.Facts)+len(retrieved.Items))
	for _, chunk := range retrieved.Facts {
		combined = append(combined, chunk.Text)
		if len(result.TopTitles) < 3 {
			result.TopTitles = append(result.TopTitles, chunk.Title)
		}
	}
	for _, item := range retrieved.Items {
		combined = append(combined, item.Name)
		combined = append(combined, item.Effects...)
	}
	for _, guide := range retrieved.Guidance {
		result.GuidanceTitles = append(result.GuidanceTitles, guide.Title)
		combined = append(combined, guide.Title, guide.Text)
	}
	corpus := strings.ToLower(strings.Join(combined, "\n"))
	for _, term := range question.ExpectTerms {
		if strings.Contains(corpus, strings.ToLower(term)) {
			result.TermsHit++
		}
	}

	if ai != nil {
		response, err := ai.Ask(ctx, agent.Request{
			Prompt:            query,
			Author:            "eval",
			History:           evalHistory(question.Context),
			Deprecated:        retrieved.Deprecated,
			Items:             retrieved.Items,
			Myth:              retrieved.Myth,
			FactType:          factType,
			AllowPrice:        factType == "prices",
			GuidanceSuggested: retrieved.GuidanceSuggested,
			CollectSources:    true,
		})
		if err != nil {
			return Result{}, fmt.Errorf("cannot answer: %w", err)
		}
		result.Answer = response.Text
		result.InvalidLinks = response.InvalidLinks
		result.Refused = response.Refused
		result.ModelCalls = response.ModelCalls
		result.PromptTokens = response.Usage.PromptTokens
		result.CompletionTokens = response.Usage.CompletionTokens
		result.TotalTokens = response.Usage.TotalTokens
		// The agent retrieved inside the tool loop, so grade what it actually
		// searched rather than the identity-only pack.
		result.SourceHit = len(question.ExpectSources) == 0
		for _, want := range question.ExpectSources {
			if matchesTitle(response.Sources, want) {
				result.SourceHit = true
				break
			}
		}
		result.GuidanceHit = false
		for _, want := range question.ExpectGuidance {
			if matchesTitle(response.GuidanceTitles, want) {
				result.GuidanceHit = true
				break
			}
		}
		result.ForbiddenSources = nil
		for _, banned := range question.ForbidSources {
			if matchesTitle(response.Sources, banned) {
				result.ForbiddenSources = append(result.ForbiddenSources, banned)
			}
		}
		result.GuidanceTitles = response.GuidanceTitles
		result.TopTitles = response.Sources
		if len(result.TopTitles) > 3 {
			result.TopTitles = result.TopTitles[:3]
		}
		result.TermsHit = 0
		modelCorpus := strings.ToLower(strings.Join(response.Retrieved, "\n"))
		for _, term := range question.ExpectTerms {
			if strings.Contains(modelCorpus, strings.ToLower(term)) {
				result.TermsHit++
			}
		}
		result.ToolHit = false
		if question.ExpectTool {
			for _, name := range response.ToolNames {
				if !isKnowledgeTool(name) {
					result.ToolHit = true
					break
				}
			}
		}
		answerText := strings.ToLower(response.Text)
		answerTerms := question.ExpectTerms
		if len(question.AnswerTerms) > 0 {
			answerTerms = question.AnswerTerms
		}
		result.AnswerHit = len(answerTerms) == 0
		if len(answerTerms) > 0 {
			hit := 0
			for _, term := range answerTerms {
				if strings.Contains(answerText, strings.ToLower(term)) {
					hit++
				}
			}
			result.AnswerHit = hit > 0
		}
		if question.MaxChars > 0 {
			if len([]rune(response.Text)) > question.MaxChars {
				result.AnswerTooLong = true
			}
		}
		for _, term := range question.ForbidTerms {
			if strings.Contains(answerText, strings.ToLower(term)) {
				result.ForbiddenTerms = append(result.ForbiddenTerms, term)
			}
		}
		for _, name := range question.ExpectItems {
			if strings.Contains(answerText, strings.ToLower(name)) {
				result.ItemHits++
			}
		}
	}

	result.DurationMS = time.Since(started).Milliseconds()
	return result, nil
}

// matchesTitle reports whether any retrieved title equals want. Titles are
// exact page or guide names, so case and underscore differences are the only
// normalization needed.
func matchesTitle(titles []string, want string) bool {
	want = strings.TrimSpace(want)
	for _, title := range titles {
		if strings.EqualFold(strings.TrimSpace(title), want) {
			return true
		}
	}
	return false
}

// isKnowledgeTool reports whether a tool only retrieves knowledge. The model
// path always uses these, so an expect_tool question needs a non-knowledge tool
// to count as a hit.
func isKnowledgeTool(name string) bool {
	switch name {
	case "search_facts", "search_guidance", "read_page":
		return true
	}
	return false
}

// aggregate folds one result into the run summary. It only runs after the
// workers finish, so the summary needs no lock.
func aggregate(s *Summary, question Question, result Result, answered bool) {
	s.Questions++
	s.DurationMS += result.DurationMS
	s.ModelCalls += result.ModelCalls
	s.PromptTokens += result.PromptTokens
	s.CompletionTokens += result.CompletionTokens
	s.TotalTokens += result.TotalTokens
	s.TermsHit += result.TermsHit
	s.TermsTotal += result.TermsTotal
	if result.SourceHit {
		s.SourceHits++
	}
	if result.GuidanceExpected {
		s.GuidanceQuestions++
		if result.GuidanceHit {
			s.GuidanceHits++
		}
	}
	s.Results = append(s.Results, result)
	if !answered {
		return
	}
	s.Answers++
	s.InvalidLinks += result.InvalidLinks
	if result.Refused {
		s.Refusals++
	}
	if result.AnswerHit {
		s.AnswerHits++
	}
	if question.MaxChars > 0 {
		s.LengthChecks++
		if !result.AnswerTooLong {
			s.LengthHits++
		}
	}
	if len(result.ForbiddenTerms) > 0 {
		s.ForbiddenHits++
	}
	if len(result.ForbiddenSources) > 0 {
		s.ForbiddenSources++
	}
	s.ItemExpected += result.ItemTotal
	s.ItemHits += result.ItemHits
	if question.ExpectTool {
		s.ToolChecks++
		if result.ToolHit {
			s.ToolHits++
		}
	}
}

// evalHistory turns the case context into the user turns the agent would see
// in Discord, so a follow-up case is answered with the same conversation.
func evalHistory(context []string) []agent.Turn {
	if len(context) == 0 {
		return nil
	}
	turns := make([]agent.Turn, 0, len(context))
	for _, text := range context {
		if strings.TrimSpace(text) == "" {
			continue
		}
		turns = append(turns, agent.Turn{Role: "user", Author: "eval", Content: text})
	}
	return turns
}

// Print writes a readable report.
func (s Summary) Print() {
	answered := s.Answers > 0
	for _, result := range s.Results {
		status := "PASS"
		failed := !result.SourceHit || (result.GuidanceExpected && !result.GuidanceHit) ||
			len(result.ForbiddenSources) > 0
		if answered {
			failed = failed || result.AnswerTooLong || len(result.ForbiddenTerms) > 0 ||
				(result.ItemTotal > 0 && result.ItemHits < result.ItemTotal) ||
				(result.ToolExpected && !result.ToolHit)
		}
		if failed {
			status = "FAIL"
		}
		fmt.Printf("[%s] %s: source=%t terms=%d/%d", status, result.ID, result.SourceHit, result.TermsHit, result.TermsTotal)
		if result.GuidanceExpected {
			fmt.Printf(" guidance=%t", result.GuidanceHit)
		}
		if answered && result.ItemTotal > 0 {
			fmt.Printf(" items=%d/%d", result.ItemHits, result.ItemTotal)
		}
		if answered && result.ToolExpected {
			fmt.Printf(" tool=%t", result.ToolHit)
		}
		if result.AnswerTooLong {
			fmt.Printf(" too_long=true")
		}
		if len(result.ForbiddenTerms) > 0 {
			fmt.Printf(" forbidden=%s", strings.Join(result.ForbiddenTerms, ","))
		}
		if len(result.ForbiddenSources) > 0 {
			fmt.Printf(" forbidden_source=%s", strings.Join(result.ForbiddenSources, ","))
		}
		if result.InvalidLinks > 0 {
			fmt.Printf(" invalid_links=%d", result.InvalidLinks)
		}
		if result.Refused {
			fmt.Printf(" refused=true")
		}
		fmt.Println()
		if !result.SourceHit && len(result.TopTitles) > 0 {
			fmt.Printf("  top results: %s\n", strings.Join(result.TopTitles, ", "))
		}
		if result.GuidanceExpected && !result.GuidanceHit {
			fmt.Printf("  guidance: %s\n", strings.Join(result.GuidanceTitles, ", "))
		}
	}
	mode := "corpus"
	if s.Answers > 0 {
		mode = "answers"
	}
	fmt.Printf("\nSummary (%s): sources %d/%d, terms %d/%d", mode, s.SourceHits, s.Questions, s.TermsHit, s.TermsTotal)
	if s.GuidanceQuestions > 0 {
		fmt.Printf(", guidance %d/%d", s.GuidanceHits, s.GuidanceQuestions)
	}
	if s.Answers > 0 {
		fmt.Printf(", answers %d/%d", s.AnswerHits, s.Answers)
		if s.LengthChecks > 0 {
			fmt.Printf(", length %d/%d", s.LengthHits, s.LengthChecks)
		}
		if s.ForbiddenHits > 0 {
			fmt.Printf(", forbidden %d", s.ForbiddenHits)
		}
		if s.ForbiddenSources > 0 {
			fmt.Printf(", forbidden sources %d", s.ForbiddenSources)
		}
		if s.ItemExpected > 0 {
			fmt.Printf(", items %d/%d", s.ItemHits, s.ItemExpected)
		}
		if s.ToolChecks > 0 {
			fmt.Printf(", tools %d/%d", s.ToolHits, s.ToolChecks)
		}
		if s.Refusals > 0 {
			fmt.Printf(", refusals %d", s.Refusals)
		}
		fmt.Printf(", invalid links %d", s.InvalidLinks)
	}
	fmt.Printf(", wall %s, sum %s, calls %d, tokens %d",
		time.Duration(s.WallMS)*time.Millisecond,
		time.Duration(s.DurationMS)*time.Millisecond,
		s.ModelCalls, s.TotalTokens)
	fmt.Println()
}

func hasGuidance(guidance []kb.Guidance, title string) bool {
	for _, guide := range guidance {
		if strings.EqualFold(guide.Title, title) {
			return true
		}
	}
	return false
}

// WriteReport writes a full run, including answers, as JSON.
func WriteReport(path string, summary Summary) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("cannot create report directory: %w", err)
		}
	}
	report := struct {
		GeneratedAt string  `json:"generated_at"`
		Summary     Summary `json:"summary"`
	}{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Summary:     summary,
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("cannot encode report: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("cannot write report: %w", err)
	}
	return nil
}
