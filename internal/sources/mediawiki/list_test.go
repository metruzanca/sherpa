package mediawiki

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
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

func TestListWalksRecursiveCategoriesAndSkipsArchived(t *testing.T) {
	var requested []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		category := r.URL.Query().Get("cmtitle")
		namespace := r.URL.Query().Get("cmnamespace")
		requested = append(requested, category+"|"+namespace)
		w.Header().Set("Content-Type", "application/json")
		switch category + "|" + namespace {
		case "Category:Mods|0":
			fmt.Fprint(w, `{"query":{"categorymembers":[{"title":"A"},{"title":"Duplicate"},{"title":"Skip"}]}}`)
		case "Category:Mods|14":
			fmt.Fprint(w, `{"query":{"categorymembers":[{"title":"Category:Sub"},{"title":"Category:Archived Mods"}]}}`)
		case "Category:Sub|0":
			fmt.Fprint(w, `{"query":{"categorymembers":[{"title":"B"},{"title":"Duplicate"}]}}`)
		case "Category:Sub|14":
			fmt.Fprint(w, `{"query":{"categorymembers":[{"title":"Category:Deep"}]}}`)
		case "Category:Deep|0":
			fmt.Fprint(w, `{"query":{"categorymembers":[{"title":"C"}]}}`)
		case "Category:Deep|14":
			fmt.Fprint(w, `{"query":{"categorymembers":[{"title":"Category:Too Deep"}]}}`)
		default:
			http.Error(w, "unexpected category "+category, http.StatusBadRequest)
		}
	}))
	defer server.Close()

	client := New(server.URL, "test", []string{"Seed"})
	client.HTTP = server.Client()
	client.RecursiveCategories = []string{"Mods"}
	client.ExcludePatterns = []string{"Skip"}

	got, err := client.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Seed", "A", "Duplicate", "B", "C"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected list:\n got %#v\nwant %#v", got, want)
	}
	for _, request := range requested {
		if strings.HasPrefix(request, "Category:Archived") || strings.HasPrefix(request, "Category:Too Deep") {
			t.Fatalf("walked a category it should have skipped: %s", request)
		}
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
