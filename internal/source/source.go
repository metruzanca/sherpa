// Package source defines the adapter boundary for ingested knowledge.
package source

import "context"

// Section is one headed block of a document.
type Section struct {
	Heading string
	Text    string
}

// Document is a normalized source document.
type Document struct {
	ExternalID   string
	URL          string
	Title        string
	Revision     string
	FactType     string
	Patch        string
	PublishedAt  string
	Audience     string
	Priority     int
	RelatedPages []string
	Sections     []Section
}

// Adapter turns one kind of source into Documents.
type Adapter interface {
	ID() string
	List(ctx context.Context) ([]string, error)
	Fetch(ctx context.Context, ref string) (Document, error)
}
