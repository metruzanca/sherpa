package mediawiki

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLeadContentReturnsTemplatesAndMisses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("prop"); got != "revisions" {
			t.Errorf("prop = %q", got)
		}
		if got := r.URL.Query().Get("rvsection"); got != "0" {
			t.Errorf("rvsection = %q", got)
		}
		titles := strings.Split(r.URL.Query().Get("titles"), "|")
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"query":{"pages":[`)
		for i, title := range titles {
			if i > 0 {
				fmt.Fprint(w, ",")
			}
			switch title {
			case "Caustic Ruinate":
				fmt.Fprintf(w, `{"title":%q,"revisions":[{"slots":{"main":{"content":%q}}}]}`, title, "{{ModBox}} is a mod.")
			case "Kinbound Hornet Strike":
				fmt.Fprintf(w, `{"title":%q,"revisions":[{"slots":{"main":{"content":%q}}}]}`, title, "{{ModBox|}} is a mod.")
			default:
				fmt.Fprintf(w, `{"title":%q,"missing":true}`, title)
			}
		}
		fmt.Fprint(w, `]}}`)
	}))
	defer server.Close()

	client := New(server.URL, "test", nil)
	client.HTTP = server.Client()
	leads, err := client.LeadContent(context.Background(), []string{"Caustic Ruinate", "Kinbound Hornet Strike", "Missing"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(leads["Caustic Ruinate"], "ModBox") {
		t.Fatalf("caustic lead = %q", leads["Caustic Ruinate"])
	}
	if !strings.Contains(leads["Kinbound Hornet Strike"], "ModBox") {
		t.Fatalf("kinbound lead = %q", leads["Kinbound Hornet Strike"])
	}
	if _, ok := leads["Missing"]; ok {
		t.Fatal("missing page returned lead content")
	}
}
