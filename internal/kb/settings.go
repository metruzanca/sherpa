package kb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Settings returns every stored runtime override, keyed by setting name.
func (s *Store) Settings(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, fmt.Errorf("cannot read settings: %w", err)
	}
	defer rows.Close()

	values := make(map[string]string)
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("cannot scan setting: %w", err)
		}
		values[key] = value
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read settings: %w", err)
	}
	return values, nil
}

// SaveSettings writes overrides in one transaction.
func (s *Store) SaveSettings(ctx context.Context, values map[string]string) error {
	if len(values) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin settings write: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for key, value := range values {
		key = strings.TrimSpace(key)
		if key == "" {
			tx.Rollback()
			return fmt.Errorf("setting key is empty")
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO settings(key, value, updated_at) VALUES(?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
		`, key, value, now); err != nil {
			tx.Rollback()
			return fmt.Errorf("cannot save setting %q: %w", key, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot commit settings: %w", err)
	}
	return nil
}

// DeleteSettings removes overrides so the environment defaults apply again.
func (s *Store) DeleteSettings(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin settings delete: %w", err)
	}
	for _, key := range keys {
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key); err != nil {
			tx.Rollback()
			return fmt.Errorf("cannot delete setting %q: %w", key, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot commit settings delete: %w", err)
	}
	return nil
}

// Checkpoint returns one stored runtime value for a source.
func (s *Store) Checkpoint(ctx context.Context, sourceID, key string) (string, bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `
		SELECT value FROM source_checkpoints WHERE source_id = ? AND key = ?
	`, sourceID, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("cannot read checkpoint: %w", err)
	}
	return value, true, nil
}

// SaveCheckpoint writes one runtime value for a source.
func (s *Store) SaveCheckpoint(ctx context.Context, sourceID, key, value string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO source_checkpoints(source_id, key, value, updated_at) VALUES(?, ?, ?, ?)
		ON CONFLICT(source_id, key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
	`, sourceID, key, value, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("cannot save checkpoint: %w", err)
	}
	return nil
}

// DocumentTitleSources maps normalized active document titles to their source
// id. Stale and deprecated documents are omitted so the change feed cannot
// revive a page the full sweep retired.
func (s *Store) DocumentTitleSources(ctx context.Context) (map[string]string, error) {
	// A title can exist in both the facts and news sources. Prefer the news
	// source so an update page cannot be refreshed through the facts lane.
	rows, err := s.db.QueryContext(ctx, `
		SELECT title, source_id FROM documents
		WHERE status = 'active'
		ORDER BY title, CASE role WHEN 'news' THEN 0 WHEN 'facts' THEN 1 ELSE 2 END
	`)
	if err != nil {
		return nil, fmt.Errorf("cannot list document titles: %w", err)
	}
	defer rows.Close()

	sources := make(map[string]string)
	for rows.Next() {
		var title, sourceID string
		if err := rows.Scan(&title, &sourceID); err != nil {
			return nil, fmt.Errorf("cannot scan document title: %w", err)
		}
		key := NormalizeTitle(title)
		if key == "" || sources[key] != "" {
			continue
		}
		sources[key] = sourceID
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot list document titles: %w", err)
	}
	return sources, nil
}
