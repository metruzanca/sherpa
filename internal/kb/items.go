package kb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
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
	ImageURL    string
	Unreleased  bool
	Effects     []string
	Stats       []ItemStat
}

// ItemName is one known item name and its category.
type ItemName struct {
	Name     string
	Category string
}

// Item is one item returned from a stats query.
type Item struct {
	ID          string
	Name        string
	Category    string
	ItemType    string
	MasteryRank *int
	Rarity      string
	Tradable    bool
	WikiURL     string
	ImageURL    string
	Unreleased  bool
	Effects     []string
	Stats       map[string]float64
	Units       map[string]string
	// Forms holds each named attack form's stats. It is populated only when
	// the query asks for it, because a weapon can have a dozen forms and a
	// ranking query does not need them.
	Forms map[string]map[string]float64
	// BaseStats is the default fire's stats, loaded with Forms. It stays fixed
	// when the query asks for another form, so a form can still be compared
	// with the base.
	BaseStats map[string]float64
}

// ItemFilter is one stat comparison.
type ItemFilter struct {
	Stat  string
	Op    string
	Value float64
}

// ItemQuery controls an item stats lookup.
type ItemQuery struct {
	Name      string
	Category  string
	ItemType  string
	Form      string
	Filters   []ItemFilter
	SortBy    string
	Order     string
	Limit     int
	WithForms bool
}

// ItemNames returns every known item name with its category. It is the
// vocabulary a grounding check uses to spot names the answer invented.
func (s *Store) ItemNames(ctx context.Context) ([]ItemName, error) {
	if s == nil {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT name, category FROM items WHERE name <> '' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("cannot read item names: %w", err)
	}
	defer rows.Close()

	var out []ItemName
	for rows.Next() {
		var name, category string
		if err := rows.Scan(&name, &category); err != nil {
			return nil, fmt.Errorf("cannot scan item name: %w", err)
		}
		out = append(out, ItemName{Name: name, Category: category})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read item names: %w", err)
	}
	return out, nil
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

// ItemSyncDataVersion returns the local parsed-data version currently loaded.
func (s *Store) ItemSyncDataVersion(ctx context.Context) (int, error) {
	var version int
	err := s.db.QueryRowContext(ctx, `SELECT data_version FROM item_sync_state WHERE id = 'wfcd'`).Scan(&version)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return version, nil
}

// ReplaceItems clears the item tables and writes one sync snapshot.
func (s *Store) ReplaceItems(ctx context.Context, version string, dataVersion int, records []ItemRecord, fetchedAt string) error {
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
		unreleased := 0
		if record.Unreleased {
			unreleased = 1
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO items(id, name, category, item_type, mastery_rank, rarity, tradable, wiki_url, image_url, unreleased, effects_json, fetched_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, record.ID, record.Name, record.Category, record.ItemType, record.MasteryRank, record.Rarity, tradable, record.WikiURL, record.ImageURL, unreleased, string(effects), fetchedAt); err != nil {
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
		INSERT INTO item_sync_state(id, source_version, data_version, fetched_at)
		VALUES ('wfcd', ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			source_version = excluded.source_version,
			data_version = excluded.data_version,
			fetched_at = excluded.fetched_at
	`, version, dataVersion, fetchedAt); err != nil {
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
			"(SELECT s.stat_value FROM item_stats s WHERE s.item_id = i.id AND lower(s.form) = lower(?) AND s.stat_key = ?) %s NULLS LAST", order)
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
		SELECT i.id, i.name, i.category, i.item_type, i.mastery_rank, i.rarity, i.tradable, i.wiki_url, i.image_url, i.unreleased, i.effects_json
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
	for rows.Next() {
		var item Item
		var mastery sql.NullInt64
		var tradable, unreleased int
		var effectsJSON string
		if err := rows.Scan(&item.ID, &item.Name, &item.Category, &item.ItemType, &mastery, &item.Rarity, &tradable, &item.WikiURL, &item.ImageURL, &unreleased, &effectsJSON); err != nil {
			return nil, fmt.Errorf("cannot scan item: %w", err)
		}
		item.Tradable = tradable != 0
		item.Unreleased = unreleased != 0
		if mastery.Valid {
			rank := int(mastery.Int64)
			item.MasteryRank = &rank
		}
		_ = json.Unmarshal([]byte(effectsJSON), &item.Effects)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read item rows: %w", err)
	}
	if len(items) == 0 {
		return items, nil
	}
	if err := s.loadItemStats(ctx, items, q.Form); err != nil {
		return nil, err
	}
	if q.WithForms {
		if err := s.loadItemForms(ctx, items); err != nil {
			return nil, err
		}
	}
	return items, nil
}

// SuggestItemNames returns distinct item names for autocomplete. Prefix
// matches come first, then names that contain the query.
func (s *Store) SuggestItemNames(ctx context.Context, query string, limit int) ([]string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 25 {
		limit = 25
	}
	escaped := escapeLike(query)
	prefix := escaped + "%"
	contains := "%" + escaped + "%"
	rows, err := s.db.QueryContext(ctx, `
		SELECT name
		FROM items
		WHERE name LIKE ? ESCAPE '\' OR name LIKE ? ESCAPE '\'
		GROUP BY name
		ORDER BY CASE WHEN name LIKE ? ESCAPE '\' THEN 0 ELSE 1 END, LENGTH(name), name COLLATE NOCASE
		LIMIT ?
	`, prefix, contains, prefix, limit)
	if err != nil {
		return nil, fmt.Errorf("item suggestion failed: %w", err)
	}
	defer rows.Close()

	names := make([]string, 0, limit)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("cannot scan item suggestion: %w", err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read item suggestions: %w", err)
	}
	return names, nil
}

// LookupItemByName returns the canonical item for an exact name. WFCD carries
// duplicate names, so prefer the max-rank mod and the highest-damage variant.
func (s *Store) LookupItemByName(ctx context.Context, name string) (Item, bool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Item{}, false, nil
	}
	var item Item
	var mastery sql.NullInt64
	var tradable, unreleased int
	var effectsJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT i.id, i.name, i.category, i.item_type, i.mastery_rank, i.rarity, i.tradable, i.wiki_url, i.image_url, i.unreleased, i.effects_json
		FROM items i
		WHERE lower(i.name) = lower(?)
		ORDER BY
			COALESCE((SELECT s.stat_value FROM item_stats s WHERE s.item_id = i.id AND s.form = '' AND s.stat_key = 'max_rank'), -1) DESC,
			COALESCE((SELECT s.stat_value FROM item_stats s WHERE s.item_id = i.id AND s.form = '' AND s.stat_key = 'total_damage'), -1) DESC,
			LENGTH(i.effects_json) DESC,
			i.id
		LIMIT 1
	`, name).Scan(&item.ID, &item.Name, &item.Category, &item.ItemType, &mastery, &item.Rarity, &tradable, &item.WikiURL, &item.ImageURL, &unreleased, &effectsJSON)
	if err == sql.ErrNoRows {
		return Item{}, false, nil
	}
	if err != nil {
		return Item{}, false, fmt.Errorf("item lookup failed: %w", err)
	}
	item.Tradable = tradable != 0
	item.Unreleased = unreleased != 0
	if mastery.Valid {
		rank := int(mastery.Int64)
		item.MasteryRank = &rank
	}
	_ = json.Unmarshal([]byte(effectsJSON), &item.Effects)

	items := []Item{item}
	if err := s.loadItemStats(ctx, items, ""); err != nil {
		return Item{}, false, err
	}
	if err := s.loadItemForms(ctx, items); err != nil {
		return Item{}, false, err
	}
	return items[0], true, nil
}

// ItemStats returns every stored stat row for one item across all forms. It
// backs the CLI raw view, where an attack form must be visible even though
// the tool payload only loads the requested form.
func (s *Store) ItemStats(ctx context.Context, itemID string) ([]ItemStat, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT form, stat_key, stat_value, raw_value, unit
		FROM item_stats
		WHERE item_id = ?
		ORDER BY form, stat_key
	`, itemID)
	if err != nil {
		return nil, fmt.Errorf("item stat query failed: %w", err)
	}
	defer rows.Close()

	var out []ItemStat
	for rows.Next() {
		var stat ItemStat
		if err := rows.Scan(&stat.Form, &stat.Key, &stat.Value, &stat.Raw, &stat.Unit); err != nil {
			return nil, fmt.Errorf("cannot scan item stat: %w", err)
		}
		out = append(out, stat)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read item stats: %w", err)
	}
	return out, nil
}

func (s *Store) loadItemStats(ctx context.Context, items []Item, form string) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]any, 0, len(items))
	index := make(map[string]int, len(items))
	for i := range items {
		items[i].Stats = make(map[string]float64)
		items[i].Units = make(map[string]string)
		index[items[i].ID] = i
		ids = append(ids, items[i].ID)
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	statArgs := append(append([]any{}, ids...), form)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT item_id, stat_key, stat_value, unit
		FROM item_stats
		WHERE item_id IN (%s) AND lower(form) = lower(?)
	`, placeholders), statArgs...)
	if err != nil {
		return fmt.Errorf("item stat query failed: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var itemID, key, unit string
		var value float64
		if err := rows.Scan(&itemID, &key, &value, &unit); err != nil {
			return fmt.Errorf("cannot scan item stat: %w", err)
		}
		if i, ok := index[itemID]; ok {
			items[i].Stats[key] = value
			items[i].Units[key] = unit
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("cannot read item stats: %w", err)
	}
	return nil
}

// loadItemForms fills the named attack forms and the fixed base stats for each
// item. BaseStats stays the default fire even when the query asks for a form.
func (s *Store) loadItemForms(ctx context.Context, items []Item) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]any, 0, len(items))
	index := make(map[string]int, len(items))
	for i := range items {
		items[i].Forms = make(map[string]map[string]float64)
		items[i].BaseStats = make(map[string]float64)
		index[items[i].ID] = i
		ids = append(ids, items[i].ID)
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT item_id, form, stat_key, stat_value
		FROM item_stats
		WHERE item_id IN (%s)
	`, placeholders), ids...)
	if err != nil {
		return fmt.Errorf("item form query failed: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var itemID, form, key string
		var value float64
		if err := rows.Scan(&itemID, &form, &key, &value); err != nil {
			return fmt.Errorf("cannot scan item form: %w", err)
		}
		i, ok := index[itemID]
		if !ok {
			continue
		}
		if form == "" {
			items[i].BaseStats[key] = value
			continue
		}
		if items[i].Forms[form] == nil {
			items[i].Forms[form] = make(map[string]float64)
		}
		items[i].Forms[form][key] = value
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("cannot read item forms: %w", err)
	}
	return nil
}

// FormNames returns the item's named attack forms in a stable order, so a
// caller can tell a model which modes exist.
func (i Item) FormNames() []string {
	names := make([]string, 0, len(i.Forms))
	for name := range i.Forms {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func escapeLike(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "%", "\\%")
	value = strings.ReplaceAll(value, "_", "\\_")
	return value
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
			"EXISTS (SELECT 1 FROM item_stats s WHERE s.item_id = i.id AND lower(s.form) = lower(?) AND s.stat_key = ? AND s.stat_value %s ?)", op))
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

// FindItemMentions returns the canonical items whose names appear in text.
// Matching is case-insensitive and ignores punctuation, so "[Primed Streamline]"
// and "primed-streamline" both match "Primed Streamline". The longest name wins
// at each position, so "Primed Streamline" does not also return "Streamline".
func (s *Store) FindItemMentions(ctx context.Context, text string, limit int) ([]Item, error) {
	if s == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 3
	}
	tokens := strings.Fields(normalizeItemText(text))
	if len(tokens) == 0 {
		return nil, nil
	}

	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT name FROM items`)
	if err != nil {
		return nil, fmt.Errorf("item name query failed: %w", err)
	}
	names := make(map[string]string)
	maxTokens := 1
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, fmt.Errorf("cannot scan item name: %w", err)
		}
		key := normalizeItemText(name)
		if key == "" {
			continue
		}
		if _, ok := names[key]; !ok {
			names[key] = name
		}
		if count := len(strings.Fields(key)); count > maxTokens {
			maxTokens = count
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("cannot read item names: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	matched := make([]string, 0, limit)
	seen := make(map[string]bool, limit)
	for i := 0; i < len(tokens); i++ {
		size := len(tokens) - i
		if size > maxTokens {
			size = maxTokens
		}
		for ; size >= 1; size-- {
			name, ok := names[strings.Join(tokens[i:i+size], " ")]
			if !ok {
				continue
			}
			if !seen[name] {
				seen[name] = true
				matched = append(matched, name)
			}
			i += size - 1
			break
		}
		if len(matched) >= limit {
			break
		}
	}
	if len(matched) == 0 {
		return nil, nil
	}

	out := make([]Item, 0, len(matched))
	for _, name := range matched {
		item, found, err := s.LookupItemByName(ctx, name)
		if err != nil {
			return nil, err
		}
		if found {
			out = append(out, item)
		}
	}
	return out, nil
}

// normalizeItemText lowercases text and collapses every punctuation run into a
// single space, so item names and questions share a matching key.
func normalizeItemText(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	space := false
	for _, r := range strings.ToLower(text) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			space = false
			continue
		}
		if !space && b.Len() > 0 {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}
