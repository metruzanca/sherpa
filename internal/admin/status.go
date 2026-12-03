package admin

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/backup"
	"github.com/metruzanca/sherpa/internal/kb"
)

type statusData struct {
	baseData
	Version       string
	Commit        string
	BuildTime     string
	Uptime        string
	DiscordOK     bool
	Stats         Stats
	DatabaseOK    bool
	DatabaseError string
	Documents     int
	Chunks        int
	Items         kb.ItemSyncInfo
	Runs          []kb.IngestionRun
	Sources       []kb.SourceFreshness
	Backups       []backup.Info
	LastBackup    backup.Info
	HasBackup     bool
	Warnings      []string
	Notices       []string
	Environment   Environment
	BackupDir     string
	BackupKeep    int
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request, sess session) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	data := statusData{
		baseData:    baseData{CSRF: sess.CSRF, Flash: flashFor(r)},
		Environment: s.environment,
		BackupDir:   s.backupDir,
		BackupKeep:  s.backupKeep,
	}
	if s.runtime != nil {
		data.Version = s.runtime.Version
		data.Commit = s.runtime.Commit
		data.BuildTime = s.runtime.BuildTime
		if !s.runtime.StartedAt.IsZero() {
			data.Uptime = time.Since(s.runtime.StartedAt).Round(time.Second).String()
		}
		if s.runtime.Discord != nil {
			data.DiscordOK = s.runtime.Discord()
		}
		if s.runtime.Stats != nil {
			data.Stats = s.runtime.Stats()
		}
	}

	if err := s.store.Ping(ctx); err != nil {
		data.DatabaseError = "Database is not reachable."
	} else {
		data.DatabaseOK = true
		if documents, chunks, err := s.store.Counts(ctx); err != nil {
			data.DatabaseError = "Could not read document counts."
		} else {
			data.Documents = documents
			data.Chunks = chunks
		}
		if items, err := s.store.ItemSnapshot(ctx); err != nil {
			log.Error("admin item snapshot failed", "err", err)
		} else {
			data.Items = items
		}
		if runs, err := s.store.RecentRuns(ctx, 10); err != nil {
			log.Error("admin recent runs failed", "err", err)
		} else {
			data.Runs = runs
		}
		if sources, err := s.store.SourceFreshness(ctx); err != nil {
			log.Error("admin source freshness failed", "err", err)
		} else {
			data.Sources = sources
		}
	}

	if backups, err := backup.List(s.backupDir); err != nil {
		log.Error("admin list backups failed", "err", err)
		data.Warnings = append(data.Warnings, "Could not read the backup directory.")
	} else {
		data.Backups = backups
		if len(backups) > 0 {
			data.LastBackup = backups[0]
			data.HasBackup = true
		}
	}

	data.Warnings = append(data.Warnings, s.statusWarnings(ctx, data)...)
	if s.environment.BetaMode {
		data.Notices = append(data.Notices, "Beta mode is on: new users get the one-time notice.")
	}
	if !s.environment.VectorSearch {
		data.Notices = append(data.Notices, "Vector search is off: retrieval uses keyword search only.")
	}

	s.render(w, "status.html", data, http.StatusOK)
}

func (s *Server) statusWarnings(ctx context.Context, data statusData) []string {
	var warnings []string
	if !data.DatabaseOK {
		warnings = append(warnings, "Database is not reachable.")
	}
	if s.runtime != nil && s.runtime.Discord != nil && !data.DiscordOK {
		warnings = append(warnings, "Discord gateway is not ready. The bot cannot answer.")
	}
	if data.DatabaseOK && data.Items.Version == "" {
		warnings = append(warnings, "Item data is not synced. /lookup will fail.")
	}
	if data.DatabaseOK && data.Documents == 0 {
		warnings = append(warnings, "Knowledge base is empty. Run sherpa ingest.")
	}
	if !s.environment.ItemsSync {
		warnings = append(warnings, "Automatic item sync is disabled.")
	}
	if s.backupDir == "" {
		warnings = append(warnings, "Backups are disabled: BACKUP_DIR is empty.")
	} else if !data.HasBackup {
		warnings = append(warnings, "No database backup exists yet.")
	} else if time.Since(data.LastBackup.ModTime) > 48*time.Hour {
		warnings = append(warnings, fmt.Sprintf("The newest backup is %s old.", humanWhen(data.LastBackup.ModTime)))
	}
	if len(s.password) < 12 {
		warnings = append(warnings, "The admin password is shorter than 12 characters.")
	}
	if guilds, err := s.store.ListGuilds(ctx); err == nil {
		var noRoles int
		for _, guild := range guilds {
			if len(guild.AllowedRoles) == 0 {
				noRoles++
			}
		}
		if noRoles > 0 {
			warnings = append(warnings, fmt.Sprintf("%d guild(s) have no allowed roles, so only owners and admins can use the bot.", noRoles))
		}
	}
	return warnings
}

func (s *Server) handleBackupNow(w http.ResponseWriter, r *http.Request, _ session) {
	if s.backupDir == "" {
		http.Redirect(w, r, "/admin/status?msg=backupfail", http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	info, err := backup.Create(ctx, s.store, s.backupDir)
	if err != nil {
		log.Error("admin backup failed", "err", err)
		http.Redirect(w, r, "/admin/status?msg=backupfail", http.StatusSeeOther)
		return
	}
	if s.backupKeep > 0 {
		if err := backup.Prune(s.backupDir, s.backupKeep); err != nil {
			log.Warn("admin backup prune failed", "err", err)
		}
	}
	log.Info("admin backup written", "path", info.Path, "size", info.Size)
	http.Redirect(w, r, "/admin/status?msg=backedup", http.StatusSeeOther)
}
