package main

import (
	"context"
	"strings"
	"time"

	"github.com/metruzanca/sherpa/internal/config"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/settings"
	"github.com/metruzanca/sherpa/internal/sources/mediawiki"
)

// discoveryResult is one RecentChanges scan, routed to source ids.
type discoveryResult struct {
	Refs map[string][]string
	Next mediawiki.ChangeCursor

	Events           int
	Titles           int
	Known            int
	Matched          int
	SkippedMissing   int
	SkippedRedirect  int
	SkippedShort     int
	SkippedExcluded  int
	SkippedUnmatched int
	Unmatched        []string
	Backlog          int
}

// discoverWikiChanges turns recent wiki changes into refs for each mediawiki
// source. New pages must match a configured category or seed. Existing
// documents always update, so a page does not leave the corpus just because
// the wiki recategorized it.
func discoverWikiChanges(
	ctx context.Context,
	profile *config.Profile,
	store *kb.Store,
	client *mediawiki.Client,
	since mediawiki.ChangeCursor,
	until time.Time,
	newOnly bool,
	values settings.Ingest,
	related map[string][]string,
) (discoveryResult, error) {
	result := discoveryResult{Refs: make(map[string][]string)}

	events, next, err := client.RecentChanges(ctx, since, until, newOnly)
	if err != nil {
		return result, err
	}
	result.Events = len(events)
	if len(events) == 0 {
		result.Next = next
		if result.Next.Timestamp.IsZero() {
			result.Next = mediawiki.ChangeCursor{Timestamp: until}
		}
		return result, nil
	}

	// Cap the number of unique titles considered. Events are oldest first, so
	// the cursor can stop at the last fully processed event and resume next
	// cycle.
	type eventBatch struct {
		titles []string
	}
	var batches []eventBatch
	seen := make(map[string]bool)
	var last mediawiki.ChangeCursor
	processed := 0
	for _, event := range events {
		var titles []string
		var keys []string
		add := func(title string) {
			title = strings.TrimSpace(title)
			if title == "" {
				return
			}
			key := kb.NormalizeTitle(title)
			if key == "" || seen[key] {
				return
			}
			seen[key] = true
			titles = append(titles, title)
			keys = append(keys, key)
		}
		add(event.Title)
		add(event.Target)
		if len(batches) > 0 && len(seen) > values.MaxPerCycle {
			// This event would exceed the cap. Drop the titles added above and
			// leave the cursor on the previous event so the next cycle
			// resumes here.
			for _, key := range keys {
				delete(seen, key)
			}
			result.Backlog = len(events) - processed
			break
		}
		processed++
		last = mediawiki.ChangeCursor{Timestamp: event.Timestamp, RCID: event.RCID}
		if len(titles) > 0 {
			batches = append(batches, eventBatch{titles: titles})
		}
	}
	result.Titles = len(seen)
	if last.Timestamp.IsZero() {
		result.Next = mediawiki.ChangeCursor{Timestamp: until}
		return result, nil
	}
	result.Next = last
	if len(batches) == 0 {
		return result, nil
	}

	known, err := store.DocumentTitleSources(ctx)
	if err != nil {
		return result, err
	}

	var allTitles []string
	for _, batch := range batches {
		allTitles = append(allTitles, batch.titles...)
	}
	info, err := client.PageInfo(ctx, allTitles)
	if err != nil {
		return result, err
	}
	// PageInfo keys follow the mediawiki normalizer, which does not strip a
	// leading "the". Fold both forms onto the knowledge-base key.
	pages := make(map[string]mediawiki.PageInfo, len(info))
	for _, page := range info {
		pages[kb.NormalizeTitle(page.Title)] = page
	}

	added := make(map[string]bool)
	addRef := func(sourceID, title string) {
		key := sourceID + "\x00" + kb.NormalizeTitle(title)
		if added[key] {
			return
		}
		added[key] = true
		result.Refs[sourceID] = append(result.Refs[sourceID], title)
	}

	for _, batch := range batches {
		for _, title := range batch.titles {
			key := kb.NormalizeTitle(title)
			page, ok := pages[key]
			if !ok || page.Missing {
				result.SkippedMissing++
				continue
			}
			if page.Redirect {
				result.SkippedRedirect++
				continue
			}
			if sourceID, ok := known[key]; ok {
				src, found := profile.Source(sourceID)
				if !found || src.Kind != "mediawiki" {
					continue
				}
				if sourceExcluded(title, src) {
					result.SkippedExcluded++
					continue
				}
				addRef(sourceID, title)
				result.Known++
				continue
			}
			if page.Length < values.MinBytes {
				result.SkippedShort++
				continue
			}
			matched := false
			// News wins when a page is in both kinds of category, so an
			// update page cannot leak into the facts lane.
			for _, src := range profile.Sources {
				if src.Kind != "mediawiki" || src.Role != "news" {
					continue
				}
				if titleMatchesSource(key, page.Categories, src, related[src.ID]) {
					addRef(src.ID, title)
					result.Matched++
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			for _, src := range profile.Sources {
				if src.Kind != "mediawiki" || src.Role != "facts" {
					continue
				}
				if titleMatchesSource(key, page.Categories, src, related[src.ID]) {
					addRef(src.ID, title)
					result.Matched++
					matched = true
					break
				}
			}
			if !matched {
				if sourceExcludedByAll(title, profile) {
					result.SkippedExcluded++
				} else {
					result.SkippedUnmatched++
					result.Unmatched = append(result.Unmatched, describeUnmatched(title, page.Categories))
				}
			}
		}
	}
	return result, nil
}

// describeUnmatched keeps a candidate title and up to three categories for the
// cycle log, so an operator can see what the category gate skipped.
func describeUnmatched(title string, categories []string) string {
	if len(categories) == 0 {
		return title
	}
	if len(categories) > 3 {
		categories = categories[:3]
	}
	return title + " [" + strings.Join(categories, ", ") + "]"
}

func titleMatchesSource(key string, categories []string, src config.SourceConfig, extra []string) bool {
	if sourceExcluded(key, src) {
		return false
	}
	for _, seed := range src.SeedPages {
		if kb.NormalizeTitle(seed) == key {
			return true
		}
	}
	for _, seed := range extra {
		if kb.NormalizeTitle(seed) == key {
			return true
		}
	}
	for _, category := range src.Categories {
		catKey := kb.NormalizeTitle(category)
		for _, pageCategory := range categories {
			if kb.NormalizeTitle(pageCategory) == catKey {
				return true
			}
		}
	}
	return false
}

func sourceExcluded(title string, src config.SourceConfig) bool {
	lower := strings.ToLower(title)
	for _, pattern := range src.ExcludePatterns {
		pattern = strings.ToLower(strings.TrimSpace(pattern))
		if pattern != "" && strings.Contains(lower, pattern) {
			return true
		}
	}
	return false
}

func sourceExcludedByAll(title string, profile *config.Profile) bool {
	seen := false
	for _, src := range profile.Sources {
		if src.Kind != "mediawiki" {
			continue
		}
		seen = true
		if !sourceExcluded(title, src) {
			return false
		}
	}
	return seen
}
