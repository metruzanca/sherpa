package kb

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Deprecation retires documents whose titles match. Prefix also retires the
// page's subpages, so "Damage_2.0" covers "Damage 2.0/Alloy Armor".
type Deprecation struct {
	Title      string
	Prefix     bool
	ReplacedBy string
}

// DeprecatedPage is a retired page that a question named.
type DeprecatedPage struct {
	Title        string
	SupersededBy string
}

// Deprecate tombstones matching documents: their chunks and vectors are
// deleted, so the text cannot be retrieved, and the row is kept as a
// deprecated record so the bot still knows the page existed. It returns the
// number of documents retired.
func (s *Store) Deprecate(ctx context.Context, sourceID string, rules []Deprecation) (int, error) {
	prepared := make([]Deprecation, 0, len(rules))
	for _, rule := range rules {
		title := normalizeTitle(rule.Title)
		if title == "" {
			continue
		}
		prepared = append(prepared, Deprecation{
			Title:      title,
			Prefix:     rule.Prefix,
			ReplacedBy: strings.TrimSpace(rule.ReplacedBy),
		})
	}
	if len(prepared) == 0 {
		return 0, nil
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT id, title FROM documents WHERE source_id = ? AND status = 'active'`,
		sourceID,
	)
	if err != nil {
		return 0, fmt.Errorf("cannot read documents to deprecate: %w", err)
	}
	type target struct {
		id         string
		replacedBy string
	}
	var targets []target
	for rows.Next() {
		var id, title string
		if err := rows.Scan(&id, &title); err != nil {
			rows.Close()
			return 0, fmt.Errorf("cannot scan document to deprecate: %w", err)
		}
		normalized := normalizeTitle(title)
		for _, rule := range prepared {
			if normalized == rule.Title || (rule.Prefix && strings.HasPrefix(normalized, rule.Title+"/")) {
				targets = append(targets, target{id: id, replacedBy: rule.ReplacedBy})
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("cannot read documents to deprecate: %w", err)
	}
	rows.Close()
	if len(targets) == 0 {
		return 0, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("cannot begin deprecation: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339)
	for _, target := range targets {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM vec_chunks WHERE chunk_id IN (SELECT id FROM chunks WHERE document_id = ?)`,
			target.id,
		); err != nil {
			return 0, fmt.Errorf("cannot delete deprecated vectors: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM chunks WHERE document_id = ?`, target.id); err != nil {
			return 0, fmt.Errorf("cannot delete deprecated chunks: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE documents SET status = 'deprecated', superseded_by = ?, fetched_at = ?
			WHERE id = ?
		`, target.replacedBy, now, target.id); err != nil {
			return 0, fmt.Errorf("cannot mark document deprecated: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("cannot commit deprecation: %w", err)
	}
	return len(targets), nil
}

// DeprecatedMentioned returns retired pages named in the question. It matches
// whole words only, skips titles that are also active pages, and caps the
// result so one question cannot pull a pile of retired topics into the prompt.
func (s *Store) DeprecatedMentioned(ctx context.Context, query string) ([]DeprecatedPage, error) {
	normalizedQuery := normalizeTitle(query)
	if normalizedQuery == "" {
		return nil, nil
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT title, superseded_by FROM documents WHERE status = 'deprecated'`,
	)
	if err != nil {
		return nil, fmt.Errorf("cannot read deprecated documents: %w", err)
	}
	defer rows.Close()

	var matches []DeprecatedPage
	seen := make(map[string]bool)
	for rows.Next() {
		var title, supersededBy string
		if err := rows.Scan(&title, &supersededBy); err != nil {
			return nil, fmt.Errorf("cannot scan deprecated document: %w", err)
		}
		normalized := normalizeTitle(title)
		if len([]rune(normalized)) < 4 || seen[normalized] {
			continue
		}
		if !containsWords(normalizedQuery, normalized) {
			continue
		}
		seen[normalized] = true
		matches = append(matches, DeprecatedPage{Title: title, SupersededBy: strings.TrimSpace(supersededBy)})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read deprecated documents: %w", err)
	}
	if len(matches) == 0 {
		return nil, nil
	}

	// A title that is also an active page is current, not retired.
	active, err := s.activeTitles(ctx, matches)
	if err != nil {
		return nil, err
	}
	pages := make([]DeprecatedPage, 0, len(matches))
	for _, page := range matches {
		if active[page.Title] {
			continue
		}
		pages = append(pages, page)
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].Title < pages[j].Title })
	if len(pages) > 2 {
		pages = pages[:2]
	}
	return pages, nil
}

// activeTitles returns the subset of titles that currently exist as active
// documents, so a retired page that came back is not reported as retired.
func (s *Store) activeTitles(ctx context.Context, pages []DeprecatedPage) (map[string]bool, error) {
	titles := make([]any, 0, len(pages))
	for _, page := range pages {
		titles = append(titles, page.Title)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(titles)), ",")
	rows, err := s.db.QueryContext(ctx,
		`SELECT title FROM documents WHERE status = 'active' AND title IN (`+placeholders+`)`,
		titles...,
	)
	if err != nil {
		return nil, fmt.Errorf("cannot read active titles: %w", err)
	}
	defer rows.Close()
	active := make(map[string]bool)
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			return nil, fmt.Errorf("cannot scan active title: %w", err)
		}
		active[title] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read active titles: %w", err)
	}
	return active, nil
}

// containsWords reports whether needle appears in haystack on word boundaries,
// so "artifact" does not match "artifact defense event" inside another word.
func containsWords(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	for start := 0; start <= len(haystack)-len(needle); {
		index := strings.Index(haystack[start:], needle)
		if index < 0 {
			return false
		}
		index += start
		before := rune(0)
		if index > 0 {
			before = rune(haystack[index-1])
		}
		after := rune(0)
		if end := index + len(needle); end < len(haystack) {
			after = rune(haystack[end])
		}
		if !isWordRune(before) && !isWordRune(after) {
			return true
		}
		start = index + 1
	}
	return false
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
