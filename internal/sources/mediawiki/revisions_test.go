package mediawiki

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRevisionsMapsNormalizedTitles(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("prop"); got != "revisions" {
			t.Errorf("unexpected prop %q", got)
		}
		if got := r.URL.Query().Get("redirects"); got != "1" {
			t.Errorf("expected redirects=1, got %q", got)
		}
		if !strings.Contains(r.URL.Query().Get("titles"), "condition_overload_(mechanic)") {
			t.Errorf("titles missing the requested page: %q", r.URL.Query().Get("titles"))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"query": map[string]any{
				"normalized": []map[string]string{
					{"from": "condition_overload_(mechanic)", "to": "Condition Overload (Mechanic)"},
				},
				"pages": []map[string]any{
					{
						"pageid": 1580250,
						"title":  "Condition Overload (Mechanic)",
						"revisions": []map[string]int{
							{"revid": 2826494},
						},
					},
					{
						"pageid": 123,
						"title":  "Serration",
						"revisions": []map[string]int{
							{"revid": 999},
						},
					},
					{"pageid": 0, "title": "Missing", "missing": true},
				},
			},
		})
	}))
	defer server.Close()

	client := New(server.URL, "test", nil)
	client.HTTP = server.Client()

	refs := []string{"condition_overload_(mechanic)", "Serration", "Missing"}
	got, err := client.Revisions(context.Background(), refs)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("expected three revisions, got %#v", got)
	}
	if page := got["condition_overload_(mechanic)"]; page.ExternalID != "1580250" || page.Revision != "2826494" {
		t.Fatalf("unexpected normalized page: %+v", page)
	}
	if page := got["Serration"]; page.ExternalID != "123" || page.Revision != "999" {
		t.Fatalf("unexpected exact page: %+v", page)
	}
	if page := got["Missing"]; !page.Missing {
		t.Fatalf("missing page should be marked missing: %+v", page)
	}
}

func TestRevisionsBatchesTitles(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		titles := strings.Split(r.URL.Query().Get("titles"), "|")
		if len(titles) > revisionBatchSize {
			t.Errorf("batch too large: %d", len(titles))
		}
		pages := make([]map[string]any, 0, len(titles))
		for index, title := range titles {
			pages = append(pages, map[string]any{
				"pageid": index + 1,
				"title":  title,
				"revisions": []map[string]int{
					{"revid": index + 10},
				},
			})
		}
		json.NewEncoder(w).Encode(map[string]any{"query": map[string]any{"pages": pages}})
	}))
	defer server.Close()

	client := New(server.URL, "test", nil)
	client.HTTP = server.Client()

	refs := make([]string, revisionBatchSize+1)
	for i := range refs {
		refs[i] = fmt.Sprintf("Page %d", i)
	}
	got, err := client.Revisions(context.Background(), refs)
	if err != nil {
		t.Fatal(err)
	}
	if requests != 2 {
		t.Fatalf("expected two requests, got %d", requests)
	}
	if len(got) != len(refs) {
		t.Fatalf("expected %d revisions, got %d", len(refs), len(got))
	}
}

func TestRevisionsReturnsAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]string{"code": "maxlag", "info": "lagged"},
		})
	}))
	defer server.Close()

	client := New(server.URL, "test", nil)
	client.HTTP = server.Client()
	if _, err := client.Revisions(context.Background(), []string{"Serration"}); err == nil {
		t.Fatal("expected API error")
	}
}
