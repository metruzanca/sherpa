package kb

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// maxTitleAnchors caps how many mentioned titles can boost one query.
const maxTitleAnchors = 8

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
