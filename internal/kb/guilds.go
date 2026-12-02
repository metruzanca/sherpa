package kb

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Guild is a Discord server that is allowed to use the bot.
type Guild struct {
	ID        string
	Name      string
	APIKey    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// UpsertGuild authorizes a guild or rotates its key. The name is kept when the
// incoming name is empty.
func (s *Store) UpsertGuild(ctx context.Context, guild Guild) error {
	id := strings.TrimSpace(guild.ID)
	name := strings.TrimSpace(guild.Name)
	key := strings.TrimSpace(guild.APIKey)
	if !validGuildID(id) {
		return fmt.Errorf("guild id must be 15 to 22 digits")
	}
	if key == "" {
		return fmt.Errorf("openrouter api key is required")
	}

	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO guilds(guild_id, name, openrouter_api_key, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(guild_id) DO UPDATE SET
			name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE guilds.name END,
			openrouter_api_key = excluded.openrouter_api_key,
			updated_at = excluded.updated_at
	`, id, name, key, now, now)
	if err != nil {
		return fmt.Errorf("cannot upsert guild: %w", err)
	}
	return nil
}

// GuildKey returns the OpenRouter key for an authorized guild. A missing row or
// an empty key both report false.
func (s *Store) GuildKey(ctx context.Context, guildID string) (string, bool, error) {
	guildID = strings.TrimSpace(guildID)
	if guildID == "" {
		return "", false, nil
	}
	var key string
	err := s.db.QueryRowContext(ctx,
		`SELECT openrouter_api_key FROM guilds WHERE guild_id = ?`,
		guildID,
	).Scan(&key)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("cannot read guild key: %w", err)
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return "", false, nil
	}
	return key, true, nil
}

// ListGuilds returns every authorized guild.
func (s *Store) ListGuilds(ctx context.Context) ([]Guild, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT guild_id, name, openrouter_api_key, created_at, updated_at
		FROM guilds
		ORDER BY name, guild_id
	`)
	if err != nil {
		return nil, fmt.Errorf("cannot list guilds: %w", err)
	}
	defer rows.Close()

	var guilds []Guild
	for rows.Next() {
		var guild Guild
		var createdAt, updatedAt string
		if err := rows.Scan(&guild.ID, &guild.Name, &guild.APIKey, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("cannot read guild: %w", err)
		}
		if parsed, err := time.Parse(time.RFC3339, createdAt); err == nil {
			guild.CreatedAt = parsed
		}
		if parsed, err := time.Parse(time.RFC3339, updatedAt); err == nil {
			guild.UpdatedAt = parsed
		}
		guilds = append(guilds, guild)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read guilds: %w", err)
	}
	return guilds, nil
}

// RemoveGuild revokes a guild. It reports whether a row was removed.
func (s *Store) RemoveGuild(ctx context.Context, guildID string) (bool, error) {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM guilds WHERE guild_id = ?`,
		strings.TrimSpace(guildID),
	)
	if err != nil {
		return false, fmt.Errorf("cannot remove guild: %w", err)
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("cannot count removed guilds: %w", err)
	}
	return removed > 0, nil
}

func validGuildID(id string) bool {
	if len(id) < 15 || len(id) > 22 {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
