package kb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// DebugTraceRetention is how long a stored answer trace is kept.
const DebugTraceRetention = 30 * 24 * time.Hour

// DebugTrace is one answer's debugging record. The payload is the JSON the
// trace embed is rendered from, so the row is the source of truth even after
// the corpus changes.
type DebugTrace struct {
	MessageID  string
	GuildID    string
	ChannelID  string
	Question   string
	Answer     string
	Stage      string
	Payload    string
	CapturedAt time.Time
}

// SaveDebugTrace writes one answer trace and prunes expired rows. A message id
// is unique, so a second write replaces the record.
func (s *Store) SaveDebugTrace(ctx context.Context, trace DebugTrace) error {
	messageID := strings.TrimSpace(trace.MessageID)
	if messageID == "" {
		return fmt.Errorf("debug trace message id is required")
	}
	if trace.Payload == "" {
		return fmt.Errorf("debug trace payload is required")
	}
	capturedAt := trace.CapturedAt
	if capturedAt.IsZero() {
		capturedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO debug_traces(message_id, guild_id, channel_id, question, answer, stage, payload, captured_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(message_id) DO UPDATE SET
			guild_id = excluded.guild_id,
			channel_id = excluded.channel_id,
			question = excluded.question,
			answer = excluded.answer,
			stage = excluded.stage,
			payload = excluded.payload,
			captured_at = excluded.captured_at
	`, messageID,
		strings.TrimSpace(trace.GuildID),
		strings.TrimSpace(trace.ChannelID),
		trace.Question,
		trace.Answer,
		trace.Stage,
		trace.Payload,
		capturedAt.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("cannot save debug trace: %w", err)
	}
	// Pruning is best effort. A failure must not drop the trace we just wrote.
	_, _ = s.db.ExecContext(ctx, `
		DELETE FROM debug_traces WHERE captured_at < ?
	`, time.Now().UTC().Add(-DebugTraceRetention).Format(time.RFC3339))
	return nil
}

// DebugTraceFor returns the stored trace for one answer message.
func (s *Store) DebugTraceFor(ctx context.Context, messageID string) (DebugTrace, bool, error) {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return DebugTrace{}, false, nil
	}
	var trace DebugTrace
	var captured string
	err := s.db.QueryRowContext(ctx, `
		SELECT message_id, guild_id, channel_id, question, answer, stage, payload, captured_at
		FROM debug_traces
		WHERE message_id = ?
	`, messageID).Scan(
		&trace.MessageID,
		&trace.GuildID,
		&trace.ChannelID,
		&trace.Question,
		&trace.Answer,
		&trace.Stage,
		&trace.Payload,
		&captured,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return DebugTrace{}, false, nil
	}
	if err != nil {
		return DebugTrace{}, false, fmt.Errorf("cannot read debug trace: %w", err)
	}
	trace.CapturedAt = parseUserTime(captured)
	return trace, true, nil
}

// ClearDebugTraces removes every stored trace. It reports how many rows were
// deleted.
func (s *Store) ClearDebugTraces(ctx context.Context) (int64, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM debug_traces`)
	if err != nil {
		return 0, fmt.Errorf("cannot clear debug traces: %w", err)
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("cannot count debug traces: %w", err)
	}
	return removed, nil
}

// RecentDebugTraces lists stored traces newest first, without the payload.
func (s *Store) RecentDebugTraces(ctx context.Context, limit int) ([]DebugTrace, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT message_id, guild_id, channel_id, question, answer, stage, captured_at
		FROM debug_traces
		ORDER BY captured_at DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("cannot list debug traces: %w", err)
	}
	defer rows.Close()

	traces := make([]DebugTrace, 0, limit)
	for rows.Next() {
		var trace DebugTrace
		var captured string
		if err := rows.Scan(
			&trace.MessageID,
			&trace.GuildID,
			&trace.ChannelID,
			&trace.Question,
			&trace.Answer,
			&trace.Stage,
			&captured,
		); err != nil {
			return nil, fmt.Errorf("cannot scan debug trace: %w", err)
		}
		trace.CapturedAt = parseUserTime(captured)
		traces = append(traces, trace)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read debug traces: %w", err)
	}
	return traces, nil
}
