package kb

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// NewswireHit is one dated developer page or recap. Newswire documents are
// dated announcements and developer process, not current game state, so they
// live in their own role and are reachable only through the newswire tool.
type NewswireHit struct {
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Number  int    `json:"number,omitempty"`
	Date    string `json:"date,omitempty"`
	Heading string `json:"heading"`
	Text    string `json:"text"`
	URL     string `json:"url"`

	docID string
}

const (
	newswireUpdates    = "updates"
	newswireDevstreams = "devstreams"
	newswireDevshorts  = "devshorts"
)

var (
	devstreamDatePattern = regexp.MustCompile(`(?i)aired on ([A-Z][a-z]+ \d{1,2}, \d{4})`)
	updateDatePattern    = regexp.MustCompile(`(?i)released (?:in|on) ([0-9]{1,2}(?:st|nd|rd|th)? [A-Z][a-z]+ [0-9]{4})`)
	devshortDatePattern  = regexp.MustCompile(`(?i)went live ([A-Z][a-z]+ [0-9]{1,2}(?:st|nd|rd|th)?)`)
)

// SearchNewswire finds dated update, Devstream, and Devshort material that
// mentions the topic. It never touches the facts lanes: the query is limited to
// documents with role "news". Devstreams keep earliest-first ordering because
// "first mentioned" needs the oldest stream, not the closest match.
func (s *Store) SearchNewswire(ctx context.Context, topic, kind string, limit int) ([]NewswireHit, error) {
	topic = strings.TrimSpace(topic)
	if topic == "" {
		return nil, nil
	}
	kind = normalizeNewswireKind(kind)
	if kind == "" {
		kind = inferNewswireKind(topic)
	}
	if limit <= 0 || limit > 5 {
		limit = 3
	}

	// "latest Devshort" names no topic words that appear in the page, so resolve
	// the highest number first.
	if kind != "" && newswireHasRecencyIntent(topic) {
		title, ok, err := s.latestNewswireTitle(ctx, kind)
		if err != nil {
			return nil, err
		}
		if ok {
			return s.newswireTitleHits(ctx, title, kind)
		}
	}

	query := newswireFTSQuery(topic)
	if query == "" {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.heading, c.text, d.title, d.url, d.id
		FROM chunks_fts f
		JOIN chunks c ON c.id = f.rowid
		JOIN documents d ON d.id = c.document_id
		WHERE chunks_fts MATCH ?
			AND d.status = 'active' AND d.role = 'news'
			AND `+newswireKindFilter(kind)+`
		ORDER BY bm25(chunks_fts)
		LIMIT 2000
	`, query)
	if err != nil {
		return nil, fmt.Errorf("newswire search failed: %w", err)
	}
	defer rows.Close()

	type match struct {
		heading, text, title, url, docID string
	}
	seen := make(map[string]bool)
	matches := make([]match, 0, limit)
	for rows.Next() {
		var m match
		if err := rows.Scan(&m.heading, &m.text, &m.title, &m.url, &m.docID); err != nil {
			return nil, fmt.Errorf("cannot read newswire match: %w", err)
		}
		if seen[m.docID] {
			continue
		}
		seen[m.docID] = true
		matches = append(matches, m)
		if len(matches) >= limit {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read newswire matches: %w", err)
	}
	// Close before the per-document lookups: the store can hold a single
	// connection, and an open cursor would block them.
	rows.Close()

	hits := make([]NewswireHit, 0, len(matches))
	for _, m := range matches {
		overviewHeading, overview, err := s.documentOverview(ctx, m.docID)
		if err != nil {
			return nil, err
		}
		if overviewHeading == "" {
			overviewHeading = m.heading
		}
		body := overview
		if !strings.EqualFold(m.heading, overviewHeading) {
			if body != "" {
				body += "\n"
			}
			body += m.text
		}
		hits = append(hits, NewswireHit{
			Title:   m.title,
			Kind:    newswireKindForTitle(m.title),
			Number:  newswireNumber(m.title),
			Heading: m.heading,
			Text:    truncateText(body, 1400),
			URL:     m.url,
			docID:   m.docID,
		})
	}

	if kind == newswireDevstreams {
		sort.Slice(hits, func(i, j int) bool {
			if hits[i].Number == hits[j].Number {
				return hits[i].Title < hits[j].Title
			}
			return hits[i].Number < hits[j].Number
		})
	}
	for i := range hits {
		date, err := s.newswireDate(ctx, hits[i].docID)
		if err != nil {
			return nil, err
		}
		hits[i].Date = date
	}
	return hits, nil
}

// newswireTitleHits reads one exact newswire page. It is the recency path, so
// the caller already knows the title.
func (s *Store) newswireTitleHits(ctx context.Context, title, kind string) ([]NewswireHit, error) {
	chunks, err := s.DocumentChunksByTitle(ctx, title, "news")
	if err != nil {
		return nil, err
	}
	if len(chunks) == 0 {
		return nil, nil
	}
	body := chunks[0].Text
	if len(chunks) > 1 {
		body += "\n" + chunks[1].Text
	}
	hit := NewswireHit{
		Title:   chunks[0].Title,
		Kind:    newswireKindForTitle(chunks[0].Title),
		Number:  newswireNumber(chunks[0].Title),
		Heading: chunks[0].Heading,
		Text:    truncateText(body, 1400),
		URL:     chunks[0].URL,
		docID:   chunks[0].DocumentID,
	}
	date, err := s.newswireDate(ctx, hit.docID)
	if err != nil {
		return nil, err
	}
	hit.Date = date
	return []NewswireHit{hit}, nil
}

func (s *Store) latestNewswireTitle(ctx context.Context, kind string) (string, bool, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.title FROM documents d
		WHERE d.status = 'active' AND d.role = 'news' AND `+newswireKindFilter(kind),
	)
	if err != nil {
		return "", false, fmt.Errorf("latest newswire title lookup failed: %w", err)
	}
	defer rows.Close()

	best := ""
	bestNumber := -1
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			return "", false, fmt.Errorf("cannot read newswire title: %w", err)
		}
		number := newswireNumber(title)
		if number > bestNumber {
			best = title
			bestNumber = number
		}
	}
	if err := rows.Err(); err != nil {
		return "", false, fmt.Errorf("cannot read newswire titles: %w", err)
	}
	return best, best != "", nil
}

func (s *Store) documentOverview(ctx context.Context, docID string) (string, string, error) {
	var heading, text string
	err := s.db.QueryRowContext(ctx, `
		SELECT heading, text FROM chunks WHERE document_id = ? AND ordinal = 0
	`, docID).Scan(&heading, &text)
	if err == sql.ErrNoRows {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("cannot read newswire overview: %w", err)
	}
	return heading, text, nil
}

// newswireDate reads the first date the page states. Devstreams say "aired on",
// updates say "released in", and Devshorts say "went live".
func (s *Store) newswireDate(ctx context.Context, docID string) (string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT text FROM chunks WHERE document_id = ? ORDER BY ordinal LIMIT 3
	`, docID)
	if err != nil {
		return "", fmt.Errorf("cannot read newswire intro: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return "", fmt.Errorf("cannot read newswire intro: %w", err)
		}
		for _, pattern := range []*regexp.Regexp{devstreamDatePattern, updateDatePattern, devshortDatePattern} {
			if match := pattern.FindStringSubmatch(text); len(match) == 2 {
				return match[1], nil
			}
		}
	}
	return "", rows.Err()
}

func normalizeNewswireKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "updates", "update", "patches", "patch":
		return newswireUpdates
	case "devstreams", "devstream":
		return newswireDevstreams
	case "devshorts", "devshort":
		return newswireDevshorts
	default:
		return ""
	}
}

func inferNewswireKind(topic string) string {
	lower := strings.ToLower(topic)
	switch {
	case strings.Contains(lower, "devshort"):
		return newswireDevshorts
	case strings.Contains(lower, "devstream"):
		return newswireDevstreams
	case strings.Contains(lower, "update") || strings.Contains(lower, "hotfix"):
		return newswireUpdates
	default:
		return ""
	}
}

func newswireKindFilter(kind string) string {
	switch kind {
	case newswireUpdates:
		return "lower(d.title) LIKE 'update %'"
	case newswireDevstreams:
		return "(lower(d.title) LIKE 'devstream %' OR lower(d.title) LIKE 'home devstream %')"
	case newswireDevshorts:
		return "lower(d.title) LIKE 'devshort %'"
	default:
		return "1 = 1"
	}
}

func newswireKindForTitle(title string) string {
	lower := strings.ToLower(strings.TrimSpace(title))
	switch {
	case strings.HasPrefix(lower, "devshort "):
		return "devshort"
	case strings.HasPrefix(lower, "devstream ") || strings.HasPrefix(lower, "home devstream "):
		return "devstream"
	case strings.HasPrefix(lower, "update "):
		return "update"
	default:
		return "news"
	}
}

// newswireNumber reads the leading release number. Updates carry a subtitle
// after the number, while streams end in it.
func newswireNumber(title string) int {
	lower := strings.ToLower(strings.TrimSpace(title))
	if strings.HasPrefix(lower, "update ") {
		rest := strings.TrimSpace(lower[len("update "):])
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		if number, err := strconv.Atoi(rest[:end]); err == nil {
			return number
		}
		return 0
	}
	for _, prefix := range []string{"devstream ", "home devstream ", "devshort "} {
		if !strings.HasPrefix(lower, prefix) {
			continue
		}
		rest := strings.TrimSpace(lower[len(prefix):])
		number, err := strconv.Atoi(rest)
		if err != nil {
			return 0
		}
		return number
	}
	return 0
}

func newswireHasRecencyIntent(topic string) bool {
	for _, field := range strings.FieldsFunc(strings.ToLower(topic), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		switch field {
		case "latest", "newest", "recent", "last":
			return true
		}
	}
	return false
}

func newswireFTSQuery(topic string) string {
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
