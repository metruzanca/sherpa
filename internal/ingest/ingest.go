package ingest

import (
	"context"
	"fmt"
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
}

// Stats summarizes one ingestion run.
type Stats struct {
	Seen    int
	Changed int
	Chunks  int
	Errors  int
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

	refs, err := i.Adapter.List(ctx)
	if err != nil {
		i.Store.FinishRun(ctx, runID, "failed", 0, 0, 0, 1, err.Error())
		return stats, err
	}
	if i.Limit > 0 && len(refs) > i.Limit {
		refs = refs[:i.Limit]
	}

	seenIDs := make([]string, 0, len(refs))
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			i.Store.FinishRun(ctx, runID, "cancelled", stats.Seen, stats.Changed, stats.Chunks, stats.Errors, err.Error())
			return stats, err
		}

		stats.Seen++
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
			SourceID:     i.SourceID,
			ExternalID:   doc.ExternalID,
			URL:          doc.URL,
			Title:        doc.Title,
			Revision:     doc.Revision,
			ContentHash:  hash,
			FactType:     factType,
			Role:         i.Source.Role,
			Audience:     doc.Audience,
			Priority:     doc.Priority,
			RelatedPages: doc.RelatedPages,
			Patch:        doc.Patch,
			PublishedAt:  doc.PublishedAt,
			FetchedAt:    time.Now().UTC().Format(time.RFC3339),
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
	if i.Limit <= 0 && stats.Errors == 0 {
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

func documentHash(doc source.Document) string {
	parts := []string{
		doc.ExternalID, doc.URL, doc.Title, doc.Revision, doc.FactType,
		doc.Patch, doc.PublishedAt, doc.Audience, fmt.Sprintf("%d", doc.Priority),
	}
	parts = append(parts, doc.RelatedPages...)
	for _, section := range doc.Sections {
		parts = append(parts, section.Heading, section.Text)
	}
	return kb.HashStrings(parts...)
}
