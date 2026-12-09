package kb

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// maxSuggestionChars keeps one suggestion readable in a Discord embed.
const maxSuggestionChars = 1000

// AnswerSuggestion is one user's proposed correction for an answer. A user has
// at most one row per answer; a resubmit replaces the text.
type AnswerSuggestion struct {
	MessageID  string    `json:"message_id"`
	GuildID    string    `json:"guild_id"`
	ChannelID  string    `json:"channel_id"`
	UserID     string    `json:"user_id"`
	UserName   string    `json:"user_name"`
	Question   string    `json:"question"`
	Answer     string    `json:"answer"`
	Suggestion string    `json:"suggestion"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// SaveSuggestion stores or replaces one user's suggested correction.
func (s *Store) SaveSuggestion(ctx context.Context, suggestion AnswerSuggestion) error {
	messageID := strings.TrimSpace(suggestion.MessageID)
	userID := strings.TrimSpace(suggestion.UserID)
	text := strings.TrimSpace(suggestion.Suggestion)
	if !validSnowflake(messageID) {
		return fmt.Errorf("message id must be 15 to 22 digits")
	}
	if !validSnowflake(userID) {
		return fmt.Errorf("user id must be 15 to 22 digits")
	}
	if text == "" {
		return fmt.Errorf("suggestion is empty")
	}
	if len([]rune(text)) > maxSuggestionChars {
		return fmt.Errorf("suggestion is too long")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO answer_suggestions(
			message_id, guild_id, channel_id, user_id, user_name,
			question, answer, suggestion, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(message_id, user_id) DO UPDATE SET
			guild_id = excluded.guild_id,
			channel_id = excluded.channel_id,
			user_name = excluded.user_name,
			question = excluded.question,
			answer = excluded.answer,
			suggestion = excluded.suggestion,
			updated_at = excluded.updated_at
	`, messageID,
		strings.TrimSpace(suggestion.GuildID),
		strings.TrimSpace(suggestion.ChannelID),
		userID,
		strings.TrimSpace(suggestion.UserName),
		strings.TrimSpace(suggestion.Question),
		strings.TrimSpace(suggestion.Answer),
		text,
		now,
		now,
	)
	if err != nil {
		return fmt.Errorf("cannot save suggestion: %w", err)
	}
	return nil
}

// SuggestionsFor returns the suggestions for the given answer message ids,
// oldest first, grouped by message id.
func (s *Store) SuggestionsFor(ctx context.Context, messageIDs []string) (map[string][]AnswerSuggestion, error) {
	ids := make([]string, 0, len(messageIDs))
	seen := make(map[string]bool, len(messageIDs))
	for _, id := range messageIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	out := make(map[string][]AnswerSuggestion, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT message_id, guild_id, channel_id, user_id, user_name,
			question, answer, suggestion, created_at, updated_at
		FROM answer_suggestions
		WHERE message_id IN (`+placeholders+`)
		ORDER BY created_at, id
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("cannot read suggestions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var suggestion AnswerSuggestion
		var created, updated string
		if err := rows.Scan(
			&suggestion.MessageID,
			&suggestion.GuildID,
			&suggestion.ChannelID,
			&suggestion.UserID,
			&suggestion.UserName,
			&suggestion.Question,
			&suggestion.Answer,
			&suggestion.Suggestion,
			&created,
			&updated,
		); err != nil {
			return nil, fmt.Errorf("cannot scan suggestion: %w", err)
		}
		suggestion.CreatedAt, _ = time.Parse(time.RFC3339, created)
		suggestion.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
		out[suggestion.MessageID] = append(out[suggestion.MessageID], suggestion)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read suggestions: %w", err)
	}
	return out, nil
}
