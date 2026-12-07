package mediawiki

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestArchivedPageReadsBanner(t *testing.T) {
	archived := `<div class="mbox noexcerpt notpageimage textSelect mbox-type-gray" id="archived">old page</div>`
	if !archivedPage(archived) {
		t.Fatal("expected the archived banner to be detected")
	}
	current := `<div class="mbox">This article covers the current system.</div>`
	if archivedPage(current) {
		t.Fatal("did not expect a current page to be archived")
	}
}

func TestSuccessorPageReadsSuccessionRow(t *testing.T) {
	page := `<th><span style="color:#E60000">Succeeded by</span></th></tr>
<tr><td><a href="/w/Damage_3.0" class="mw-redirect" title="Damage 3.0">Damage 3.0</a></td></tr>`
	if got := successorPage(page); got != "Damage 3.0" {
		t.Fatalf("successorPage = %q, want Damage 3.0", got)
	}
	if got := successorPage(`<p>Damage types are succeeded by nothing here.</p>`); got != "" {
		t.Fatalf("successorPage = %q, want empty", got)
	}
}

func TestDeprecatedListsArchivedCategory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("cmtitle"); got != "Category:Archived" {
			t.Errorf("cmtitle = %q, want Category:Archived", got)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"query":{"categorymembers":[{"title":"Damage 2.0"},{"title":"Damage 1.0"}]}}`)
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, UserAgent: "test"}
	titles, err := client.Deprecated(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Damage 2.0", "Damage 1.0"}
	if !reflect.DeepEqual(titles, want) {
		t.Fatalf("Deprecated = %#v, want %#v", titles, want)
	}
}
