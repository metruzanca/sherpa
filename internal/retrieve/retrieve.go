// Package retrieve runs the guidance and fact lanes.
package retrieve

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/llm"
)

// Config controls the two-lane retrieval.
type Config struct {
	GuidanceLimit    int
	FactLimit        int
	PointedFactLimit int
	Candidates       int
	PerDocument      int
	GuidanceMinScore float64
	GuidanceMaxChars int
	WeakScore        float64
	EmbeddingTimeout time.Duration
	DisableVector    bool
}

// minFactCandidates keeps curated anchors reachable after the corpus grows.
// Large categories such as mods fill a small candidate pool with near
// duplicates before a related page can receive its anchor boost.
const minFactCandidates = 100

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
	Items    []kb.Item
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
	if cfg.PointedFactLimit <= 0 {
		cfg.PointedFactLimit = 3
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
	useGuidance := isAdviceQuery(opts.Query, opts.FactType)
	searchQuery := expandAcquisitionQuery(opts.Query, intent)
	if title, ok := e.latestNumberedTitle(ctx, opts.Query, &result); ok {
		searchQuery += " " + title
		intent.subject = title
	}

	var queryVector []float32
	if !e.Config.DisableVector {
		queryVector = e.embed(ctx, searchQuery, &result)
	}
	if useGuidance {
		guidanceLimit := e.Config.GuidanceLimit * 2
		if guidanceLimit < 4 {
			guidanceLimit = 4
		}
		guidanceHits, err := e.Store.Search(ctx, kb.SearchOptions{
			Query:       searchQuery,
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
	}

	var anchors []string
	if len(result.Guidance) > 0 {
		var warnings []string
		anchors, warnings = e.relatedTitles(ctx, result.Guidance)
		result.Warnings = append(result.Warnings, warnings...)
	}
	mentioned, err := e.Store.TitlesMentioned(ctx, searchQuery)
	if err != nil {
		result.Warnings = append(result.Warnings, "title lookup failed: "+err.Error())
	} else {
		mentioned = subtractTitles(mentioned, anchors)
	}

	factLimit := e.Config.FactLimit
	if !useGuidance && e.Config.PointedFactLimit > 0 && e.Config.PointedFactLimit < factLimit {
		factLimit = e.Config.PointedFactLimit
	}
	factCandidates := e.Config.Candidates
	if factCandidates < minFactCandidates {
		factCandidates = minFactCandidates
	}

	facts, err := e.Store.Search(ctx, kb.SearchOptions{
		Query:            searchQuery,
		Vector:           queryVector,
		FactType:         opts.FactType,
		Role:             "facts",
		Limit:            factLimit,
		Candidates:       factCandidates,
		PerDocument:      e.Config.PerDocument,
		BoostOverview:    intent.definition,
		BoostAcquisition: intent.acquisition,
		ExactTitle:       intent.subject,
		AnchorTitles:     anchors,
		MentionTitles:    mentioned,
	})
	if err != nil {
		return result, err
	}
	result.Facts = facts

	items, err := e.Store.FindItemMentions(ctx, opts.Query, 3)
	if err != nil {
		result.Warnings = append(result.Warnings, "item lookup failed: "+err.Error())
	} else {
		result.Items = items
	}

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

// subtractTitles drops titles already in anchors so a page gets one boost, not
// both the guidance anchor and the weaker mention.
func subtractTitles(all, exclude []string) []string {
	seen := make(map[string]bool, len(exclude))
	for _, title := range exclude {
		seen[titleKey(title)] = true
	}
	out := make([]string, 0, len(all))
	for _, title := range all {
		key := titleKey(title)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, title)
	}
	return out
}

func titleKey(title string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(title), "_", " "))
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

// expandAcquisitionQuery adds unlock and access synonyms to "how to get"
// questions, so the overview that holds the unlock steps ranks above reward
// sections. Where and farm questions are left alone because those are drop
// lookups.
func expandAcquisitionQuery(query string, intent queryIntent) string {
	if !intent.acquisition {
		return query
	}
	lower := strings.ToLower(query)
	if strings.Contains(lower, "unlock") || strings.Contains(lower, "access") {
		return query
	}
	for _, phrase := range []string{
		"how to get", "how do i get", "how can i get", "how to obtain", "how to acquire",
	} {
		if strings.Contains(lower, phrase) {
			return query + " unlock access"
		}
	}
	return query
}

func detectQueryIntent(query string) queryIntent {
	query = strings.ToLower(strings.TrimSpace(query))
	intent := queryIntent{
		definition: strings.HasPrefix(query, "what is") ||
			strings.HasPrefix(query, "what are") ||
			strings.HasPrefix(query, "what's") ||
			strings.HasPrefix(query, "whats ") ||
			strings.HasPrefix(query, "what does") ||
			strings.HasPrefix(query, "what do") ||
			strings.HasPrefix(query, "how does") ||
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
		for _, prefix := range []string{"what is ", "what are ", "what's ", "whats ", "what does ", "what do ", "how does ", "who is ", "who are ", "define ", "explain "} {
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
		subject = strings.TrimSuffix(subject, " do")
		subject = strings.TrimSuffix(subject, " work")
		intent.subject = strings.TrimSpace(subject)
	}
	return intent
}

// latestNumberedTitle resolves "latest Devshort" style questions to the page
// with the highest number. Without this the newest page has no retrieval edge
// over older ones, because the title numbering is not in the question.
func (e *Engine) latestNumberedTitle(ctx context.Context, query string, result *Result) (string, bool) {
	if !hasRecencyIntent(query) {
		return "", false
	}
	for _, word := range latestSubjectWords(query) {
		title, ok, err := e.Store.LatestNumberedTitle(ctx, word)
		if err != nil {
			result.Warnings = append(result.Warnings, "latest title lookup failed: "+err.Error())
			return "", false
		}
		if ok {
			return title, true
		}
	}
	return "", false
}

var recencyWords = map[string]bool{
	"latest": true,
	"newest": true,
	"last":   true,
	"most":   true,
	"recent": true,
}

// latestSkipWords are question words and recency words that never name the
// series a user wants. Without this, "latest" could resolve against a page
// called "Latest Patch Notes".
var latestSkipWords = map[string]bool{
	"about": true, "again": true, "current": true, "does": true,
	"from": true, "have": true, "here": true, "just": true,
	"know": true, "more": true, "news": true, "please": true,
	"reveal": true, "revealed": true, "said": true, "say": true,
	"show": true, "showcase": true, "tell": true, "that": true,
	"this": true, "today": true, "want": true, "week": true,
	"what": true, "when": true, "where": true, "which": true,
	"with": true, "your": true,
}

func hasRecencyIntent(query string) bool {
	for _, word := range latestWords(query) {
		if recencyWords[word] {
			return true
		}
	}
	return false
}

func latestSubjectWords(query string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, word := range latestWords(query) {
		if len(word) < 4 || recencyWords[word] || latestSkipWords[word] || seen[word] {
			continue
		}
		seen[word] = true
		out = append(out, word)
	}
	return out
}

func latestWords(query string) []string {
	return strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// isAdviceQuery reports whether a question wants guidance and a recommendation
// rather than a pointed fact. Build questions and explicit advice markers use
// the guidance lane; simple factual questions skip it.
func isAdviceQuery(query, factType string) bool {
	if factType == "builds" {
		return true
	}
	lower := strings.ToLower(query)
	markers := []string{
		"should i", "should we", "should you",
		"worth it", "worth using", "worth building",
		"bad idea", "rate my", "rate this",
		"how should", "how do i mod", "how to mod",
		"recommend", "improve", "fix my", "help me",
		"which is better", "better than", "good on", "best for", "best",
		"ranking", "rank the", "get lots", "how do i farm", "how to farm", "farming",
		"is it good", "is this good",
	}
	for _, marker := range markers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}
