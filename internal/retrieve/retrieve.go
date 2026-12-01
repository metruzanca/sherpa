// Package retrieve runs the guidance and fact lanes.
package retrieve

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/llm"
)

// Config controls the two-lane retrieval.
type Config struct {
	GuidanceLimit    int
	FactLimit        int
	Candidates       int
	PerDocument      int
	GuidanceMinScore float64
	GuidanceMaxChars int
	WeakScore        float64
	EmbeddingTimeout time.Duration
	DisableVector    bool
}

// Engine retrieves curated guidance and current facts.
type Engine struct {
	Store    *kb.Store
	Embedder llm.Embedder
	Config   Config
}

// Options is one retrieval request.
type Options struct {
	Query    string
	FactType string
}

// Result is one two-lane retrieval.
type Result struct {
	Guidance []kb.Guidance
	Facts    []kb.Chunk
	Weak     bool
	Warnings []string
}

// New creates a retrieval engine with safe defaults.
func New(store *kb.Store, embedder llm.Embedder, cfg Config) *Engine {
	if cfg.GuidanceLimit <= 0 {
		cfg.GuidanceLimit = 2
	}
	if cfg.FactLimit <= 0 {
		cfg.FactLimit = 6
	}
	if cfg.Candidates <= 0 {
		cfg.Candidates = 20
	}
	if cfg.PerDocument <= 0 {
		cfg.PerDocument = 2
	}
	if cfg.GuidanceMinScore <= 0 {
		cfg.GuidanceMinScore = 0.020
	}
	if cfg.GuidanceMaxChars <= 0 {
		cfg.GuidanceMaxChars = 5000
	}
	if cfg.WeakScore <= 0 {
		cfg.WeakScore = 0.008
	}
	if cfg.EmbeddingTimeout <= 0 {
		cfg.EmbeddingTimeout = 3 * time.Second
	}
	return &Engine{Store: store, Embedder: embedder, Config: cfg}
}

// Retrieve fetches curated guidance first, then uses it to expand the fact
// query. Facts never include guidance documents.
func (e *Engine) Retrieve(ctx context.Context, opts Options) (Result, error) {
	var result Result
	if e == nil || e.Store == nil {
		return result, fmt.Errorf("retriever is not configured")
	}
	if strings.TrimSpace(opts.Query) == "" {
		return result, fmt.Errorf("empty retrieval query")
	}
	intent := detectQueryIntent(opts.Query)

	var queryVector []float32
	if !e.Config.DisableVector {
		queryVector = e.embed(ctx, opts.Query, &result)
	}
	guidanceLimit := e.Config.GuidanceLimit * 2
	if guidanceLimit < 4 {
		guidanceLimit = 4
	}
	guidanceHits, err := e.Store.Search(ctx, kb.SearchOptions{
		Query:       opts.Query,
		Vector:      queryVector,
		FactType:    opts.FactType,
		Role:        "guidance",
		Limit:       guidanceLimit,
		Candidates:  e.Config.Candidates,
		PerDocument: 1,
	})
	if err != nil {
		return result, err
	}
	guidanceMinScore := e.Config.GuidanceMinScore
	if len(queryVector) == 0 {
		// Without embeddings, only the FTS lane can match. Accept that signal
		// instead of silently disabling guidance.
		guidanceMinScore /= 2
	}
	qualified := make([]kb.Chunk, 0, len(guidanceHits))
	for _, hit := range guidanceHits {
		if hit.Relevance >= guidanceMinScore {
			qualified = append(qualified, hit)
		}
	}
	sort.SliceStable(qualified, func(i, j int) bool {
		if qualified[i].Priority != qualified[j].Priority {
			return qualified[i].Priority > qualified[j].Priority
		}
		return qualified[i].Relevance > qualified[j].Relevance
	})
	if len(qualified) > 0 {
		guidance, err := e.expandGuidance(ctx, qualified)
		if err != nil {
			return result, err
		}
		result.Guidance = guidance
	}

	var anchors []string
	if len(result.Guidance) > 0 {
		var warnings []string
		anchors, warnings = e.relatedTitles(ctx, result.Guidance)
		result.Warnings = append(result.Warnings, warnings...)
	}

	factsQuery := opts.Query
	factsVector := queryVector
	if len(result.Guidance) > 0 {
		factsQuery = expandFactsQuery(opts.Query, result.Guidance)
	}

	facts, err := e.Store.Search(ctx, kb.SearchOptions{
		Query:            factsQuery,
		Vector:           factsVector,
		FactType:         opts.FactType,
		Role:             "facts",
		Limit:            e.Config.FactLimit,
		Candidates:       e.Config.Candidates,
		PerDocument:      e.Config.PerDocument,
		BoostOverview:    intent.definition,
		BoostAcquisition: intent.acquisition,
		ExactTitle:       intent.subject,
		AnchorTitles:     anchors,
	})
	if err != nil {
		return result, err
	}

	if len(result.Guidance) > 0 && factsQuery != opts.Query {
		original, err := e.Store.Search(ctx, kb.SearchOptions{
			Query:            opts.Query,
			Vector:           queryVector,
			FactType:         opts.FactType,
			Role:             "facts",
			Limit:            e.Config.FactLimit,
			Candidates:       e.Config.Candidates,
			PerDocument:      e.Config.PerDocument,
			BoostOverview:    intent.definition,
			BoostAcquisition: intent.acquisition,
			ExactTitle:       intent.subject,
			AnchorTitles:     anchors,
		})
		if err == nil {
			facts = mergeFacts(original, facts, e.Config.FactLimit, e.Config.PerDocument)
		}
	}
	result.Facts = facts

	result.Weak = len(result.Facts) == 0 || kb.TopRelevance(result.Facts) < e.Config.WeakScore
	return result, nil
}

func (e *Engine) embed(ctx context.Context, text string, result *Result) []float32 {
	if e.Embedder == nil {
		return nil
	}
	embedCtx := ctx
	var cancel context.CancelFunc
	if e.Config.EmbeddingTimeout > 0 {
		embedCtx, cancel = context.WithTimeout(ctx, e.Config.EmbeddingTimeout)
		defer cancel()
	}
	vectors, err := e.Embedder.Embed(embedCtx, []string{text})
	if err != nil {
		result.Warnings = append(result.Warnings, "embedding failed: "+err.Error())
		return nil
	}
	if len(vectors) != 1 {
		result.Warnings = append(result.Warnings, fmt.Sprintf("embedding returned %d vectors", len(vectors)))
		return nil
	}
	return vectors[0]
}

func (e *Engine) expandGuidance(ctx context.Context, hits []kb.Chunk) ([]kb.Guidance, error) {
	seen := make(map[string]bool)
	out := make([]kb.Guidance, 0, e.Config.GuidanceLimit)
	for _, hit := range hits {
		if seen[hit.DocumentID] {
			continue
		}
		seen[hit.DocumentID] = true
		chunks, err := e.Store.DocumentChunks(ctx, hit.DocumentID)
		if err != nil {
			return nil, err
		}
		if len(chunks) == 0 {
			continue
		}
		out = append(out, buildGuidance(chunks, hit, e.Config.GuidanceMaxChars))
		if len(out) >= e.Config.GuidanceLimit {
			break
		}
	}
	return out, nil
}

func (e *Engine) relatedTitles(ctx context.Context, guidance []kb.Guidance) ([]string, []string) {
	var out []string
	var warnings []string
	seen := make(map[string]bool)
	for _, guide := range guidance {
		pages, err := e.Store.DocumentRelatedPages(ctx, guide.DocumentID)
		if err != nil {
			warnings = append(warnings, "related pages for "+guide.Title+" failed: "+err.Error())
			continue
		}
		for _, page := range pages {
			key := strings.ToLower(strings.ReplaceAll(page, "_", " "))
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, page)
		}
	}
	return out, warnings
}

func buildGuidance(chunks []kb.Chunk, matched kb.Chunk, maxChars int) kb.Guidance {
	first := chunks[0]
	guidance := kb.Guidance{
		DocumentID: first.DocumentID,
		Title:      first.Title,
		SourceID:   first.SourceID,
		URL:        first.URL,
		Patch:      first.Patch,
		Audience:   first.Audience,
		Priority:   first.Priority,
		ReviewedAt: first.PublishedAt,
	}

	total := 0
	for _, chunk := range chunks {
		total += len([]rune(chunk.Text)) + 2
	}
	if total <= maxChars {
		texts := make([]string, 0, len(chunks))
		for _, chunk := range chunks {
			texts = append(texts, chunk.Text)
		}
		guidance.Text = truncateRunes(strings.Join(texts, "\n\n"), maxChars)
		guidance.Truncated = len([]rune(strings.Join(texts, "\n\n"))) > maxChars
		return guidance
	}

	indexByOrdinal := make(map[int]int, len(chunks))
	for index, chunk := range chunks {
		indexByOrdinal[chunk.Ordinal] = index
	}
	var order []int
	if index, ok := indexByOrdinal[matched.Ordinal]; ok {
		order = append(order, index)
		if index-1 >= 0 {
			order = append(order, index-1)
		}
		if index+1 < len(chunks) {
			order = append(order, index+1)
		}
	} else {
		order = append(order, 0)
	}

	headings := make([]string, 0, len(chunks))
	seenHeadings := make(map[string]bool)
	for _, chunk := range chunks {
		if chunk.Heading != "" && !seenHeadings[chunk.Heading] {
			seenHeadings[chunk.Heading] = true
			headings = append(headings, chunk.Heading)
		}
	}

	var b strings.Builder
	if len(headings) > 0 {
		b.WriteString("Outline:\n")
		for _, heading := range headings {
			b.WriteString("- ")
			b.WriteString(heading)
			b.WriteByte('\n')
		}
		b.WriteString("\nSelected sections:\n")
	}
	seenIndexes := make(map[int]bool, len(order))
	for _, index := range order {
		if seenIndexes[index] {
			continue
		}
		seenIndexes[index] = true
		b.WriteString(chunks[index].Text)
		b.WriteString("\n\n")
	}
	guidance.Text = truncateRunes(strings.TrimSpace(b.String()), maxChars)
	guidance.Truncated = true
	return guidance
}

func expandFactsQuery(query string, guidance []kb.Guidance) string {
	parts := make([]string, 0, len(guidance)*2+1)
	for _, guide := range guidance {
		parts = append(parts, guide.Title)
		text := truncateRunes(guide.Text, 1200)
		if text != "" {
			parts = append(parts, text)
		}
	}
	parts = append(parts, query)
	return truncateRunes(strings.Join(parts, "\n"), 2400)
}

func mergeFacts(primary, secondary []kb.Chunk, limit, perDocument int) []kb.Chunk {
	seen := make(map[int64]bool)
	perDoc := make(map[string]int)
	out := make([]kb.Chunk, 0, limit)
	for _, group := range [][]kb.Chunk{primary, secondary} {
		for _, chunk := range group {
			if seen[chunk.ID] {
				continue
			}
			if perDocument > 0 && perDoc[chunk.DocumentID] >= perDocument {
				continue
			}
			seen[chunk.ID] = true
			perDoc[chunk.DocumentID]++
			out = append(out, chunk)
			if len(out) >= limit {
				return out
			}
		}
	}
	return out
}

func truncateRunes(text string, max int) string {
	if max <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max])
}

type queryIntent struct {
	definition  bool
	acquisition bool
	subject     string
}

func detectQueryIntent(query string) queryIntent {
	query = strings.ToLower(strings.TrimSpace(query))
	intent := queryIntent{
		definition: strings.HasPrefix(query, "what is") ||
			strings.HasPrefix(query, "what are") ||
			strings.HasPrefix(query, "what's") ||
			strings.HasPrefix(query, "who is") ||
			strings.HasPrefix(query, "who are") ||
			strings.HasPrefix(query, "define") ||
			strings.HasPrefix(query, "explain"),
		acquisition: strings.Contains(query, "where") ||
			strings.Contains(query, "how do i get") ||
			strings.Contains(query, "how to get") ||
			strings.Contains(query, "drop") ||
			strings.Contains(query, "farm") ||
			strings.Contains(query, "obtain") ||
			strings.Contains(query, "acquire"),
	}
	if intent.definition {
		subject := query
		for _, prefix := range []string{"what is ", "what are ", "what's ", "who is ", "who are ", "define ", "explain "} {
			if strings.HasPrefix(subject, prefix) {
				subject = strings.TrimSpace(subject[len(prefix):])
				break
			}
		}
		subject = strings.Trim(subject, "?.! ")
		subject = strings.TrimPrefix(subject, "a ")
		subject = strings.TrimPrefix(subject, "an ")
		subject = strings.TrimPrefix(subject, "the ")
		subject = strings.TrimSuffix(subject, " used for")
		intent.subject = strings.TrimSpace(subject)
	}
	return intent
}
