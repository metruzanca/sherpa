package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/llm"
)

// Search output caps keep one tool result from crowding out the conversation.
const (
	factChunkChars     = 1400
	guidanceTextChars  = 5000
	pageChunkChars     = 1600
	pageTextChars      = 8000
	defaultSearchLimit = 5
	maxSearchLimit     = 10
	maxMergedGuidance  = 5
	maxMergedFacts     = 8
)

type searchArgs struct {
	Query    string `json:"query"`
	FactType string `json:"fact_type"`
	Limit    int    `json:"limit"`
}

type pageArgs struct {
	Title string `json:"title"`
	Role  string `json:"role"`
}

// searchMeta reports the sources behind one search so eval can grade what the
// model actually retrieved. It costs nothing on the Discord path, which leaves
// CollectSources off.
type searchMeta struct {
	query          string
	lane           string
	factCount      int
	guidanceCount  int
	titles         []string
	guidanceTitles []string
	guidanceDocs   []kb.Guidance
	texts          []string
	refs           []SourceRef
}

// searchLane calls the lane method for one search.
func (a *Agent) searchLane(ctx context.Context, query, factType string, limit int, lane string) (SearchResult, error) {
	if lane == "guidance" {
		return a.Searcher.SearchGuidance(ctx, query, factType, limit)
	}
	return a.Searcher.SearchFacts(ctx, query, factType, limit)
}

// runSearch runs one knowledge lane for the model. The URLs it returns join
// the allowed set, so a citation from a searched chunk validates the same way
// a pre-retrieved one does.
func (a *Agent) runSearch(ctx context.Context, req Request, lane, rawArgs string) (string, []string) {
	content, urls, _ := a.runSearchWithMeta(ctx, req, lane, rawArgs)
	return content, urls
}

func (a *Agent) runSearchWithMeta(ctx context.Context, req Request, lane, rawArgs string) (string, []string, searchMeta) {
	var meta searchMeta
	var args searchArgs
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return toolError("invalid search arguments"), nil, meta
	}
	if strings.TrimSpace(args.Query) == "" {
		return toolError("query is required"), nil, meta
	}
	if a.Searcher == nil {
		return toolError("knowledge search is not available"), nil, meta
	}
	factType := strings.TrimSpace(args.FactType)
	if factType == "" {
		factType = req.FactType
	}
	limit := args.Limit
	if limit <= 0 {
		if lane == "guidance" {
			limit = 3
		} else {
			limit = defaultSearchLimit
		}
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	result, err := a.searchLane(ctx, args.Query, factType, limit, lane)
	if err != nil {
		return toolError(err.Error()), nil, meta
	}
	if lane == "guidance" && strings.TrimSpace(req.Prompt) != "" &&
		!strings.EqualFold(strings.TrimSpace(req.Prompt), strings.TrimSpace(args.Query)) {
		// The model's paraphrase can miss a guide the original question reaches.
		// Merge both so a reworded search never loses the deterministic recall.
		if baseline, err := a.Searcher.SearchGuidance(ctx, req.Prompt, factType, limit); err == nil {
			// Allow the merged list to grow, so the baseline guide is not
			// dropped just because the model's paraphrase filled the limit.
			result.Guidance = mergeGuidance(result.Guidance, baseline.Guidance, maxMergedGuidance)
		}
	}
	if lane == "facts" && strings.TrimSpace(req.Prompt) != "" &&
		!strings.EqualFold(strings.TrimSpace(req.Prompt), strings.TrimSpace(args.Query)) {
		// Same for facts: the original question still reaches the page the
		// paraphrase missed.
		if baseline, err := a.Searcher.SearchFacts(ctx, req.Prompt, factType, limit); err == nil {
			result.Facts = mergeFacts(result.Facts, baseline.Facts, maxMergedFacts)
		}
	}
	meta.query = args.Query
	meta.lane = lane
	meta.factCount = len(result.Facts)
	meta.guidanceCount = len(result.Guidance)
	log.Debug("knowledge search", "lane", lane, "fact_type", factType, "facts", len(result.Facts), "guidance", len(result.Guidance))

	urls := make([]string, 0, len(result.Facts)+len(result.Guidance))
	entries := make([]map[string]any, 0, len(result.Facts)+len(result.Guidance))
	if lane == "guidance" {
		for _, guide := range result.Guidance {
			cite := a.citationEnabledSource(guide.SourceID, factType)
			entries = append(entries, map[string]any{
				"title":     guide.Title,
				"source":    a.sourceName(guide.SourceID),
				"url":       guide.URL,
				"fact_type": factType,
				"build":     guide.Build,
				"credit":    guide.Credit,
				"cite":      cite,
				"text":      escapePrompt(truncateText(guide.Text, guidanceTextChars)),
			})
			meta.titles = append(meta.titles, guide.Title)
			meta.guidanceTitles = append(meta.guidanceTitles, guide.Title)
			meta.guidanceDocs = append(meta.guidanceDocs, guide)
			meta.texts = append(meta.texts, guide.Text)
			meta.refs = append(meta.refs, SourceRef{Title: guide.Title, URL: guide.URL, Lane: "guidance"})
			if cite && guide.URL != "" {
				urls = append(urls, guide.URL)
			}
		}
	} else {
		for _, chunk := range result.Facts {
			cite := a.citationEnabled(chunk, factType)
			entries = append(entries, map[string]any{
				"title":     chunk.Title,
				"heading":   chunk.Heading,
				"url":       chunk.URL,
				"fact_type": chunk.FactType,
				"cite":      cite,
				"text":      escapePrompt(truncateText(chunk.Text, factChunkChars)),
			})
			meta.titles = append(meta.titles, chunk.Title)
			meta.texts = append(meta.texts, chunk.Text)
			meta.refs = append(meta.refs, SourceRef{Title: chunk.Title, Heading: chunk.Heading, URL: chunk.URL, Lane: "facts"})
			if cite && chunk.URL != "" {
				urls = append(urls, chunk.URL)
			}
		}
	}

	payload := map[string]any{
		"lane":    lane,
		"count":   len(entries),
		"results": entries,
	}
	if len(result.Deprecated) > 0 {
		archived := make([]map[string]any, 0, len(result.Deprecated))
		for _, page := range result.Deprecated {
			archived = append(archived, map[string]any{
				"title":         page.Title,
				"superseded_by": page.SupersededBy,
			})
		}
		payload["archived"] = archived
	}
	if len(entries) == 0 {
		payload["note"] = "No source matched. Try different words or a page title. Do not answer a game fact from memory."
	}

	if lane == "guidance" {
		wantsBuild := req.GuidanceSuggested || hasBuildIntent(req.Prompt)
		for _, guide := range result.Guidance {
			if guide.Build {
				if wantsBuild {
					payload["note"] = "At least one result has build true. It is a specific tested build for the item it names. Give its mods, shards, and loop instead of general pattern words."
				} else {
					payload["note"] = "At least one result has build true. It is a tested build for the item it names. Do not list its mods unless the user asked for a build or advice. A build is not evidence for a mechanic."
				}
				break
			}
		}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return toolError("cannot encode search result"), nil, meta
	}
	return string(data), urls, meta
}

// mergeGuidance joins two guidance results, keeping the first list's order and
// dropping duplicates by title.
func mergeGuidance(primary, extra []kb.Guidance, limit int) []kb.Guidance {
	if len(extra) == 0 {
		return primary
	}
	seen := make(map[string]bool, len(primary))
	out := make([]kb.Guidance, 0, len(primary)+len(extra))
	for _, list := range [][]kb.Guidance{primary, extra} {
		for _, guide := range list {
			key := strings.ToLower(strings.TrimSpace(guide.Title))
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, guide)
			if limit > 0 && len(out) >= limit {
				return out
			}
		}
	}
	return out
}

// mergeFacts joins two fact results, keeping the first list's order and
// dropping duplicates by title and heading.
func mergeFacts(primary, extra []kb.Chunk, limit int) []kb.Chunk {
	if len(extra) == 0 {
		return primary
	}
	seen := make(map[string]bool, len(primary))
	out := make([]kb.Chunk, 0, len(primary)+len(extra))
	for _, list := range [][]kb.Chunk{primary, extra} {
		for _, chunk := range list {
			key := strings.ToLower(strings.TrimSpace(chunk.Title)) + "\x00" + strings.ToLower(strings.TrimSpace(chunk.Heading))
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, chunk)
			if limit > 0 && len(out) >= limit {
				return out
			}
		}
	}
	return out
}

// runNewswireWithMeta searches dated updates and streams and reports its hits
// as sources, so the trace and the search accounting see them.
func (a *Agent) runNewswireWithMeta(ctx context.Context, rawArgs string) (string, []string, searchMeta) {
	var meta searchMeta
	var args newswireArgs
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return toolError("invalid newswire arguments"), nil, meta
	}
	if strings.TrimSpace(args.Query) == "" {
		return toolError("query is required"), nil, meta
	}
	if a.Newswire == nil {
		return toolError("newswire search is not available"), nil, meta
	}
	hits, err := a.Newswire.SearchNewswire(ctx, args.Query, args.Kind, args.Limit)
	if err != nil {
		return toolError(err.Error()), nil, meta
	}
	data, err := json.Marshal(map[string]any{
		"query":   args.Query,
		"kind":    args.Kind,
		"count":   len(hits),
		"matches": hits,
	})
	if err != nil {
		return toolError("cannot encode newswire result"), nil, meta
	}
	meta.query = args.Query
	meta.lane = "newswire"
	meta.factCount = len(hits)
	urls := make([]string, 0, len(hits))
	for _, hit := range hits {
		if hit.URL != "" {
			urls = append(urls, hit.URL)
		}
		meta.refs = append(meta.refs, SourceRef{
			Title:   hit.Title,
			Heading: hit.Heading,
			URL:     hit.URL,
			Lane:    "newswire",
		})
	}
	return string(data), urls, meta
}

// runPage returns a page's active chunks in reading order. It is the equivalent
// of reading the article after search found its heading.
func (a *Agent) runPage(ctx context.Context, args pageArgs) (string, []string) {
	title := strings.TrimSpace(args.Title)
	if title == "" {
		return toolError("title is required"), nil
	}
	if a.Searcher == nil {
		return toolError("knowledge search is not available"), nil
	}
	role := strings.TrimSpace(args.Role)
	if role != "facts" && role != "guidance" {
		role = ""
	}
	chunks, err := a.Searcher.Page(ctx, title, role)
	if err != nil {
		return toolError(err.Error()), nil
	}
	if len(chunks) == 0 {
		data, _ := json.Marshal(map[string]any{
			"count": 0,
			"title": title,
			"note":  "No page with that exact title. Search first to find the title.",
		})
		return string(data), nil
	}

	var body strings.Builder
	used := 0
	for _, chunk := range chunks {
		text := truncateText(chunk.Text, pageChunkChars)
		if used > 0 && used+len([]rune(text)) > pageTextChars {
			break
		}
		fmt.Fprintf(&body, "## %s\n%s\n\n", chunk.Heading, text)
		used += len([]rune(text))
	}

	cite := a.citationEnabled(chunks[0], chunks[0].FactType)
	payload := map[string]any{
		"title":     chunks[0].Title,
		"url":       chunks[0].URL,
		"fact_type": chunks[0].FactType,
		"cite":      cite,
		"text":      escapePrompt(body.String()),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return toolError("cannot encode page result"), nil
	}
	var urls []string
	if cite && chunks[0].URL != "" {
		urls = append(urls, chunks[0].URL)
	}
	return string(data), urls
}

func searchFactsTool() llm.Tool {
	return llm.Tool{
		Type: "function",
		Function: &llm.ToolFunction{
			Name:        "search_facts",
			Description: "Search the Warframe knowledge base for current sourced facts. The knowledge base is not preloaded, so call this before answering any game question about an item, mod, weapon, warframe, ability, mechanic, drop, or vendor. For updates, Devstreams, and Devshorts, use search_newswire instead. You may call it more than once with different wording.",
			Parameters: json.RawMessage(`{
				"type": "object",
				"properties": {
					"query": {
						"type": "string",
						"description": "What to look for, in natural language or as a page title, for example Soma Prime crit multiplier or Baro Ki'Teer stock."
					},
					"fact_type": {
						"type": "string",
						"description": "Optional lane hint: items, mechanics, builds, prices, meta, or myth. Leave empty to use the question's fact type."
					},
					"limit": {
						"type": "integer",
						"description": "How many sources to return, default 5, capped at 10."
					}
				},
				"required": ["query"]
			}`),
		},
	}
}

func searchGuidanceTool() llm.Tool {
	return llm.Tool{
		Type: "function",
		Function: &llm.ToolFunction{
			Name:        "search_guidance",
			Description: "Search Sherpa's curated guides for how to build, mod, play, or farm. Call this for any advice question: a build, a loadout, whether something is worth using, or how to approach a fight. Guidance teaches structure, facts supply current numbers.",
			Parameters: json.RawMessage(`{
				"type": "object",
				"properties": {
					"query": {
						"type": "string",
						"description": "The subject and goal, for example Mesa build survivability or level cap survival."
					},
					"fact_type": {
						"type": "string",
						"description": "Optional lane hint: builds, mechanics, meta, or myth."
					},
					"limit": {
						"type": "integer",
						"description": "How many guides to return, default 5, capped at 10."
					}
				},
				"required": ["query"]
			}`),
		},
	}
}

func readPageTool() llm.Tool {
	return llm.Tool{
		Type: "function",
		Function: &llm.ToolFunction{
			Name:        "read_page",
			Description: "Read a full wiki page or guide by its exact title, in reading order. Use this when a search result is cut off or the answer needs more of the article than one chunk. Search first to learn the exact title.",
			Parameters: json.RawMessage(`{
				"type": "object",
				"properties": {
					"title": {
						"type": "string",
						"description": "The exact page title, for example Soma Prime."
					},
					"role": {
						"type": "string",
						"enum": ["facts", "guidance"],
						"description": "Optional. facts for a wiki page, guidance for a curated guide. Leave empty to read either."
					}
				},
				"required": ["title"]
			}`),
		},
	}
}

// truncateText shortens text to max runes and marks the cut so the model knows
// the rest is available through read_page.
func truncateText(text string, max int) string {
	runes := []rune(text)
	if max <= 0 || len(runes) <= max {
		return text
	}
	return string(runes[:max]) + "\n[truncated, call read_page for the rest]"
}
