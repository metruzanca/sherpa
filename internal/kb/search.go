package kb

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const rrfK = 60

// guidanceAnchorBoost lifts the fact pages a matched guide names. It must beat
// the broad similarity that large categories of pages carry, or pages titled
// "Rifle Ammo Mutation" outrank the curated "Mod" and "Damage" pages a build
// answer is built on.
const guidanceAnchorBoost = 0.030

// mentionedTitleBoost is the smaller lift for a title the question names. It
// should break ties without pulling the answer away from a table page that
// mentions the subject in passing.
const mentionedTitleBoost = 0.015

// contextTitleBoost lifts the subject carried over from earlier turns. It stays
// below a title the question names, so a new subject outranks the old one, and
// it is backed by the coverage pass that fetches the carried title directly.
const contextTitleBoost = 0.010

// SearchOptions controls hybrid retrieval.
type SearchOptions struct {
	Query    string
	Vector   []float32
	FactType string
	Role     string
	// RequireFactType, when set, limits both lanes to one fact type. A meta
	// question uses it so the bot's own guide cannot be crowded out by game
	// guides, which carry a higher priority.
	RequireFactType  string
	Limit            int
	Candidates       int
	PerDocument      int
	BoostOverview    bool
	BoostAcquisition bool
	ExactTitle       string
	AnchorTitles     []string
	MentionTitles    []string
	ContextTitles    []string
}

// Search runs FTS5 and vector search, merges them with reciprocal rank fusion,
// and applies source authority.
func (s *Store) Search(ctx context.Context, opts SearchOptions) ([]Chunk, error) {
	if opts.Limit <= 0 {
		opts.Limit = 8
	}
	if opts.Candidates <= 0 {
		opts.Candidates = 20
	}
	if opts.PerDocument <= 0 {
		opts.PerDocument = 2
	}

	scores := make(map[int64]float64)

	if query := ftsQuery(opts.Query); query != "" {
		rows, err := s.db.QueryContext(ctx, `
			SELECT f.rowid FROM chunks_fts f
			JOIN chunks c ON c.id = f.rowid
			JOIN documents d ON d.id = c.document_id
			WHERE chunks_fts MATCH ?
				AND d.status = 'active' AND (? = '' OR d.role = ?)
				AND (? = '' OR d.fact_type = ?)
			ORDER BY bm25(chunks_fts)
			LIMIT ?
		`, query, opts.Role, opts.Role, opts.RequireFactType, opts.RequireFactType, opts.Candidates)
		if err != nil {
			return nil, fmt.Errorf("fts search failed: %w", err)
		}
		rank := 0
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, fmt.Errorf("cannot read fts result: %w", err)
			}
			rank++
			scores[id] += 1.0 / float64(rrfK+rank)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("fts search failed: %w", err)
		}
		rows.Close()
	}

	if len(opts.Vector) > 0 {
		rows, err := s.db.QueryContext(ctx, `
			SELECT chunk_id FROM vec_chunks
			WHERE embedding MATCH vec_f32(?)
				AND chunk_id IN (
					SELECT c.id FROM chunks c
					JOIN documents d ON d.id = c.document_id
					WHERE d.status = 'active' AND (? = '' OR d.role = ?)
						AND (? = '' OR d.fact_type = ?)
				)
			ORDER BY distance
			LIMIT ?
		`, vectorJSON(opts.Vector), opts.Role, opts.Role, opts.RequireFactType, opts.RequireFactType, opts.Candidates)
		if err != nil {
			return nil, fmt.Errorf("vector search failed: %w", err)
		}
		rank := 0
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, fmt.Errorf("cannot read vector result: %w", err)
			}
			rank++
			scores[id] += 1.0 / float64(rrfK+rank)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("vector search failed: %w", err)
		}
		rows.Close()
	}

	if len(scores) == 0 {
		return nil, nil
	}

	ids := make([]int64, 0, len(scores))
	for id := range scores {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.document_id, c.ordinal, c.heading, c.text,
			d.title, d.url, d.source_id, d.fact_type, d.patch, d.revision, d.published_at,
			d.role, d.audience, d.build, d.credit, d.status, d.priority
		FROM chunks c
		JOIN documents d ON d.id = c.document_id
		WHERE c.id IN (`+placeholders+`) AND d.status = 'active' AND (? = '' OR d.role = ?)
			AND (? = '' OR d.fact_type = ?)
	`, append(args, opts.Role, opts.Role, opts.RequireFactType, opts.RequireFactType)...)
	if err != nil {
		return nil, fmt.Errorf("cannot load chunks: %w", err)
	}
	defer rows.Close()

	chunks := make([]Chunk, 0, len(ids))
	for rows.Next() {
		var chunk Chunk
		var build int
		if err := rows.Scan(&chunk.ID, &chunk.DocumentID, &chunk.Ordinal, &chunk.Heading, &chunk.Text,
			&chunk.Title, &chunk.URL, &chunk.SourceID, &chunk.FactType, &chunk.Patch, &chunk.Revision,
			&chunk.PublishedAt, &chunk.Role, &chunk.Audience, &build, &chunk.Credit, &chunk.Status, &chunk.Priority); err != nil {
			return nil, fmt.Errorf("cannot scan chunk: %w", err)
		}
		chunk.Build = build != 0
		chunk.Score = scores[chunk.ID] + s.authorityBoost(chunk.SourceID, opts.FactType, chunk.FactType) +
			0.005*float64(chunk.Priority)
		chunk.Relevance = scores[chunk.ID]
		if opts.Role == "guidance" {
			chunk.Score = chunk.Relevance + 0.005*float64(chunk.Priority)
		} else {
			if opts.BoostOverview && isOverviewHeading(chunk.Heading) {
				chunk.Score += 0.012
			}
			if opts.BoostAcquisition && isAcquisitionHeading(chunk.Heading) {
				chunk.Score += 0.010
			}
			if opts.ExactTitle != "" && sameTitle(chunk.Title, opts.ExactTitle) {
				chunk.Score += 0.030
			}
			if matchesAnyTitle(chunk.Title, opts.AnchorTitles) {
				chunk.Score += guidanceAnchorBoost
			}
			if matchesAnyTitle(chunk.Title, opts.MentionTitles) {
				chunk.Score += mentionedTitleBoost
			}
			if matchesAnyTitle(chunk.Title, opts.ContextTitles) {
				chunk.Score += contextTitleBoost
			}
		}
		chunks = append(chunks, chunk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read chunks: %w", err)
	}

	sort.SliceStable(chunks, func(i, j int) bool {
		if chunks[i].Score == chunks[j].Score {
			return chunks[i].ID < chunks[j].ID
		}
		return chunks[i].Score > chunks[j].Score
	})

	out := make([]Chunk, 0, opts.Limit)
	perDocument := make(map[string]int)
	for _, chunk := range chunks {
		if perDocument[chunk.DocumentID] >= opts.PerDocument {
			continue
		}
		perDocument[chunk.DocumentID]++
		out = append(out, chunk)
		if len(out) >= opts.Limit {
			break
		}
	}
	return out, nil
}

func (s *Store) authorityBoost(sourceID, factType, documentFactType string) float64 {
	if s.profile == nil {
		return 0
	}
	ft := factType
	if ft == "" {
		ft = documentFactType
	}
	authority, ok := s.profile.Authority(sourceID, ft)
	if !ok && documentFactType != "" {
		authority, ok = s.profile.Authority(sourceID, documentFactType)
	}
	if !ok {
		return 0
	}
	maxRank := s.profile.MaxAuthorityRank(ft)
	if maxRank < authority.Rank {
		maxRank = authority.Rank
	}
	return 0.01 * float64(maxRank-authority.Rank+1)
}

func ftsQuery(text string) string {
	fields := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	parts := make([]string, 0, len(fields))
	seen := make(map[string]bool)
	for _, field := range fields {
		if len([]rune(field)) < 2 || seen[field] || stopword(field) {
			continue
		}
		seen[field] = true
		parts = append(parts, `"`+strings.ReplaceAll(field, `"`, `""`)+`"`)
		if len(parts) >= 16 {
			break
		}
	}
	return strings.Join(parts, " OR ")
}

func stopword(word string) bool {
	switch word {
	case "a", "an", "and", "are", "as", "at", "be", "but", "by", "can", "do", "does", "for",
		"from", "get", "got", "how", "i", "if", "in", "is", "it", "its", "me", "my", "of",
		"on", "or", "so", "that", "the", "their", "this", "to", "was", "what", "when",
		"where", "which", "who", "why", "with", "you", "your":
		return true
	default:
		return false
	}
}

func vectorJSON(vector []float32) string {
	var b strings.Builder
	b.Grow(len(vector) * 8)
	b.WriteByte('[')
	for i, value := range vector {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(value), 'f', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}

// TopScore returns the best final score in a result set.
func TopScore(chunks []Chunk) float64 {
	if len(chunks) == 0 {
		return 0
	}
	return chunks[0].Score
}

// TopRelevance returns the best raw retrieval relevance in a result set.
func TopRelevance(chunks []Chunk) float64 {
	if len(chunks) == 0 {
		return 0
	}
	return chunks[0].Relevance
}

// HasDocument reports whether a title is in the result set.
func HasDocument(chunks []Chunk, title string) bool {
	for _, chunk := range chunks {
		if strings.EqualFold(chunk.Title, title) {
			return true
		}
	}
	return false
}

func isOverviewHeading(heading string) bool {
	heading = strings.ToLower(strings.TrimSpace(heading))
	return heading == "overview" || strings.HasSuffix(heading, "> overview")
}

func isAcquisitionHeading(heading string) bool {
	heading = strings.ToLower(heading)
	for _, term := range []string{"acquisition", "drop", "obtained", "reward", "where to get"} {
		if strings.Contains(heading, term) {
			return true
		}
	}
	return false
}

func sameTitle(title, want string) bool {
	return normalizeTitle(title) == normalizeTitle(want)
}

func matchesAnyTitle(title string, wants []string) bool {
	for _, want := range wants {
		if sameTitle(title, want) {
			return true
		}
	}
	return false
}

// NormalizeTitle folds a page title to the form used for comparisons: lower
// case, underscores as spaces, single spaces.
func NormalizeTitle(title string) string {
	return normalizeTitle(title)
}

func normalizeTitle(title string) string {
	title = strings.ToLower(strings.TrimSpace(title))
	title = strings.ReplaceAll(title, "_", " ")
	title = strings.TrimPrefix(title, "the ")
	return strings.Join(strings.Fields(title), " ")
}
