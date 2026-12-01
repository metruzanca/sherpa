package mediawiki

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestListSeedsCategoriesFiltersAndCap(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		category := r.URL.Query().Get("cmtitle")
		continuation := r.URL.Query().Get("cmcontinue")
		switch {
		case category == "Category:Warframes" && continuation == "":
			fmt.Fprint(w, `{"query":{"categorymembers":[{"title":"Ash"},{"title":"Ash/Main"},{"title":"Abilities"},{"title":"Serration"}]},"continue":{"cmcontinue":"page2"}}`)
		case category == "Category:Warframes" && continuation == "page2":
			fmt.Fprint(w, `{"query":{"categorymembers":[{"title":"Atlas"},{"title":"Ash/Prime"}]}}`)
		case category == "Category:Prime Weapons":
			fmt.Fprint(w, `{"query":{"categorymembers":[{"title":"Acceltra Prime"}]}}`)
		default:
			http.Error(w, "unexpected category", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	client := New(server.URL, "test", []string{"Serration"})
	client.HTTP = server.Client()
	client.Categories = []string{"Warframes", "Prime Weapons"}
	client.MaxPages = 5
	client.ExcludePatterns = []string{"/Main", "Abilities"}

	got, err := client.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Serration", "Ash", "Atlas", "Ash/Prime", "Acceltra Prime"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected list:\n got %#v\nwant %#v", got, want)
	}
}

func TestListMaxPagesAppliesToSeeds(t *testing.T) {
	client := New("https://example.invalid", "test", []string{"One", "Two", "Three"})
	client.MaxPages = 2
	got, err := client.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "One" || got[1] != "Two" {
		t.Fatalf("unexpected capped list: %#v", got)
	}
}

func TestListCategoryError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer server.Close()

	client := New(server.URL, "test", nil)
	client.HTTP = server.Client()
	client.Categories = []string{"Warframes"}
	if _, err := client.List(context.Background()); err == nil {
		t.Fatal("expected category error")
	}
}
