package kb

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// memoryTimeLayout keeps timestamps fixed width so SQL text ordering matches
// time ordering.
const memoryTimeLayout = "2006-01-02T15:04:05.000000000Z07:00"

const (
	defaultMaxFacts      = 8
	defaultMaxFactChars  = 200
	defaultMaxFactsChars = 1000
	defaultMaxTurns      = 6
	defaultMaxTurnChars  = 800
	defaultMaxTurnsChars = 1500
)

// MemoryLimits caps the durable facts stored for one user.
type MemoryLimits struct {
	MaxFacts      int
	MaxFactChars  int
	MaxFactsChars int
}

func (l MemoryLimits) withDefaults() MemoryLimits {
	if l.MaxFacts <= 0 {
		l.MaxFacts = defaultMaxFacts
	}
	if l.MaxFactChars <= 0 {
		l.MaxFactChars = defaultMaxFactChars
	}
	if l.MaxFactsChars <= 0 {
		l.MaxFactsChars = defaultMaxFactsChars
	}
	return l
}

// TurnLimits caps the recent conversation stored for one user.
type TurnLimits struct {
	MaxTurns     int
	MaxChars     int
	MaxTurnChars int
}

func (l TurnLimits) withDefaults() TurnLimits {
	if l.MaxTurns <= 0 {
		l.MaxTurns = defaultMaxTurns
	}
	if l.MaxChars <= 0 {
		l.MaxChars = defaultMaxTurnsChars
	}
	if l.MaxTurnChars <= 0 {
		l.MaxTurnChars = defaultMaxTurnChars
	}
	return l
}

// UserTurn is one stored message in a user's recent conversation.
type UserTurn struct {
	Role            string
	Content         string
	SourceMessageID string
	GuildID         string
	ChannelID       string
	CreatedAt       time.Time
}

// MemoryFact is one durable personal fact stored for a user.
type MemoryFact struct {
	Fact      string
	UpdatedAt time.Time
}

// MemoryUser is one user with stored facts.
type MemoryUser struct {
	UserID string
	Facts  []MemoryFact
}

// MemoryUsers returns every user with stored facts, the most recently updated
// user first. Facts within a user are newest first.
func (s *Store) MemoryUsers(ctx context.Context) ([]MemoryUser, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT user_id, fact, updated_at
		FROM user_memory
		ORDER BY updated_at DESC, id DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("cannot read user memory: %w", err)
	}
	defer rows.Close()

	var users []MemoryUser
	index := make(map[string]int)
	for rows.Next() {
		var userID, fact, updated string
		if err := rows.Scan(&userID, &fact, &updated); err != nil {
			return nil, fmt.Errorf("cannot scan user memory: %w", err)
		}
		position, ok := index[userID]
		if !ok {
			users = append(users, MemoryUser{UserID: userID})
			position = len(users) - 1
			index[userID] = position
		}
		users[position].Facts = append(users[position].Facts, MemoryFact{
			Fact:      fact,
			UpdatedAt: parseUserTime(updated),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read user memory: %w", err)
	}
	return users, nil
}

// RememberFact stores one durable personal fact for a user. Duplicate facts
// replace the stored text and move to the end. When the count or total size
// cap is exceeded, the oldest facts are dropped.
func (s *Store) RememberFact(ctx context.Context, userID, fact string, limits MemoryLimits) (bool, error) {
	userID = strings.TrimSpace(userID)
	if !validSnowflake(userID) {
		return false, fmt.Errorf("user id must be 15 to 22 digits")
	}
	limits = limits.withDefaults()
	if limits.MaxFactsChars < limits.MaxFactChars {
		limits.MaxFactsChars = limits.MaxFactChars
	}
	fact = normalizeFact(fact, limits.MaxFactChars)
	if fact == "" {
		return false, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("cannot begin memory write: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(memoryTimeLayout)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO user_memory(user_id, fact, fact_key, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(user_id, fact_key) DO UPDATE SET
			fact = excluded.fact,
			updated_at = excluded.updated_at
	`, userID, fact, strings.ToLower(fact), now, now); err != nil {
		return false, fmt.Errorf("cannot remember fact: %w", err)
	}
	if err := trimFacts(ctx, tx, userID, limits); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("cannot commit memory write: %w", err)
	}
	return true, nil
}

// ForgetFact removes one exact fact for a user. It reports whether a fact was
// removed.
func (s *Store) ForgetFact(ctx context.Context, userID, fact string) (bool, error) {
	userID = strings.TrimSpace(userID)
	if !validSnowflake(userID) {
		return false, fmt.Errorf("user id must be 15 to 22 digits")
	}
	fact = normalizeFact(fact, 0)
	if fact == "" {
		return false, nil
	}
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM user_memory WHERE user_id = ? AND fact_key = ?`,
		userID, strings.ToLower(fact),
	)
	if err != nil {
		return false, fmt.Errorf("cannot forget fact: %w", err)
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("cannot count forgotten facts: %w", err)
	}
	return removed > 0, nil
}

// UserFacts returns a user's facts up to the caps, oldest first so the prompt
// stays stable.
func (s *Store) UserFacts(ctx context.Context, userID string, maxFacts, maxChars int) ([]string, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, nil
	}
	limits := MemoryLimits{MaxFacts: maxFacts, MaxFactsChars: maxChars}.withDefaults()

	rows, err := s.db.QueryContext(ctx, `
		SELECT fact FROM user_memory
		WHERE user_id = ?
		ORDER BY updated_at DESC, id DESC
		LIMIT ?
	`, userID, limits.MaxFacts)
	if err != nil {
		return nil, fmt.Errorf("cannot read user facts: %w", err)
	}
	defer rows.Close()

	var facts []string
	used := 0
	for rows.Next() {
		var fact string
		if err := rows.Scan(&fact); err != nil {
			return nil, fmt.Errorf("cannot scan user fact: %w", err)
		}
		size := len([]rune(fact))
		if len(facts) > 0 && used+size > limits.MaxFactsChars {
			break
		}
		facts = append(facts, fact)
		used += size
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read user facts: %w", err)
	}
	for i, j := 0, len(facts)-1; i < j; i, j = i+1, j-1 {
		facts[i], facts[j] = facts[j], facts[i]
	}
	return facts, nil
}

// ClearMemory removes every stored fact and turn for a user.
func (s *Store) ClearMemory(ctx context.Context, userID string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin memory clear: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_memory WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("cannot clear user facts: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_turns WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("cannot clear user turns: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot commit memory clear: %w", err)
	}
	return nil
}

// AppendTurn stores one message in a user's recent conversation and trims the
// oldest messages past the limits. A duplicate source message is ignored.
func (s *Store) AppendTurn(ctx context.Context, userID string, turn UserTurn, limits TurnLimits) error {
	userID = strings.TrimSpace(userID)
	if !validSnowflake(userID) {
		return fmt.Errorf("user id must be 15 to 22 digits")
	}
	limits = limits.withDefaults()
	if limits.MaxChars < limits.MaxTurnChars {
		limits.MaxChars = limits.MaxTurnChars
	}
	role := strings.ToLower(strings.TrimSpace(turn.Role))
	if role != "user" && role != "assistant" {
		return fmt.Errorf("turn role must be user or assistant")
	}
	content := truncateText(turn.Content, limits.MaxTurnChars)
	if content == "" {
		return nil
	}
	created := turn.CreatedAt.UTC()
	if created.IsZero() {
		created = time.Now().UTC()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin turn write: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO user_turns(user_id, role, content, source_message_id, guild_id, channel_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, userID, role, content,
		strings.TrimSpace(turn.SourceMessageID),
		strings.TrimSpace(turn.GuildID),
		strings.TrimSpace(turn.ChannelID),
		created.Format(time.RFC3339),
	); err != nil {
		return fmt.Errorf("cannot append turn: %w", err)
	}
	if err := trimTurns(ctx, tx, userID, limits); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot commit turn write: %w", err)
	}
	return nil
}

// RecentTurns returns the newest turns that fit the caps, oldest first.
func (s *Store) RecentTurns(ctx context.Context, userID string, maxTurns, maxChars int) ([]UserTurn, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, nil
	}
	limits := TurnLimits{MaxTurns: maxTurns, MaxChars: maxChars}.withDefaults()

	rows, err := s.db.QueryContext(ctx, `
		SELECT role, content, source_message_id, guild_id, channel_id, created_at
		FROM user_turns
		WHERE user_id = ?
		ORDER BY id DESC
		LIMIT ?
	`, userID, limits.MaxTurns)
	if err != nil {
		return nil, fmt.Errorf("cannot read recent turns: %w", err)
	}
	defer rows.Close()

	var turns []UserTurn
	used := 0
	for rows.Next() {
		var turn UserTurn
		var created string
		if err := rows.Scan(&turn.Role, &turn.Content, &turn.SourceMessageID, &turn.GuildID, &turn.ChannelID, &created); err != nil {
			return nil, fmt.Errorf("cannot scan recent turn: %w", err)
		}
		size := len([]rune(turn.Content))
		if len(turns) > 0 && used+size > limits.MaxChars {
			break
		}
		turn.CreatedAt = parseUserTime(created)
		turns = append(turns, turn)
		used += size
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read recent turns: %w", err)
	}
	for i, j := 0, len(turns)-1; i < j; i, j = i+1, j-1 {
		turns[i], turns[j] = turns[j], turns[i]
	}
	return turns, nil
}

func trimFacts(ctx context.Context, tx *sql.Tx, userID string, limits MemoryLimits) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, fact FROM user_memory
		WHERE user_id = ?
		ORDER BY updated_at ASC, id ASC
	`, userID)
	if err != nil {
		return fmt.Errorf("cannot read facts for trimming: %w", err)
	}
	type factRow struct {
		id   int64
		size int
	}
	var list []factRow
	for rows.Next() {
		var id int64
		var fact string
		if err := rows.Scan(&id, &fact); err != nil {
			rows.Close()
			return fmt.Errorf("cannot scan fact for trimming: %w", err)
		}
		list = append(list, factRow{id: id, size: len([]rune(fact))})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("cannot read facts for trimming: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("cannot close facts for trimming: %w", err)
	}

	total := 0
	for _, row := range list {
		total += row.size
	}
	remove := 0
	for len(list)-remove > limits.MaxFacts || total > limits.MaxFactsChars {
		if remove >= len(list) {
			break
		}
		total -= list[remove].size
		remove++
	}
	for i := 0; i < remove; i++ {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM user_memory WHERE id = ?`,
			list[i].id,
		); err != nil {
			return fmt.Errorf("cannot trim old fact: %w", err)
		}
	}
	return nil
}

func trimTurns(ctx context.Context, tx *sql.Tx, userID string, limits TurnLimits) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, content FROM user_turns
		WHERE user_id = ?
		ORDER BY id ASC
	`, userID)
	if err != nil {
		return fmt.Errorf("cannot read turns for trimming: %w", err)
	}
	type turnRow struct {
		id   int64
		size int
	}
	var list []turnRow
	for rows.Next() {
		var id int64
		var content string
		if err := rows.Scan(&id, &content); err != nil {
			rows.Close()
			return fmt.Errorf("cannot scan turn for trimming: %w", err)
		}
		list = append(list, turnRow{id: id, size: len([]rune(content))})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("cannot read turns for trimming: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("cannot close turns for trimming: %w", err)
	}

	total := 0
	for _, row := range list {
		total += row.size
	}
	remove := 0
	for len(list)-remove > limits.MaxTurns || total > limits.MaxChars {
		if remove >= len(list) {
			break
		}
		total -= list[remove].size
		remove++
	}
	for i := 0; i < remove; i++ {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM user_turns WHERE id = ?`,
			list[i].id,
		); err != nil {
			return fmt.Errorf("cannot trim old turn: %w", err)
		}
	}
	return nil
}

func normalizeFact(text string, max int) string {
	text = strings.Join(strings.Fields(text), " ")
	return truncateText(text, max)
}

func truncateText(text string, max int) string {
	text = strings.TrimSpace(text)
	if max > 0 {
		runes := []rune(text)
		if len(runes) > max {
			text = strings.TrimSpace(string(runes[:max]))
		}
	}
	return text
}
