package mediawiki

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPageSourceReturnsWikitextAndRevision(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("prop"); got != "revisions" {
			t.Errorf("unexpected prop %q", got)
		}
		if got := r.URL.Query().Get("rvprop"); got != "ids|content" {
			t.Errorf("unexpected rvprop %q", got)
		}
		if got := r.URL.Query().Get("titles"); got != "Module:Vendors/data" {
			t.Errorf("unexpected titles %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"query": map[string]any{
				"pages": []map[string]any{{
					"title": "Module:Vendors/data",
					"revisions": []map[string]any{{
						"revid": 2826897,
						"slots": map[string]any{
							"main": map[string]string{"content": "return { Vendors = {} }"},
						},
					}},
				}},
			},
		})
	}))
	defer server.Close()

	client := New(server.URL, "test", nil)
	client.HTTP = server.Client()

	content, revision, err := client.PageSource(context.Background(), "Module:Vendors/data")
	if err != nil {
		t.Fatal(err)
	}
	if content != "return { Vendors = {} }" {
		t.Fatalf("unexpected content %q", content)
	}
	if revision != "2826897" {
		t.Fatalf("unexpected revision %q", revision)
	}
}

func TestPageSourceRejectsMissingPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"query": map[string]any{
				"pages": []map[string]any{{
					"title":   "Nope",
					"missing": true,
				}},
			},
		})
	}))
	defer server.Close()

	client := New(server.URL, "test", nil)
	client.HTTP = server.Client()

	if _, _, err := client.PageSource(context.Background(), "Nope"); err == nil {
		t.Fatal("expected an error for a missing page")
	}
}
