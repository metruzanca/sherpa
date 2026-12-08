package agent

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/metruzanca/sherpa/internal/kb"
)

// ItemName is one known game item name and its category.
type ItemName = kb.ItemName

// DetectedName is one item name found in free text.
type DetectedName struct {
	Name     string
	Category string
	Key      string
	Words    int
}

type nameEntry struct {
	name     string
	category string
	key      string
	words    int
}

// NameSet matches known item names in free text. Matching is case-sensitive on
// the first letter of each word so ordinary prose ("fast hands") does not look
// like a mod ("Fast Hands").
type NameSet struct {
	entries  map[string]nameEntry
	maxWords int
}

// NewNameSet builds a matcher from the known item vocabulary.
func NewNameSet(items []ItemName) *NameSet {
	set := &NameSet{entries: make(map[string]nameEntry), maxWords: 1}
	for _, item := range items {
		key, words := nameKey(item.Name)
		if key == "" {
			continue
		}
		if words > set.maxWords {
			set.maxWords = words
		}
		if existing, ok := set.entries[key]; ok && existing.words >= words {
			continue
		}
		set.entries[key] = nameEntry{
			name:     item.Name,
			category: item.Category,
			key:      key,
			words:    words,
		}
	}
	return set
}

// Find returns the known names that appear in text, longest match first.
func (s *NameSet) Find(text string) []DetectedName {
	if s == nil || len(s.entries) == 0 {
		return nil
	}
	tokens := textTokens(text)
	if len(tokens) == 0 {
		return nil
	}
	var out []DetectedName
	for i := 0; i < len(tokens); {
		max := s.maxWords
		if max > len(tokens)-i {
			max = len(tokens) - i
		}
		matched := false
		for size := max; size >= 1; size-- {
			window := tokens[i : i+size]
			if !properName(window) {
				continue
			}
			key := joinTokens(window)
			entry, ok := s.entries[key]
			if !ok {
				continue
			}
			out = append(out, DetectedName{
				Name:     entry.name,
				Category: entry.category,
				Key:      entry.key,
				Words:    entry.words,
			})
			i += size
			matched = true
			break
		}
		if !matched {
			i++
		}
	}
	return out
}

type textToken struct {
	lower  string
	proper bool
}

func textTokens(text string) []textToken {
	text = possessivePattern.ReplaceAllString(text, "")
	var tokens []textToken
	var word strings.Builder
	proper := false
	first := true
	flush := func() {
		if word.Len() == 0 {
			return
		}
		tokens = append(tokens, textToken{lower: word.String(), proper: proper})
		word.Reset()
		proper = false
		first = true
	}
	for _, r := range text {
		if r == '\'' || r == '\u2019' {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if first {
				proper = unicode.IsUpper(r)
				first = false
			}
			word.WriteRune(unicode.ToLower(r))
			continue
		}
		flush()
	}
	flush()
	return tokens
}

func nameKey(text string) (string, int) {
	tokens := textTokens(text)
	if len(tokens) == 0 {
		return "", 0
	}
	return joinTokens(tokens), len(tokens)
}

func joinTokens(tokens []textToken) string {
	parts := make([]string, len(tokens))
	for i, token := range tokens {
		parts[i] = token.lower
	}
	return strings.Join(parts, " ")
}

func properName(tokens []textToken) bool {
	if len(tokens) == 0 || !tokens[0].proper {
		return false
	}
	for _, token := range tokens[1:] {
		if token.proper || connectorWords[token.lower] {
			continue
		}
		return false
	}
	return true
}

var connectorWords = map[string]bool{
	"a": true, "an": true, "and": true, "for": true, "in": true,
	"of": true, "on": true, "the": true, "to": true, "with": true,
}

var possessivePattern = regexp.MustCompile(`(?i)['’]s\b`)

// normalizeText lowercases text and pads it with spaces so a name key can be
// tested with a word-boundary Contains.
func normalizeText(text string) string {
	tokens := textTokens(text)
	if len(tokens) == 0 {
		return " "
	}
	parts := make([]string, len(tokens))
	for i, token := range tokens {
		parts[i] = token.lower
	}
	return " " + strings.Join(parts, " ") + " "
}

func containsKey(normalized, key string) bool {
	if key == "" {
		return false
	}
	return strings.Contains(normalized, " "+key+" ")
}
