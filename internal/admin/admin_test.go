package admin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/metruzanca/gothic"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/settings"
)

const (
	testGuildID = "123456789012345678"
	testRoleID  = "223456789012345678"
	testRoleTwo = "323456789012345678"
	testUserID  = "423456789012345678"
	testUserTwo = "523456789012345678"
)

var csrfPattern = regexp.MustCompile(`name="csrf_token"[^>]*value="([^"]+)"`)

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

type adminClient struct {
	t      *testing.T
	base   string
	client *http.Client
	csrf   string
}

func newClient(t *testing.T, server *Server) *adminClient {
	t.Helper()
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &adminClient{
		t:    t,
		base: ts.URL,
		client: &http.Client{
			Jar: jar,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *adminClient) get(path string) (*http.Response, string) {
	c.t.Helper()
	res, err := c.client.Get(c.base + path)
	if err != nil {
		c.t.Fatalf("GET %s: %v", path, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatalf("read GET %s: %v", path, err)
	}
	return res, string(body)
}

func (c *adminClient) postForm(path string, values url.Values) (*http.Response, string) {
	c.t.Helper()
	res, err := c.client.PostForm(c.base+path, values)
	if err != nil {
		c.t.Fatalf("POST %s: %v", path, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatalf("read POST %s: %v", path, err)
	}
	return res, string(body)
}

func csrfToken(t *testing.T, body string) string {
	t.Helper()
	match := csrfPattern.FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("cannot find csrf token in page:\n%s", body)
	}
	return match[1]
}

func (c *adminClient) login() {
	c.t.Helper()
	_, body := c.get("/admin/login")
	c.csrf = csrfToken(c.t, body)
	res, _ := c.postForm("/admin/login", url.Values{
		"csrf_token": {c.csrf},
		"username":   {"admin"},
		"password":   {"correct horse battery staple"},
	})
	if res.StatusCode != http.StatusSeeOther {
		c.t.Fatalf("login status = %d, want 303", res.StatusCode)
	}
	c.csrf = ""
	res, body = c.get("/admin/")
	if res.StatusCode != http.StatusOK {
		c.t.Fatalf("list status = %d, body = %s", res.StatusCode, body)
	}
	c.csrf = csrfToken(c.t, body)
}

func (c *adminClient) callRaw(name string, args []any, csrf string) (json.RawMessage, int, string) {
	c.t.Helper()
	if args == nil {
		args = []any{}
	}
	payload, err := json.Marshal(map[string]any{"args": args})
	if err != nil {
		c.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, c.base+"/admin/_gothic/rpc/"+name, strings.NewReader(string(payload)))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if csrf != "" {
		req.Header.Set("X-Gothic-Csrf", csrf)
	}
	res, err := c.client.Do(req)
	if err != nil {
		c.t.Fatalf("RPC %s: %v", name, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatalf("read RPC %s: %v", name, err)
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		if res.StatusCode >= 400 {
			return nil, res.StatusCode, strings.TrimSpace(string(body))
		}
		c.t.Fatalf("decode RPC %s: %v\n%s", name, err, body)
	}
	if envelope.Error != nil {
		return nil, res.StatusCode, envelope.Error.Message
	}
	return envelope.Result, res.StatusCode, ""
}

func (c *adminClient) call(name string, args ...any) (json.RawMessage, int, string) {
	c.t.Helper()
	return c.callRaw(name, args, c.csrf)
}

func decode[T any](t *testing.T, data json.RawMessage) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("decode result: %v\n%s", err, data)
	}
	return value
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
	client := newClient(t, server)
	res, _ := client.get("/admin/login")
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", res.StatusCode)
	}
}

func TestAdminRequiresLogin(t *testing.T) {
	server, _ := newTestAdmin(t)
	client := newClient(t, server)
	res, _ := client.get("/admin/")
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", res.StatusCode)
	}
	if location := res.Header.Get("Location"); location != "/admin/login" {
		t.Fatalf("location = %q", location)
	}
}

func TestAdminLogin(t *testing.T) {
	server, _ := newTestAdmin(t)
	client := newClient(t, server)

	_, body := client.get("/admin/login")
	token := csrfToken(t, body)
	res, _ := client.postForm("/admin/login", url.Values{
		"csrf_token": {token},
		"username":   {"admin"},
		"password":   {"wrong"},
	})
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad login status = %d, want 401", res.StatusCode)
	}

	res, _ = client.postForm("/admin/login", url.Values{
		"csrf_token": {token},
		"username":   {"admin"},
		"password":   {"correct horse battery staple"},
	})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("login status = %d, want 303", res.StatusCode)
	}
	var sessionCookie *http.Cookie
	for _, cookie := range res.Cookies() {
		if cookie.Name == sessionCookieName {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil {
		t.Fatal("login did not set a session cookie")
	}
	if !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected cookie %+v", sessionCookie)
	}
}

func TestAdminLoginRateLimit(t *testing.T) {
	server, _ := newTestAdmin(t)
	client := newClient(t, server)
	_, body := client.get("/admin/login")
	token := csrfToken(t, body)
	for i := 0; i < maxLoginFailures; i++ {
		res, _ := client.postForm("/admin/login", url.Values{
			"csrf_token": {token},
			"username":   {"admin"},
			"password":   {"wrong"},
		})
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d", i, res.StatusCode)
		}
	}
	res, _ := client.postForm("/admin/login", url.Values{
		"csrf_token": {token},
		"username":   {"admin"},
		"password":   {"correct horse battery staple"},
	})
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", res.StatusCode)
	}
}

func TestAdminCSRF(t *testing.T) {
	server, _ := newTestAdmin(t)
	client := newClient(t, server)
	client.login()

	res, _ := client.postForm("/admin/login", url.Values{
		"username": {"admin"},
		"password": {"correct horse battery staple"},
	})
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("login without csrf = %d, want 403", res.StatusCode)
	}

	_, status, message := client.callRaw("LoadUsage", []any{""}, "")
	if status != http.StatusForbidden {
		t.Fatalf("rpc without csrf = %d (%s), want 403", status, message)
	}
}

func TestAdminLogout(t *testing.T) {
	server, _ := newTestAdmin(t)
	client := newClient(t, server)
	client.login()

	res, _ := client.postForm("/admin/logout", url.Values{"csrf_token": {client.csrf}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout status = %d, want 303", res.StatusCode)
	}
	res, _ = client.get("/admin/")
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("list after logout = %d, want 303", res.StatusCode)
	}
}

func TestAdminTamperedSession(t *testing.T) {
	server, _ := newTestAdmin(t)
	client := newClient(t, server)
	req, err := http.NewRequest(http.MethodGet, client.base+"/admin/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "tampered"})
	res, err := client.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", res.StatusCode)
	}
}

func TestAdminSecurityHeaders(t *testing.T) {
	server, _ := newTestAdmin(t)
	client := newClient(t, server)
	res, _ := client.get("/admin/login")
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("cache-control = %q", got)
	}
	if got := res.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("x-frame-options = %q", got)
	}
	csp := res.Header.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "script-src 'self' 'unsafe-inline'", "connect-src 'self'", "form-action 'self'"} {
		if !strings.Contains(csp, want) {
			t.Fatalf("csp missing %q: %s", want, csp)
		}
	}
}

func TestAdminListShowsInviteLink(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	invite := "https://discord.com/oauth2/authorize?client_id=123456789012345678"
	userInstall := "https://discord.com/oauth2/authorize?client_id=123456789012345678&integration_type=1&scope=applications.commands"
	server := New(Config{
		Store:      store,
		Username:   "admin",
		Password:   "correct horse battery staple",
		SessionTTL: time.Hour,
		Runtime: &Runtime{
			InviteURL:      func() string { return invite },
			UserInstallURL: func() string { return userInstall },
		},
	})
	client := newClient(t, server)
	client.login()

	_, body := client.get("/admin/")
	if !strings.Contains(body, invite) {
		t.Fatal("list page does not show the invite link")
	}
	if !strings.Contains(body, strings.ReplaceAll(userInstall, "&", "&amp;")) {
		t.Fatal("list page does not show the user install link")
	}
}

func TestAdminCreateGuild(t *testing.T) {
	server, store := newTestAdmin(t)
	client := newClient(t, server)
	client.login()

	result, status, message := client.call("SaveGuild", GuildInput{
		IsNew:     true,
		ID:        testGuildID,
		Name:      "Test Server",
		Key:       "sk-or-v1-supersecretvalue",
		RolesText: testRoleID + ", " + testRoleTwo,
	})
	if status != http.StatusOK {
		t.Fatalf("save status = %d (%s)", status, message)
	}
	saved := decode[GuildSaveResult](t, result)
	if !saved.Created || saved.GuildID != testGuildID {
		t.Fatalf("unexpected result %+v", saved)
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

	_, body := client.get("/admin/")
	if strings.Contains(body, "sk-or-v1-supersecretvalue") {
		t.Fatal("list page contains the full key")
	}
	if !strings.Contains(body, "sk-or-...alue") {
		t.Fatalf("list page does not show the masked key:\n%s", body)
	}
	if !strings.Contains(body, testRoleID) {
		t.Fatal("list page does not show the role ids")
	}
}

func TestAdminUpdateKeepsAndRotatesKey(t *testing.T) {
	server, store := newTestAdmin(t)
	client := newClient(t, server)
	client.login()

	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:           testGuildID,
		Name:         "Old",
		APIKey:       "sk-or-v1-original",
		AllowedRoles: []string{testRoleID},
	}); err != nil {
		t.Fatal(err)
	}

	_, status, message := client.call("SaveGuild", GuildInput{
		ID:        testGuildID,
		Name:      "New",
		RolesText: testRoleTwo,
	})
	if status != http.StatusOK {
		t.Fatalf("update status = %d (%s)", status, message)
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

	_, status, message = client.call("SaveGuild", GuildInput{
		ID:        testGuildID,
		Name:      "New",
		Key:       "sk-or-v1-rotated",
		RolesText: testRoleTwo,
	})
	if status != http.StatusOK {
		t.Fatalf("rotate status = %d (%s)", status, message)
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
	client := newClient(t, server)
	client.login()

	_, status, _ := client.call("SaveGuild", GuildInput{
		IsNew:     true,
		ID:        testGuildID,
		Key:       "sk-or-v1-key",
		RolesText: "not-a-role",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", status)
	}
	if _, ok, err := store.Guild(context.Background(), testGuildID); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("invalid guild should not be saved")
	}

	_, status, _ = client.call("SaveGuild", GuildInput{
		IsNew: true,
		ID:    "not-a-guild",
		Key:   "sk-or-v1-key",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("bad id status = %d, want 400", status)
	}
}

func TestAdminDelete(t *testing.T) {
	server, store := newTestAdmin(t)
	client := newClient(t, server)
	client.login()

	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:     testGuildID,
		APIKey: "sk-or-v1-key",
	}); err != nil {
		t.Fatal(err)
	}
	_, status, message := client.call("DeleteGuild", testGuildID)
	if status != http.StatusOK {
		t.Fatalf("delete status = %d (%s)", status, message)
	}
	if _, ok, err := store.Guild(context.Background(), testGuildID); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("guild was not deleted")
	}
}

func TestAdminTestKey(t *testing.T) {
	var status int
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	defer fake.Close()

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
		OpenRouterBaseURL: fake.URL,
	})
	client := newClient(t, server)
	client.login()
	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:     testGuildID,
		APIKey: "sk-or-v1-key",
	}); err != nil {
		t.Fatal(err)
	}

	status = http.StatusOK
	result, code, message := client.call("TestGuildKey", testGuildID)
	if code != http.StatusOK {
		t.Fatalf("test key status = %d (%s)", code, message)
	}
	checked := decode[KeyTestResult](t, result)
	if checked.Kind != "ok" {
		t.Fatalf("unexpected result %+v", checked)
	}

	status = http.StatusUnauthorized
	result, code, message = client.call("TestGuildKey", testGuildID)
	if code != http.StatusOK {
		t.Fatalf("test key status = %d (%s)", code, message)
	}
	checked = decode[KeyTestResult](t, result)
	if checked.Kind != "bad" {
		t.Fatalf("unexpected result %+v", checked)
	}
}

func TestAdminBackupNow(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	backupDir := t.TempDir()
	server := New(Config{
		Store:      store,
		Username:   "admin",
		Password:   "correct horse battery staple",
		SessionTTL: time.Hour,
		BackupDir:  backupDir,
		BackupKeep: 2,
	})
	client := newClient(t, server)
	client.login()

	result, status, message := client.call("BackupNow")
	if status != http.StatusOK {
		t.Fatalf("backup status = %d (%s)", status, message)
	}
	model := decode[StatusModel](t, result)
	if !model.HasBackup {
		t.Fatalf("backup result has no backup: %+v", model)
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("backup directory is empty")
	}
}

func TestAdminStatusPage(t *testing.T) {
	server, store := newTestAdmin(t)
	client := newClient(t, server)
	client.login()

	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:     testGuildID,
		APIKey: "sk-or-v1-key",
	}); err != nil {
		t.Fatal(err)
	}
	_, body := client.get("/admin/status")
	for _, want := range []string{"Knowledge base", "Recent ingestion runs", "Backups are disabled"} {
		if !strings.Contains(body, want) {
			t.Fatalf("status page missing %q:\n%s", want, body)
		}
	}
}

func TestAdminStatusRuntime(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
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
			Discord:   func() bool { return true },
			Stats:     func() Stats { return Stats{Answered: 7, Errors: 2, Denied: 1, QueueDrops: 0} },
		},
	})
	client := newClient(t, server)
	client.login()

	_, body := client.get("/admin/status")
	for _, want := range []string{"1.2.3", "abc123", "Ready", "since restart"} {
		if !strings.Contains(body, want) {
			t.Fatalf("status page missing %q:\n%s", want, body)
		}
	}
}

func TestAdminUsagePageAndCSV(t *testing.T) {
	server, store := newTestAdmin(t)
	client := newClient(t, server)
	client.login()

	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:     testGuildID,
		Name:   "Test Server",
		APIKey: "sk-or-v1-key",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.TrackUser(context.Background(), kb.User{
		ID:          testUserID,
		Username:    "ada",
		DisplayName: "Ada Lovelace",
		GuildID:     testGuildID,
	}); err != nil {
		t.Fatal(err)
	}

	_, body := client.get("/admin/usage")
	for _, want := range []string{"Ada Lovelace", testUserID, "Test Server", "Download CSV"} {
		if !strings.Contains(body, want) {
			t.Fatalf("usage page missing %q:\n%s", want, body)
		}
	}

	res, csvBody := client.get("/admin/usage.csv")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("csv status = %d", res.StatusCode)
	}
	if !strings.Contains(csvBody, "user_id,username") || !strings.Contains(csvBody, testUserID) {
		t.Fatalf("unexpected csv:\n%s", csvBody)
	}
}

func TestAdminUsageProcedures(t *testing.T) {
	server, store := newTestAdmin(t)
	client := newClient(t, server)
	client.login()

	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:     testGuildID,
		Name:   "Test Server",
		APIKey: "sk-or-v1-key",
	}); err != nil {
		t.Fatal(err)
	}
	for _, user := range []kb.User{
		{ID: testUserID, Username: "ada", DisplayName: "Ada Lovelace", GuildID: testGuildID},
		{ID: testUserTwo, Username: "grace", DisplayName: "Grace Hopper", GuildID: testGuildID},
	} {
		if err := store.TrackUser(context.Background(), user); err != nil {
			t.Fatal(err)
		}
	}

	result, status, message := client.call("LoadUsage", "ada")
	if status != http.StatusOK {
		t.Fatalf("load usage status = %d (%s)", status, message)
	}
	model := decode[UsageModel](t, result)
	if model.TotalUsers != 2 || len(model.Users) != 1 || model.Users[0].ID != testUserID {
		t.Fatalf("unexpected filtered usage %+v", model)
	}

	result, status, message = client.call("ForgetUser", testUserID, "")
	if status != http.StatusOK {
		t.Fatalf("forget status = %d (%s)", status, message)
	}
	model = decode[UsageModel](t, result)
	if model.TotalUsers != 1 || len(model.Users) != 1 || model.Users[0].ID != testUserTwo {
		t.Fatalf("unexpected usage after forget %+v", model)
	}
	if model.Message != "User record deleted." {
		t.Fatalf("unexpected message %q", model.Message)
	}
	users, err := store.ListUsers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range users {
		if user.ID == testUserID {
			t.Fatal("user was not deleted")
		}
	}
}

func TestAdminEditFormMasksKey(t *testing.T) {
	server, store := newTestAdmin(t)
	client := newClient(t, server)
	client.login()

	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:           testGuildID,
		Name:         "Test Server",
		APIKey:       "sk-or-v1-supersecretvalue",
		AllowedRoles: []string{testRoleID},
	}); err != nil {
		t.Fatal(err)
	}
	_, body := client.get("/admin/guilds/" + testGuildID)
	if strings.Contains(body, "sk-or-v1-supersecretvalue") {
		t.Fatal("edit form contains the full key")
	}
	if !strings.Contains(body, "sk-or-...alue") {
		t.Fatalf("edit form does not show the masked key:\n%s", body)
	}
	if !strings.Contains(body, testRoleID) {
		t.Fatal("edit form does not show the role ids")
	}
}

func TestAdminModuleServed(t *testing.T) {
	server, _ := newTestAdmin(t)
	client := newClient(t, server)
	res, body := client.get("/admin" + gothic.ModuleURL("/_gothic/modules/app_gothic.js"))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("module status = %d", res.StatusCode)
	}
	if !strings.Contains(body, "SaveGuild") {
		t.Fatal("generated module does not mention SaveGuild")
	}
}

func TestAdminRatingsPage(t *testing.T) {
	server, store := newTestAdmin(t)
	client := newClient(t, server)
	client.login()

	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:     testGuildID,
		Name:   "Test Server",
		APIKey: "sk-or-v1-key",
	}); err != nil {
		t.Fatal(err)
	}
	channelID := "1578101939080536217"
	upID := "1578551819225800807"
	downID := "1578551819225800808"
	upLink := "https://discord.com/channels/" + testGuildID + "/" + channelID + "/" + upID
	downLink := "https://discord.com/channels/" + testGuildID + "/" + channelID + "/" + downID
	texts := map[string]string{
		upID:   "Use Serration and Split Chamber first.",
		downID: "This answer missed the point.",
	}
	questions := map[string]string{
		upID:   "What mods should I put on my rifle first?",
		downID: "Why does my build not work?",
	}
	for _, messageID := range []string{upID, downID} {
		link := "https://discord.com/channels/" + testGuildID + "/" + channelID + "/" + messageID
		if err := store.RecordAnswer(context.Background(), messageID, testGuildID, channelID, link, questions[messageID], texts[messageID]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.SetResponseRating(context.Background(), upID, "up", testUserID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetResponseRating(context.Background(), downID, "down", testUserTwo); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSuggestion(context.Background(), kb.AnswerSuggestion{
		MessageID:  downID,
		GuildID:    testGuildID,
		ChannelID:  channelID,
		UserID:     testUserID,
		UserName:   "tester",
		Question:   questions[downID],
		Answer:     texts[downID],
		Suggestion: "It should mention Galvanized Chamber.",
	}); err != nil {
		t.Fatal(err)
	}

	_, body := client.get("/admin/ratings")
	for _, want := range []string{
		"Helpful", "Not helpful", "Rated messages", "Test Server", upLink, downLink,
		"What mods should I put on my rifle first?", "Why does my build not work?",
		"Use Serration and Split Chamber first.", "This answer missed the point.",
		"Suggested answers", "It should mention Galvanized Chamber.", "tester",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("ratings page missing %q:\n%s", want, body)
		}
	}

	result, status, message := client.call("ResolveRating", upID)
	if status != http.StatusOK {
		t.Fatalf("dismiss rating status = %d (%s)", status, message)
	}
	model := decode[RatingsModel](t, result)
	if model.Message != "Rating dismissed." {
		t.Fatalf("unexpected message %q", model.Message)
	}
	if len(model.Ratings) != 1 || model.Ratings[0].MessageID != downID {
		t.Fatalf("unexpected ratings after dismiss %+v", model.Ratings)
	}

	_, body = client.get("/admin/ratings")
	if strings.Contains(body, upLink) {
		t.Fatal("dismissed rating is still listed")
	}
	if !strings.Contains(body, downLink) {
		t.Fatal("open rating disappeared")
	}
}

func TestAdminMemoryPage(t *testing.T) {
	server, store := newTestAdmin(t)
	client := newClient(t, server)
	client.login()

	if err := store.UpsertGuild(context.Background(), kb.Guild{
		ID:     testGuildID,
		Name:   "Test Server",
		APIKey: "sk-or-v1-key",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.TrackUser(context.Background(), kb.User{
		ID:          testUserID,
		Username:    "tester",
		DisplayName: "Tester",
		GuildID:     testGuildID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RememberFact(context.Background(), testUserID, "mains Mesa", kb.MemoryLimits{}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RememberFact(context.Background(), testUserID, "plays on PS5", kb.MemoryLimits{}); err != nil {
		t.Fatal(err)
	}

	_, body := client.get("/admin/memory")
	for _, want := range []string{
		"Memory", "Tester", "Test Server", "mains Mesa", "plays on PS5",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("memory page missing %q:\n%s", want, body)
		}
	}

	result, status, message := client.call("ForgetMemoryFact", testUserID, "mains Mesa")
	if status != http.StatusOK {
		t.Fatalf("forget memory status = %d (%s)", status, message)
	}
	model := decode[MemoryModel](t, result)
	if model.Message != "Memory deleted." {
		t.Fatalf("unexpected message %q", model.Message)
	}
	if len(model.Users) != 1 || len(model.Users[0].Facts) != 1 || model.Users[0].Facts[0].Fact != "plays on PS5" {
		t.Fatalf("unexpected memory after forget %+v", model.Users)
	}
	facts, err := store.UserFacts(context.Background(), testUserID, 10, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 || facts[0] != "plays on PS5" {
		t.Fatalf("unexpected stored facts %v", facts)
	}
}

func TestAdminIngestSettings(t *testing.T) {
	store, err := kb.Open(filepath.Join(t.TempDir(), "test.db"), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	defaults := settings.Ingest{
		Enabled:      true,
		BusyMinutes:  1440,
		QuietMinutes: 1440,
		BusyPages:    5,
		QuietCycles:  3,
		RefreshHours: 24,
		MaxPerCycle:  100,
		MinBytes:     500,
		LookbackDays: 7,
	}
	cfg := settings.New(defaults, store)
	statuses := settings.NewStatusStore()
	server := New(Config{
		Store:      store,
		Username:   "admin",
		Password:   "correct horse battery staple",
		SessionTTL: time.Hour,
		Settings:   cfg,
		Ingest:     statuses,
	})
	client := newClient(t, server)
	client.login()

	res, body := client.get("/admin/ingest")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("ingest page status = %d", res.StatusCode)
	}
	for _, want := range []string{"Ingestion", "Busy interval", "Check now"} {
		if !strings.Contains(body, want) {
			t.Fatalf("ingest page missing %q", want)
		}
	}

	input := IngestSettingsInput{
		Enabled:      true,
		BusyMinutes:  60,
		QuietMinutes: 60,
		BusyPages:    5,
		QuietCycles:  3,
		RefreshHours: 24,
		MaxPerCycle:  100,
		MinBytes:     500,
		LookbackDays: 7,
	}
	result, code, message := client.call("SaveIngestSettings", input)
	if code != http.StatusOK {
		t.Fatalf("save status = %d (%s)", code, message)
	}
	model := decode[IngestSettingsModel](t, result)
	if model.BusyMinutes != 60 || model.Message == "" {
		t.Fatalf("unexpected saved model %+v", model)
	}
	if cfg.Current().BusyMinutes != 60 {
		t.Fatalf("settings store not updated: %+v", cfg.Current())
	}

	result, code, message = client.call("ResetIngestSettings")
	if code != http.StatusOK {
		t.Fatalf("reset status = %d (%s)", code, message)
	}
	_ = decode[IngestSettingsModel](t, result)
	if cfg.Current() != defaults {
		t.Fatalf("reset did not revert: %+v", cfg.Current())
	}

	_, code, message = client.call("TriggerIngest", "change")
	if code != http.StatusOK {
		t.Fatalf("trigger status = %d (%s)", code, message)
	}
	select {
	case <-statuses.ChangeTrigger():
	default:
		t.Fatal("trigger did not queue a change cycle")
	}
}
