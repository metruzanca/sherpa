package ingest

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestAcquireLockExcludesSecondOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sherpa.db")
	first, err := AcquireLock(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireLock(path); !errors.Is(err, ErrLocked) {
		t.Fatalf("expected ErrLocked, got %v", err)
	}
	first.Release()

	second, err := AcquireLock(path)
	if err != nil {
		t.Fatalf("lock should be available after release: %v", err)
	}
	second.Release()
}
