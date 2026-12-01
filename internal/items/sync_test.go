package items

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/metruzanca/sherpa/internal/kb"
)

func TestSyncWritesItems(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/latest"):
			_ = json.NewEncoder(w).Encode(map[string]string{"version": "1.2.3"})
		case strings.HasSuffix(r.URL.Path, "/Primary.json"):
			_, _ = w.Write([]byte(`[{
				"uniqueName": "/Lotus/Weapons/Tenno/Rifle/SomaPrime",
				"name": "Soma Prime",
				"category": "Primary",
				"type": "Rifle",
				"masteryReq": 7,
				"criticalChance": 0.3,
				"criticalMultiplier": 3
			}]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer server.Close()

	store, err := kb.Open(filepath.Join(t.TempDir(), "sync.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	syncer := &Syncer{
		Store:       store,
		RegistryURL: server.URL + "/latest",
		BaseURL:     server.URL + "/pkg",
		Force:       true,
		HTTP:        server.Client(),
	}
	stats, err := syncer.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Version != "1.2.3" || stats.Items != 1 {
		t.Fatalf("unexpected sync stats: %+v", stats)
	}

	items, err := store.QueryItems(ctx, kb.ItemQuery{Name: "Soma Prime"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("expected one item, got %#v", items)
	}
	if items[0].Stats["crit_multiplier"] != 3 {
		t.Fatalf("unexpected stats: %#v", items[0].Stats)
	}

	syncer.Force = false
	stats, err = syncer.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !stats.Skipped {
		t.Fatalf("expected a skipped sync, got %+v", stats)
	}
}
