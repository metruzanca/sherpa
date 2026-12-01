package kb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// ItemStat is one numeric item stat for one form.
type ItemStat struct {
	Form  string
	Key   string
	Value float64
	Raw   string
	Unit  string
}

// ItemRecord is one item ready to write to the stats tables.
type ItemRecord struct {
	ID          string
	Name        string
	Category    string
	ItemType    string
	MasteryRank *int
	Rarity      string
	Tradable    bool
	WikiURL     string
	Effects     []string
	Stats       []ItemStat
}

// Item is one item returned from a stats query.
type Item struct {
	ID          string
	Name        string
	Category    string
	ItemType    string
	MasteryRank *int
	WikiURL     string
	Effects     []string
	Stats       map[string]float64
	Units       map[string]string
}

// ItemFilter is one stat comparison.
type ItemFilter struct {
	Stat  string
	Op    string
	Value float64
}

// ItemQuery controls an item stats lookup.
type ItemQuery struct {
	Name     string
	Category string
	ItemType string
	Form     string
	Filters  []ItemFilter
	SortBy   string
	Order    string
	Limit    int
}

// ItemSyncVersion returns the item data version currently loaded.
func (s *Store) ItemSyncVersion(ctx context.Context) (string, error) {
	var version string
	err := s.db.QueryRowContext(ctx, `SELECT source_version FROM item_sync_state WHERE id = 'wfcd'`).Scan(&version)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return version, nil
}

// ReplaceItems clears the item tables and writes one sync snapshot.
func (s *Store) ReplaceItems(ctx context.Context, version string, records []ItemRecord, fetchedAt string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("cannot begin item write: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM items`); err != nil {
		return fmt.Errorf("cannot clear items: %w", err)
	}
	for _, record := range records {
		effects, err := json.Marshal(record.Effects)
		if err != nil {
			return fmt.Errorf("cannot encode item effects: %w", err)
		}
		tradable := 0
		if record.Tradable {
			tradable = 1
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO items(id, name, category, item_type, mastery_rank, rarity, tradable, wiki_url, effects_json, fetched_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, record.ID, record.Name, record.Category, record.ItemType, record.MasteryRank, record.Rarity, tradable, record.WikiURL, string(effects), fetchedAt); err != nil {
			return fmt.Errorf("cannot insert item %q: %w", record.Name, err)
		}
		for _, stat := range record.Stats {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO item_stats(item_id, form, stat_key, stat_value, raw_value, unit)
				VALUES (?, ?, ?, ?, ?, ?)
			`, record.ID, stat.Form, stat.Key, stat.Value, stat.Raw, stat.Unit); err != nil {
				return fmt.Errorf("cannot insert stat %q for %q: %w", stat.Key, record.Name, err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO item_sync_state(id, source_version, fetched_at)
		VALUES ('wfcd', ?, ?)
		ON CONFLICT(id) DO UPDATE SET source_version = excluded.source_version, fetched_at = excluded.fetched_at
	`, version, fetchedAt); err != nil {
		return fmt.Errorf("cannot record item sync: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("cannot commit item write: %w", err)
	}
	return nil
}

// QueryItems filters and sorts the structured item stats.
func (s *Store) QueryItems(ctx context.Context, q ItemQuery) ([]Item, error) {
	where, args, err := itemWhere(q)
	if err != nil {
		return nil, err
	}

	order := "ASC"
	if strings.EqualFold(q.Order, "desc") {
		order = "DESC"
	}
	orderBy := "i.name ASC"
	if sortBy := strings.TrimSpace(q.SortBy); sortBy != "" {
		orderBy = fmt.Sprintf(
			"(SELECT s.stat_value FROM item_stats s WHERE s.item_id = i.id AND s.form = ? AND s.stat_key = ?) %s NULLS LAST", order)
		args = append(args, q.Form, sortBy)
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 25
	}
	if limit > 25 {
		limit = 25
	}

	query := fmt.Sprintf(`
		SELECT i.id, i.name, i.category, i.item_type, i.mastery_rank, i.wiki_url, i.effects_json
		FROM items i
		WHERE %s
		ORDER BY %s
		LIMIT ?
	`, where, orderBy)
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("item query failed: %w", err)
	}
	defer rows.Close()

	items := make([]Item, 0, limit)
	ids := make([]any, 0, limit)
	index := make(map[string]int, limit)
	for rows.Next() {
		var item Item
		var mastery sql.NullInt64
		var effectsJSON string
		if err := rows.Scan(&item.ID, &item.Name, &item.Category, &item.ItemType, &mastery, &item.WikiURL, &effectsJSON); err != nil {
			return nil, fmt.Errorf("cannot scan item: %w", err)
		}
		if mastery.Valid {
			rank := int(mastery.Int64)
			item.MasteryRank = &rank
		}
		_ = json.Unmarshal([]byte(effectsJSON), &item.Effects)
		item.Stats = make(map[string]float64)
		item.Units = make(map[string]string)
		index[item.ID] = len(items)
		items = append(items, item)
		ids = append(ids, item.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read item rows: %w", err)
	}
	if len(items) == 0 {
		return items, nil
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	statArgs := append(append([]any{}, ids...), q.Form)
	statRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT item_id, stat_key, stat_value, unit
		FROM item_stats
		WHERE item_id IN (%s) AND form = ?
	`, placeholders), statArgs...)
	if err != nil {
		return nil, fmt.Errorf("item stat query failed: %w", err)
	}
	defer statRows.Close()
	for statRows.Next() {
		var itemID, key, unit string
		var value float64
		if err := statRows.Scan(&itemID, &key, &value, &unit); err != nil {
			return nil, fmt.Errorf("cannot scan item stat: %w", err)
		}
		if i, ok := index[itemID]; ok {
			items[i].Stats[key] = value
			items[i].Units[key] = unit
		}
	}
	if err := statRows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read item stats: %w", err)
	}
	return items, nil
}

// CountItems returns how many items match without applying the result limit.
func (s *Store) CountItems(ctx context.Context, q ItemQuery) (int, error) {
	where, args, err := itemWhere(q)
	if err != nil {
		return 0, err
	}
	var count int
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM items i WHERE %s`, where), args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("item count failed: %w", err)
	}
	return count, nil
}

func itemWhere(q ItemQuery) (string, []any, error) {
	where := []string{"1=1"}
	args := make([]any, 0, len(q.Filters)*3+6)
	if name := strings.TrimSpace(q.Name); name != "" {
		where = append(where, "(lower(i.name) = lower(?) OR lower(i.name) LIKE lower(?))")
		args = append(args, name, "%"+name+"%")
	}
	if category := strings.TrimSpace(q.Category); category != "" {
		where = append(where, "lower(i.category) = lower(?)")
		args = append(args, category)
	}
	if itemType := strings.TrimSpace(q.ItemType); itemType != "" {
		where = append(where, "lower(i.item_type) = lower(?)")
		args = append(args, itemType)
	}
	for _, filter := range q.Filters {
		op, ok := itemOperator(filter.Op)
		if !ok {
			return "", nil, fmt.Errorf("unsupported item operator %q", filter.Op)
		}
		where = append(where, fmt.Sprintf(
			"EXISTS (SELECT 1 FROM item_stats s WHERE s.item_id = i.id AND s.form = ? AND s.stat_key = ? AND s.stat_value %s ?)", op))
		args = append(args, q.Form, filter.Stat, filter.Value)
	}
	return strings.Join(where, " AND "), args, nil
}

func itemOperator(op string) (string, bool) {
	switch strings.TrimSpace(op) {
	case ">=", ">", "<=", "<", "=":
		return op, true
	default:
		return "", false
	}
}
