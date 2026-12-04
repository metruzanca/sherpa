package kb

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// maxTitleAnchors caps how many mentioned titles can boost one query.
const maxTitleAnchors = 8

// LatestNumberedTitle returns the active title that starts with prefix and
// ends in a number, choosing the highest number. It resolves "latest Devshort"
// style questions where the newest page is only identifiable by its title.
func (s *Store) LatestNumberedTitle(ctx context.Context, prefix string) (string, bool, error) {
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	if prefix == "" {
		return "", false, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT title FROM documents
		WHERE status = 'active' AND lower(title) LIKE ?
	`, prefix+"%")
	if err != nil {
		return "", false, fmt.Errorf("latest title lookup failed: %w", err)
	}
	defer rows.Close()

	best := ""
	bestNumber := -1
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			return "", false, fmt.Errorf("cannot read title: %w", err)
		}
		number, ok := numberedTitleSuffix(title, prefix)
		if ok && number > bestNumber {
			best = title
			bestNumber = number
		}
	}
	if err := rows.Err(); err != nil {
		return "", false, fmt.Errorf("cannot read titles: %w", err)
	}
	return best, best != "", nil
}

// numberedTitleSuffix reports the number in a title like "Devshort 123".
// The prefix must match case-insensitively and the rest must be only a number.
func numberedTitleSuffix(title, prefix string) (int, bool) {
	trimmed := strings.TrimSpace(strings.ToLower(title))
	if !strings.HasPrefix(trimmed, prefix) {
		return 0, false
	}
	rest := strings.TrimSpace(trimmed[len(prefix):])
	rest = strings.TrimPrefix(rest, "#")
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return 0, false
	}
	number, err := strconv.Atoi(rest)
	if err != nil {
		return 0, false
	}
	return number, true
}

// TitlesMentioned returns active document titles whose words all appear in
// text. A question often names the page it wants in passing, and a small boost
// keeps that page from being crowded out by broader pages that mention the
// same words.
func (s *Store) TitlesMentioned(ctx context.Context, text string) ([]string, error) {
	words := wordSet(text)
	if len(words) == 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT title FROM documents WHERE status = 'active'`)
	if err != nil {
		return nil, fmt.Errorf("title lookup failed: %w", err)
	}
	defer rows.Close()

	titles := make([]string, 0, maxTitleAnchors)
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			return nil, fmt.Errorf("cannot read title: %w", err)
		}
		titleWords := wordList(title)
		if len(titleWords) == 0 {
			continue
		}
		matched := true
		for _, word := range titleWords {
			// A plural question should still point at a singular page title.
			if !words[word] && !words[word+"s"] {
				matched = false
				break
			}
		}
		if matched {
			titles = append(titles, title)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read titles: %w", err)
	}

	sort.Slice(titles, func(i, j int) bool {
		left, right := wordList(titles[i]), wordList(titles[j])
		if len(left) != len(right) {
			return len(left) > len(right)
		}
		if len(titles[i]) != len(titles[j]) {
			return len(titles[i]) > len(titles[j])
		}
		return titles[i] < titles[j]
	})
	if len(titles) > maxTitleAnchors {
		titles = titles[:maxTitleAnchors]
	}
	return titles, nil
}

func wordSet(text string) map[string]bool {
	words := wordList(text)
	if len(words) == 0 {
		return nil
	}
	set := make(map[string]bool, len(words))
	for _, word := range words {
		set[word] = true
	}
	return set
}

func wordList(text string) []string {
	fields := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := fields[:0]
	for _, field := range fields {
		if len([]rune(field)) >= 2 {
			out = append(out, field)
		}
	}
	return out
}
