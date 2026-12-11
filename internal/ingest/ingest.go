package ingest

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/config"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/llm"
	"github.com/metruzanca/sherpa/internal/source"
)

// Ingester runs one source adapter into the knowledge base.
type Ingester struct {
	Store    *kb.Store
	Embedder llm.Embedder
	Adapter  source.Adapter
	SourceID string
	Source   config.SourceConfig
	MaxChars int
	Limit    int
	FactType string
	// Refs, when non-nil, replaces Adapter.List. Incremental change cycles use
	// it so they do not re-crawl every configured category.
	Refs []string
	// KeepMissing skips the stale sweep. Incremental runs see only changed
	// refs, so everything else must stay active.
	KeepMissing bool

	deprecatedPatterns []string
}

// Stats summarizes one ingestion run.
type Stats struct {
	Seen     int
	Skipped  int
	Changed  int
	Chunks   int
	Errors   int
	Archived int
}

// Run ingests every document the adapter lists.
func (i *Ingester) Run(ctx context.Context) (Stats, error) {
	var stats Stats
	if i.Store == nil || i.Embedder == nil || i.Adapter == nil {
		return stats, fmt.Errorf("ingester is missing a store, embedder, or adapter")
	}

	authority := i.Source.Authority
	if authority == nil {
		authority = map[string]config.Authority{}
	}
	if err := i.Store.UpsertSource(ctx, kb.SourceRecord{
		ID:        i.SourceID,
		Name:      i.Source.Name,
		Kind:      i.Source.Kind,
		Role:      i.Source.Role,
		BaseURL:   i.Source.BaseURL,
		Authority: authority,
	}); err != nil {
		return stats, err
	}

	runID, err := i.Store.BeginRun(ctx, i.SourceID)
	if err != nil {
		return stats, err
	}

	refs := i.Refs
	if refs == nil {
		refs, err = i.Adapter.List(ctx)
		if err != nil {
			i.Store.FinishRun(ctx, runID, "failed", 0, 0, 0, 1, err.Error())
			return stats, err
		}
	}
	if i.Limit > 0 && len(refs) > i.Limit {
		refs = refs[:i.Limit]
	}

	i.deprecate(ctx)
	revisions, states := i.revisionStates(ctx, refs)

	seenIDs := make([]string, 0, len(refs))
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			i.Store.FinishRun(ctx, runID, "cancelled", stats.Seen, stats.Changed, stats.Chunks, stats.Errors, err.Error())
			return stats, err
		}

		if i.deprecatedRef(ref) {
			stats.Archived++
			continue
		}

		stats.Seen++
		extractorVersion := ""
		legacyVersion := ""
		if versioner, ok := i.Adapter.(source.ExtractorVersioner); ok {
			extractorVersion = versioner.ExtractorVersion(ref)
			legacyVersion = versioner.LegacyExtractorVersion()
		}
		if info, ok := revisions[ref]; ok {
			if info.Missing {
				log.Warn("ingest page missing upstream", "source", i.SourceID, "ref", ref)
				continue
			}
			if info.ExternalID != "" {
				state, ok := states[info.ExternalID]
				storedVersion := state.ExtractorVersion
				if storedVersion == "" {
					storedVersion = legacyVersion
				}
				if ok && state.Revision == info.Revision && storedVersion == extractorVersion {
					seenIDs = append(seenIDs, info.ExternalID)
					if state.Status == "active" {
						stats.Skipped++
						continue
					}
					if err := i.Store.ReactivateDocument(ctx, i.SourceID, info.ExternalID); err == nil {
						stats.Skipped++
						continue
					} else {
						log.Error("ingest reactivation failed", "source", i.SourceID, "ref", ref, "err", err)
					}
				}
			}
		}

		doc, err := i.Adapter.Fetch(ctx, ref)
		if err != nil {
			stats.Errors++
			log.Warn("ingest fetch failed", "source", i.SourceID, "ref", ref, "err", err)
			continue
		}
		if len(doc.Sections) == 0 {
			stats.Errors++
			log.Warn("ingest document has no sections", "source", i.SourceID, "ref", ref)
			continue
		}
		seenIDs = append(seenIDs, doc.ExternalID)

		hash := documentHash(doc)
		hash = kb.HashStrings(hash, i.Source.Role)
		if existing, status, ok, err := i.Store.DocumentState(ctx, i.SourceID, doc.ExternalID); err != nil {
			stats.Errors++
			log.Error("ingest state check failed", "source", i.SourceID, "ref", ref, "err", err)
			continue
		} else if ok && existing == hash {
			if status != "active" {
				if err := i.Store.ReactivateDocument(ctx, i.SourceID, doc.ExternalID); err != nil {
					stats.Errors++
					log.Error("ingest reactivation failed", "source", i.SourceID, "ref", ref, "err", err)
					continue
				}
			}
			stats.Skipped++
			continue
		}

		factType := doc.FactType
		if factType == "" {
			factType = i.FactType
		}
		chunks := ChunkSections(doc.Title, doc.Sections, i.MaxChars)
		if len(chunks) == 0 {
			stats.Errors++
			log.Warn("ingest document produced no chunks", "source", i.SourceID, "ref", ref)
			continue
		}

		texts := make([]string, len(chunks))
		for index, chunk := range chunks {
			texts[index] = chunk.Text
		}
		vectors, err := i.Embedder.Embed(ctx, texts)
		if err != nil {
			stats.Errors++
			log.Error("ingest embedding failed", "source", i.SourceID, "ref", ref, "err", err)
			continue
		}

		changed, err := i.Store.UpsertDocument(ctx, kb.Document{
			SourceID:         i.SourceID,
			ExternalID:       doc.ExternalID,
			URL:              doc.URL,
			Title:            doc.Title,
			Revision:         doc.Revision,
			ExtractorVersion: doc.ExtractorVersion,
			ContentHash:      hash,
			FactType:         factType,
			Role:             i.Source.Role,
			Audience:         doc.Audience,
			Priority:         doc.Priority,
			Build:            doc.Build,
			Credit:           doc.Credit,
			RelatedPages:     doc.RelatedPages,
			Patch:            doc.Patch,
			PublishedAt:      doc.PublishedAt,
			FetchedAt:        time.Now().UTC().Format(time.RFC3339),
			Archived:         doc.Archived,
			SupersededBy:     doc.SupersededBy,
		}, chunks, vectors)
		if err != nil {
			stats.Errors++
			log.Error("ingest write failed", "source", i.SourceID, "ref", ref, "err", err)
			continue
		}
		if changed {
			stats.Changed++
			stats.Chunks += len(chunks)
			log.Info("ingested document", "source", i.SourceID, "title", doc.Title, "chunks", len(chunks))
		}
	}

	status := "ok"
	if stats.Errors > 0 {
		status = "partial"
	}
	if !i.KeepMissing && i.Limit <= 0 && stats.Errors == 0 {
		stale, err := i.Store.MarkStale(ctx, i.SourceID, seenIDs)
		if err != nil {
			stats.Errors++
			status = "partial"
			log.Error("ingest stale sweep failed", "source", i.SourceID, "err", err)
		} else if stale > 0 {
			log.Info("marked documents stale", "source", i.SourceID, "count", stale)
		}
	}
	if err := i.Store.FinishRun(ctx, runID, status, stats.Seen, stats.Changed, stats.Chunks, stats.Errors, ""); err != nil {
		return stats, err
	}
	return stats, nil
}

// deprecate retires pages the source has archived, then the pages the profile
// lists explicitly. Retired pages are tombstoned: their chunks are deleted, so
// their text can never be retrieved, and their refs are skipped below.
func (i *Ingester) deprecate(ctx context.Context) {
	var rules []kb.Deprecation
	patterns := make(map[string]bool)
	add := func(title, replacedBy string, prefix bool) {
		normalized := kb.NormalizeTitle(title)
		if normalized == "" || patterns[normalized] {
			return
		}
		patterns[normalized] = true
		rules = append(rules, kb.Deprecation{Title: normalized, Prefix: prefix, ReplacedBy: replacedBy})
	}
	for _, page := range i.Source.DeprecatedPages {
		add(page.Title, page.ReplacedBy, true)
	}
	if deprecator, ok := i.Adapter.(source.Deprecator); ok {
		titles, err := deprecator.Deprecated(ctx)
		if err != nil {
			log.Warn("archived page list failed", "source", i.SourceID, "err", err)
		}
		for _, title := range titles {
			add(title, "", false)
		}
	}

	i.deprecatedPatterns = i.deprecatedPatterns[:0]
	for pattern := range patterns {
		i.deprecatedPatterns = append(i.deprecatedPatterns, pattern)
	}
	if len(rules) == 0 {
		return
	}
	count, err := i.Store.Deprecate(ctx, i.SourceID, rules)
	if err != nil {
		log.Error("deprecation sweep failed", "source", i.SourceID, "err", err)
		return
	}
	if count > 0 {
		log.Info("deprecated documents", "source", i.SourceID, "count", count)
	}
}

// deprecatedRef reports whether a ref matches a retired page or one of its
// subpages.
func (i *Ingester) deprecatedRef(ref string) bool {
	normalized := kb.NormalizeTitle(ref)
	for _, pattern := range i.deprecatedPatterns {
		if normalized == pattern || strings.HasPrefix(normalized, pattern+"/") {
			return true
		}
	}
	return false
}

// revisionStates loads current upstream revisions and stored document states.
// A failed check is not fatal: the ingester falls back to fetching every page.
func (i *Ingester) revisionStates(ctx context.Context, refs []string) (map[string]source.PageRevision, map[string]kb.DocumentState) {
	checker, ok := i.Adapter.(source.RevisionChecker)
	if !ok || len(refs) == 0 {
		return nil, nil
	}
	revisions, err := checker.Revisions(ctx, refs)
	if err != nil {
		log.Warn("ingest revision check failed; fetching all documents", "source", i.SourceID, "err", err)
		return nil, nil
	}
	if len(revisions) == 0 {
		return revisions, nil
	}
	states, err := i.Store.DocumentStates(ctx, i.SourceID)
	if err != nil {
		log.Warn("ingest state lookup failed; fetching all documents", "source", i.SourceID, "err", err)
		return revisions, nil
	}
	return revisions, states
}

func documentHash(doc source.Document) string {
	parts := []string{
		doc.ExternalID, doc.URL, doc.Title, doc.Revision, doc.ExtractorVersion, doc.FactType,
		doc.Patch, doc.PublishedAt, doc.Audience, fmt.Sprintf("%d", doc.Priority),
		fmt.Sprintf("%t", doc.Archived), doc.SupersededBy,
	}
	// Add the build marker only when set, so introducing the flag does not
	// re-embed every document that is not a build page.
	if doc.Build {
		parts = append(parts, "build")
	}
	parts = append(parts, doc.RelatedPages...)
	for _, section := range doc.Sections {
		parts = append(parts, section.Heading, section.Text)
	}
	return kb.HashStrings(parts...)
}
