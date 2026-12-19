package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/kb"
)

func TestCreateListPrune(t *testing.T) {
	root := t.TempDir()
	store, err := kb.Open(filepath.Join(root, "sherpa.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	dir := filepath.Join(root, "backups")
	first, err := Create(context.Background(), store, dir)
	if err != nil {
		t.Fatal(err)
	}
	if first.Size == 0 {
		t.Fatal("backup is empty")
	}
	if _, err := os.Stat(first.Path); err != nil {
		t.Fatal(err)
	}

	// Create a second snapshot with a distinct name, then age the first one.
	time.Sleep(1100 * time.Millisecond)
	second, err := Create(context.Background(), store, dir)
	if err != nil {
		t.Fatal(err)
	}
	if second.Name == first.Name {
		t.Fatal("backup names collided")
	}

	infos, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 2 || infos[0].Name != second.Name {
		t.Fatalf("unexpected backups %+v", infos)
	}

	if err := Prune(dir, 1); err != nil {
		t.Fatal(err)
	}
	infos, err = List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 1 || infos[0].Name != second.Name {
		t.Fatalf("prune kept the wrong backup: %+v", infos)
	}
}

func TestCreateWithoutDir(t *testing.T) {
	if _, err := Create(context.Background(), nil, ""); err == nil {
		t.Fatal("expected an error for an empty backup directory")
	}
}

func TestSnapshotPrunesBeforeCreate(t *testing.T) {
	root := t.TempDir()
	store, err := kb.Open(filepath.Join(root, "sherpa.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	dir := filepath.Join(root, "backups")
	first, err := Create(context.Background(), store, dir)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	second, err := Snapshot(context.Background(), store, dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first.Path); !os.IsNotExist(err) {
		t.Fatalf("old backup was not pruned: %v", err)
	}
	infos, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 1 || infos[0].Name != second.Name {
		t.Fatalf("unexpected backups after snapshot: %+v", infos)
	}
}
