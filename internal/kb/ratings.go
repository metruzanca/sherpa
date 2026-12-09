package kb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ResponseRating is an answer message that received a vote.
type ResponseRating struct {
	MessageID  string    `json:"message_id"`
	GuildID    string    `json:"guild_id"`
	ChannelID  string    `json:"channel_id"`
	Link       string    `json:"link"`
	Question   string    `json:"question"`
	Text       string    `json:"text"`
	Vote       string    `json:"vote"`
	VoterID    string    `json:"voter_id"`
	CreatedAt  time.Time `json:"created_at"`
	RatedAt    time.Time `json:"rated_at"`
	ResolvedAt time.Time `json:"resolved_at"`
}

// RecordAnswer registers an answer message and the question it replied to, so
// votes on it can be stored. A message that is already registered is left
// alone.
func (s *Store) RecordAnswer(ctx context.Context, messageID, guildID, channelID, link, question, text string) error {
	messageID = strings.TrimSpace(messageID)
	if !validSnowflake(messageID) {
		return fmt.Errorf("message id must be 15 to 22 digits")
	}
	link = strings.TrimSpace(link)
	if link == "" {
		return fmt.Errorf("message link is required")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO response_ratings(message_id, guild_id, channel_id, link, question, text, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(message_id) DO NOTHING
	`, messageID,
		strings.TrimSpace(guildID),
		strings.TrimSpace(channelID),
		link,
		strings.TrimSpace(question),
		strings.TrimSpace(text),
		time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("cannot record answer: %w", err)
	}
	return nil
}

// SetResponseRating stores the newest vote for a registered answer. It reports
// whether the message was a registered answer.
func (s *Store) SetResponseRating(ctx context.Context, messageID, vote, voterID string) (bool, error) {
	messageID = strings.TrimSpace(messageID)
	if !validSnowflake(messageID) {
		return false, nil
	}
	vote = strings.ToLower(strings.TrimSpace(vote))
	if vote != "up" && vote != "down" {
		return false, fmt.Errorf("vote must be up or down")
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE response_ratings
		SET vote = ?, voter_id = ?, rated_at = ?
		WHERE message_id = ?
	`, vote,
		strings.TrimSpace(voterID),
		time.Now().UTC().Format(time.RFC3339),
		messageID,
	)
	if err != nil {
		return false, fmt.Errorf("cannot store response rating: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("cannot count response ratings: %w", err)
	}
	return updated > 0, nil
}

// ResponseRatings returns open, voted answers newest first.
func (s *Store) ResponseRatings(ctx context.Context, limit int) ([]ResponseRating, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT message_id, guild_id, channel_id, link, question, text, vote, voter_id, created_at, rated_at, resolved_at
		FROM response_ratings
		WHERE vote IN ('up', 'down') AND resolved_at = ''
		ORDER BY rated_at DESC, message_id DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("cannot read response ratings: %w", err)
	}
	defer rows.Close()

	var ratings []ResponseRating
	for rows.Next() {
		var rating ResponseRating
		var created, rated, resolved string
		if err := rows.Scan(
			&rating.MessageID,
			&rating.GuildID,
			&rating.ChannelID,
			&rating.Link,
			&rating.Question,
			&rating.Text,
			&rating.Vote,
			&rating.VoterID,
			&created,
			&rated,
			&resolved,
		); err != nil {
			return nil, fmt.Errorf("cannot scan response rating: %w", err)
		}
		rating.CreatedAt = parseUserTime(created)
		rating.RatedAt = parseUserTime(rated)
		rating.ResolvedAt = parseUserTime(resolved)
		ratings = append(ratings, rating)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read response ratings: %w", err)
	}
	return ratings, nil
}

// ResponseRatingFor returns one registered answer by message id. It reports
// whether the message is a known answer.
func (s *Store) ResponseRatingFor(ctx context.Context, messageID string) (ResponseRating, bool, error) {
	messageID = strings.TrimSpace(messageID)
	if !validSnowflake(messageID) {
		return ResponseRating{}, false, nil
	}
	var rating ResponseRating
	var created, rated, resolved string
	err := s.db.QueryRowContext(ctx, `
		SELECT message_id, guild_id, channel_id, link, question, text, vote, voter_id, created_at, rated_at, resolved_at
		FROM response_ratings
		WHERE message_id = ?
	`, messageID).Scan(
		&rating.MessageID,
		&rating.GuildID,
		&rating.ChannelID,
		&rating.Link,
		&rating.Question,
		&rating.Text,
		&rating.Vote,
		&rating.VoterID,
		&created,
		&rated,
		&resolved,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ResponseRating{}, false, nil
	}
	if err != nil {
		return ResponseRating{}, false, fmt.Errorf("cannot read response rating: %w", err)
	}
	rating.CreatedAt = parseUserTime(created)
	rating.RatedAt = parseUserTime(rated)
	rating.ResolvedAt = parseUserTime(resolved)
	return rating, true, nil
}

// RatingTotals is the all-time vote counter set.
type RatingTotals struct {
	Up   int
	Down int
}

// RatingTotals returns all-time up and down vote counts.
func (s *Store) RatingTotals(ctx context.Context) (RatingTotals, error) {
	var totals RatingTotals
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(CASE WHEN vote = 'up' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN vote = 'down' THEN 1 ELSE 0 END), 0)
		FROM response_ratings
	`).Scan(&totals.Up, &totals.Down)
	if err != nil {
		return RatingTotals{}, fmt.Errorf("cannot read rating totals: %w", err)
	}
	return totals, nil
}

// RatingActivity is one UTC day of votes.
type RatingActivity struct {
	Day  string
	Up   int
	Down int
}

// RatingActivity returns per-day vote counts on or after since.
func (s *Store) RatingActivity(ctx context.Context, since time.Time) ([]RatingActivity, error) {
	sinceDay := since.UTC().Format("2006-01-02")
	byDay := make(map[string]*RatingActivity)
	entry := func(day string) *RatingActivity {
		if byDay[day] == nil {
			byDay[day] = &RatingActivity{Day: day}
		}
		return byDay[day]
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT substr(rated_at, 1, 10) AS day, vote, COUNT(*)
		FROM response_ratings
		WHERE vote IN ('up', 'down') AND rated_at >= ?
		GROUP BY day, vote
	`, sinceDay)
	if err != nil {
		return nil, fmt.Errorf("cannot read vote activity: %w", err)
	}
	for rows.Next() {
		var day, vote string
		var count int
		if err := rows.Scan(&day, &vote, &count); err != nil {
			rows.Close()
			return nil, fmt.Errorf("cannot scan vote activity: %w", err)
		}
		activity := entry(day)
		switch vote {
		case "up":
			activity.Up = count
		case "down":
			activity.Down = count
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("cannot read vote activity: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("cannot close vote activity: %w", err)
	}

	activity := make([]RatingActivity, 0, len(byDay))
	for _, day := range byDay {
		activity = append(activity, *day)
	}
	sort.Slice(activity, func(i, j int) bool { return activity[i].Day < activity[j].Day })
	return activity, nil
}

// ResolveResponseRating marks a voted answer as resolved so it leaves the
// ratings queue. The row itself is kept. It reports whether a row changed.
func (s *Store) ResolveResponseRating(ctx context.Context, messageID string) (bool, error) {
	messageID = strings.TrimSpace(messageID)
	if !validSnowflake(messageID) {
		return false, nil
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE response_ratings
		SET resolved_at = ?
		WHERE message_id = ? AND resolved_at = ''
	`, time.Now().UTC().Format(time.RFC3339), messageID)
	if err != nil {
		return false, fmt.Errorf("cannot resolve response rating: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("cannot count resolved ratings: %w", err)
	}
	return updated > 0, nil
}
