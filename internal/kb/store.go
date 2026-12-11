// Package kb stores documents, chunks, and vectors in SQLite.
package kb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/metruzanca/sherpa/internal/config"
	_ "modernc.org/sqlite"
	_ "modernc.org/sqlite/vec"
)

// Store owns the SQLite database.
type Store struct {
	db      *sql.DB
	profile *config.Profile
	dims    int
}

// SourceRecord is the persisted form of a source.
type SourceRecord struct {
	ID        string
	Name      string
	Kind      string
	Role      string
	BaseURL   string
	Authority map[string]config.Authority
}

// Document is one ingested source document.
type Document struct {
	ID               string
	SourceID         string
	ExternalID       string
	URL              string
	Title            string
	Revision         string
	ExtractorVersion string
	ContentHash      string
	FactType         string
	Role             string
	Audience         string
	Priority         int
	Build            bool
	Credit           string
	RelatedPages     []string
	Patch            string
	PublishedAt      string
	FetchedAt        string
	Status           string
	Archived         bool
	SupersededBy     string
}

// DocumentState is the stored change-detection state for one document.
type DocumentState struct {
	ExternalID       string
	Revision         string
	ExtractorVersion string
	Status           string
}

// ChunkInput is a chunk before it is stored.
type ChunkInput struct {
	Heading     string
	Text        string
	TokenCount  int
	StartSec    *int
	EndSec      *int
	ContentHash string
}

// Chunk is a retrieved chunk with its document metadata.
type Chunk struct {
	ID          int64
	DocumentID  string
	Ordinal     int
	Heading     string
	Text        string
	Title       string
	URL         string
	SourceID    string
	FactType    string
	Patch       string
	Revision    string
	PublishedAt string
	Role        string
	Audience    string
	Status      string
	Priority    int
	Build       bool
	Credit      string
	Relevance   float64
	Score       float64
}

// Guidance is a curated teaching document assembled for the prompt.
type Guidance struct {
	DocumentID string
	Title      string
	SourceID   string
	URL        string
	Patch      string
	Audience   string
	Priority   int
	Build      bool
	Credit     string
	ReviewedAt string
	Text       string
	Truncated  bool
}

// Open opens and migrates a SQLite database.
func Open(path string, dims int, profile *config.Profile) (*Store, error) {
	if dims <= 0 {
		dims = 1536
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("cannot create database directory: %w", err)
		}
	}

	dsn := path
	if path != ":memory:" {
		// Begin immediate transactions so a writer takes the lock before its
		// first read. A deferred transaction that upgrades after another writer
		// commits fails with SQLITE_BUSY immediately, and busy_timeout cannot
		// retry it.
		dsn = path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("cannot open database: %w", err)
	}
	// One writer connection keeps SQLite honest. Startup ingestion opens its
	// own store so it does not serialize the bot's reads behind a bulk write.
	db.SetMaxOpenConns(1)

	store := &Store{db: db, profile: profile, dims: dims}
	if err := store.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if path != ":memory:" {
		// The guild table stores OpenRouter keys, so keep the database private.
		_ = os.Chmod(path, 0o600)
	}
	return store, nil
}

// IsMyth reports whether text names one of the in-world joke subjects.
// The profile owns the list, so an empty store or profile is never a myth.
func (s *Store) IsMyth(text string) bool {
	if s == nil || s.profile == nil {
		return false
	}
	return s.profile.IsMyth(text)
}

type migration struct {
	sql   string
	apply func(*sql.Tx) error
}

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("cannot create schema_migrations: %w", err)
	}

	applied := make(map[int]bool)
	rows, err := s.db.Query(`SELECT version FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("cannot read schema versions: %w", err)
	}
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			rows.Close()
			return fmt.Errorf("cannot scan schema version: %w", err)
		}
		applied[version] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("cannot read schema versions: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("cannot close schema versions: %w", err)
	}

	migrations := []migration{
		{sql: schemaSQL(s.dims)},
		{sql: schemaRoleSQL},
		{sql: schemaItemsSQL},
		{sql: schemaItemImagesSQL},
		{sql: schemaItemReleaseSQL},
		{sql: schemaGuildsSQL},
		{sql: schemaGuildRolesSQL},
		{sql: schemaUsersSQL},
		{apply: applyGuildErrorsMigration},
		{apply: applyItemReleaseMigration},
		{sql: schemaExtractorVersionSQL},
		{sql: schemaUserMemorySQL},
		{sql: schemaResponseRatingsSQL},
		{sql: schemaResponseRatingTextSQL},
		{sql: schemaResponseRatingQuestionSQL},
		{sql: schemaSupersededBySQL},
		{sql: schemaResponseRatingResolvedSQL},
		{sql: schemaDailyUsesSQL},
		{sql: schemaDocumentBuildSQL},
		{sql: schemaDocumentCreditSQL},
		{sql: schemaDebugTracesSQL},
		{sql: schemaAnswerSuggestionsSQL},
		{sql: schemaSettingsSQL},
		{sql: schemaCheckpointsSQL},
	}
	for version := 0; version < len(migrations); version++ {
		if applied[version+1] {
			continue
		}
		tx, err := s.db.Begin()
		if err != nil {
			return fmt.Errorf("cannot begin migration: %w", err)
		}
		migration := migrations[version]
		if migration.apply != nil {
			err = migration.apply(tx)
		} else {
			_, err = tx.Exec(migration.sql)
		}
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d failed: %w", version+1, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)`,
			version+1, time.Now().UTC().Format(time.RFC3339)); err != nil {
			tx.Rollback()
			return fmt.Errorf("cannot record migration %d: %w", version+1, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("cannot commit migration %d: %w", version+1, err)
		}
	}
	return nil
}

// applyGuildErrorsMigration adds the guild error columns. Columns are checked
// first because a previous deploy can leave the schema changed without the
// migration version being recorded.
func applyGuildErrorsMigration(tx *sql.Tx) error {
	if err := addColumnIfMissing(tx, "guilds", "last_error_at", `ALTER TABLE guilds ADD COLUMN last_error_at TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	return addColumnIfMissing(tx, "guilds", "last_error_kind", `ALTER TABLE guilds ADD COLUMN last_error_kind TEXT NOT NULL DEFAULT ''`)
}

// applyItemReleaseMigration repairs databases that recorded the item release
// migration before it existed. It is a no-op on a current schema.
func applyItemReleaseMigration(tx *sql.Tx) error {
	return addColumnIfMissing(tx, "items", "unreleased", `ALTER TABLE items ADD COLUMN unreleased INTEGER NOT NULL DEFAULT 0`)
}

func addColumnIfMissing(tx *sql.Tx, table, column, statement string) error {
	rows, err := tx.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid, notNull, pk int
		var name, columnType string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = tx.Exec(statement)
	return err
}

func schemaSQL(dims int) string {
	return fmt.Sprintf(`
CREATE TABLE sources (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL,
	base_url TEXT NOT NULL DEFAULT '',
	authority_json TEXT NOT NULL DEFAULT '{}'
);

CREATE TABLE documents (
	id TEXT PRIMARY KEY,
	source_id TEXT NOT NULL REFERENCES sources(id),
	external_id TEXT NOT NULL,
	url TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	revision TEXT NOT NULL DEFAULT '',
	content_hash TEXT NOT NULL,
	fact_type TEXT NOT NULL DEFAULT 'mechanics',
	patch TEXT NOT NULL DEFAULT '',
	published_at TEXT NOT NULL DEFAULT '',
	fetched_at TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'active',
	UNIQUE(source_id, external_id)
);

CREATE TABLE chunks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
	ordinal INTEGER NOT NULL,
	heading TEXT NOT NULL DEFAULT '',
	text TEXT NOT NULL,
	token_count INTEGER NOT NULL DEFAULT 0,
	start_seconds INTEGER,
	end_seconds INTEGER,
	content_hash TEXT NOT NULL,
	UNIQUE(document_id, ordinal)
);

CREATE VIRTUAL TABLE chunks_fts USING fts5(
	heading,
	text,
	content='chunks',
	content_rowid='id'
);

CREATE TRIGGER chunks_ai AFTER INSERT ON chunks BEGIN
	INSERT INTO chunks_fts(rowid, heading, text) VALUES (new.id, new.heading, new.text);
END;

CREATE TRIGGER chunks_ad AFTER DELETE ON chunks BEGIN
	INSERT INTO chunks_fts(chunks_fts, rowid, heading, text) VALUES ('delete', old.id, old.heading, old.text);
END;

CREATE TRIGGER chunks_au AFTER UPDATE ON chunks BEGIN
	INSERT INTO chunks_fts(chunks_fts, rowid, heading, text) VALUES ('delete', old.id, old.heading, old.text);
	INSERT INTO chunks_fts(rowid, heading, text) VALUES (new.id, new.heading, new.text);
END;

CREATE VIRTUAL TABLE vec_chunks USING vec0(
	chunk_id INTEGER PRIMARY KEY,
	embedding float[%d]
);

CREATE TABLE item_aliases (
	canonical TEXT NOT NULL,
	alias TEXT NOT NULL,
	market_slug TEXT NOT NULL DEFAULT '',
	wiki_page TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (canonical, alias)
);

CREATE TABLE ingestion_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	source_id TEXT NOT NULL,
	started_at TEXT NOT NULL,
	finished_at TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'running',
	documents_seen INTEGER NOT NULL DEFAULT 0,
	documents_changed INTEGER NOT NULL DEFAULT 0,
	chunks_written INTEGER NOT NULL DEFAULT 0,
	errors INTEGER NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT ''
);
`, dims)
}

const schemaRoleSQL = `
ALTER TABLE sources ADD COLUMN role TEXT NOT NULL DEFAULT 'facts';
ALTER TABLE documents ADD COLUMN role TEXT NOT NULL DEFAULT 'facts';
ALTER TABLE documents ADD COLUMN audience TEXT NOT NULL DEFAULT '';
ALTER TABLE documents ADD COLUMN priority INTEGER NOT NULL DEFAULT 0;
ALTER TABLE documents ADD COLUMN related_pages TEXT NOT NULL DEFAULT '[]';
CREATE INDEX IF NOT EXISTS idx_documents_title ON documents(title);
CREATE INDEX IF NOT EXISTS idx_documents_role ON documents(role);
`

const schemaItemsSQL = `
CREATE TABLE items (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	category TEXT NOT NULL DEFAULT '',
	item_type TEXT NOT NULL DEFAULT '',
	mastery_rank INTEGER,
	rarity TEXT NOT NULL DEFAULT '',
	tradable INTEGER NOT NULL DEFAULT 0,
	wiki_url TEXT NOT NULL DEFAULT '',
	effects_json TEXT NOT NULL DEFAULT '[]',
	fetched_at TEXT NOT NULL
);

CREATE TABLE item_stats (
	item_id TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
	form TEXT NOT NULL DEFAULT '',
	stat_key TEXT NOT NULL,
	stat_value REAL NOT NULL,
	raw_value TEXT NOT NULL,
	unit TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (item_id, form, stat_key)
);

CREATE TABLE item_sync_state (
	id TEXT PRIMARY KEY,
	source_version TEXT NOT NULL,
	fetched_at TEXT NOT NULL
);

CREATE INDEX idx_items_category ON items(category);
CREATE INDEX idx_items_name ON items(name);
CREATE INDEX idx_item_stats_key_value ON item_stats(stat_key, stat_value);
`

const schemaItemImagesSQL = `
ALTER TABLE items ADD COLUMN image_url TEXT NOT NULL DEFAULT '';
ALTER TABLE item_sync_state ADD COLUMN data_version INTEGER NOT NULL DEFAULT 0;
`

const schemaItemReleaseSQL = `
ALTER TABLE items ADD COLUMN unreleased INTEGER NOT NULL DEFAULT 0;
`

const schemaExtractorVersionSQL = `
ALTER TABLE documents ADD COLUMN extractor_version TEXT NOT NULL DEFAULT '';
`

const schemaGuildsSQL = `
CREATE TABLE guilds (
	guild_id TEXT PRIMARY KEY,
	name TEXT NOT NULL DEFAULT '',
	openrouter_api_key TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
`

const schemaGuildRolesSQL = `
ALTER TABLE guilds ADD COLUMN allowed_roles TEXT NOT NULL DEFAULT '[]';
`

const schemaUsersSQL = `
CREATE TABLE users (
	user_id TEXT PRIMARY KEY,
	username TEXT NOT NULL DEFAULT '',
	display_name TEXT NOT NULL DEFAULT '',
	guild_id TEXT NOT NULL DEFAULT '',
	first_seen TEXT NOT NULL,
	last_seen TEXT NOT NULL,
	uses INTEGER NOT NULL DEFAULT 0,
	disclaimer_sent_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_users_last_seen ON users(last_seen);
`

const schemaGuildErrorsSQL = `
ALTER TABLE guilds ADD COLUMN last_error_at TEXT NOT NULL DEFAULT '';
ALTER TABLE guilds ADD COLUMN last_error_kind TEXT NOT NULL DEFAULT '';
`

const schemaUserMemorySQL = `
CREATE TABLE user_memory (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id TEXT NOT NULL,
	fact TEXT NOT NULL,
	fact_key TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(user_id, fact_key)
);
CREATE INDEX IF NOT EXISTS idx_user_memory_updated ON user_memory(user_id, updated_at, id);

CREATE TABLE user_turns (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id TEXT NOT NULL,
	role TEXT NOT NULL,
	content TEXT NOT NULL,
	source_message_id TEXT NOT NULL DEFAULT '',
	guild_id TEXT NOT NULL DEFAULT '',
	channel_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_user_turns_user ON user_turns(user_id, id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_user_turns_source
	ON user_turns(user_id, source_message_id, role)
	WHERE source_message_id <> '';
`

const schemaResponseRatingsSQL = `
CREATE TABLE response_ratings (
	message_id TEXT PRIMARY KEY,
	guild_id TEXT NOT NULL DEFAULT '',
	channel_id TEXT NOT NULL DEFAULT '',
	link TEXT NOT NULL,
	vote TEXT NOT NULL DEFAULT '',
	voter_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	rated_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_response_ratings_vote ON response_ratings(vote, rated_at);
`

const schemaResponseRatingTextSQL = `
ALTER TABLE response_ratings ADD COLUMN text TEXT NOT NULL DEFAULT '';
`

const schemaResponseRatingQuestionSQL = `
ALTER TABLE response_ratings ADD COLUMN question TEXT NOT NULL DEFAULT '';
`

const schemaSupersededBySQL = `
ALTER TABLE documents ADD COLUMN superseded_by TEXT NOT NULL DEFAULT '';
`

const schemaResponseRatingResolvedSQL = `
ALTER TABLE response_ratings ADD COLUMN resolved_at TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_response_ratings_open ON response_ratings(resolved_at, rated_at);
`

const schemaDailyUsesSQL = `
CREATE TABLE daily_uses (
	day TEXT PRIMARY KEY,
	uses INTEGER NOT NULL DEFAULT 0
);
`

const schemaDocumentBuildSQL = `
ALTER TABLE documents ADD COLUMN build INTEGER NOT NULL DEFAULT 0;
`

const schemaDocumentCreditSQL = `
ALTER TABLE documents ADD COLUMN credit TEXT NOT NULL DEFAULT '';
`

// schemaAnswerSuggestionsSQL stores one suggested correction per user and
// answer. A resubmit replaces that user's text so the admin sees one row per
// person, while every submission still posts to the channel.
const schemaAnswerSuggestionsSQL = `
CREATE TABLE answer_suggestions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	message_id TEXT NOT NULL,
	guild_id TEXT NOT NULL DEFAULT '',
	channel_id TEXT NOT NULL DEFAULT '',
	user_id TEXT NOT NULL,
	user_name TEXT NOT NULL DEFAULT '',
	question TEXT NOT NULL DEFAULT '',
	answer TEXT NOT NULL DEFAULT '',
	suggestion TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(message_id, user_id)
);
CREATE INDEX idx_answer_suggestions_message ON answer_suggestions(message_id);
`

// schemaDebugTracesSQL stores one debugging record per answer message so a
// player can react for an explanation. Rows are pruned on write.
const schemaDebugTracesSQL = `
CREATE TABLE debug_traces (
	message_id TEXT PRIMARY KEY,
	guild_id TEXT NOT NULL DEFAULT '',
	channel_id TEXT NOT NULL DEFAULT '',
	question TEXT NOT NULL DEFAULT '',
	answer TEXT NOT NULL DEFAULT '',
	stage TEXT NOT NULL DEFAULT '',
	payload TEXT NOT NULL,
	captured_at TEXT NOT NULL
);
CREATE INDEX debug_traces_captured_at ON debug_traces(captured_at);
`

// schemaSettingsSQL stores admin-editable runtime overrides. Environment
// values remain the defaults; a row here wins until it is reset.
const schemaSettingsSQL = `
CREATE TABLE settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
`

// schemaCheckpointsSQL stores per-source ingestion cursors and adaptive
// scheduling state. It is runtime state, not configuration.
const schemaCheckpointsSQL = `
CREATE TABLE source_checkpoints (
	source_id TEXT NOT NULL,
	key TEXT NOT NULL,
	value TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (source_id, key)
);
`

// Ping checks the database connection.
func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

// Dimensions returns the configured vector size.
func (s *Store) Dimensions() int {
	return s.dims
}

// UpsertSource stores source metadata.
func (s *Store) UpsertSource(ctx context.Context, source SourceRecord) error {
	authority, err := json.Marshal(source.Authority)
	if err != nil {
		return fmt.Errorf("cannot encode authority: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO sources(id, name, kind, role, base_url, authority_json)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			kind = excluded.kind,
			role = excluded.role,
			base_url = excluded.base_url,
			authority_json = excluded.authority_json
	`, source.ID, source.Name, source.Kind, defaultRole(source.Role), source.BaseURL, string(authority))
	if err != nil {
		return fmt.Errorf("cannot upsert source: %w", err)
	}
	return nil
}

// DocumentState returns the stored content hash and status for a source
// document.
func (s *Store) DocumentState(ctx context.Context, sourceID, externalID string) (string, string, bool, error) {
	var hash, status string
	err := s.db.QueryRowContext(ctx,
		`SELECT content_hash, status FROM documents WHERE source_id = ? AND external_id = ?`,
		sourceID, externalID,
	).Scan(&hash, &status)
	if err == sql.ErrNoRows {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("cannot read document state: %w", err)
	}
	return hash, status, true, nil
}

// DocumentStates returns the change-detection state for every document in a
// source, keyed by external ID.
func (s *Store) DocumentStates(ctx context.Context, sourceID string) (map[string]DocumentState, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT external_id, revision, extractor_version, status
		FROM documents WHERE source_id = ?
	`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("cannot read document states: %w", err)
	}
	defer rows.Close()

	states := make(map[string]DocumentState)
	for rows.Next() {
		var state DocumentState
		if err := rows.Scan(&state.ExternalID, &state.Revision, &state.ExtractorVersion, &state.Status); err != nil {
			return nil, fmt.Errorf("cannot scan document state: %w", err)
		}
		states[state.ExternalID] = state
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read document states: %w", err)
	}
	return states, nil
}

// ReactivateDocument marks a previously stale document active again.
func (s *Store) ReactivateDocument(ctx context.Context, sourceID, externalID string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE documents SET status = 'active', fetched_at = ?
		WHERE source_id = ? AND external_id = ? AND status = 'stale'
	`, time.Now().UTC().Format(time.RFC3339), sourceID, externalID)
	if err != nil {
		return fmt.Errorf("cannot reactivate document: %w", err)
	}
	return nil
}

// UpsertDocument replaces a document and its chunks when the content hash
// changed. It returns true when the document was written.
func (s *Store) UpsertDocument(ctx context.Context, doc Document, chunks []ChunkInput, vectors [][]float32) (bool, error) {
	if doc.Archived {
		return s.tombstoneDocument(ctx, doc)
	}
	if len(chunks) != len(vectors) {
		return false, fmt.Errorf("chunk and vector counts differ: %d vs %d", len(chunks), len(vectors))
	}
	if len(chunks) == 0 {
		return false, nil
	}
	if doc.ID == "" {
		doc.ID = DocumentID(doc.SourceID, doc.ExternalID)
	}
	if doc.FetchedAt == "" {
		doc.FetchedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if doc.Status == "" {
		doc.Status = "active"
	}
	if doc.FactType == "" {
		doc.FactType = "mechanics"
	}
	doc.Role = defaultRole(doc.Role)
	build := 0
	if doc.Build {
		build = 1
	}
	relatedPages := []byte("[]")
	if len(doc.RelatedPages) > 0 {
		data, err := json.Marshal(doc.RelatedPages)
		if err != nil {
			return false, fmt.Errorf("cannot encode related pages: %w", err)
		}
		relatedPages = data
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("cannot begin document write: %w", err)
	}
	defer tx.Rollback()

	var existingID, existingHash, existingStatus string
	err = tx.QueryRowContext(ctx,
		`SELECT id, content_hash, status FROM documents WHERE source_id = ? AND external_id = ?`,
		doc.SourceID, doc.ExternalID,
	).Scan(&existingID, &existingHash, &existingStatus)
	if err != nil && err != sql.ErrNoRows {
		return false, fmt.Errorf("cannot read existing document: %w", err)
	}
	if err == nil {
		if existingHash == doc.ContentHash {
			if existingStatus == "deprecated" {
				// Retired pages stay retired even when their content is unchanged.
				return false, nil
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE documents SET status = 'active', fetched_at = ? WHERE id = ?`,
				doc.FetchedAt, existingID,
			); err != nil {
				return false, fmt.Errorf("cannot reactivate document: %w", err)
			}
			if err := tx.Commit(); err != nil {
				return false, fmt.Errorf("cannot commit reactivated document: %w", err)
			}
			return false, nil
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM vec_chunks WHERE chunk_id IN (SELECT id FROM chunks WHERE document_id = ?)`,
			existingID,
		); err != nil {
			return false, fmt.Errorf("cannot delete old vectors: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM documents WHERE id = ?`, existingID); err != nil {
			return false, fmt.Errorf("cannot delete old document: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO documents(id, source_id, external_id, url, title, revision, extractor_version, content_hash,
			fact_type, role, audience, priority, build, credit, related_pages, patch, published_at, fetched_at, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, doc.ID, doc.SourceID, doc.ExternalID, doc.URL, doc.Title, doc.Revision, doc.ExtractorVersion, doc.ContentHash,
		doc.FactType, doc.Role, doc.Audience, doc.Priority, build, doc.Credit, string(relatedPages),
		doc.Patch, doc.PublishedAt, doc.FetchedAt, doc.Status); err != nil {
		return false, fmt.Errorf("cannot insert document: %w", err)
	}

	ids := make([]int64, len(chunks))
	for i, chunk := range chunks {
		result, err := tx.ExecContext(ctx, `
			INSERT INTO chunks(document_id, ordinal, heading, text, token_count, start_seconds, end_seconds, content_hash)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`, doc.ID, i, chunk.Heading, chunk.Text, chunk.TokenCount, chunk.StartSec, chunk.EndSec, chunk.ContentHash)
		if err != nil {
			return false, fmt.Errorf("cannot insert chunk %d: %w", i, err)
		}
		id, err := result.LastInsertId()
		if err != nil {
			return false, fmt.Errorf("cannot read chunk id: %w", err)
		}
		ids[i] = id
	}

	for i, vector := range vectors {
		if len(vector) != s.dims {
			return false, fmt.Errorf("vector %d has %d dimensions, expected %d", i, len(vector), s.dims)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO vec_chunks(chunk_id, embedding) VALUES (?, vec_f32(?))`,
			ids[i], vectorJSON(vector),
		); err != nil {
			return false, fmt.Errorf("cannot insert vector %d: %w", i, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("cannot commit document: %w", err)
	}
	return true, nil
}

// tombstoneDocument retires a document the source marks archived. It keeps the
// row as a record and deletes its chunks and vectors, so the text can never be
// retrieved again.
func (s *Store) tombstoneDocument(ctx context.Context, doc Document) (bool, error) {
	if doc.ID == "" {
		doc.ID = DocumentID(doc.SourceID, doc.ExternalID)
	}
	if doc.FetchedAt == "" {
		doc.FetchedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if doc.FactType == "" {
		doc.FactType = "mechanics"
	}
	doc.Role = defaultRole(doc.Role)
	build := 0
	if doc.Build {
		build = 1
	}
	relatedPages := []byte("[]")
	if len(doc.RelatedPages) > 0 {
		data, err := json.Marshal(doc.RelatedPages)
		if err != nil {
			return false, fmt.Errorf("cannot encode related pages: %w", err)
		}
		relatedPages = data
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("cannot begin tombstone write: %w", err)
	}
	defer tx.Rollback()

	var existingID string
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM documents WHERE source_id = ? AND external_id = ?`,
		doc.SourceID, doc.ExternalID,
	).Scan(&existingID)
	switch {
	case err == nil:
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM vec_chunks WHERE chunk_id IN (SELECT id FROM chunks WHERE document_id = ?)`,
			existingID,
		); err != nil {
			return false, fmt.Errorf("cannot delete tombstoned vectors: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM chunks WHERE document_id = ?`, existingID); err != nil {
			return false, fmt.Errorf("cannot delete tombstoned chunks: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE documents
			SET title = ?, url = ?, revision = ?, extractor_version = ?, content_hash = ?,
				fact_type = ?, role = ?, audience = ?, priority = ?, build = ?, related_pages = ?,
				patch = ?, published_at = ?, fetched_at = ?, status = 'deprecated', superseded_by = ?
			WHERE id = ?
		`, doc.Title, doc.URL, doc.Revision, doc.ExtractorVersion, doc.ContentHash,
			doc.FactType, doc.Role, doc.Audience, doc.Priority, build, string(relatedPages),
			doc.Patch, doc.PublishedAt, doc.FetchedAt, doc.SupersededBy, existingID); err != nil {
			return false, fmt.Errorf("cannot update tombstoned document: %w", err)
		}
	case err == sql.ErrNoRows:
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO documents(id, source_id, external_id, url, title, revision, extractor_version, content_hash,
				fact_type, role, audience, priority, build, credit, related_pages, patch, published_at, fetched_at, status, superseded_by)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'deprecated', ?)
		`, doc.ID, doc.SourceID, doc.ExternalID, doc.URL, doc.Title, doc.Revision, doc.ExtractorVersion, doc.ContentHash,
			doc.FactType, doc.Role, doc.Audience, doc.Priority, build, doc.Credit, string(relatedPages),
			doc.Patch, doc.PublishedAt, doc.FetchedAt, doc.SupersededBy); err != nil {
			return false, fmt.Errorf("cannot insert tombstoned document: %w", err)
		}
	default:
		return false, fmt.Errorf("cannot read tombstoned document: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("cannot commit tombstoned document: %w", err)
	}
	return true, nil
}

// MarkStale marks documents from a source that were not part of a full sweep.
func (s *Store) MarkStale(ctx context.Context, sourceID string, activeIDs []string) (int64, error) {
	if len(activeIDs) == 0 {
		result, err := s.db.ExecContext(ctx,
			`UPDATE documents SET status = 'stale' WHERE source_id = ? AND status = 'active'`,
			sourceID,
		)
		if err != nil {
			return 0, fmt.Errorf("cannot mark documents stale: %w", err)
		}
		return result.RowsAffected()
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(activeIDs)), ",")
	args := make([]any, 0, len(activeIDs)+1)
	args = append(args, sourceID)
	for _, id := range activeIDs {
		args = append(args, id)
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE documents SET status = 'stale'
		WHERE source_id = ? AND status = 'active' AND external_id NOT IN (`+placeholders+`)
	`, args...)
	if err != nil {
		return 0, fmt.Errorf("cannot mark documents stale: %w", err)
	}
	return result.RowsAffected()
}

// BeginRun records the start of an ingestion run.
func (s *Store) BeginRun(ctx context.Context, sourceID string) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO ingestion_runs(source_id, started_at) VALUES (?, ?)
	`, sourceID, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return 0, fmt.Errorf("cannot begin ingestion run: %w", err)
	}
	return result.LastInsertId()
}

// FinishRun records the end of an ingestion run.
func (s *Store) FinishRun(ctx context.Context, id int64, status string, seen, changed, chunks, errors int, note string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE ingestion_runs
		SET finished_at = ?, status = ?, documents_seen = ?, documents_changed = ?,
			chunks_written = ?, errors = ?, note = ?
		WHERE id = ?
	`, time.Now().UTC().Format(time.RFC3339), status, seen, changed, chunks, errors, note, id)
	if err != nil {
		return fmt.Errorf("cannot finish ingestion run: %w", err)
	}
	return nil
}

// Counts returns active document and chunk totals.
func (s *Store) Counts(ctx context.Context) (documents, chunks int, err error) {
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM documents WHERE status = 'active'`).Scan(&documents); err != nil {
		return 0, 0, err
	}
	if err = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM chunks c JOIN documents d ON d.id = c.document_id WHERE d.status = 'active'
	`).Scan(&chunks); err != nil {
		return 0, 0, err
	}
	return documents, chunks, nil
}

// DocumentChunks returns all active chunks for one document in order.
func (s *Store) DocumentChunks(ctx context.Context, documentID string) ([]Chunk, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.document_id, c.ordinal, c.heading, c.text,
			d.title, d.url, d.source_id, d.fact_type, d.patch, d.revision, d.published_at,
			d.role, d.audience, d.build, d.credit, d.priority
		FROM chunks c
		JOIN documents d ON d.id = c.document_id
		WHERE c.document_id = ? AND d.status = 'active'
		ORDER BY c.ordinal
	`, documentID)
	if err != nil {
		return nil, fmt.Errorf("cannot load document chunks: %w", err)
	}
	defer rows.Close()

	var chunks []Chunk
	for rows.Next() {
		var chunk Chunk
		var build int
		if err := rows.Scan(&chunk.ID, &chunk.DocumentID, &chunk.Ordinal, &chunk.Heading, &chunk.Text,
			&chunk.Title, &chunk.URL, &chunk.SourceID, &chunk.FactType, &chunk.Patch, &chunk.Revision,
			&chunk.PublishedAt, &chunk.Role, &chunk.Audience, &build, &chunk.Credit, &chunk.Priority); err != nil {
			return nil, fmt.Errorf("cannot scan document chunk: %w", err)
		}
		chunk.Build = build != 0
		chunks = append(chunks, chunk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read document chunks: %w", err)
	}
	return chunks, nil
}

// DocumentChunksByTitle returns the chunks of every active document with the
// exact title, in reading order. Titles come from TitlesMentioned, so the match
// is exact and needs no fuzzy lookup.
func (s *Store) DocumentChunksByTitle(ctx context.Context, title, role string) ([]Chunk, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.document_id, c.ordinal, c.heading, c.text,
			d.title, d.url, d.source_id, d.fact_type, d.patch, d.revision, d.published_at,
			d.role, d.audience, d.build, d.credit, d.priority
		FROM chunks c
		JOIN documents d ON d.id = c.document_id
		WHERE d.status = 'active' AND lower(d.title) = lower(?)
			AND (? = '' OR d.role = ?)
		ORDER BY d.id, c.ordinal
		LIMIT 24
	`, title, role, role)
	if err != nil {
		return nil, fmt.Errorf("cannot load document chunks by title: %w", err)
	}
	defer rows.Close()

	var chunks []Chunk
	for rows.Next() {
		var chunk Chunk
		var build int
		if err := rows.Scan(&chunk.ID, &chunk.DocumentID, &chunk.Ordinal, &chunk.Heading, &chunk.Text,
			&chunk.Title, &chunk.URL, &chunk.SourceID, &chunk.FactType, &chunk.Patch, &chunk.Revision,
			&chunk.PublishedAt, &chunk.Role, &chunk.Audience, &build, &chunk.Credit, &chunk.Priority); err != nil {
			return nil, fmt.Errorf("cannot scan document chunk by title: %w", err)
		}
		chunk.Build = build != 0
		chunks = append(chunks, chunk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot read document chunks by title: %w", err)
	}
	return chunks, nil
}

// DocumentRelatedPages returns the curated guide's explicit fact anchors.
func (s *Store) DocumentRelatedPages(ctx context.Context, documentID string) ([]string, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT related_pages FROM documents WHERE id = ?`, documentID).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read related pages: %w", err)
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil, nil
	}
	var pages []string
	if err := json.Unmarshal([]byte(raw), &pages); err != nil {
		return nil, fmt.Errorf("cannot decode related pages: %w", err)
	}
	return pages, nil
}

// Backup writes a consistent copy of the database.
func (s *Store) Backup(ctx context.Context, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("cannot create backup directory: %w", err)
	}
	_ = os.Remove(path)
	quoted := strings.ReplaceAll(path, "'", "''")
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", quoted)); err != nil {
		return fmt.Errorf("cannot back up database: %w", err)
	}
	// Backups contain guild OpenRouter keys.
	_ = os.Chmod(path, 0o600)
	return nil
}

// DocumentID is a stable identifier for a source document.
func DocumentID(sourceID, externalID string) string {
	sum := sha256.Sum256([]byte(sourceID + "\x00" + externalID))
	return hex.EncodeToString(sum[:16])
}

func defaultRole(role string) string {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" {
		return "facts"
	}
	return role
}

// HashStrings hashes content for change detection.
func HashStrings(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}
