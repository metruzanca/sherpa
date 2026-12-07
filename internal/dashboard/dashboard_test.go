package dashboard

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/kb"
)

func newTestStore(t *testing.T) *kb.Store {
	t.Helper()
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestBuildDays(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	rows := []kb.RatingActivity{
		{Day: "2026-12-01", Questions: 3, Up: 2, Down: 1},
		{Day: "2026-12-03", Questions: 1},
	}
	days := buildDays(rows, start, 5)
	if len(days) != 5 {
		t.Fatalf("unexpected day count %d", len(days))
	}
	if days[0].Day != "2026-12-01" || days[0].Short != "Dec 1" {
		t.Fatalf("unexpected first day %+v", days[0])
	}
	if days[0].Questions != 3 || days[0].Up != 2 || days[0].Down != 1 {
		t.Fatalf("unexpected first day counts %+v", days[0])
	}
	if days[1].Day != "2026-12-02" || days[1].Questions != 0 || days[1].Up != 0 || days[1].Down != 0 {
		t.Fatalf("gap day was not filled %+v", days[1])
	}
	if days[2].Questions != 1 {
		t.Fatalf("unexpected third day %+v", days[2])
	}
}

func TestCharts(t *testing.T) {
	days := []dayStat{
		{Questions: 5, Up: 4, Down: 2},
		{Questions: 0},
	}
	questions := questionsChart(days)
	if len(questions.Bars) != 2 {
		t.Fatalf("unexpected question bars %d", len(questions.Bars))
	}
	if got := axisScale(5); got != 8 {
		t.Fatalf("axisScale(5) = %d, want 8", got)
	}
	ticks := axisTicks(axisScale(5))
	if len(ticks) != 5 || ticks[4].Label != "8" {
		t.Fatalf("unexpected ticks %+v", ticks)
	}
	ratings := ratingsChart(days)
	if len(ratings.Bars) != 4 {
		t.Fatalf("unexpected rating bars %d", len(ratings.Bars))
	}
	if ratings.Bars[0].Class != "bar-up" || ratings.Bars[1].Class != "bar-down" {
		t.Fatalf("unexpected rating bar classes %+v", ratings.Bars)
	}
}

func TestHandler(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	const messageID = "1578551819225800807"
	link := "https://discord.com/channels/1/2/3"
	const question = "secret question"
	const answer = "secret answer"
	if err := store.RecordAnswer(ctx, messageID, "guild", "channel", link, question, answer); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetResponseRating(ctx, messageID, "up", "user"); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(New(store).Handler())
	defer server.Close()

	res, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	for _, want := range []string{
		"Questions answered", "Helpful votes", "Not helpful votes", "Positive ratings",
		`href="/admin/"`, `/static/dashboard.css`, "Questions answered per day",
	} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("page missing %q", want)
		}
	}
	for _, banned := range []string{question, answer, messageID} {
		if strings.Contains(string(body), banned) {
			t.Fatalf("page exposed %q", banned)
		}
	}

	res, err = http.Get(server.URL + "/static/dashboard.css")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("css status = %d", res.StatusCode)
	}

	res, err = http.Get(server.URL + "/nope")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown path status = %d, want 404", res.StatusCode)
	}
}
