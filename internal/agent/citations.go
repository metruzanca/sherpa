package agent

import (
	"regexp"
	"strings"
)

const maxDistinctLinks = 3

var (
	angleMarkdownLink = regexp.MustCompile(`\[([^\]]+)\]\(<(https?://[^<>\s]+)>\)`)
	emptyMarkdownLink = regexp.MustCompile(`\[([^\]]+)\]\(\s*(?:<>)?\s*\)`)
	markdownLink      = regexp.MustCompile(`\[([^\]]+)\]\((https?://(?:[^()\s]|\([^()\s]*\))+)\)`)
	bareURL           = regexp.MustCompile(`https?://[^\s<>()]+`)
	footerLink        = regexp.MustCompile(`(?is)\s+(?:See|More detail(?:s)?(?: on| about)?|Read more(?: about)?|Full details?(?: in| on)?)\s+\[[^\]]+\]\([^)]+\)\.?\s*$`)
	bareFooter        = regexp.MustCompile(`(?is)(^|[.!?]\s+)\[[^\]]+\]\([^)]+\)\.?\s*$`)
)

// CitationResult is the cleaned text and its citation counts.
type CitationResult struct {
	Text    string
	Links   int
	Invalid int
}

// ValidateCitations keeps only links whose URL is in the allowlist, removes
// bare URLs, and caps distinct links. Invalid links keep their text.
func ValidateCitations(text string, allowed map[string]bool) CitationResult {
	allowedNormalized := make(map[string]bool, len(allowed))
	for raw := range allowed {
		allowedNormalized[normalizeURL(raw)] = true
	}

	seen := make(map[string]bool)
	links := 0
	invalid := 0

	// Discord preview suppression wraps a masked-link destination in angle
	// brackets. Normalize it before validation so the URL is not mistaken for
	// a bare URL and stripped, which would leave an empty link behind.
	text = emptyMarkdownLink.ReplaceAllString(text, "$1")
	text = angleMarkdownLink.ReplaceAllString(text, "[$1]($2)")

	text = markdownLink.ReplaceAllStringFunc(text, func(match string) string {
		parts := markdownLink.FindStringSubmatch(match)
		if len(parts) != 3 {
			return match
		}
		label, url := parts[1], parts[2]
		key := normalizeURL(url)
		if !allowedNormalized[key] {
			invalid++
			return label
		}
		if seen[key] || links >= maxDistinctLinks {
			return label
		}
		seen[key] = true
		links++
		return match
	})

	text = stripBareURLs(text)
	text = emptyMarkdownLink.ReplaceAllString(text, "$1")
	text = footerLink.ReplaceAllString(text, "")
	text = bareFooter.ReplaceAllString(text, "$1")
	text = strings.TrimSpace(text)
	return CitationResult{Text: text, Links: links, Invalid: invalid}
}

func normalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if index := strings.IndexByte(raw, '#'); index >= 0 {
		raw = raw[:index]
	}
	return strings.TrimRight(raw, "/")
}

func stripBareURLs(text string) string {
	matches := bareURL.FindAllStringIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	var b strings.Builder
	last := 0
	for _, match := range matches {
		start, end := match[0], match[1]
		if start >= 2 && text[start-2:start] == "](" {
			continue
		}
		if start > 0 && end < len(text) && text[start-1] == '<' && text[end] == '>' {
			b.WriteString(text[last : start-1])
			last = end + 1
			continue
		}
		b.WriteString(text[last:start])
		last = end
	}
	b.WriteString(text[last:])
	return b.String()
}
