package kb

import (
	"context"
	"fmt"
	"strings"
	"unicode"
)

// CorpusCovers reports whether any active document covers a term. It matches a
// title first, then any chunk whose text holds every significant word. It is a
// coverage probe, not a search: it answers whether the corpus has the subject
// anywhere, so a wrong answer can be told apart from a missing source.
func (s *Store) CorpusCovers(ctx context.Context, term string) (bool, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return false, nil
	}

	var count int
	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM documents
		WHERE status = 'active' AND lower(title) = lower(?)
	`, term).Scan(&count); err != nil {
		return false, fmt.Errorf("corpus title probe failed: %w", err)
	}
	if count > 0 {
		return true, nil
	}

	query := ftsAllQuery(term)
	if query == "" {
		return false, nil
	}
	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM chunks_fts f
		JOIN chunks c ON c.id = f.rowid
		JOIN documents d ON d.id = c.document_id
		WHERE chunks_fts MATCH ? AND d.status = 'active'
	`, query).Scan(&count); err != nil {
		return false, fmt.Errorf("corpus text probe failed: %w", err)
	}
	return count > 0, nil
}

// ftsAllQuery joins the significant words with AND, so a coverage probe needs
// one chunk to hold them all. The search lane uses OR because breadth helps
// ranking; a probe needs a real match.
func ftsAllQuery(text string) string {
	fields := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	parts := make([]string, 0, len(fields))
	seen := make(map[string]bool, len(fields))
	for _, field := range fields {
		if len([]rune(field)) < 2 || seen[field] || stopword(field) {
			continue
		}
		seen[field] = true
		parts = append(parts, `"`+strings.ReplaceAll(field, `"`, `""`)+`"`)
		if len(parts) >= 8 {
			break
		}
	}
	return strings.Join(parts, " AND ")
}
