package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/sherpa/internal/kb"
)

const (
	testGuildID = "123456789012345678"
	testRoleID  = "223456789012345678"
	testRoleTwo = "323456789012345678"
)

var csrfPattern = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

func newTestAdmin(t *testing.T) (*Server, *kb.Store) {
	t.Helper()
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return New(Config{
		Store:      store,
		Username:   "admin",
		Password:   "correct horse battery staple",
		SessionTTL: time.Hour,
	}), store
}

func doRequest(t *testing.T, server *Server, method, path string, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var body *strings.Reader
	if form == nil {
		body = strings.NewReader("")
	} else {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	req.RemoteAddr = "192.0.2.10:1234"
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)
	return rec
}

func login(t *testing.T, server *Server) (*http.Cookie, string) {
	t.Helper()
	rec := doRequest(t, server, http.MethodPost, "/admin/login", url.Values{
		"username": {"admin"},
		"password": {"correct horse battery staple"},
	}, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var cookie *http.Cookie
	for _, candidate := range rec.Result().Cookies() {
		if candidate.Name == sessionCookieName {
			cookie = candidate
		}
	}
	if cookie == nil {
		t.Fatal("login did not set a session cookie")
	}
	rec = doRequest(t, server, http.MethodGet, "/admin/", nil, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	match := csrfPattern.FindStringSubmatch(rec.Body.String())
	if len(match) != 2 {
		t.Fatal("cannot find csrf token")
	}
	return cookie, match[1]
}

func TestAdminDisabled(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	server := New(Config{Store: store})
	if server.Enabled() {
		t.Fatal("admin should be disabled without credentials")
	}
	rec := doRequest(t, server, http.MethodGet, "/admin/login", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestAdminRequiresLogin(t *testing.T) {
	server, _ := newTestAdmin(t)
	rec := doRequest(t, server, http.MethodGet, "/admin/", nil, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("status = %d, location = %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAdminLogin(t *testing.T) {
	server, _ := newTestAdmin(t)

	rec := doRequest(t, server, http.MethodPost, "/admin/login", url.Values{
		"username": {"admin"},
		"password": {"wrong"},
	}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad login status = %d", rec.Code)
	}

	cookie, _ := login(t, server)
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected cookie %+v", cookie)
	}
}

func TestAdminLoginRateLimit(t *testing.T) {
	server, _ := newTestAdmin(t)
	for i := 0; i < maxLoginFailures; i++ {
		rec := doRequest(t, server, http.MethodPost, "/admin/login", url.Values{
			"username": {"admin"},
			"password": {"wrong"},
		}, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d", i, rec.Code)
		}
	}
	rec := doRequest(t, server, http.MethodPost, "/admin/login", url.Values{
		"username": {"admin"},
		"password": {"correct horse battery staple"},
	}, nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rec.Code)
	}
}

func TestAdminCreateGuild(t *testing.T) {
	server, store := newTestAdmin(t)
	cookie, csrf := login(t, server)

	rec := doRequest(t, server, http.MethodPost, "/admin/guilds", url.Values{
		"csrf":     {csrf},
		"guild_id": {testGuildID},
		"name":     {"Test Server"},
		"key":      {"sk-or-v1-supersecretvalue"},
		"roles":    {testRoleID + ", " + testRoleTwo},
	}, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create status = %d, body = %s", rec.Code, rec.Body.String())
	}
	guild, ok, err := store.Guild(context.Background(), testGuildID)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || guild.Name != "Test Server" {
		t.Fatalf("unexpected guild %+v ok=%t", guild, ok)
	}
	if len(guild.AllowedRoles) != 2 {
		t.Fatalf("unexpected roles %v", guild.AllowedRoles)
	}

	rec = doRequest(t, server, http.MethodGet, "/admin/", nil, cookie)
	body := rec.Body.String()
	if strings.Contains(body, "sk-or-v1-supersecretvalue") {
		t.Fatal("list page contains the full key")
	}
	if !strings.Contains(body, "sk-or-...alue") {
		t.Fatalf("list page does not show the masked key: %s", body)
	}
	if !strings.Contains(body, testRoleID) {
		t.Fatal("list page does not show the role ids")
	}
}

func TestAdminUpdateKeepsAndRotatesKey(t *testing.T) {
	server, store := newTestAdmin(t)
	cookie, csrf := login(t, server)

	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:           testGuildID,
		Name:         "Old",
		APIKey:       "sk-or-v1-original",
		AllowedRoles: []string{testRoleID},
	}); err != nil {
		t.Fatal(err)
	}

	rec := doRequest(t, server, http.MethodPost, "/admin/guilds/"+testGuildID, url.Values{
		"csrf":  {csrf},
		"name":  {"New"},
		"key":   {""},
		"roles": {testRoleTwo},
	}, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("update status = %d, body = %s", rec.Code, rec.Body.String())
	}
	guild, _, err := store.Guild(context.Background(), testGuildID)
	if err != nil {
		t.Fatal(err)
	}
	if guild.APIKey != "sk-or-v1-original" {
		t.Fatalf("key should not change: %q", guild.APIKey)
	}
	if guild.Name != "New" || len(guild.AllowedRoles) != 1 || guild.AllowedRoles[0] != testRoleTwo {
		t.Fatalf("unexpected guild %+v", guild)
	}

	rec = doRequest(t, server, http.MethodPost, "/admin/guilds/"+testGuildID, url.Values{
		"csrf":  {csrf},
		"name":  {"New"},
		"key":   {"sk-or-v1-rotated"},
		"roles": {testRoleTwo},
	}, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("rotate status = %d, body = %s", rec.Code, rec.Body.String())
	}
	guild, _, err = store.Guild(context.Background(), testGuildID)
	if err != nil {
		t.Fatal(err)
	}
	if guild.APIKey != "sk-or-v1-rotated" {
		t.Fatalf("key was not rotated: %q", guild.APIKey)
	}
}

func TestAdminRejectsBadInput(t *testing.T) {
	server, store := newTestAdmin(t)
	cookie, csrf := login(t, server)

	rec := doRequest(t, server, http.MethodPost, "/admin/guilds", url.Values{
		"csrf":     {csrf},
		"guild_id": {testGuildID},
		"key":      {"sk-or-v1-key"},
		"roles":    {"not-a-role"},
	}, cookie)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if _, ok, err := store.Guild(context.Background(), testGuildID); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("invalid guild should not be saved")
	}

	rec = doRequest(t, server, http.MethodPost, "/admin/guilds", url.Values{
		"csrf":     {csrf},
		"guild_id": {"123"},
		"key":      {"sk-or-v1-key"},
	}, cookie)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestAdminCSRF(t *testing.T) {
	server, _ := newTestAdmin(t)
	cookie, _ := login(t, server)

	rec := doRequest(t, server, http.MethodPost, "/admin/guilds", url.Values{
		"guild_id": {testGuildID},
		"key":      {"sk-or-v1-key"},
	}, cookie)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestAdminDelete(t *testing.T) {
	server, store := newTestAdmin(t)
	cookie, csrf := login(t, server)

	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:     testGuildID,
		APIKey: "sk-or-v1-key",
	}); err != nil {
		t.Fatal(err)
	}

	rec := doRequest(t, server, http.MethodGet, "/admin/guilds/"+testGuildID+"/delete", nil, cookie)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Remove guild") {
		t.Fatalf("confirm status = %d", rec.Code)
	}

	rec = doRequest(t, server, http.MethodPost, "/admin/guilds/"+testGuildID+"/delete", url.Values{
		"csrf": {csrf},
	}, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("delete status = %d", rec.Code)
	}
	if _, ok, err := store.Guild(context.Background(), testGuildID); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("guild was not removed")
	}
}

func TestAdminLogout(t *testing.T) {
	server, _ := newTestAdmin(t)
	cookie, csrf := login(t, server)

	rec := doRequest(t, server, http.MethodPost, "/admin/logout", url.Values{
		"csrf": {csrf},
	}, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d", rec.Code)
	}
	var cleared bool
	for _, candidate := range rec.Result().Cookies() {
		if candidate.Name == sessionCookieName && candidate.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("logout did not clear the session cookie")
	}
}

func TestAdminSecurityHeaders(t *testing.T) {
	server, _ := newTestAdmin(t)
	rec := doRequest(t, server, http.MethodGet, "/admin/login", nil, nil)
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("missing CSP header")
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("missing frame header")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing cache header")
	}
}

func TestAdminTamperedSession(t *testing.T) {
	server, _ := newTestAdmin(t)
	cookie := &http.Cookie{Name: sessionCookieName, Value: "tampered.value"}
	rec := doRequest(t, server, http.MethodGet, "/admin/", nil, cookie)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want redirect", rec.Code)
	}
}

func TestAdminEditFormMasksKey(t *testing.T) {
	server, store := newTestAdmin(t)
	cookie, _ := login(t, server)
	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:           testGuildID,
		Name:         "Test",
		APIKey:       "sk-or-v1-supersecretvalue",
		AllowedRoles: []string{testRoleID},
	}); err != nil {
		t.Fatal(err)
	}
	rec := doRequest(t, server, http.MethodGet, "/admin/guilds/"+testGuildID, nil, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "sk-or-v1-supersecretvalue") {
		t.Fatal("edit form contains the full key")
	}
	if !strings.Contains(body, "sk-or-...alue") {
		t.Fatal("edit form does not show the masked key")
	}
}
