package kb

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// DevstreamHit is one Devstream recap chunk that mentions a topic.
type DevstreamHit struct {
	Stream  string `json:"stream"`
	Number  int    `json:"number"`
	Date    string `json:"date,omitempty"`
	Heading string `json:"heading"`
	Text    string `json:"text"`
	URL     string `json:"url"`

	docID string
}

var devstreamDatePattern = regexp.MustCompile(`(?i)aired on ([A-Z][a-z]+ \d{1,2}, \d{4})`)

// SearchDevstreams finds the earliest Devstream recaps that mention every
// word in topic. It orders by stream number, not relevance, which is what
// "first mentioned" needs.
func (s *Store) SearchDevstreams(ctx context.Context, topic string, limit int) ([]DevstreamHit, error) {
	query := devstreamFTSQuery(topic)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 5 {
		limit = 3
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT c.heading, c.text, d.title, d.url, d.id
		FROM chunks_fts f
		JOIN chunks c ON c.id = f.rowid
		JOIN documents d ON d.id = c.document_id
		WHERE chunks_fts MATCH ?
			AND d.status = 'active'
			AND (lower(d.title) LIKE 'devstream %' OR lower(d.title) LIKE 'home devstream %')
		ORDER BY bm25(chunks_fts)
		LIMIT 2000
	`, query)
	if err != nil {
		return nil, fmt.Errorf("devstream search failed: %w", err)
	}
	defer rows.Close()

	seen := make(map[string]bool)
	hits := make([]DevstreamHit, 0, limit)
	for rows.Next() {
		var heading, text, title, url string
		var docID string
		if err := rows.Scan(&heading, &text, &title, &url, &docID); err != nil {
			return nil, fmt.Errorf("cannot read devstream match: %w", err)
		}
		if seen[docID] {
			continue
		}
		number, ok := devstreamNumber(title)
		if !ok {
			continue
		}
		seen[docID] = true
		hits = append(hits, DevstreamHit{
			Stream:  title,
			Number:  number,
			Heading: heading,
			Text:    truncateText(text, 700),
			URL:     url,
			docID:   docID,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read devstream matches: %w", err)
	}

	sort.Slice(hits, func(i, j int) bool { return hits[i].Number < hits[j].Number })
	if len(hits) > limit {
		hits = hits[:limit]
	}
	for i := range hits {
		date, err := s.devstreamDate(ctx, hits[i].docID)
		if err != nil {
			return nil, err
		}
		hits[i].Date = date
	}
	return hits, nil
}

func (s *Store) devstreamDate(ctx context.Context, docID string) (string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT text FROM chunks WHERE document_id = ? ORDER BY ordinal LIMIT 3
	`, docID)
	if err != nil {
		return "", fmt.Errorf("cannot read devstream intro: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return "", fmt.Errorf("cannot read devstream intro: %w", err)
		}
		if match := devstreamDatePattern.FindStringSubmatch(text); len(match) == 2 {
			return match[1], nil
		}
	}
	return "", rows.Err()
}

func devstreamNumber(title string) (int, bool) {
	lower := strings.ToLower(strings.TrimSpace(title))
	if !strings.Contains(lower, "devstream ") {
		return 0, false
	}
	last := lower[strings.LastIndex(lower, " ")+1:]
	number, err := strconv.Atoi(last)
	if err != nil {
		return 0, false
	}
	return number, true
}

func devstreamFTSQuery(topic string) string {
	fields := strings.FieldsFunc(strings.ToLower(topic), func(r rune) bool {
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
	return strings.Join(parts, " AND ")
}
