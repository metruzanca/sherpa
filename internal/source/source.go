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
	ExternalID       string
	URL              string
	Title            string
	Revision         string
	ExtractorVersion string
	FactType         string
	Patch            string
	PublishedAt      string
	Audience         string
	Priority         int
	RelatedPages     []string
	Sections         []Section
}

// Adapter turns one kind of source into Documents.
type Adapter interface {
	ID() string
	List(ctx context.Context) ([]string, error)
	Fetch(ctx context.Context, ref string) (Document, error)
}

// PageRevision is the current revision of one source page.
type PageRevision struct {
	ExternalID string
	Revision   string
	Title      string
	Missing    bool
}

// RevisionChecker lets an adapter report current revisions without fetching
// full documents. Ingest uses it to avoid re-fetching unchanged pages.
type RevisionChecker interface {
	Revisions(ctx context.Context, refs []string) (map[string]PageRevision, error)
}

// ExtractorVersioner names the extraction logic used for a ref. A version
// change forces re-ingestion even when the upstream revision is unchanged.
type ExtractorVersioner interface {
	ExtractorVersion(ref string) string
	// LegacyExtractorVersion is assumed for documents stored before extractor
	// versions were recorded. An empty string means no assumption.
	LegacyExtractorVersion() string
}

// RelatedPageProvider lists source pages referenced by guidance documents.
type RelatedPageProvider interface {
	RelatedPages(ctx context.Context) ([]string, error)
}
