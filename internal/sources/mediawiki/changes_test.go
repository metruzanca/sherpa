package mediawiki

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRecentChangesPaginatesAndFiltersCursor(t *testing.T) {
	requests := 0
	newOnly := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if got := r.URL.Query().Get("rcdir"); got != "newer" {
			t.Errorf("rcdir = %q", got)
		}
		if r.URL.Query().Get("rctype") == "new|log" {
			newOnly = true
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("rccontinue") == "" {
			fmt.Fprint(w, `{"continue":{"rccontinue":"next"},"query":{"recentchanges":[
				{"type":"edit","title":"Skipped","timestamp":"2026-12-11T18:00:00Z","rcid":5},
				{"type":"edit","title":"Serration","timestamp":"2026-12-11T18:00:00Z","rcid":11},
				{"type":"new","title":"New Page","timestamp":"2026-12-11T18:01:00Z","rcid":12}
			]}}`)
			return
		}
		fmt.Fprint(w, `{"query":{"recentchanges":[
			{"type":"log","title":"Protected Page","timestamp":"2026-12-11T18:01:30Z","rcid":12,"logtype":"protect","logaction":"protect"},
			{"type":"log","title":"Old Name","timestamp":"2026-12-11T18:02:00Z","rcid":13,"logtype":"move","logaction":"move","logparams":{"target_title":"New Name"}}
		]}}`)
	}))
	defer server.Close()

	client := New(server.URL, "test", nil)
	client.HTTP = server.Client()
	since := ChangeCursor{Timestamp: time.Date(2026, 12, 11, 18, 0, 0, 0, time.UTC), RCID: 10}
	changes, cursor, err := client.RecentChanges(context.Background(), since, time.Date(2026, 12, 11, 19, 0, 0, 0, time.UTC), true)
	if err != nil {
		t.Fatal(err)
	}
	if !newOnly {
		t.Fatal("newOnly did not set rctype")
	}
	if requests != 2 {
		t.Fatalf("requests = %d", requests)
	}
	if len(changes) != 3 {
		t.Fatalf("changes = %d: %+v", len(changes), changes)
	}
	if changes[0].Title != "Serration" || changes[1].Title != "New Page" || changes[2].Target != "New Name" {
		t.Fatalf("unexpected changes: %+v", changes)
	}
	want := ChangeCursor{Timestamp: time.Date(2026, 12, 11, 18, 2, 0, 0, time.UTC), RCID: 13}
	if cursor != want {
		t.Fatalf("cursor = %+v, want %+v", cursor, want)
	}
}

func TestChangeCursorRoundTrip(t *testing.T) {
	raw := "2026-12-11T18:24:20Z|755541"
	cursor, ok := ParseChangeCursor(raw)
	if !ok {
		t.Fatal("cursor did not parse")
	}
	if cursor.String() != raw {
		t.Fatalf("cursor = %q, want %q", cursor.String(), raw)
	}
	if _, ok := ParseChangeCursor("garbage"); ok {
		t.Fatal("garbage cursor parsed")
	}
	older := ChangeCursor{Timestamp: cursor.Timestamp, RCID: 1}
	if !cursor.After(older) {
		t.Fatal("rcid tie-break failed")
	}
}

func TestPageInfoNormalizesAndBatches(t *testing.T) {
	var batches []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		titles := strings.Split(r.URL.Query().Get("titles"), "|")
		batches = append(batches, len(titles))
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"query":{"pages":[`)
		for i, title := range titles {
			if i > 0 {
				fmt.Fprint(w, ",")
			}
			switch title {
			case "Serration":
				fmt.Fprintf(w, `{"title":%q,"length":1000,"categories":[{"title":"Category:Mods"},{"title":"Category:Rifle_Mods"}]}`, title)
			case "Redirect":
				fmt.Fprintf(w, `{"title":%q,"redirect":true,"length":30}`, title)
			case "Missing":
				fmt.Fprintf(w, `{"title":%q,"missing":true}`, title)
			default:
				fmt.Fprintf(w, `{"title":%q,"length":100}`, title)
			}
		}
		fmt.Fprint(w, `]}}`)
	}))
	defer server.Close()

	client := New(server.URL, "test", nil)
	client.HTTP = server.Client()
	titles := []string{"Serration", "Redirect", "Missing"}
	for i := 0; i < 48; i++ {
		titles = append(titles, fmt.Sprintf("Page %d", i))
	}
	info, err := client.PageInfo(context.Background(), titles)
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 2 || batches[0] != 50 || batches[1] != 1 {
		t.Fatalf("batches = %v", batches)
	}
	serration := info[normalizePage("Serration")]
	if serration.Length != 1000 || len(serration.Categories) != 2 {
		t.Fatalf("serration = %+v", serration)
	}
	if serration.Categories[0] != "mods" || serration.Categories[1] != "rifle mods" {
		t.Fatalf("categories = %v", serration.Categories)
	}
	if !info[normalizePage("Redirect")].Redirect {
		t.Fatal("redirect flag missing")
	}
	if !info[normalizePage("Missing")].Missing {
		t.Fatal("missing flag missing")
	}
}
