// Package retrieve runs the guidance and fact lanes.
package retrieve

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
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

// maxContextTitles caps how many titles the earlier turns may add to the fact
// query. A follow-up names one thing, so a handful of anchors is enough to
// keep the subject in reach without dragging the whole conversation along.
const maxContextTitles = 6

// maxTurnTitles keeps one long answer from spending the whole context title
// budget before the turn that actually named the subject is read.
const maxTurnTitles = 3

// Engine retrieves curated guidance and current facts.
type Engine struct {
	Store    *kb.Store
	Embedder llm.Embedder
	Config   Config

	// embedCache avoids paying for the same query twice. The fact and guidance
	// lanes embed the same text, and an eval reuses prompts across runs.
	embedMu    sync.Mutex
	embedCache map[string][]float32
}

// Options is one retrieval request.
type searchOptions struct {
	query    string
	factType string
	// Context holds recent conversation turns, oldest first. Only their titles
	// reach the fact query, so a follow-up keeps the subject of earlier turns.
	context []string
	// Trace, when set, records the decisions behind this retrieval. It is for
	// diagnosing a wrong answer: which titles resolved, which guides were
	// rejected by score, and what the fact lane returned. Nil costs nothing.
	trace *Trace
	// lane is "identify", "facts", or "guidance". The public methods set it.
	lane string

	// limit overrides the active lane's result count.
	limit int
}

// Trace records one retrieval for diagnosis. It is filled only when the caller
// passes a Trace, so the answer path pays no cost.
type Trace struct {
	Query         string
	FactQuery     string
	FactType      string
	UseGuidance   bool
	Myth          bool
	Embedded      bool
	Deprecated    []string
	Mentioned     []string
	ContextTitles []string
	Anchors       []string
	Guidance      []TraceHit
	Rejected      []TraceHit
	Facts         []TraceHit
	Items         []string
	Warnings      []string
	Weak          bool
}

// TraceHit is one chunk a lane considered, with the score that decided it.
type TraceHit struct {
	Title     string
	Heading   string
	URL       string
	Role      string
	Relevance float64
	Score     float64
}

// Result is one two-lane retrieval.
type Result struct {
	Guidance []kb.Guidance
	Facts    []kb.Chunk
	Items    []kb.Item
	// Deprecated lists retired pages the question named. Their text is gone;
	// only the title and replacement are carried, so the answer can say the
	// page is retired without quoting it.
	Deprecated []kb.DeprecatedPage
	Weak       bool
	// Myth marks a question about one of the in-world jokes. The answer
	// comes from its fact_type: myth guide only, never from facts or item data.
	Myth     bool
	Warnings []string
	// GuidanceSuggested reports that the deterministic router would have used
	// the guidance lane for this question. The model path passes it on so an
	// advice question still reaches a guide even though retrieval moved into
	// tools.
	GuidanceSuggested bool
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
func (e *Engine) search(ctx context.Context, opts searchOptions) (Result, error) {
	var result Result
	if e == nil || e.Store == nil {
		return result, fmt.Errorf("retriever is not configured")
	}
	if strings.TrimSpace(opts.query) == "" {
		return result, fmt.Errorf("empty retrieval query")
	}
	trace := opts.trace
	if trace != nil {
		trace.Query = opts.query
		trace.FactType = opts.factType
		defer func() {
			trace.Warnings = append([]string(nil), result.Warnings...)
			trace.Weak = result.Weak
		}()
	}
	intent := detectQueryIntent(opts.query)
	useGuidance := isAdviceQuery(opts.query, opts.factType)
	switch opts.lane {
	case "guidance":
		// An explicit guidance search is not a guess about intent.
		useGuidance = true
	case "facts":
		useGuidance = false
	}
	myth := e.Store.IsMyth(opts.query)
	if myth {
		// A myth question is a definition question to the retriever, but its
		// only source is the in-world guide. Force the guidance lane so a
		// "what is Keles" question does not fall through to a refusal.
		result.Myth = true
		useGuidance = true
	}
	if !useGuidance && len(opts.context) > 0 {
		// A short follow-up like "trying to get a lot of it fast" continues the
		// advice thread of the turn before it.
		useGuidance = isAdviceQuery(opts.context[len(opts.context)-1], opts.factType)
	}
	if trace != nil {
		trace.Myth = myth
		trace.UseGuidance = useGuidance
	}
	result.GuidanceSuggested = useGuidance
	searchQuery := expandAcquisitionQuery(opts.query, intent)
	if title, ok := e.latestNumberedTitle(ctx, opts.query, &result); ok {
		searchQuery += " " + title
		intent.subject = title
	}

	mentioned, err := e.Store.TitlesMentioned(ctx, searchQuery)
	if err != nil {
		result.Warnings = append(result.Warnings, "title lookup failed: "+err.Error())
	}
	mentioned = dropTitleSubsets(mentioned)

	deprecated, err := e.Store.DeprecatedMentioned(ctx, searchQuery)
	if err != nil {
		result.Warnings = append(result.Warnings, "deprecated page lookup failed: "+err.Error())
	} else if len(deprecated) > 0 {
		result.Deprecated = deprecated
		for _, page := range deprecated {
			if page.SupersededBy != "" {
				mentioned = append(mentioned, page.SupersededBy)
			}
		}
	}

	// Item identity is resolved before either lane so the model-driven path
	// still gets WFCD data when it owns retrieval.
	items, err := e.Store.FindItemMentions(ctx, opts.query, 3)
	if err != nil {
		result.Warnings = append(result.Warnings, "item lookup failed: "+err.Error())
	} else {
		result.Items = items
		if trace != nil {
			for _, item := range items {
				trace.Items = append(trace.Items, item.Name)
			}
		}
	}

	contextTitles, err := e.contextTitles(ctx, opts.context)
	if err != nil {
		result.Warnings = append(result.Warnings, "context title lookup failed: "+err.Error())
	}
	contextTitles = dropTitleSubsets(subtractTitles(contextTitles, mentioned))
	factQuery := withContextTitles(searchQuery, contextTitles)
	if trace != nil {
		trace.Mentioned = append([]string(nil), mentioned...)
		trace.ContextTitles = append([]string(nil), contextTitles...)
		for _, page := range result.Deprecated {
			trace.Deprecated = append(trace.Deprecated, page.Title)
		}
	}

	var queryVector []float32
	if !e.Config.DisableVector {
		queryVector = e.embed(ctx, factQuery, &result)
	}
	if useGuidance && opts.lane != "identify" {
		guidanceWant := e.Config.GuidanceLimit
		if opts.limit > 0 {
			guidanceWant = opts.limit
			if guidanceWant > 5 {
				guidanceWant = 5
			}
		}
		guidanceLimit := guidanceWant * 2
		if guidanceLimit < 4 {
			guidanceLimit = 4
		}
		// A meta question is about the bot itself, so it must reach the meta
		// guide. Game guides carry a higher priority and would otherwise fill
		// every guidance slot.
		requireFactType := ""
		if opts.factType == "meta" {
			requireFactType = "meta"
		}
		if myth {
			// The joke guide is the only source, so no ordinary build or
			// mechanics guide can crowd it out or contradict it.
			requireFactType = "myth"
		}
		guidanceHits, err := e.Store.Search(ctx, kb.SearchOptions{
			Query:           searchQuery,
			Vector:          queryVector,
			FactType:        opts.factType,
			Role:            "guidance",
			RequireFactType: requireFactType,
			Limit:           guidanceLimit,
			Candidates:      e.Config.Candidates,
			PerDocument:     1,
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
			} else if trace != nil {
				trace.Rejected = append(trace.Rejected, TraceHit{
					Title:     hit.Title,
					Heading:   hit.Heading,
					URL:       hit.URL,
					Role:      hit.Role,
					Relevance: hit.Relevance,
					Score:     hit.Score,
				})
			}
		}
		if trace != nil {
			for _, hit := range qualified {
				trace.Guidance = append(trace.Guidance, TraceHit{
					Title:     hit.Title,
					Heading:   hit.Heading,
					URL:       hit.URL,
					Role:      hit.Role,
					Relevance: hit.Relevance,
					Score:     hit.Score,
				})
			}
		}
		// Relevance decides first, because a guide that matches the question
		// closely answers it better than a broad guide that happens to mention
		// a word. Priority only breaks a near tie, so a narrow topic is not
		// buried under the core build guides.
		sort.SliceStable(qualified, func(i, j int) bool {
			if qualified[i].Relevance != qualified[j].Relevance {
				return qualified[i].Relevance > qualified[j].Relevance
			}
			return qualified[i].Priority > qualified[j].Priority
		})
		if len(qualified) > 0 {
			guidance, err := e.expandGuidance(ctx, qualified, guidanceWant)
			if err != nil {
				return result, err
			}
			result.Guidance = guidance
		}
	}

	if opts.lane == "identify" || opts.lane == "guidance" {
		if trace != nil {
			trace.FactQuery = factQuery
			trace.Embedded = len(queryVector) > 0
		}
		return result, nil
	}

	if opts.factType == "meta" {
		// A meta question is about the bot, not the game. The matched guide is
		// the whole answer; unrelated wiki facts would only give the model
		// something to cite by mistake.
		if trace != nil {
			trace.FactQuery = factQuery
			trace.Embedded = len(queryVector) > 0
		}
		return result, nil
	}

	if myth {
		// The joke guide is the whole answer. Skipping facts keeps the wiki
		// from contradicting the joke or leaking the page that debunks it.
		if trace != nil {
			trace.FactQuery = factQuery
			trace.Embedded = len(queryVector) > 0
		}
		return result, nil
	}

	var anchors []string
	if len(result.Guidance) > 0 {
		var warnings []string
		anchors, warnings = e.relatedTitles(ctx, result.Guidance)
		result.Warnings = append(result.Warnings, warnings...)
	}
	mentioned = subtractTitles(mentioned, anchors)
	contextTitles = subtractTitles(contextTitles, anchors)
	factQuery = withContextTitles(searchQuery, contextTitles)
	if trace != nil {
		trace.Anchors = append([]string(nil), anchors...)
		trace.Mentioned = append([]string(nil), mentioned...)
		trace.ContextTitles = append([]string(nil), contextTitles...)
		trace.FactQuery = factQuery
		trace.Embedded = len(queryVector) > 0
	}

	factLimit := e.Config.FactLimit
	if opts.limit > 0 {
		factLimit = opts.limit
	} else {
		if !useGuidance && e.Config.PointedFactLimit > 0 && e.Config.PointedFactLimit < factLimit {
			factLimit = e.Config.PointedFactLimit
		}
		factLimit = titleFactLimit(factLimit, len(mentioned)+len(contextTitles), e.Config.FactLimit)
	}
	factCandidates := e.Config.Candidates
	if factCandidates < minFactCandidates {
		factCandidates = minFactCandidates
	}

	facts, err := e.Store.Search(ctx, kb.SearchOptions{
		Query:            factQuery,
		Vector:           queryVector,
		FactType:         opts.factType,
		Role:             "facts",
		Limit:            factLimit,
		Candidates:       factCandidates,
		PerDocument:      e.Config.PerDocument,
		BoostOverview:    intent.definition,
		BoostAcquisition: intent.acquisition,
		ExactTitle:       intent.subject,
		AnchorTitles:     anchors,
		MentionTitles:    mentioned,
		ContextTitles:    contextTitles,
	})
	if err != nil {
		return result, err
	}
	subjectTitles := append(append([]string{}, mentioned...), contextTitles...)
	facts, warnings := e.coverSubjects(ctx, intentSections(intent.acquisition), subjectTitles, facts)
	result.Warnings = append(result.Warnings, warnings...)
	if intent.trigger {
		facts, warnings = e.coverTriggerSections(ctx, subjectTitles, facts)
		result.Warnings = append(result.Warnings, warnings...)
	}
	result.Facts = dropInactiveFacts(facts)
	if trace != nil {
		for _, fact := range result.Facts {
			trace.Facts = append(trace.Facts, TraceHit{
				Title:     fact.Title,
				Heading:   fact.Heading,
				URL:       fact.URL,
				Role:      fact.Role,
				Relevance: fact.Relevance,
				Score:     fact.Score,
			})
		}
	}

	result.Weak = len(result.Facts) == 0 || kb.TopRelevance(result.Facts) < e.Config.WeakScore
	return result, nil
}

// Identify resolves subjects, items, myth, and retired pages without running a
// retrieval lane. The model-driven agent uses it for the pre-model identity
// work.
func (e *Engine) Identify(ctx context.Context, query, factType string, trace *Trace) (Result, error) {
	return e.search(ctx, searchOptions{query: query, factType: factType, trace: trace, lane: "identify"})
}

// SearchFacts runs the fact lane.
func (e *Engine) SearchFacts(ctx context.Context, query, factType string, limit int) (Result, error) {
	return e.search(ctx, searchOptions{query: query, factType: factType, lane: "facts", limit: limit})
}

// SearchGuidance runs the guidance lane.
func (e *Engine) SearchGuidance(ctx context.Context, query, factType string, limit int) (Result, error) {
	return e.search(ctx, searchOptions{query: query, factType: factType, lane: "guidance", limit: limit})
}

// dropInactiveFacts is the last line of defence for retired pages. Their chunks
// are deleted at ingest, so this should never match, but a future query path
// that forgets the status filter must not be able to leak their text.
func dropInactiveFacts(facts []kb.Chunk) []kb.Chunk {
	kept := make([]kb.Chunk, 0, len(facts))
	for _, fact := range facts {
		if fact.Status != "" && fact.Status != "active" {
			continue
		}
		kept = append(kept, fact)
	}
	return kept
}

func (e *Engine) embed(ctx context.Context, text string, result *Result) []float32 {
	if e.Embedder == nil {
		return nil
	}
	key := ""
	if model := e.Embedder.Model(); model != "" {
		key = model + "\x00" + text
	}
	if key != "" {
		e.embedMu.Lock()
		cached, ok := e.embedCache[key]
		e.embedMu.Unlock()
		if ok {
			return cached
		}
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
	vector := vectors[0]
	if key != "" && len(vector) > 0 {
		e.embedMu.Lock()
		if e.embedCache == nil || len(e.embedCache) >= 512 {
			e.embedCache = make(map[string][]float32)
		}
		e.embedCache[key] = vector
		e.embedMu.Unlock()
	}
	return vector
}

func (e *Engine) expandGuidance(ctx context.Context, hits []kb.Chunk, limit int) ([]kb.Guidance, error) {
	seen := make(map[string]bool)
	if limit <= 0 {
		limit = e.Config.GuidanceLimit
	}
	out := make([]kb.Guidance, 0, limit)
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
		if len(out) >= limit {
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

// contextTitles returns titles named in the earlier turns, newest turn first.
// Each turn is read on its own so one long answer cannot spend the whole
// budget before the turn that named the subject.
func (e *Engine) contextTitles(ctx context.Context, turns []string) ([]string, error) {
	if len(turns) == 0 {
		return nil, nil
	}
	out := make([]string, 0, maxContextTitles)
	seen := make(map[string]bool, maxContextTitles)
	for i := len(turns) - 1; i >= 0 && len(out) < maxContextTitles; i-- {
		text := strings.TrimSpace(turns[i])
		if text == "" {
			continue
		}
		titles, err := e.Store.TitlesMentioned(ctx, text)
		if err != nil {
			return out, err
		}
		perTurn := 0
		for _, title := range titles {
			key := titleKey(title)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, title)
			perTurn++
			if perTurn >= maxTurnTitles || len(out) >= maxContextTitles {
				break
			}
		}
	}
	return out, nil
}

// withContextTitles appends the conversation's subject titles to a query. The
// titles are short, so they survive the FTS token cap next to the question.
func withContextTitles(query string, titles []string) string {
	if len(titles) == 0 {
		return query
	}
	return strings.TrimSpace(query + " " + strings.Join(titles, " "))
}

// maxCoveredSubjects caps how many extra chunks the coverage pass may add.
const maxCoveredSubjects = 4

// coverSubjects makes sure every subject title has one section with its
// numbers in the facts. A three-mod question otherwise loses its third subject
// to See Also rows and near duplicates of the first two, and a "where does it
// drop" question can miss the acquisition section entirely.
func (e *Engine) coverSubjects(ctx context.Context, sections, titles []string, facts []kb.Chunk) ([]kb.Chunk, []string) {
	var warnings []string
	added := 0
	for _, title := range titles {
		if added >= maxCoveredSubjects {
			break
		}
		if hasSubjectSection(facts, title, sections) {
			continue
		}
		chunks, err := e.Store.DocumentChunksByTitle(ctx, title, "facts")
		if err != nil {
			warnings = append(warnings, "subject coverage failed for "+title+": "+err.Error())
			continue
		}
		chunk, ok := subjectChunk(chunks, sections)
		if !ok {
			continue
		}
		facts = append(facts, chunk)
		added++
	}
	return facts, warnings
}

// coverTriggerSections adds a valid-objects table for named subjects. A
// question about how something procs needs the list of valid objects, not just
// the overview that says the effect exists. The pass only adds the table when
// the page has one, so it never duplicates the overview chunk.
func (e *Engine) coverTriggerSections(ctx context.Context, titles []string, facts []kb.Chunk) ([]kb.Chunk, []string) {
	var warnings []string
	seen := make(map[int64]bool, len(facts))
	for _, fact := range facts {
		seen[fact.ID] = true
	}
	added := 0
	for _, title := range titles {
		if added >= maxCoveredSubjects {
			break
		}
		chunks, err := e.Store.DocumentChunksByTitle(ctx, title, "facts")
		if err != nil {
			warnings = append(warnings, "trigger coverage failed for "+title+": "+err.Error())
			continue
		}
		for _, chunk := range chunks {
			heading := strings.ToLower(chunk.Heading)
			if !strings.Contains(heading, "valid object") || strings.Contains(heading, "invalid") {
				continue
			}
			if seen[chunk.ID] {
				break
			}
			// Put the table first. A long broad fact list can bury the one
			// section that answers a proc question.
			facts = append([]kb.Chunk{chunk}, facts...)
			seen[chunk.ID] = true
			added++
			break
		}
	}
	return facts, warnings
}

// intentSections orders the sections that answer the question. An acquisition
// question wants the vendor or drop table before the stat description.
func intentSections(acquisition bool) []string {
	if acquisition {
		return []string{"acquisition", "drop location", "overview", "stats", "notes"}
	}
	return []string{"overview", "effect", "stats", "notes"}
}

// hasSubjectSection reports whether the facts already hold a section that is
// likely to answer the question about the title.
func hasSubjectSection(facts []kb.Chunk, title string, sections []string) bool {
	for _, fact := range facts {
		if !strings.EqualFold(fact.Title, title) {
			continue
		}
		for _, section := range sections {
			if strings.Contains(strings.ToLower(fact.Heading), section) {
				return true
			}
		}
	}
	return false
}

// subjectChunk picks the first section from the preference list that exists,
// then any section that is not a pointer or a changelog.
func subjectChunk(chunks []kb.Chunk, sections []string) (kb.Chunk, bool) {
	for _, want := range sections {
		for _, chunk := range chunks {
			if strings.Contains(strings.ToLower(chunk.Heading), want) {
				return chunk, true
			}
		}
	}
	for _, chunk := range chunks {
		heading := strings.ToLower(chunk.Heading)
		if !strings.Contains(heading, "see also") && !strings.Contains(heading, "patch history") {
			return chunk, true
		}
	}
	if len(chunks) > 0 {
		return chunks[0], true
	}
	return kb.Chunk{}, false
}

// dropTitleSubsets removes a mentioned title when another mentioned title
// already contains all of its words, so "Continuity" does not ride along with
// "Primed Continuity" and "Molt" with "Molt Efficiency".
func dropTitleSubsets(titles []string) []string {
	out := make([]string, 0, len(titles))
	for i, title := range titles {
		words := titleWords(title)
		subset := false
		for j, other := range titles {
			if i == j {
				continue
			}
			otherWords := titleWords(other)
			if len(otherWords) <= len(words) {
				continue
			}
			if containsWords(otherWords, words) {
				subset = true
				break
			}
		}
		if !subset {
			out = append(out, title)
		}
	}
	return out
}

func titleWords(title string) []string {
	return strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(title, "_", " ")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func containsWords(haystack, needles []string) bool {
	set := make(map[string]bool, len(haystack))
	for _, word := range haystack {
		set[word] = true
	}
	for _, word := range needles {
		if !set[word] {
			return false
		}
	}
	return true
}

// titleFactLimit grows the fact budget when a question names several subjects,
// so the third named page is not pushed out by See Also rows for the first two.
func titleFactLimit(limit, named, ceiling int) int {
	if named <= 0 {
		return limit
	}
	if want := named + 1; want > limit {
		limit = want
	}
	if ceiling > 0 && limit > ceiling {
		limit = ceiling
	}
	return limit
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
		Build:      first.Build,
		Credit:     first.Credit,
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
	trigger     bool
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
			strings.Contains(query, "how do you get") ||
			strings.Contains(query, "how can i get") ||
			strings.Contains(query, "how to get") ||
			strings.Contains(query, "how to obtain") ||
			strings.Contains(query, "how do you obtain") ||
			strings.Contains(query, "drop") ||
			strings.Contains(query, "farm") ||
			strings.Contains(query, "obtain") ||
			strings.Contains(query, "acquire"),
		trigger: strings.Contains(query, "proc") ||
			strings.Contains(query, "trigger") ||
			strings.Contains(query, "activate") ||
			strings.Contains(query, "apply") ||
			strings.Contains(query, "work on") ||
			strings.Contains(query, "work with") ||
			strings.Contains(query, "count as") ||
			strings.Contains(query, "counts as") ||
			strings.Contains(query, "valid object"),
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
// rather than a pointed fact. Build questions, meta questions about the bot,
// and explicit advice markers use the guidance lane; simple factual questions
// skip it.
func isAdviceQuery(query, factType string) bool {
	if factType == "builds" || factType == "meta" {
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
		"where to farm", "where do i farm", "where can i farm", "where should i farm",
		"best place to farm", "best node to farm",
		"is it good", "is this good",
	}
	for _, marker := range markers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}
