// Package admin serves the guild admin UI.
package admin

import (
	"embed"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/kb"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static/*
var staticFS embed.FS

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
	Version   string
	Commit    string
	BuildTime string
	StartedAt time.Time
	Discord   func() bool
	InviteURL func() string
	Stats     func() Stats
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
	runtime       *Runtime
	environment   Environment
	tmpl          *template.Template
	mux           *http.ServeMux
	limiter       *loginLimiter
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
		runtime:       cfg.Runtime,
		environment:   cfg.Environment,
		mux:           http.NewServeMux(),
		limiter:       newLoginLimiter(),
	}
	server.tmpl = template.Must(template.New("admin").Funcs(template.FuncMap{
		"join": strings.Join,
		"when": humanWhen,
		"size": humanBytes,
		"kind": errorKindLabel,
	}).ParseFS(templateFS, "templates/*.html"))
	server.routes()
	return server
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
			"default-src 'none'; style-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if isHTTPS(r) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) routes() {
	if !s.Enabled() {
		s.mux.HandleFunc("/", http.NotFound)
		return
	}
	s.mux.HandleFunc("GET /admin/login", s.handleLoginForm)
	s.mux.HandleFunc("POST /admin/login", s.handleLogin)
	s.mux.HandleFunc("GET /admin/static/admin.css", s.handleCSS)
	s.mux.HandleFunc("POST /admin/logout", s.requireAuth(s.handleLogout))
	s.mux.HandleFunc("GET /admin/", s.requireAuth(s.handleList))
	s.mux.HandleFunc("GET /admin/status", s.requireAuth(s.handleStatus))
	s.mux.HandleFunc("POST /admin/backup", s.requireAuth(s.handleBackupNow))
	s.mux.HandleFunc("GET /admin/usage", s.requireAuth(s.handleUsage))
	s.mux.HandleFunc("GET /admin/usage.csv", s.requireAuth(s.handleUsageCSV))
	s.mux.HandleFunc("POST /admin/users/{id}/delete", s.requireAuth(s.handleForgetUser))
	s.mux.HandleFunc("GET /admin/guilds/new", s.requireAuth(s.handleNewForm))
	s.mux.HandleFunc("POST /admin/guilds", s.requireAuth(s.handleCreate))
	s.mux.HandleFunc("GET /admin/guilds/{id}", s.requireAuth(s.handleEditForm))
	s.mux.HandleFunc("POST /admin/guilds/{id}", s.requireAuth(s.handleUpdate))
	s.mux.HandleFunc("POST /admin/guilds/{id}/test-key", s.requireAuth(s.handleTestKey))
	s.mux.HandleFunc("GET /admin/guilds/{id}/delete", s.requireAuth(s.handleDeleteConfirm))
	s.mux.HandleFunc("POST /admin/guilds/{id}/delete", s.requireAuth(s.handleDelete))
}

func (s *Server) requireAuth(next func(http.ResponseWriter, *http.Request, session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, ok := s.sessionFromRequest(r)
		if !ok {
			if r.Method == http.MethodGet {
				http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
				return
			}
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
			if err := r.ParseForm(); err != nil {
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			if !constantTimeEqual(r.PostFormValue("csrf"), sess.CSRF) {
				http.Error(w, "invalid csrf token", http.StatusForbidden)
				return
			}
		}
		next(w, r, sess)
	}
}

func (s *Server) handleCSS(w http.ResponseWriter, r *http.Request) {
	data, err := staticFS.ReadFile("static/admin.css")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Server) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.sessionFromRequest(r); ok {
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		return
	}
	s.render(w, "login.html", loginData{}, http.StatusOK)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		s.render(w, "login.html", loginData{Username: s.username, Error: "Invalid request."}, http.StatusBadRequest)
		return
	}
	ip := clientIP(r)
	if !s.limiter.allow(ip) {
		s.render(w, "login.html", loginData{
			Error: "Too many failed attempts. Try again later.",
		}, http.StatusTooManyRequests)
		return
	}

	username := r.PostFormValue("username")
	password := r.PostFormValue("password")
	userOK := constantTimeEqual(username, s.username)
	passwordOK := constantTimeEqual(password, s.password)
	if !userOK || !passwordOK {
		s.limiter.fail(ip)
		log.Warn("admin login failed", "ip", ip)
		s.render(w, "login.html", loginData{
			Username: username,
			Error:    "Invalid username or password.",
		}, http.StatusUnauthorized)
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

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, _ session) {
	s.clearSession(w, r)
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request, sess session) {
	guilds, err := s.store.ListGuilds(r.Context())
	if err != nil {
		log.Error("admin list guilds failed", "err", err)
		http.Error(w, "cannot list guilds", http.StatusInternalServerError)
		return
	}
	usage, err := s.store.GuildUsageByGuild(r.Context())
	if err != nil {
		log.Error("admin guild usage failed", "err", err)
	}
	views := make([]guildView, 0, len(guilds))
	for _, guild := range guilds {
		views = append(views, guildViewFrom(guild).withUsage(usage[guild.ID]))
	}
	s.render(w, "list.html", listData{
		baseData:  baseData{CSRF: sess.CSRF, Flash: flashFor(r)},
		Guilds:    views,
		InviteURL: s.inviteURL(),
	}, http.StatusOK)
}

// inviteURL asks the running bot for its invite link. It is empty until the
// gateway has reported the bot user ID.
func (s *Server) inviteURL() string {
	if s.runtime == nil || s.runtime.InviteURL == nil {
		return ""
	}
	return s.runtime.InviteURL()
}

func (s *Server) handleNewForm(w http.ResponseWriter, r *http.Request, sess session) {
	s.render(w, "form.html", formData{
		baseData: baseData{CSRF: sess.CSRF},
		IsNew:    true,
		Title:    "Add guild",
		Action:   "/admin/guilds",
	}, http.StatusOK)
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request, sess session) {
	values := readGuildForm(r)
	roles, err := parseRolesText(values.rolesText)
	if err == nil {
		err = s.store.UpsertGuild(r.Context(), kb.Guild{
			ID:           values.id,
			Name:         values.name,
			APIKey:       values.key,
			AllowedRoles: roles,
		})
	}
	if err != nil {
		s.renderFormError(w, sess, true, values, err, http.StatusBadRequest)
		return
	}
	log.Info("admin guild added", "guild", strings.TrimSpace(values.id))
	http.Redirect(w, r, "/admin/?msg=saved", http.StatusSeeOther)
}

func (s *Server) handleEditForm(w http.ResponseWriter, r *http.Request, sess session) {
	guild, ok, err := s.store.Guild(r.Context(), r.PathValue("id"))
	if err != nil {
		log.Error("admin read guild failed", "err", err, "guild", r.PathValue("id"))
		http.Error(w, "cannot read guild", http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	usage, err := s.store.GuildUsageFor(r.Context(), guild.ID)
	if err != nil {
		log.Error("admin guild usage failed", "err", err, "guild", guild.ID)
	}
	s.renderEditForm(w, sess, guild, usage, "", flashFor(r), http.StatusOK)
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request, sess session) {
	id := r.PathValue("id")
	values := readGuildForm(r)
	values.id = id
	roles, err := parseRolesText(values.rolesText)
	if err != nil {
		s.renderUpdateError(w, r, sess, id, values, err)
		return
	}
	err = s.store.UpdateGuild(r.Context(), id, values.name, roles)
	if err == nil && strings.TrimSpace(values.key) != "" {
		err = s.store.RotateGuildKey(r.Context(), id, values.key)
	}
	if err != nil {
		s.renderUpdateError(w, r, sess, id, values, err)
		return
	}
	message := "saved"
	if strings.TrimSpace(values.key) != "" {
		message = "rotated"
	}
	log.Info("admin guild updated", "guild", id, "key_rotated", message == "rotated")
	http.Redirect(w, r, "/admin/?msg="+message, http.StatusSeeOther)
}

func (s *Server) handleDeleteConfirm(w http.ResponseWriter, r *http.Request, sess session) {
	guild, ok, err := s.store.Guild(r.Context(), r.PathValue("id"))
	if err != nil {
		log.Error("admin read guild failed", "err", err, "guild", r.PathValue("id"))
		http.Error(w, "cannot read guild", http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.render(w, "delete.html", deleteData{
		baseData: baseData{CSRF: sess.CSRF},
		Guild:    guildViewFrom(guild),
	}, http.StatusOK)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request, sess session) {
	id := r.PathValue("id")
	removed, err := s.store.RemoveGuild(r.Context(), id)
	if err != nil {
		log.Error("admin remove guild failed", "err", err, "guild", id)
		http.Error(w, "cannot remove guild", http.StatusInternalServerError)
		return
	}
	if removed {
		log.Info("admin guild removed", "guild", id)
	}
	http.Redirect(w, r, "/admin/?msg=deleted", http.StatusSeeOther)
}

func (s *Server) renderUpdateError(w http.ResponseWriter, r *http.Request, sess session, id string, values guildFormValues, cause error) {
	status := http.StatusBadRequest
	if errors.Is(cause, kb.ErrGuildNotFound) {
		http.NotFound(w, r)
		return
	}
	guild, ok, err := s.store.Guild(r.Context(), id)
	if err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	guild.Name = values.name
	guild.AllowedRoles = splitRoleTokens(values.rolesText)
	usage, usageErr := s.store.GuildUsageFor(r.Context(), id)
	if usageErr != nil {
		log.Error("admin guild usage failed", "err", usageErr, "guild", id)
	}
	s.renderEditForm(w, sess, guild, usage, cause.Error(), "", status)
}

func (s *Server) renderEditForm(w http.ResponseWriter, sess session, guild kb.Guild, usage kb.GuildUsage, message, flash string, status int) {
	s.render(w, "form.html", formData{
		baseData:  baseData{CSRF: sess.CSRF, Error: message, Flash: flash},
		Guild:     guildViewFrom(guild).withUsage(usage),
		IsNew:     false,
		Title:     "Edit guild",
		Action:    "/admin/guilds/" + guild.ID,
		RolesText: strings.Join(guild.AllowedRoles, "\n"),
	}, status)
}

func (s *Server) renderFormError(w http.ResponseWriter, sess session, isNew bool, values guildFormValues, cause error, status int) {
	guild := kb.Guild{
		ID:           strings.TrimSpace(values.id),
		Name:         strings.TrimSpace(values.name),
		AllowedRoles: splitRoleTokens(values.rolesText),
	}
	title := "Edit guild"
	action := "/admin/guilds/" + guild.ID
	if isNew {
		title = "Add guild"
		action = "/admin/guilds"
	}
	s.render(w, "form.html", formData{
		baseData:  baseData{CSRF: sess.CSRF, Error: cause.Error()},
		Guild:     guildViewFrom(guild),
		IsNew:     isNew,
		Title:     title,
		Action:    action,
		RolesText: values.rolesText,
	}, status)
}

func (s *Server) render(w http.ResponseWriter, name string, data any, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := s.tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Error("admin template failed", "err", err, "template", name)
	}
}

type baseData struct {
	CSRF  string
	Flash string
	Error string
}

type loginData struct {
	Username string
	Error    string
}

type listData struct {
	baseData
	Guilds    []guildView
	InviteURL string
}

type formData struct {
	baseData
	Guild     guildView
	IsNew     bool
	Title     string
	Action    string
	RolesText string
}

type deleteData struct {
	baseData
	Guild guildView
}

type guildView struct {
	ID            string
	Name          string
	MaskedKey     string
	Roles         []string
	Updated       string
	NoRoles       bool
	Users         int
	Uses          int64
	LastSeen      string
	LastErrorAt   string
	LastErrorKind string
	HasError      bool
}

func guildViewFrom(guild kb.Guild) guildView {
	updated := ""
	if !guild.UpdatedAt.IsZero() {
		updated = guild.UpdatedAt.UTC().Format("2006-01-02 15:04")
	}
	view := guildView{
		ID:        guild.ID,
		Name:      guild.Name,
		MaskedKey: kb.MaskKey(guild.APIKey),
		Roles:     guild.AllowedRoles,
		Updated:   updated,
		NoRoles:   len(guild.AllowedRoles) == 0,
	}
	if !guild.LastErrorAt.IsZero() {
		view.HasError = true
		view.LastErrorAt = guild.LastErrorAt.UTC().Format("2006-01-02 15:04")
		view.LastErrorKind = guild.LastErrorKind
	}
	return view
}

func (v guildView) withUsage(usage kb.GuildUsage) guildView {
	v.Users = usage.Users
	v.Uses = usage.Uses
	if !usage.LastSeen.IsZero() {
		v.LastSeen = usage.LastSeen.UTC().Format("2006-01-02 15:04")
	}
	return v
}

type guildFormValues struct {
	id        string
	name      string
	key       string
	rolesText string
}

func readGuildForm(r *http.Request) guildFormValues {
	return guildFormValues{
		id:        r.PostFormValue("guild_id"),
		name:      r.PostFormValue("name"),
		key:       r.PostFormValue("key"),
		rolesText: r.PostFormValue("roles"),
	}
}

func parseRolesText(value string) ([]string, error) {
	return kb.NormalizeRoleIDs(splitRoleTokens(value))
}

func splitRoleTokens(value string) []string {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t'
	})
	return fields
}

func flashFor(r *http.Request) string {
	switch r.URL.Query().Get("msg") {
	case "saved":
		return "Guild settings saved."
	case "rotated":
		return "Guild settings saved and the key was rotated."
	case "deleted":
		return "Guild authorization removed."
	case "forgotten":
		return "User record deleted."
	case "backedup":
		return "Backup written."
	case "backupfail":
		return "Backup failed. Check the logs."
	case "keyok":
		return "OpenRouter accepted the stored key."
	case "keybad":
		return "OpenRouter rejected the stored key. Rotate it."
	case "keyunreachable":
		return "Could not reach OpenRouter to test the key."
	default:
		return ""
	}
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
