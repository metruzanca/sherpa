package kb

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// IngestionRun is one recorded ingestion pass.
type IngestionRun struct {
	ID         int64
	SourceID   string
	StartedAt  time.Time
	FinishedAt time.Time
	Status     string
	Seen       int
	Changed    int
	Chunks     int
	Errors     int
	Note       string
}

// ItemSyncInfo describes the loaded WFCD item snapshot.
type ItemSyncInfo struct {
	Version     string
	DataVersion int
	FetchedAt   time.Time
	Items       int
}

// SourceFreshness is the active document count and newest fetch for one source.
type SourceFreshness struct {
	SourceID  string
	Documents int
	FetchedAt time.Time
}

// RecentRuns returns the newest ingestion runs first.
func (s *Store) RecentRuns(ctx context.Context, limit int) ([]IngestionRun, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, source_id, started_at, finished_at, status,
			documents_seen, documents_changed, chunks_written, errors, note
		FROM ingestion_runs
		ORDER BY id DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("cannot list ingestion runs: %w", err)
	}
	defer rows.Close()

	var runs []IngestionRun
	for rows.Next() {
		var run IngestionRun
		var startedAt, finishedAt string
		if err := rows.Scan(&run.ID, &run.SourceID, &startedAt, &finishedAt, &run.Status,
			&run.Seen, &run.Changed, &run.Chunks, &run.Errors, &run.Note); err != nil {
			return nil, fmt.Errorf("cannot scan ingestion run: %w", err)
		}
		run.StartedAt = parseUserTime(startedAt)
		run.FinishedAt = parseUserTime(finishedAt)
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read ingestion runs: %w", err)
	}
	return runs, nil
}

// ItemSnapshot returns the loaded item version, date, and count.
func (s *Store) ItemSnapshot(ctx context.Context) (ItemSyncInfo, error) {
	var info ItemSyncInfo
	var fetchedAt string
	err := s.db.QueryRowContext(ctx, `
		SELECT source_version, data_version, fetched_at FROM item_sync_state WHERE id = 'wfcd'
	`).Scan(&info.Version, &info.DataVersion, &fetchedAt)
	if err != nil && err != sql.ErrNoRows {
		return ItemSyncInfo{}, fmt.Errorf("cannot read item sync state: %w", err)
	}
	if err == nil {
		info.FetchedAt = parseUserTime(fetchedAt)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM items`).Scan(&info.Items); err != nil {
		return ItemSyncInfo{}, fmt.Errorf("cannot count items: %w", err)
	}
	return info, nil
}

// SourceFreshness returns active document counts and the newest fetch per source.
func (s *Store) SourceFreshness(ctx context.Context) ([]SourceFreshness, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT source_id, COUNT(*), COALESCE(MAX(fetched_at), '')
		FROM documents
		WHERE status = 'active'
		GROUP BY source_id
		ORDER BY source_id
	`)
	if err != nil {
		return nil, fmt.Errorf("cannot summarize sources: %w", err)
	}
	defer rows.Close()

	var sources []SourceFreshness
	for rows.Next() {
		var source SourceFreshness
		var fetchedAt string
		if err := rows.Scan(&source.SourceID, &source.Documents, &fetchedAt); err != nil {
			return nil, fmt.Errorf("cannot scan source freshness: %w", err)
		}
		source.FetchedAt = parseUserTime(fetchedAt)
		sources = append(sources, source)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read source freshness: %w", err)
	}
	return sources, nil
}
