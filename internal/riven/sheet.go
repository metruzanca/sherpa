package riven

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/log"
)

// DefaultSheetURL is the Rolls & Resources main tab as CSV.
const DefaultSheetURL = "https://docs.google.com/spreadsheets/d/1OQGKpWXeoPaN0Cy7mTvVZMRcwvZXgIC3EO1AIRAkwDg/export?format=csv&gid=0"

// FallbackSheetDate is the date the embedded snapshot was taken.
const FallbackSheetDate = "2026-12-08"

//go:embed assets/picks-2026-12-08.csv
var fallbackSheet []byte

// LoaderConfig controls the live sheet loader.
type LoaderConfig struct {
	URL         string
	Client      *http.Client
	Interval    time.Duration
	MinFamilies int
	Now         func() time.Time
}

// Loader keeps the latest recommended-rolls snapshot in memory.
type Loader struct {
	url         string
	client      *http.Client
	interval    time.Duration
	minFamilies int
	now         func() time.Time
	current     atomic.Pointer[Dataset]
}

// NewLoader parses the embedded fallback and returns a loader ready to start.
func NewLoader(cfg LoaderConfig) (*Loader, error) {
	if cfg.URL == "" {
		cfg.URL = DefaultSheetURL
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 20 * time.Second}
	}
	if cfg.Interval <= 0 {
		cfg.Interval = time.Hour
	}
	if cfg.MinFamilies <= 0 {
		cfg.MinFamilies = 100
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	fallbackAt, err := time.Parse("2006-01-02", FallbackSheetDate)
	if err != nil {
		return nil, fmt.Errorf("cannot parse fallback date: %w", err)
	}
	dataset, err := ParseSheet(fallbackSheet, fallbackAt, true)
	if err != nil {
		return nil, fmt.Errorf("cannot parse embedded recommended rolls: %w", err)
	}
	loader := &Loader{
		url:         cfg.URL,
		client:      cfg.Client,
		interval:    cfg.Interval,
		minFamilies: cfg.MinFamilies,
		now:         cfg.Now,
	}
	loader.current.Store(dataset)
	return loader, nil
}

// Current returns the latest snapshot. It is never nil.
func (l *Loader) Current() *Dataset {
	return l.current.Load()
}

// Start refreshes immediately and then on an interval until the context ends.
func (l *Loader) Start(ctx context.Context) {
	go func() {
		if err := l.Refresh(ctx); err != nil {
			log.Warn("riven picks refresh failed", "err", err)
		}
		ticker := time.NewTicker(l.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := l.Refresh(ctx); err != nil {
					log.Warn("riven picks refresh failed", "err", err)
				}
			}
		}
	}()
}

// Refresh fetches and parses the live sheet, swapping it in only when valid.
func (l *Loader) Refresh(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.url, nil)
	if err != nil {
		return fmt.Errorf("cannot create sheet request: %w", err)
	}
	req.Header.Set("User-Agent", "SherpaBot/0.1 (Discord game guide)")
	resp, err := l.client.Do(req)
	if err != nil {
		return fmt.Errorf("sheet request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("sheet returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("cannot read sheet: %w", err)
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return fmt.Errorf("sheet returned an empty body")
	}
	if strings.HasPrefix(trimmed, "<") {
		return fmt.Errorf("sheet returned HTML, not CSV")
	}
	dataset, err := ParseSheet(body, l.now(), false)
	if err != nil {
		return err
	}
	if len(dataset.Families) < l.minFamilies {
		return fmt.Errorf("sheet has only %d families, expected at least %d", len(dataset.Families), l.minFamilies)
	}
	l.current.Store(dataset)
	log.Info("riven picks refreshed", "families", len(dataset.Families), "unknown_codes", len(dataset.Source.UnknownCodes))
	return nil
}
