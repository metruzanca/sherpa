package kb

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// User is a Discord user that has used the bot.
type User struct {
	ID               string
	Username         string
	DisplayName      string
	GuildID          string
	FirstSeen        time.Time
	LastSeen         time.Time
	Uses             int
	DisclaimerSentAt time.Time
}

// TrackUser records a use by a Discord user. A new row starts with one use. An
// existing row keeps its first-seen time, refreshes the last-seen time, and
// increments the use count. Empty names never erase stored values.
func (s *Store) TrackUser(ctx context.Context, user User) error {
	id := strings.TrimSpace(user.ID)
	if !validSnowflake(id) {
		return fmt.Errorf("user id must be 15 to 22 digits")
	}
	now := time.Now().UTC()
	first := user.FirstSeen.UTC()
	if first.IsZero() {
		first = now
	}
	last := user.LastSeen.UTC()
	if last.IsZero() {
		last = now
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin user tracking: %w", err)
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO users(user_id, username, display_name, guild_id, first_seen, last_seen, uses)
		VALUES (?, ?, ?, ?, ?, ?, 1)
		ON CONFLICT(user_id) DO UPDATE SET
			username = CASE WHEN excluded.username <> '' THEN excluded.username ELSE users.username END,
			display_name = CASE WHEN excluded.display_name <> '' THEN excluded.display_name ELSE users.display_name END,
			guild_id = CASE WHEN excluded.guild_id <> '' THEN excluded.guild_id ELSE users.guild_id END,
			last_seen = excluded.last_seen,
			uses = users.uses + 1
	`, id,
		strings.TrimSpace(user.Username),
		strings.TrimSpace(user.DisplayName),
		strings.TrimSpace(user.GuildID),
		first.Format(time.RFC3339),
		last.Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("cannot track user: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO daily_uses(day, uses) VALUES (?, 1)
		ON CONFLICT(day) DO UPDATE SET uses = daily_uses.uses + 1
	`, last.Format("2006-01-02"))
	if err != nil {
		return fmt.Errorf("cannot track daily use: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot commit user tracking: %w", err)
	}
	return nil
}

// ClaimDisclaimer marks the beta notice as sent for a user. It reports true for
// the one call that sent it, so concurrent uses never send the notice twice.
func (s *Store) ClaimDisclaimer(ctx context.Context, userID string) (bool, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false, nil
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE users SET disclaimer_sent_at = ?
		WHERE user_id = ? AND disclaimer_sent_at = ''
	`, time.Now().UTC().Format(time.RFC3339), userID)
	if err != nil {
		return false, fmt.Errorf("cannot claim disclaimer: %w", err)
	}
	claimed, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("cannot count claimed disclaimers: %w", err)
	}
	return claimed > 0, nil
}

// ListUsers returns tracked users, most recently seen first.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT user_id, username, display_name, guild_id, first_seen, last_seen, uses, disclaimer_sent_at
		FROM users
		ORDER BY last_seen DESC, user_id
	`)
	if err != nil {
		return nil, fmt.Errorf("cannot list users: %w", err)
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		var user User
		var firstSeen, lastSeen, disclaimerSentAt string
		if err := rows.Scan(
			&user.ID,
			&user.Username,
			&user.DisplayName,
			&user.GuildID,
			&firstSeen,
			&lastSeen,
			&user.Uses,
			&disclaimerSentAt,
		); err != nil {
			return nil, fmt.Errorf("cannot scan user: %w", err)
		}
		user.FirstSeen = parseUserTime(firstSeen)
		user.LastSeen = parseUserTime(lastSeen)
		user.DisclaimerSentAt = parseUserTime(disclaimerSentAt)
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read users: %w", err)
	}
	return users, nil
}

func parseUserTime(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}
