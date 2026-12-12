// Package settings holds the runtime ingestion configuration. Environment
// values are the defaults; an admin override stored in SQLite wins until it is
// reset. The scheduler listens for changes so a save takes effect immediately.
package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/kb"
)

// CheckpointSource is the source id used for global ingestion runtime state.
const CheckpointSource = "ingest"

const (
	keyEnabled       = "ingest.enabled"
	keyBusyMinutes   = "ingest.busy_minutes"
	keyQuietMinutes  = "ingest.quiet_minutes"
	keyBusyPages     = "ingest.busy_pages"
	keyQuietCycles   = "ingest.quiet_cycles"
	keyRefreshHours  = "ingest.refresh_hours"
	keyMaxPerCycle   = "ingest.max_per_cycle"
	keyMinBytes      = "ingest.min_bytes"
	keyLookbackDays  = "ingest.lookback_days"
	cadenceInterval  = "cadence.interval_minutes"
	cadenceQuiet     = "cadence.quiet_streak"
	checkpointCursor = "changes.cursor"
	dynamicRefsKey   = "discovery.refs"
)

var ingestKeys = []string{
	keyEnabled,
	keyBusyMinutes,
	keyQuietMinutes,
	keyBusyPages,
	keyQuietCycles,
	keyRefreshHours,
	keyMaxPerCycle,
	keyMinBytes,
	keyLookbackDays,
}

// DefaultIngest is the safe fallback used when environment values are invalid.
// It matches the shipped daily defaults.
func DefaultIngest() Ingest {
	return Ingest{
		Enabled:      true,
		BusyMinutes:  1440,
		QuietMinutes: 1440,
		BusyPages:    5,
		QuietCycles:  3,
		RefreshHours: 24,
		MaxPerCycle:  100,
		MinBytes:     500,
		LookbackDays: 7,
	}
}

// Ingest is the runtime ingestion configuration.
type Ingest struct {
	Enabled      bool
	BusyMinutes  int
	QuietMinutes int
	BusyPages    int
	QuietCycles  int
	RefreshHours int
	MaxPerCycle  int
	MinBytes     int
	LookbackDays int
}

// Validate rejects values that would make the scheduler act nonsensically.
func (v Ingest) Validate() error {
	if v.BusyMinutes < 1 || v.BusyMinutes > 10080 {
		return fmt.Errorf("busy minutes must be between 1 and 10080")
	}
	if v.QuietMinutes < v.BusyMinutes || v.QuietMinutes > 20160 {
		return fmt.Errorf("quiet minutes must be between busy minutes and 20160")
	}
	if v.BusyPages < 1 || v.BusyPages > 1000 {
		return fmt.Errorf("busy pages must be between 1 and 1000")
	}
	if v.QuietCycles < 1 || v.QuietCycles > 100 {
		return fmt.Errorf("quiet cycles must be between 1 and 100")
	}
	if v.RefreshHours < 1 || v.RefreshHours > 336 {
		return fmt.Errorf("refresh hours must be between 1 and 336")
	}
	if v.MaxPerCycle < 1 || v.MaxPerCycle > 1000 {
		return fmt.Errorf("max pages per cycle must be between 1 and 1000")
	}
	if v.MinBytes < 0 || v.MinBytes > 100000 {
		return fmt.Errorf("minimum page size must be between 0 and 100000")
	}
	if v.LookbackDays < 1 || v.LookbackDays > 90 {
		return fmt.Errorf("lookback days must be between 1 and 90")
	}
	return nil
}

// Fixed reports whether the cadence is a single interval rather than an
// adaptive busy-to-quiet schedule.
func (v Ingest) Fixed() bool {
	return v.BusyMinutes == v.QuietMinutes
}

// Store holds the live settings and notifies listeners when they change.
type Store struct {
	mu       sync.RWMutex
	defaults Ingest
	current  Ingest
	db       *kb.Store
	changed  chan struct{}
}

// New creates a settings store. Call Load to apply database overrides.
func New(defaults Ingest, db *kb.Store) *Store {
	return &Store{
		defaults: defaults,
		current:  defaults,
		db:       db,
		changed:  make(chan struct{}),
	}
}

// Load applies stored overrides on top of the defaults. A malformed value
// falls back to its default instead of preventing startup.
func (s *Store) Load(ctx context.Context) error {
	if s.db == nil {
		return nil
	}
	values, err := s.db.Settings(ctx)
	if err != nil {
		return err
	}
	next := overlayIngest(values, s.defaults)
	if err := next.Validate(); err != nil {
		log.Warn("invalid stored ingest settings; using environment defaults", "err", err)
		next = s.defaults
	}
	s.mu.Lock()
	s.current = next
	s.mu.Unlock()
	return nil
}

// Defaults returns the environment-derived defaults.
func (s *Store) Defaults() Ingest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.defaults
}

// Current returns the live configuration.
func (s *Store) Current() Ingest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

// Save validates and stores an override, then wakes the scheduler.
func (s *Store) Save(ctx context.Context, v Ingest) error {
	if err := v.Validate(); err != nil {
		return err
	}
	if s.db != nil {
		if err := s.db.SaveSettings(ctx, ingestValues(v)); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.current = v
	s.mu.Unlock()
	s.notify()
	return nil
}

// Reset removes the overrides so the environment defaults apply again.
func (s *Store) Reset(ctx context.Context) error {
	if s.db != nil {
		if err := s.db.DeleteSettings(ctx, ingestKeys); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.current = s.defaults
	s.mu.Unlock()
	s.notify()
	return nil
}

// Changed returns a channel that is closed on the next save or reset.
func (s *Store) Changed() <-chan struct{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.changed
}

func (s *Store) notify() {
	s.mu.Lock()
	defer s.mu.Unlock()
	close(s.changed)
	s.changed = make(chan struct{})
}

func overlayIngest(values map[string]string, fallback Ingest) Ingest {
	fallback.Enabled = boolValue(values, keyEnabled, fallback.Enabled)
	fallback.BusyMinutes = intValue(values, keyBusyMinutes, fallback.BusyMinutes)
	fallback.QuietMinutes = intValue(values, keyQuietMinutes, fallback.QuietMinutes)
	fallback.BusyPages = intValue(values, keyBusyPages, fallback.BusyPages)
	fallback.QuietCycles = intValue(values, keyQuietCycles, fallback.QuietCycles)
	fallback.RefreshHours = intValue(values, keyRefreshHours, fallback.RefreshHours)
	fallback.MaxPerCycle = intValue(values, keyMaxPerCycle, fallback.MaxPerCycle)
	fallback.MinBytes = intValue(values, keyMinBytes, fallback.MinBytes)
	fallback.LookbackDays = intValue(values, keyLookbackDays, fallback.LookbackDays)
	// A stale row from an older build must not disable ingestion with values
	// that no longer validate. Keep the defaults for that field set instead.
	if fallback.QuietMinutes < fallback.BusyMinutes {
		fallback.QuietMinutes = fallback.BusyMinutes
	}
	return fallback
}

func ingestValues(v Ingest) map[string]string {
	return map[string]string{
		keyEnabled:      boolString(v.Enabled),
		keyBusyMinutes:  strconv.Itoa(v.BusyMinutes),
		keyQuietMinutes: strconv.Itoa(v.QuietMinutes),
		keyBusyPages:    strconv.Itoa(v.BusyPages),
		keyQuietCycles:  strconv.Itoa(v.QuietCycles),
		keyRefreshHours: strconv.Itoa(v.RefreshHours),
		keyMaxPerCycle:  strconv.Itoa(v.MaxPerCycle),
		keyMinBytes:     strconv.Itoa(v.MinBytes),
		keyLookbackDays: strconv.Itoa(v.LookbackDays),
	}
}

func intValue(values map[string]string, key string, fallback int) int {
	raw, ok := values[key]
	if !ok {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		log.Warn("invalid stored setting, using default", "key", key, "value", raw, "err", err)
		return fallback
	}
	return n
}

func boolValue(values map[string]string, key string, fallback bool) bool {
	raw, ok := values[key]
	if !ok {
		return fallback
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "on", "yes":
		return true
	case "false", "0", "off", "no":
		return false
	default:
		log.Warn("invalid stored setting, using default", "key", key, "value", raw)
		return fallback
	}
}

func boolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

// Cadence is the persisted adaptive scheduling state.
type Cadence struct {
	IntervalMinutes int
	QuietStreak     int
}

// NewCadence returns the starting state at the busy interval.
func NewCadence(v Ingest) Cadence {
	return Cadence{IntervalMinutes: v.BusyMinutes}
}

// Next advances the cadence after one change cycle. A busy cycle, or a
// backlog, resets to the busy interval. Otherwise the interval doubles after
// QuietCycles consecutive quiet cycles, capped at the quiet interval.
func (c Cadence) Next(v Ingest, changed, backlog int) Cadence {
	if v.BusyMinutes < 1 {
		v.BusyMinutes = 1440
	}
	if v.QuietMinutes < v.BusyMinutes {
		v.QuietMinutes = v.BusyMinutes
	}
	if v.QuietCycles < 1 {
		v.QuietCycles = 1
	}
	if c.IntervalMinutes < v.BusyMinutes || c.IntervalMinutes > v.QuietMinutes {
		c.IntervalMinutes = v.BusyMinutes
	}
	if v.Fixed() {
		return Cadence{IntervalMinutes: v.BusyMinutes}
	}
	if backlog > 0 || changed >= v.BusyPages {
		return Cadence{IntervalMinutes: v.BusyMinutes}
	}
	c.QuietStreak++
	if c.QuietStreak >= v.QuietCycles {
		c.IntervalMinutes = nextInterval(c.IntervalMinutes, v)
		c.QuietStreak = 0
	}
	return c
}

// Duration returns the current change interval.
func (c Cadence) Duration() time.Duration {
	if c.IntervalMinutes < 1 {
		return time.Hour
	}
	return time.Duration(c.IntervalMinutes) * time.Minute
}

func nextInterval(current int, v Ingest) int {
	if current < v.BusyMinutes {
		current = v.BusyMinutes
	}
	next := current * 2
	if next < v.BusyMinutes {
		next = v.BusyMinutes
	}
	if next > v.QuietMinutes {
		next = v.QuietMinutes
	}
	return next
}

// LoadCadence reads the persisted adaptive state, falling back to the busy
// interval when nothing is stored.
func LoadCadence(ctx context.Context, db *kb.Store, v Ingest) Cadence {
	state := NewCadence(v)
	if db == nil {
		return state
	}
	if raw, ok, err := db.Checkpoint(ctx, CheckpointSource, cadenceInterval); err == nil && ok {
		if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n > 0 {
			state.IntervalMinutes = n
		}
	} else if err != nil {
		log.Warn("cannot read cadence interval", "err", err)
	}
	if raw, ok, err := db.Checkpoint(ctx, CheckpointSource, cadenceQuiet); err == nil && ok {
		if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n >= 0 {
			state.QuietStreak = n
		}
	} else if err != nil {
		log.Warn("cannot read cadence quiet streak", "err", err)
	}
	if state.IntervalMinutes < v.BusyMinutes || state.IntervalMinutes > v.QuietMinutes {
		state.IntervalMinutes = v.BusyMinutes
		state.QuietStreak = 0
	}
	return state
}

// SaveCadence persists the adaptive state so a restart does not reset a quiet
// wiki back to the busy interval.
func SaveCadence(ctx context.Context, db *kb.Store, state Cadence) {
	if db == nil {
		return
	}
	if err := db.SaveCheckpoint(ctx, CheckpointSource, cadenceInterval, strconv.Itoa(state.IntervalMinutes)); err != nil {
		log.Warn("cannot save cadence interval", "err", err)
	}
	if err := db.SaveCheckpoint(ctx, CheckpointSource, cadenceQuiet, strconv.Itoa(state.QuietStreak)); err != nil {
		log.Warn("cannot save cadence quiet streak", "err", err)
	}
}

// LoadChangeCursor reads the RecentChanges cursor.
func LoadChangeCursor(ctx context.Context, db *kb.Store) (string, bool) {
	if db == nil {
		return "", false
	}
	value, ok, err := db.Checkpoint(ctx, CheckpointSource, checkpointCursor)
	if err != nil {
		log.Warn("cannot read change cursor", "err", err)
		return "", false
	}
	return value, ok
}

// SaveChangeCursor stores the RecentChanges cursor.
func SaveChangeCursor(ctx context.Context, db *kb.Store, value string) {
	if db == nil || strings.TrimSpace(value) == "" {
		return
	}
	if err := db.SaveCheckpoint(ctx, CheckpointSource, checkpointCursor, value); err != nil {
		log.Warn("cannot save change cursor", "err", err)
	}
}

// LoadDynamicRefs reads the per-source refs discovered from a page template.
// They are merged into the full sweep so a page without a category stays
// active and keeps getting its revisions checked.
func LoadDynamicRefs(ctx context.Context, db *kb.Store, sourceID string) []string {
	if db == nil || strings.TrimSpace(sourceID) == "" {
		return nil
	}
	raw, ok, err := db.Checkpoint(ctx, sourceID, dynamicRefsKey)
	if err != nil {
		log.Warn("cannot read dynamic refs", "source", sourceID, "err", err)
		return nil
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var refs []string
	if err := json.Unmarshal([]byte(raw), &refs); err != nil {
		log.Warn("cannot decode dynamic refs", "source", sourceID, "err", err)
		return nil
	}
	return refs
}

// SaveDynamicRefs stores the per-source template-discovered refs.
func SaveDynamicRefs(ctx context.Context, db *kb.Store, sourceID string, refs []string) {
	if db == nil || strings.TrimSpace(sourceID) == "" {
		return
	}
	if len(refs) == 0 {
		return
	}
	data, err := json.Marshal(refs)
	if err != nil {
		log.Warn("cannot encode dynamic refs", "source", sourceID, "err", err)
		return
	}
	if err := db.SaveCheckpoint(ctx, sourceID, dynamicRefsKey, string(data)); err != nil {
		log.Warn("cannot save dynamic refs", "source", sourceID, "err", err)
	}
}

// MergeDynamicRefs adds refs in order, skips duplicates by normalized title,
// and caps the list. A cap keeps a long-lived database from accumulating
// thousands of seeds.
func MergeDynamicRefs(existing, add []string, limit int) []string {
	if limit <= 0 {
		limit = 500
	}
	seen := make(map[string]bool, len(existing)+len(add))
	out := make([]string, 0, len(existing)+len(add))
	for _, list := range [][]string{existing, add} {
		for _, ref := range list {
			ref = strings.TrimSpace(ref)
			key := kb.NormalizeTitle(ref)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, ref)
			if len(out) >= limit {
				return out
			}
		}
	}
	return out
}

// Status is a point-in-time snapshot of the ingestion scheduler.
type Status struct {
	Running         bool
	Mode            string
	CurrentInterval time.Duration
	NextChange      time.Time
	NextFull        time.Time
	LastChange      time.Time
	LastChanged     int
	LastErrors      int
	Cursor          string
	Backlog         int
}

// StatusStore guards the scheduler snapshot and carries admin triggers.
type StatusStore struct {
	mu     sync.RWMutex
	status Status
	change chan struct{}
	full   chan struct{}
}

// NewStatusStore creates a status snapshot and trigger channels.
func NewStatusStore() *StatusStore {
	return &StatusStore{
		change: make(chan struct{}, 1),
		full:   make(chan struct{}, 1),
	}
}

// Snapshot returns a copy of the current status.
func (s *StatusStore) Snapshot() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status
}

// Update mutates the snapshot under the lock.
func (s *StatusStore) Update(fn func(*Status)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.status)
}

// TriggerChange queues an immediate change check.
func (s *StatusStore) TriggerChange() bool {
	select {
	case s.change <- struct{}{}:
		return true
	default:
		return false
	}
}

// TriggerFull queues an immediate full ingest.
func (s *StatusStore) TriggerFull() bool {
	select {
	case s.full <- struct{}{}:
		return true
	default:
		return false
	}
}

// ChangeTrigger returns the change trigger channel.
func (s *StatusStore) ChangeTrigger() <-chan struct{} {
	return s.change
}

// FullTrigger returns the full ingest trigger channel.
func (s *StatusStore) FullTrigger() <-chan struct{} {
	return s.full
}
