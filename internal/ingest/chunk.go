// Package ingest turns source documents into chunks and vectors.
package ingest

import (
	"strings"

	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/source"
)

// ChunkSections splits sections into retrievable chunks with a title and
// heading breadcrumb.
func ChunkSections(title string, sections []source.Section, maxChars int) []kb.ChunkInput {
	if maxChars <= 0 {
		maxChars = 2200
	}
	var chunks []kb.ChunkInput
	for _, section := range sections {
		heading := strings.TrimSpace(section.Heading)
		if heading == "" {
			heading = "Overview"
		}
		fullHeading := strings.TrimSpace(title + " > " + heading)
		prefix := fullHeading + "\n\n"
		available := maxChars - len([]rune(prefix))
		if available < 600 {
			available = 600
		}
		for _, piece := range splitText(section.Text, available) {
			piece = strings.TrimSpace(piece)
			if len([]rune(piece)) < 40 {
				continue
			}
			text := prefix + piece
			chunks = append(chunks, kb.ChunkInput{
				Heading:     fullHeading,
				Text:        text,
				TokenCount:  len([]rune(text)) / 4,
				ContentHash: kb.HashStrings(fullHeading, piece),
			})
		}
	}
	return chunks
}

func splitText(text string, max int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if len([]rune(text)) <= max {
		return []string{text}
	}

	var out []string
	var current strings.Builder
	flush := func() {
		value := strings.TrimSpace(current.String())
		if value != "" {
			out = append(out, value)
		}
		current.Reset()
	}

	for _, paragraph := range strings.Split(text, "\n") {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		if len([]rune(paragraph)) > max {
			flush()
			for _, piece := range splitLongParagraph(paragraph, max) {
				out = append(out, piece)
			}
			continue
		}
		if current.Len() > 0 && len([]rune(current.String()))+len([]rune(paragraph))+1 > max {
			flush()
		}
		if current.Len() > 0 {
			current.WriteByte('\n')
		}
		current.WriteString(paragraph)
	}
	flush()
	return out
}

func splitLongParagraph(paragraph string, max int) []string {
	var out []string
	sentences := splitSentences(paragraph)
	var current strings.Builder
	flush := func() {
		value := strings.TrimSpace(current.String())
		if value != "" {
			out = append(out, value)
		}
		current.Reset()
	}
	for _, sentence := range sentences {
		if len([]rune(sentence)) > max {
			flush()
			out = append(out, splitWords(sentence, max)...)
			continue
		}
		if current.Len() > 0 && len([]rune(current.String()))+len([]rune(sentence))+1 > max {
			flush()
		}
		if current.Len() > 0 {
			current.WriteByte(' ')
		}
		current.WriteString(sentence)
	}
	flush()
	return out
}

func splitSentences(text string) []string {
	var out []string
	var current strings.Builder
	runes := []rune(text)
	for i, r := range runes {
		current.WriteRune(r)
		if r == '.' || r == '!' || r == '?' {
			if i+1 == len(runes) || runes[i+1] == ' ' || runes[i+1] == '\n' {
				out = append(out, strings.TrimSpace(current.String()))
				current.Reset()
			}
		}
	}
	if strings.TrimSpace(current.String()) != "" {
		out = append(out, strings.TrimSpace(current.String()))
	}
	return out
}

func splitWords(text string, max int) []string {
	words := strings.Fields(text)
	var out []string
	var current strings.Builder
	flush := func() {
		value := strings.TrimSpace(current.String())
		if value != "" {
			out = append(out, value)
		}
		current.Reset()
	}
	for _, word := range words {
		if current.Len() > 0 && len([]rune(current.String()))+len([]rune(word))+1 > max {
			flush()
		}
		if current.Len() > 0 {
			current.WriteByte(' ')
		}
		current.WriteString(word)
	}
	flush()
	return out
}
