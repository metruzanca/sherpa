// Package items syncs structured Warframe item stats from WFCD.
package items

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/kb"
)

const (
	// DefaultRegistryURL resolves the current @wfcd/items version.
	DefaultRegistryURL = "https://registry.npmjs.org/@wfcd/items/latest"
	// DefaultBaseURL is the jsDelivr package root for @wfcd/items.
	DefaultBaseURL = "https://cdn.jsdelivr.net/npm/@wfcd/items"
	// ItemDataVersion bumps when the parsed item shape changes and existing
	// snapshots must be refreshed even when the WFCD package version is unchanged.
	ItemDataVersion = 3
)

var dataFiles = []string{
	"Primary.json",
	"Secondary.json",
	"Melee.json",
	"Warframes.json",
	"Mods.json",
	"Arcanes.json",
	"Arch-Gun.json",
	"Arch-Melee.json",
}

// Syncer fetches and stores one item data snapshot.
type Syncer struct {
	Store       *kb.Store
	RegistryURL string
	BaseURL     string
	Version     string
	Force       bool
	Timeout     time.Duration
	HTTP        *http.Client
}

// Stats summarizes one sync run.
type Stats struct {
	Version  string
	Skipped  bool
	Files    int
	Items    int
	Stats    int
	Duration time.Duration
}

// Sync fetches the latest WFCD data and replaces the item tables.
func (s *Syncer) Sync(ctx context.Context) (stats Stats, err error) {
	start := time.Now()
	defer func() { stats.Duration = time.Since(start) }()

	if s == nil || s.Store == nil {
		return stats, fmt.Errorf("item sync is not configured")
	}
	if s.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Timeout)
		defer cancel()
	}

	version := strings.TrimSpace(s.Version)
	if version == "" {
		resolved, err := s.latestVersion(ctx)
		if err != nil {
			return stats, err
		}
		version = resolved
	}
	stats.Version = version

	if !s.Force {
		current, err := s.Store.ItemSyncVersion(ctx)
		if err != nil {
			return stats, err
		}
		currentDataVersion, err := s.Store.ItemSyncDataVersion(ctx)
		if err != nil {
			return stats, err
		}
		if current == version && currentDataVersion == ItemDataVersion {
			stats.Skipped = true
			return stats, nil
		}
	}

	records := make([]kb.ItemRecord, 0, 3000)
	for _, file := range dataFiles {
		raw, err := s.fetchFile(ctx, version, file)
		if err != nil {
			return stats, err
		}
		if raw == nil {
			continue
		}
		stats.Files++
		for _, entry := range raw {
			record, ok := parseItem(entry)
			if !ok {
				continue
			}
			records = append(records, record)
			stats.Stats += len(record.Stats)
		}
	}
	stats.Items = len(records)
	if err := s.Store.ReplaceItems(ctx, version, ItemDataVersion, records, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return stats, err
	}
	log.Info("item sync finished", "version", version, "data_version", ItemDataVersion, "files", stats.Files, "items", stats.Items, "stats", stats.Stats)
	return stats, nil
}

func (s *Syncer) latestVersion(ctx context.Context) (string, error) {
	registry := strings.TrimSpace(s.RegistryURL)
	if registry == "" {
		registry = DefaultRegistryURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, registry, nil)
	if err != nil {
		return "", fmt.Errorf("cannot create item registry request: %w", err)
	}
	req.Header.Set("User-Agent", "SherpaBot/0.1 (Discord game guide)")
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("item registry request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("item registry returned status %d", resp.StatusCode)
	}
	var payload struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", fmt.Errorf("cannot decode item registry response: %w", err)
	}
	if strings.TrimSpace(payload.Version) == "" {
		return "", fmt.Errorf("item registry returned an empty version")
	}
	return payload.Version, nil
}

func (s *Syncer) fetchFile(ctx context.Context, version, file string) ([]map[string]any, error) {
	base := strings.TrimRight(s.BaseURL, "/")
	if base == "" {
		base = DefaultBaseURL
	}
	url := fmt.Sprintf("%s@%s/data/json/%s", base, version, file)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("cannot create item request for %s: %w", file, err)
	}
	req.Header.Set("User-Agent", "SherpaBot/0.1 (Discord game guide)")
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("item request for %s failed: %w", file, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("item file %s returned status %d", file, resp.StatusCode)
	}
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 64<<20))
	decoder.UseNumber()
	var payload []map[string]any
	if err := decoder.Decode(&payload); err != nil {
		return nil, fmt.Errorf("cannot decode item file %s: %w", file, err)
	}
	return payload, nil
}

func (s *Syncer) httpClient() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 90 * time.Second}
}
