package kb

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// UsageSummary is the beta roster at a glance.
type UsageSummary struct {
	TotalUsers int
	TotalUses  int64
	Active24h  int
	Active7d   int
	Active30d  int
	New7d      int
}

// GuildUsage is the use count for one guild.
type GuildUsage struct {
	GuildID  string
	Users    int
	Uses     int64
	LastSeen time.Time
}

// UsageSummary totals the tracked user roster.
func (s *Store) UsageSummary(ctx context.Context) (UsageSummary, error) {
	var summary UsageSummary
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(uses), 0) FROM users
	`).Scan(&summary.TotalUsers, &summary.TotalUses)
	if err != nil {
		return UsageSummary{}, fmt.Errorf("cannot summarize users: %w", err)
	}

	now := time.Now().UTC()
	countSince := func(column string, since time.Time) (int, error) {
		var count int
		query := fmt.Sprintf(`SELECT COUNT(*) FROM users WHERE %s >= ?`, column)
		if err := s.db.QueryRowContext(ctx, query, since.Format(time.RFC3339)).Scan(&count); err != nil {
			return 0, fmt.Errorf("cannot count users: %w", err)
		}
		return count, nil
	}

	if summary.Active24h, err = countSince("last_seen", now.Add(-24*time.Hour)); err != nil {
		return UsageSummary{}, err
	}
	if summary.Active7d, err = countSince("last_seen", now.Add(-7*24*time.Hour)); err != nil {
		return UsageSummary{}, err
	}
	if summary.Active30d, err = countSince("last_seen", now.Add(-30*24*time.Hour)); err != nil {
		return UsageSummary{}, err
	}
	if summary.New7d, err = countSince("first_seen", now.Add(-7*24*time.Hour)); err != nil {
		return UsageSummary{}, err
	}
	return summary, nil
}

// UsageActivity is one UTC day of tracked uses.
type UsageActivity struct {
	Day  string
	Uses int
}

// UsageActivity returns per-day use counts on or after since.
func (s *Store) UsageActivity(ctx context.Context, since time.Time) ([]UsageActivity, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT day, uses
		FROM daily_uses
		WHERE day >= ?
		ORDER BY day
	`, since.UTC().Format("2006-01-02"))
	if err != nil {
		return nil, fmt.Errorf("cannot read usage activity: %w", err)
	}
	defer rows.Close()

	var activity []UsageActivity
	for rows.Next() {
		var day UsageActivity
		if err := rows.Scan(&day.Day, &day.Uses); err != nil {
			return nil, fmt.Errorf("cannot scan usage activity: %w", err)
		}
		activity = append(activity, day)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read usage activity: %w", err)
	}
	return activity, nil
}

// UsageStart returns the first day with tracked uses, or an empty string when
// no uses have been recorded.
func (s *Store) UsageStart(ctx context.Context) (string, error) {
	var day string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MIN(day), '') FROM daily_uses`).Scan(&day)
	if err != nil {
		return "", fmt.Errorf("cannot read usage start: %w", err)
	}
	return day, nil
}

// UsageInterval is one user's activity range, used to estimate daily history
// before daily tracking started.
type UsageInterval struct {
	FirstSeen time.Time
	LastSeen  time.Time
	Uses      int
}

// UsageIntervals returns every tracked user's activity range and use count.
func (s *Store) UsageIntervals(ctx context.Context) ([]UsageInterval, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT first_seen, last_seen, uses
		FROM users
		WHERE uses > 0
	`)
	if err != nil {
		return nil, fmt.Errorf("cannot read usage intervals: %w", err)
	}
	defer rows.Close()

	var intervals []UsageInterval
	for rows.Next() {
		var interval UsageInterval
		var first, last string
		if err := rows.Scan(&first, &last, &interval.Uses); err != nil {
			return nil, fmt.Errorf("cannot scan usage interval: %w", err)
		}
		interval.FirstSeen = parseUserTime(first)
		interval.LastSeen = parseUserTime(last)
		intervals = append(intervals, interval)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read usage intervals: %w", err)
	}
	return intervals, nil
}

// GuildUsageByGuild returns use counts grouped by guild.
func (s *Store) GuildUsageByGuild(ctx context.Context) (map[string]GuildUsage, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT guild_id, COUNT(*), SUM(uses), MAX(last_seen)
		FROM users
		WHERE guild_id <> ''
		GROUP BY guild_id
	`)
	if err != nil {
		return nil, fmt.Errorf("cannot summarize guild usage: %w", err)
	}
	defer rows.Close()

	usage := make(map[string]GuildUsage)
	for rows.Next() {
		var entry GuildUsage
		var lastSeen string
		if err := rows.Scan(&entry.GuildID, &entry.Users, &entry.Uses, &lastSeen); err != nil {
			return nil, fmt.Errorf("cannot scan guild usage: %w", err)
		}
		entry.LastSeen = parseUserTime(lastSeen)
		usage[entry.GuildID] = entry
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read guild usage: %w", err)
	}
	return usage, nil
}

// GuildUsageFor returns the use count for one guild.
func (s *Store) GuildUsageFor(ctx context.Context, guildID string) (GuildUsage, error) {
	var usage GuildUsage
	var lastSeen string
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(guild_id, ?), COUNT(*), COALESCE(SUM(uses), 0), COALESCE(MAX(last_seen), '')
		FROM users
		WHERE guild_id = ?
	`, guildID, guildID).Scan(&usage.GuildID, &usage.Users, &usage.Uses, &lastSeen)
	if err != nil {
		return GuildUsage{}, fmt.Errorf("cannot read guild usage: %w", err)
	}
	usage.LastSeen = parseUserTime(lastSeen)
	return usage, nil
}

// DeleteUser removes a tracked user and all memory stored for them. It reports
// whether a user row was removed.
func (s *Store) DeleteUser(ctx context.Context, userID string) (bool, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("cannot begin user delete: %w", err)
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, `DELETE FROM users WHERE user_id = ?`, userID)
	if err != nil {
		return false, fmt.Errorf("cannot delete user: %w", err)
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("cannot count deleted users: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_memory WHERE user_id = ?`, userID); err != nil {
		return false, fmt.Errorf("cannot delete user facts: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_turns WHERE user_id = ?`, userID); err != nil {
		return false, fmt.Errorf("cannot delete user turns: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("cannot commit user delete: %w", err)
	}
	return removed > 0, nil
}
