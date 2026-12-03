package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/kb"
)

func TestAdminListShowsInviteLink(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	invite := "https://discord.com/oauth2/authorize?client_id=123456789012345678"
	server := New(Config{
		Store:      store,
		Username:   "admin",
		Password:   "correct horse battery staple",
		SessionTTL: time.Hour,
		Runtime:    &Runtime{InviteURL: func() string { return invite }},
	})
	cookie, _ := login(t, server)

	rec := doRequest(t, server, http.MethodGet, "/admin/", nil, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), invite) {
		t.Fatal("list page does not show the invite link")
	}
}

func TestAdminStatusPage(t *testing.T) {
	server, store := newTestAdmin(t)
	cookie, _ := login(t, server)

	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:     testGuildID,
		APIKey: "sk-or-v1-key",
	}); err != nil {
		t.Fatal(err)
	}

	rec := doRequest(t, server, http.MethodGet, "/admin/status", nil, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"Knowledge base", "Recent ingestion runs", "Backups are disabled"} {
		if !strings.Contains(body, want) {
			t.Fatalf("status page missing %q", want)
		}
	}
}

func TestAdminStatusRuntime(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	connected := true
	server := New(Config{
		Store:      store,
		Username:   "admin",
		Password:   "correct horse battery staple",
		SessionTTL: time.Hour,
		Runtime: &Runtime{
			Version:   "1.2.3",
			Commit:    "abc123",
			BuildTime: "2026-12-02T00:00:00Z",
			StartedAt: time.Now().Add(-2 * time.Minute),
			Discord:   func() bool { return connected },
			Stats: func() Stats {
				return Stats{Answered: 7, Errors: 1, Denied: 2, QueueDrops: 3}
			},
		},
		Environment: Environment{BetaMode: true, VectorSearch: true, ItemsSync: true, Model: "test-model"},
	})
	cookie, _ := login(t, server)

	rec := doRequest(t, server, http.MethodGet, "/admin/status", nil, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"1.2.3", "abc123", "test-model", "Beta mode is on"} {
		if !strings.Contains(body, want) {
			t.Fatalf("status page missing %q", want)
		}
	}

	connected = false
	rec = doRequest(t, server, http.MethodGet, "/admin/status", nil, cookie)
	if !strings.Contains(rec.Body.String(), "Discord gateway is not ready") {
		t.Fatal("status page did not warn about a disconnected gateway")
	}
}

func TestAdminUsagePageAndCSV(t *testing.T) {
	server, store := newTestAdmin(t)
	cookie, csrf := login(t, server)

	if err := store.TrackUser(context.Background(), kb.User{
		ID:          "111111111111111111",
		Username:    "beta-tester",
		DisplayName: "Beta Tester",
		GuildID:     testGuildID,
	}); err != nil {
		t.Fatal(err)
	}

	rec := doRequest(t, server, http.MethodGet, "/admin/usage", nil, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("usage status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Beta Tester") || !strings.Contains(body, "111111111111111111") {
		t.Fatal("usage page does not show the tracked user")
	}

	rec = doRequest(t, server, http.MethodGet, "/admin/usage?q=nobody", nil, cookie)
	if strings.Contains(rec.Body.String(), "Beta Tester") {
		t.Fatal("search did not filter the user list")
	}

	rec = doRequest(t, server, http.MethodGet, "/admin/usage.csv", nil, cookie)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("csv status = %d, type = %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Body.String(), "beta-tester") {
		t.Fatal("CSV does not contain the user")
	}

	rec = doRequest(t, server, http.MethodPost, "/admin/users/111111111111111111/delete", url.Values{
		"csrf": {csrf},
	}, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("forget status = %d", rec.Code)
	}
	users, err := store.ListUsers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 0 {
		t.Fatalf("user was not deleted: %+v", users)
	}
}

func TestAdminTestKey(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/key" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer sk-or-v1-good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	server := New(Config{
		Store:             store,
		Username:          "admin",
		Password:          "correct horse battery staple",
		SessionTTL:        time.Hour,
		OpenRouterBaseURL: upstream.URL,
	})
	cookie, csrf := login(t, server)

	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:     testGuildID,
		APIKey: "sk-or-v1-good",
	}); err != nil {
		t.Fatal(err)
	}
	rec := doRequest(t, server, http.MethodPost, "/admin/guilds/"+testGuildID+"/test-key", url.Values{
		"csrf": {csrf},
	}, cookie)
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "msg=keyok") {
		t.Fatalf("status = %d, location = %q", rec.Code, rec.Header().Get("Location"))
	}

	rec = doRequest(t, server, http.MethodGet, "/admin/guilds/"+testGuildID+"?msg=keyok", nil, cookie)
	if !strings.Contains(rec.Body.String(), "OpenRouter accepted the stored key") {
		t.Fatal("flash message for a passing key was not shown")
	}
}

func TestAdminBackupNow(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dir := t.TempDir()
	server := New(Config{
		Store:      store,
		Username:   "admin",
		Password:   "correct horse battery staple",
		SessionTTL: time.Hour,
		BackupDir:  dir,
		BackupKeep: 2,
	})
	cookie, csrf := login(t, server)

	rec := doRequest(t, server, http.MethodPost, "/admin/backup", url.Values{
		"csrf": {csrf},
	}, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	rec = doRequest(t, server, http.MethodGet, "/admin/status?msg=backedup", nil, cookie)
	if !strings.Contains(rec.Body.String(), "Backup written") {
		t.Fatal("backup flash was not shown")
	}
	if !strings.Contains(rec.Body.String(), "sherpa-") {
		t.Fatal("backup file is not listed")
	}
}
