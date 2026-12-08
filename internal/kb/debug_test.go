package kb

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestDebugTraceRoundTrip(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)
	err = store.SaveDebugTrace(ctx, DebugTrace{
		MessageID:  "123456789012345678",
		GuildID:    "223456789012345678",
		ChannelID:  "323456789012345678",
		Question:   "What does Serration do?",
		Answer:     "It adds base damage.",
		Stage:      "cited",
		Payload:    `{"stage":"cited"}`,
		CapturedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}

	trace, ok, err := store.DebugTraceFor(ctx, "123456789012345678")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected the trace")
	}
	if trace.Stage != "cited" || trace.Payload != `{"stage":"cited"}` || trace.Question != "What does Serration do?" {
		t.Fatalf("trace = %#v", trace)
	}

	recent, err := store.RecentDebugTraces(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 1 || recent[0].MessageID != trace.MessageID {
		t.Fatalf("recent = %#v", recent)
	}

	removed, err := store.ClearDebugTraces(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, ok, _ := store.DebugTraceFor(ctx, "123456789012345678"); ok {
		t.Fatal("trace survived the clear")
	}
}

func TestDebugTracePrunesExpired(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	old := time.Now().UTC().Add(-DebugTraceRetention - time.Hour)
	if err := store.SaveDebugTrace(ctx, DebugTrace{
		MessageID:  "123456789012345679",
		Payload:    "{}",
		CapturedAt: old,
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.DebugTraceFor(ctx, "123456789012345679"); ok {
		t.Fatal("expired trace should have been pruned")
	}
}
