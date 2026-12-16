// Package admin serves the guild admin UI.
package admin

// The generator runs with an explicit version. Its LSP dependency pulls a
// newer charmbracelet/x/ansi than the bot uses, so it must not enter this
// module graph. Keep the version in sync with go.mod.
//go:generate go run github.com/metruzanca/gothic/cmd/gothic generate .

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/cathedral"
	"github.com/metruzanca/gothic"
	"github.com/metruzanca/gothic/route"
	"github.com/metruzanca/sherpa/internal/kb"
	"github.com/metruzanca/sherpa/internal/settings"
)

//go:embed static/admin.css
var adminCSS []byte

const (
	defaultSessionTTL = 12 * time.Hour
	loginWindow       = 15 * time.Minute
	maxLoginFailures  = 5
	maxFormBytes      = 64 << 10
)

// Stats is a point-in-time snapshot of bot counters.
type Stats struct {
	Answered   uint64
	Errors     uint64
	Denied     uint64
	QueueDrops uint64
}

// Runtime describes the running process for the status page.
type Runtime struct {
	Version        string
	Commit         string
	BuildTime      string
	StartedAt      time.Time
	Discord        func() bool
	InviteURL      func() string
	UserInstallURL func() string
	Stats          func() Stats
}

// Environment is the read-only configuration shown on the status page.
type Environment struct {
	BetaMode       bool
	VectorSearch   bool
	ItemsSync      bool
	Model          string
	EmbeddingModel string
}

// Config controls the admin UI.
type Config struct {
	Store             *kb.Store
	Username          string
	Password          string
	SessionTTL        time.Duration
	BackupDir         string
	BackupKeep        int
	OpenRouterBaseURL string
	Settings          *settings.Store
	Ingest            *settings.StatusStore
	Runtime           *Runtime
	Environment       Environment
}

// Server serves the admin pages.
type Server struct {
	store         *kb.Store
	username      string
	password      string
	ttl           time.Duration
	backupDir     string
	backupKeep    int
	openRouterURL string
	settings      *settings.Store
	ingest        *settings.StatusStore
	runtime       *Runtime
	environment   Environment
	doc           gothic.Document
	handler       http.Handler
	limiter       *loginLimiter
}

type serverContextKey struct{}

func withServer(ctx context.Context, s *Server) context.Context {
	return context.WithValue(ctx, serverContextKey{}, s)
}

func serverFromContext(ctx context.Context) *Server {
	s, _ := ctx.Value(serverContextKey{}).(*Server)
	return s
}

// New creates an admin server.
func New(cfg Config) *Server {
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = defaultSessionTTL
	}
	baseURL := strings.TrimSpace(cfg.OpenRouterBaseURL)
	if baseURL == "" {
		baseURL = "https://openrouter.ai/api/v1"
	}
	server := &Server{
		store:         cfg.Store,
		username:      strings.TrimSpace(cfg.Username),
		password:      cfg.Password,
		ttl:           cfg.SessionTTL,
		backupDir:     strings.TrimSpace(cfg.BackupDir),
		backupKeep:    cfg.BackupKeep,
		openRouterURL: strings.TrimRight(baseURL, "/"),
		settings:      cfg.Settings,
		ingest:        cfg.Ingest,
		runtime:       cfg.Runtime,
		environment:   cfg.Environment,
		limiter:       newLoginLimiter(),
	}
	server.doc = gothic.Document{
		Title:       "Sherpa Admin",
		Description: "Sherpa guild administration.",
		SiteName:    "Sherpa Admin",
		Styles:      []string{adminCSSHref()},
	}
	if !server.Enabled() {
		server.handler = http.NotFoundHandler()
		return server
	}
	server.setup()
	return server
}

func (s *Server) setup() {
	root := cathedral.NewServer(
		cathedral.WithoutDefaultMiddleware(),
		cathedral.WithCSRF(cathedral.WithCSRFSecret(s.csrfKey())),
		cathedral.WithMaxBodyBytes(maxFormBytes),
	)
	admin := root.Scope("/admin")
	admin.Use(s.contextMiddleware)
	admin.Use(s.authMiddleware)
	RegisterProcedures(admin, procedures{server: s})
	RegisterComponentLoaders(admin)
	admin.Asset("/static/admin.css", adminCSS)
	admin.Get("/login", s.handleLoginForm)
	admin.Post("/login", s.handleLogin)
	admin.Post("/logout", s.handleLogout)
	admin.Get("/usage.csv", s.handleUsageCSV)
	admin.MountApp("/", gothic.NewAppFunc(s.newModel), gothic.WithDocument(s.doc))
	s.handler = root
}

// Enabled reports whether credentials and a store are configured.
func (s *Server) Enabled() bool {
	return s != nil && s.store != nil && s.username != "" && s.password != ""
}

// Handler returns the HTTP handler. Mount it at /admin/.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy",
			"default-src 'none'; script-src 'self' 'unsafe-inline'; connect-src 'self'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if isHTTPS(r) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		if r.Method == http.MethodPost && !strings.HasPrefix(r.URL.Path, "/admin/_gothic/") {
			r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
		}
		s.handler.ServeHTTP(w, r)
	})
}

func adminCSSHref() string {
	sum := sha256.Sum256(adminCSS)
	return "/admin/static/admin.css?v=" + hex.EncodeToString(sum[:6])
}

func (s *Server) csrfKey() []byte {
	sum := sha256.Sum256([]byte("sherpa-admin-csrf-v1|" + s.password))
	return sum[:]
}

func (s *Server) contextMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := withServer(r.Context(), s)
		ctx = gothic.WithBasePath(ctx, "/admin")
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func adminExempt(path string) bool {
	switch path {
	case "/admin/login", "/admin/logout":
		return true
	}
	return strings.HasPrefix(path, "/admin/_gothic/") || strings.HasPrefix(path, "/admin/static/")
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if adminExempt(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if _, ok := s.sessionFromRequest(r); !ok {
			if r.Method == http.MethodGet {
				http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
				return
			}
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) newModel(r *http.Request) Model {
	m := Model{
		Path:  r.URL.Path,
		Page:  "notfound",
		Query: strings.TrimSpace(r.URL.Query().Get("q")),
		CSRF:  cathedral.CSRFToken(r),
	}
	switch {
	case r.URL.Path == "/admin" || r.URL.Path == "/admin/":
		m.Page = "guilds"
	case r.URL.Path == "/admin/status":
		m.Page = "status"
	case r.URL.Path == "/admin/ingest":
		m.Page = "ingest"
	case r.URL.Path == "/admin/usage":
		m.Page = "usage"
	case r.URL.Path == "/admin/ratings":
		m.Page = "ratings"
	case r.URL.Path == "/admin/memory":
		m.Page = "memory"
	case r.URL.Path == "/admin/login":
		m.Page = "login"
	case r.URL.Path == "/admin/guilds/new":
		m.Page = "guild-new"
	}
	if r.URL.Path != "/admin/guilds/new" {
		if params := route.Params("/admin/guilds/:id/delete", r.URL.Path); params != nil {
			m.Page = "guild-delete"
			m.GuildID = params["id"]
		}
		if params := route.Params("/admin/guilds/:id", r.URL.Path); params != nil {
			m.Page = "guild-edit"
			m.GuildID = params["id"]
		}
	}
	return m
}

func loginModel(r *http.Request, username, message string) Model {
	return Model{
		Path:       r.URL.Path,
		Page:       "login",
		CSRF:       cathedral.CSRFToken(r),
		Username:   username,
		LoginError: message,
	}
}

func (s *Server) renderPage(w http.ResponseWriter, r *http.Request, status int, model Model) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := gothic.WriteDocument(w, r, s.doc, model.View()); err != nil {
		log.Error("admin render failed", "err", err)
	}
}

func (s *Server) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.sessionFromRequest(r); ok {
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		return
	}
	s.renderPage(w, r, http.StatusOK, loginModel(r, "", ""))
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.renderPage(w, r, http.StatusBadRequest, loginModel(r, "", "Invalid request."))
		return
	}
	ip := clientIP(r)
	if !s.limiter.allow(ip) {
		s.renderPage(w, r, http.StatusTooManyRequests, loginModel(r, "", "Too many failed attempts. Try again later."))
		return
	}

	username := r.PostFormValue("username")
	password := r.PostFormValue("password")
	userOK := constantTimeEqual(username, s.username)
	passwordOK := constantTimeEqual(password, s.password)
	if !userOK || !passwordOK {
		s.limiter.fail(ip)
		log.Warn("admin login failed", "ip", ip)
		s.renderPage(w, r, http.StatusUnauthorized, loginModel(r, username, "Invalid username or password."))
		return
	}

	s.limiter.reset(ip)
	if err := s.startSession(w, r); err != nil {
		log.Error("cannot start admin session", "err", err)
		http.Error(w, "cannot start session", http.StatusInternalServerError)
		return
	}
	log.Info("admin login", "ip", ip)
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.clearSession(w, r)
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

func (s *Server) requestSession(ctx context.Context) (session, bool) {
	r := gothic.Request(ctx)
	if r == nil {
		return session{}, false
	}
	return s.sessionFromRequest(r)
}

func humanWhen(value time.Time) string {
	if value.IsZero() {
		return "never"
	}
	delta := time.Since(value)
	switch {
	case delta < time.Minute:
		return "just now"
	case delta < time.Hour:
		return fmt.Sprintf("%dm ago", int(delta.Minutes()))
	case delta < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(delta.Hours()))
	case delta < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(delta.Hours()/24))
	default:
		return value.UTC().Format("2006-01-02")
	}
}

func humanBytes(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(size)/float64(div), "KMGTPE"[exp])
}

func errorKindLabel(kind string) string {
	switch kind {
	case "key":
		return "OpenRouter key rejected"
	case "other":
		return "answer failure"
	default:
		return kind
	}
}

func clientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		parts := strings.Split(forwarded, ",")
		if ip := strings.TrimSpace(parts[0]); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		if r.RemoteAddr != "" {
			return r.RemoteAddr
		}
		return "unknown"
	}
	return host
}

type loginAttempt struct {
	count int
	first time.Time
}

type loginLimiter struct {
	mu       sync.Mutex
	attempts map[string]loginAttempt
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{attempts: make(map[string]loginAttempt)}
}

func (l *loginLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	attempt, ok := l.attempts[ip]
	if !ok {
		return true
	}
	if time.Since(attempt.first) > loginWindow {
		delete(l.attempts, ip)
		return true
	}
	return attempt.count < maxLoginFailures
}

func (l *loginLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	attempt, ok := l.attempts[ip]
	if !ok || time.Since(attempt.first) > loginWindow {
		l.attempts[ip] = loginAttempt{count: 1, first: time.Now()}
		return
	}
	attempt.count++
	l.attempts[ip] = attempt
}

func (l *loginLimiter) reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, ip)
}
