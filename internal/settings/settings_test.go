package settings

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/kb"
)

func testDefaults() Ingest {
	return Ingest{
		Enabled:      true,
		BusyMinutes:  1440,
		QuietMinutes: 2880,
		BusyPages:    5,
		QuietCycles:  3,
		RefreshHours: 24,
		MaxPerCycle:  100,
		MinBytes:     500,
		LookbackDays: 7,
	}
}

func openTestStore(t *testing.T) (*Store, *kb.Store) {
	t.Helper()
	db, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return New(testDefaults(), db), db
}

func TestLoadUsesDefaultsAndOverrides(t *testing.T) {
	ctx := context.Background()
	store, db := openTestStore(t)
	if err := store.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if store.Current() != testDefaults() {
		t.Fatalf("expected defaults, got %+v", store.Current())
	}

	if err := db.SaveSettings(ctx, map[string]string{
		"ingest.busy_minutes":  "60",
		"ingest.quiet_minutes": "1440",
		"ingest.enabled":       "false",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Load(ctx); err != nil {
		t.Fatal(err)
	}
	got := store.Current()
	if got.Enabled {
		t.Fatal("enabled override not applied")
	}
	if got.BusyMinutes != 60 || got.QuietMinutes != 1440 {
		t.Fatalf("cadence override not applied: %+v", got)
	}
	if got.RefreshHours != 24 {
		t.Fatalf("missing field should keep default: %+v", got)
	}
}

func TestSaveValidatesAndNotifies(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	changed := store.Changed()

	bad := testDefaults()
	bad.BusyMinutes = 0
	if err := store.Save(ctx, bad); err == nil {
		t.Fatal("expected validation error")
	}

	good := testDefaults()
	good.BusyMinutes = 60
	good.QuietMinutes = 60
	if err := store.Save(ctx, good); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	default:
		t.Fatal("save did not notify listeners")
	}
	if store.Current() != good {
		t.Fatalf("save did not update current: %+v", store.Current())
	}
}

func TestResetRevertsToDefaults(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	good := testDefaults()
	good.BusyMinutes = 60
	good.QuietMinutes = 60
	if err := store.Save(ctx, good); err != nil {
		t.Fatal(err)
	}
	if err := store.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	if store.Current() != testDefaults() {
		t.Fatalf("reset did not revert: %+v", store.Current())
	}
}

func TestInvalidStoredValueFallsBack(t *testing.T) {
	ctx := context.Background()
	store, db := openTestStore(t)
	if err := db.SaveSettings(ctx, map[string]string{"ingest.busy_minutes": "nope"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if store.Current().BusyMinutes != testDefaults().BusyMinutes {
		t.Fatalf("invalid value should fall back, got %+v", store.Current())
	}
}

func TestCadenceStepsDownAndResetsOnActivity(t *testing.T) {
	values := testDefaults()
	values.BusyMinutes = 60
	values.QuietMinutes = 240
	values.QuietCycles = 2
	values.BusyPages = 5

	cadence := NewCadence(values)
	if cadence.IntervalMinutes != 60 {
		t.Fatalf("start = %d", cadence.IntervalMinutes)
	}
	cadence = cadence.Next(values, 0, 0)
	if cadence.IntervalMinutes != 60 || cadence.QuietStreak != 1 {
		t.Fatalf("first quiet = %+v", cadence)
	}
	cadence = cadence.Next(values, 0, 0)
	if cadence.IntervalMinutes != 120 || cadence.QuietStreak != 0 {
		t.Fatalf("backoff = %+v", cadence)
	}
	cadence = cadence.Next(values, 0, 0)
	cadence = cadence.Next(values, 0, 0)
	if cadence.IntervalMinutes != 240 {
		t.Fatalf("cap = %+v", cadence)
	}
	cadence = cadence.Next(values, 10, 0)
	if cadence.IntervalMinutes != 60 || cadence.QuietStreak != 0 {
		t.Fatalf("activity reset = %+v", cadence)
	}
	cadence = cadence.Next(values, 0, 3)
	if cadence.IntervalMinutes != 60 {
		t.Fatalf("backlog should keep busy = %+v", cadence)
	}
}

func TestFixedCadenceNeverBacksOff(t *testing.T) {
	values := testDefaults()
	values.BusyMinutes = 1440
	values.QuietMinutes = 1440
	cadence := NewCadence(values)
	for i := 0; i < 5; i++ {
		cadence = cadence.Next(values, 0, 0)
	}
	if cadence.IntervalMinutes != 1440 {
		t.Fatalf("fixed cadence changed: %+v", cadence)
	}
}

func TestCadenceCheckpointRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, db := openTestStore(t)
	values := store.Defaults()
	values.BusyMinutes = 60
	values.QuietMinutes = 240
	state := Cadence{IntervalMinutes: 120, QuietStreak: 1}
	SaveCadence(ctx, db, state)
	if got := LoadCadence(ctx, db, values); got != state {
		t.Fatalf("cadence = %+v, want %+v", got, state)
	}
	SaveChangeCursor(ctx, db, "2026-12-11T18:24:20Z|755541")
	if got, ok := LoadChangeCursor(ctx, db); !ok || got != "2026-12-11T18:24:20Z|755541" {
		t.Fatalf("cursor = %q ok=%v", got, ok)
	}
}

func TestDuration(t *testing.T) {
	if got := (Cadence{IntervalMinutes: 90}).Duration(); got != 90*time.Minute {
		t.Fatalf("duration = %s", got)
	}
}

func TestDynamicRefsRoundTripAndMerge(t *testing.T) {
	ctx := context.Background()
	_, db := openTestStore(t)
	SaveDynamicRefs(ctx, db, "wiki", []string{"Kinbound Hornet Strike", "Corecracker (Weapon)"})
	got := LoadDynamicRefs(ctx, db, "wiki")
	want := []string{"Kinbound Hornet Strike", "Corecracker (Weapon)"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("dynamic refs = %v, want %v", got, want)
	}
	merged := MergeDynamicRefs(got, []string{"corecracker (weapon)", "Arcane Barricade"}, 10)
	want = []string{"Kinbound Hornet Strike", "Corecracker (Weapon)", "Arcane Barricade"}
	if !reflect.DeepEqual(merged, want) {
		t.Fatalf("merged = %v, want %v", merged, want)
	}
	capped := MergeDynamicRefs([]string{"a", "b", "c"}, []string{"d"}, 2)
	if !reflect.DeepEqual(capped, []string{"a", "b"}) {
		t.Fatalf("capped = %v", capped)
	}
}
