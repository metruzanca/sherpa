package kb

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ResponseRating is an answer message that received a vote.
type ResponseRating struct {
	MessageID string
	GuildID   string
	ChannelID string
	Link      string
	Question  string
	Text      string
	Vote      string
	VoterID   string
	CreatedAt time.Time
	RatedAt   time.Time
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

// ResponseRatings returns voted answers newest first, split into the up and
// down piles.
func (s *Store) ResponseRatings(ctx context.Context, limit int) ([]ResponseRating, []ResponseRating, error) {
	up, err := s.responseRatings(ctx, "up", limit)
	if err != nil {
		return nil, nil, err
	}
	down, err := s.responseRatings(ctx, "down", limit)
	if err != nil {
		return nil, nil, err
	}
	return up, down, nil
}

func (s *Store) responseRatings(ctx context.Context, vote string, limit int) ([]ResponseRating, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT message_id, guild_id, channel_id, link, question, text, vote, voter_id, created_at, rated_at
		FROM response_ratings
		WHERE vote = ?
		ORDER BY rated_at DESC, message_id DESC
		LIMIT ?
	`, vote, limit)
	if err != nil {
		return nil, fmt.Errorf("cannot read response ratings: %w", err)
	}
	defer rows.Close()

	var ratings []ResponseRating
	for rows.Next() {
		var rating ResponseRating
		var created, rated string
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
		); err != nil {
			return nil, fmt.Errorf("cannot scan response rating: %w", err)
		}
		rating.CreatedAt = parseUserTime(created)
		rating.RatedAt = parseUserTime(rated)
		ratings = append(ratings, rating)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read response ratings: %w", err)
	}
	return ratings, nil
}
