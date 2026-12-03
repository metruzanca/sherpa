package kb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ErrGuildNotFound reports a guild that is not authorized.
var ErrGuildNotFound = errors.New("guild not found")

// Guild is a Discord server that is allowed to use the bot.
type Guild struct {
	ID            string
	Name          string
	APIKey        string
	AllowedRoles  []string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	LastErrorAt   time.Time
	LastErrorKind string
}

// GuildAccess is the access data the bot needs for one guild.
type GuildAccess struct {
	GuildID      string
	Name         string
	APIKey       string
	AllowedRoles []string
}

// UpsertGuild authorizes a guild or rotates its key. The name is kept when the
// incoming name is empty.
func (s *Store) UpsertGuild(ctx context.Context, guild Guild) error {
	id := strings.TrimSpace(guild.ID)
	name := strings.TrimSpace(guild.Name)
	key := strings.TrimSpace(guild.APIKey)
	if !validSnowflake(id) {
		return fmt.Errorf("guild id must be 15 to 22 digits")
	}
	if key == "" {
		return fmt.Errorf("openrouter api key is required")
	}
	roles, err := NormalizeRoleIDs(guild.AllowedRoles)
	if err != nil {
		return err
	}
	rolesProvided := len(roles) > 0
	rawRoles, err := json.Marshal(roles)
	if err != nil {
		return fmt.Errorf("cannot encode roles: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO guilds(guild_id, name, openrouter_api_key, allowed_roles, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(guild_id) DO UPDATE SET
			name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE guilds.name END,
			openrouter_api_key = excluded.openrouter_api_key,
			allowed_roles = CASE WHEN ? THEN excluded.allowed_roles ELSE guilds.allowed_roles END,
			updated_at = excluded.updated_at
	`, id, name, key, string(rawRoles), now, now, rolesProvided)
	if err != nil {
		return fmt.Errorf("cannot upsert guild: %w", err)
	}
	return nil
}

// Guild returns one authorized guild, including its stored key.
func (s *Store) Guild(ctx context.Context, guildID string) (Guild, bool, error) {
	guildID = strings.TrimSpace(guildID)
	if guildID == "" {
		return Guild{}, false, nil
	}
	var guild Guild
	var rawRoles, createdAt, updatedAt, lastErrorAt string
	err := s.db.QueryRowContext(ctx, `
		SELECT guild_id, name, openrouter_api_key, allowed_roles, created_at, updated_at,
			last_error_at, last_error_kind
		FROM guilds WHERE guild_id = ?
	`, guildID).Scan(&guild.ID, &guild.Name, &guild.APIKey, &rawRoles, &createdAt, &updatedAt,
		&lastErrorAt, &guild.LastErrorKind)
	if err == sql.ErrNoRows {
		return Guild{}, false, nil
	}
	if err != nil {
		return Guild{}, false, fmt.Errorf("cannot read guild: %w", err)
	}
	roles, err := parseRoles(rawRoles)
	if err != nil {
		return Guild{}, false, fmt.Errorf("cannot read guild roles: %w", err)
	}
	guild.AllowedRoles = roles
	if parsed, err := time.Parse(time.RFC3339, createdAt); err == nil {
		guild.CreatedAt = parsed
	}
	if parsed, err := time.Parse(time.RFC3339, updatedAt); err == nil {
		guild.UpdatedAt = parsed
	}
	if parsed, err := time.Parse(time.RFC3339, lastErrorAt); err == nil {
		guild.LastErrorAt = parsed
	}
	return guild, true, nil
}

// GuildAccess returns the key and allowed roles for an authorized guild. A
// missing row or an empty key both report false.
func (s *Store) GuildAccess(ctx context.Context, guildID string) (GuildAccess, bool, error) {
	guildID = strings.TrimSpace(guildID)
	if guildID == "" {
		return GuildAccess{}, false, nil
	}
	var access GuildAccess
	var rawRoles string
	err := s.db.QueryRowContext(ctx,
		`SELECT guild_id, name, openrouter_api_key, allowed_roles FROM guilds WHERE guild_id = ?`,
		guildID,
	).Scan(&access.GuildID, &access.Name, &access.APIKey, &rawRoles)
	if err == sql.ErrNoRows {
		return GuildAccess{}, false, nil
	}
	if err != nil {
		return GuildAccess{}, false, fmt.Errorf("cannot read guild access: %w", err)
	}
	access.APIKey = strings.TrimSpace(access.APIKey)
	if access.APIKey == "" {
		return GuildAccess{}, false, nil
	}
	roles, err := parseRoles(rawRoles)
	if err != nil {
		return GuildAccess{}, false, fmt.Errorf("cannot read guild roles: %w", err)
	}
	access.AllowedRoles = roles
	return access, true, nil
}

// UpdateGuild changes the name and role allowlist without touching the key.
func (s *Store) UpdateGuild(ctx context.Context, guildID, name string, allowedRoles []string) error {
	guildID = strings.TrimSpace(guildID)
	if !validSnowflake(guildID) {
		return fmt.Errorf("guild id must be 15 to 22 digits")
	}
	roles, err := NormalizeRoleIDs(allowedRoles)
	if err != nil {
		return err
	}
	rawRoles, err := json.Marshal(roles)
	if err != nil {
		return fmt.Errorf("cannot encode roles: %w", err)
	}
	name = strings.TrimSpace(name)
	result, err := s.db.ExecContext(ctx, `
		UPDATE guilds
		SET name = CASE WHEN ? <> '' THEN ? ELSE name END,
			allowed_roles = ?,
			updated_at = ?
		WHERE guild_id = ?
	`, name, name, string(rawRoles), time.Now().UTC().Format(time.RFC3339), guildID)
	if err != nil {
		return fmt.Errorf("cannot update guild: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("cannot count updated guilds: %w", err)
	}
	if updated == 0 {
		return ErrGuildNotFound
	}
	return nil
}

// RotateGuildKey replaces a guild's OpenRouter key.
func (s *Store) RotateGuildKey(ctx context.Context, guildID, apiKey string) error {
	guildID = strings.TrimSpace(guildID)
	apiKey = strings.TrimSpace(apiKey)
	if !validSnowflake(guildID) {
		return fmt.Errorf("guild id must be 15 to 22 digits")
	}
	if apiKey == "" {
		return fmt.Errorf("openrouter api key is required")
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE guilds
		SET openrouter_api_key = ?, updated_at = ?
		WHERE guild_id = ?
	`, apiKey, time.Now().UTC().Format(time.RFC3339), guildID)
	if err != nil {
		return fmt.Errorf("cannot rotate guild key: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("cannot count updated guilds: %w", err)
	}
	if updated == 0 {
		return ErrGuildNotFound
	}
	return nil
}

// RecordGuildError stores the last answer failure for a guild, so the admin UI
// can show a key that stopped working without waiting for a user report.
func (s *Store) RecordGuildError(ctx context.Context, guildID, kind string) error {
	guildID = strings.TrimSpace(guildID)
	if guildID == "" {
		return nil
	}
	kind = strings.TrimSpace(kind)
	if kind == "" {
		kind = "other"
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE guilds SET last_error_at = ?, last_error_kind = ? WHERE guild_id = ?
	`, time.Now().UTC().Format(time.RFC3339), kind, guildID)
	if err != nil {
		return fmt.Errorf("cannot record guild error: %w", err)
	}
	return nil
}

// ClearGuildError removes the stored failure after a successful answer.
func (s *Store) ClearGuildError(ctx context.Context, guildID string) error {
	guildID = strings.TrimSpace(guildID)
	if guildID == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE guilds SET last_error_at = '', last_error_kind = '' WHERE guild_id = ?
	`, guildID)
	if err != nil {
		return fmt.Errorf("cannot clear guild error: %w", err)
	}
	return nil
}

// ListGuilds returns every authorized guild.
func (s *Store) ListGuilds(ctx context.Context) ([]Guild, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT guild_id, name, openrouter_api_key, allowed_roles, created_at, updated_at,
			last_error_at, last_error_kind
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
		var rawRoles, createdAt, updatedAt, lastErrorAt string
		if err := rows.Scan(&guild.ID, &guild.Name, &guild.APIKey, &rawRoles, &createdAt, &updatedAt,
			&lastErrorAt, &guild.LastErrorKind); err != nil {
			return nil, fmt.Errorf("cannot read guild: %w", err)
		}
		roles, err := parseRoles(rawRoles)
		if err != nil {
			return nil, fmt.Errorf("cannot read roles for guild %s: %w", guild.ID, err)
		}
		guild.AllowedRoles = roles
		if parsed, err := time.Parse(time.RFC3339, createdAt); err == nil {
			guild.CreatedAt = parsed
		}
		if parsed, err := time.Parse(time.RFC3339, updatedAt); err == nil {
			guild.UpdatedAt = parsed
		}
		if parsed, err := time.Parse(time.RFC3339, lastErrorAt); err == nil {
			guild.LastErrorAt = parsed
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

// NormalizeRoleIDs trims, deduplicates, and sorts role IDs. It accepts role
// mentions such as <@&123456789012345678>.
func NormalizeRoleIDs(roleIDs []string) ([]string, error) {
	seen := make(map[string]bool, len(roleIDs))
	normalized := make([]string, 0, len(roleIDs))
	for _, raw := range roleIDs {
		id := strings.TrimSpace(raw)
		id = strings.TrimPrefix(id, "<@&")
		id = strings.TrimPrefix(id, "<@")
		id = strings.TrimSuffix(id, ">")
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if !validSnowflake(id) {
			return nil, fmt.Errorf("invalid role id %q", raw)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		normalized = append(normalized, id)
	}
	sort.Strings(normalized)
	return normalized, nil
}

// MaskKey hides most of an API key for display.
func MaskKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	if len(key) <= 8 {
		return strings.Repeat("*", len(key))
	}
	return key[:6] + "..." + key[len(key)-4:]
}

func parseRoles(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return []string{}, nil
	}
	var roles []string
	if err := json.Unmarshal([]byte(raw), &roles); err != nil {
		return nil, fmt.Errorf("invalid role list: %w", err)
	}
	return NormalizeRoleIDs(roles)
}

func validSnowflake(id string) bool {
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
