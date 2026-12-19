// Package backup writes, lists, and prunes SQLite database snapshots.
package backup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/metruzanca/sherpa/internal/kb"
)

const (
	prefix = "sherpa-"
	suffix = ".db"
)

// Info describes one snapshot on disk.
type Info struct {
	Name    string
	Path    string
	Size    int64
	ModTime time.Time
}

// Create writes a consistent copy of the store into dir and returns its info.
// A failed copy leaves no partial file behind.
func Create(ctx context.Context, store *kb.Store, dir string) (Info, error) {
	if strings.TrimSpace(dir) == "" {
		return Info{}, fmt.Errorf("backup directory is not configured")
	}
	name := prefix + time.Now().UTC().Format("20060102-150405") + suffix
	path := filepath.Join(dir, name)
	created := false
	defer func() {
		if !created {
			_ = os.Remove(path)
		}
	}()
	if err := store.Backup(ctx, path); err != nil {
		return Info{}, err
	}
	stat, err := os.Stat(path)
	if err != nil {
		return Info{}, fmt.Errorf("cannot read backup: %w", err)
	}
	created = true
	return Info{Name: name, Path: path, Size: stat.Size(), ModTime: stat.ModTime()}, nil
}

// Snapshot writes a new backup while keeping at most keep snapshots. It prunes
// old snapshots before copying so the new copy has disk space to land.
func Snapshot(ctx context.Context, store *kb.Store, dir string, keep int) (Info, error) {
	if strings.TrimSpace(dir) == "" {
		return Create(ctx, store, dir)
	}
	if keep > 0 {
		if err := pruneTo(dir, keep-1); err != nil {
			return Info{}, err
		}
	}
	return Create(ctx, store, dir)
}

// List returns snapshots newest first.
func List(dir string) ([]Info, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("cannot list backups: %w", err)
	}
	infos := make([]Info, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, fmt.Errorf("cannot read backup %s: %w", name, err)
		}
		infos = append(infos, Info{
			Name:    name,
			Path:    filepath.Join(dir, name),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		})
	}
	sort.Slice(infos, func(i, j int) bool {
		return infos[i].ModTime.After(infos[j].ModTime)
	})
	return infos, nil
}

// Prune removes the oldest snapshots until at most keep remain.
func Prune(dir string, keep int) error {
	if strings.TrimSpace(dir) == "" || keep <= 0 {
		return nil
	}
	return pruneTo(dir, keep)
}

func pruneTo(dir string, keep int) error {
	infos, err := List(dir)
	if err != nil {
		return err
	}
	if len(infos) <= keep {
		return nil
	}
	for _, info := range infos[keep:] {
		if err := os.Remove(info.Path); err != nil {
			return fmt.Errorf("cannot remove backup %s: %w", info.Name, err)
		}
	}
	return nil
}
