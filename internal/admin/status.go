package admin

import (
	"context"
	"fmt"
	"time"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/backup"
)

func (s *Server) loadStatus(ctx context.Context) (StatusData, error) {
	data := StatusData{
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
			data.Items = ItemView{
				Version:     items.Version,
				DataVersion: items.DataVersion,
				Fetched:     humanWhen(items.FetchedAt),
				Items:       items.Items,
			}
		}
		if runs, err := s.store.RecentRuns(ctx, 10); err != nil {
			log.Error("admin recent runs failed", "err", err)
		} else {
			for _, run := range runs {
				data.Runs = append(data.Runs, RunView{
					SourceID: run.SourceID,
					Started:  humanWhen(run.StartedAt),
					Status:   run.Status,
					Seen:     run.Seen,
					Changed:  run.Changed,
					Chunks:   run.Chunks,
					Errors:   run.Errors,
				})
			}
		}
		if sources, err := s.store.SourceFreshness(ctx); err != nil {
			log.Error("admin source freshness failed", "err", err)
		} else {
			for _, source := range sources {
				data.Sources = append(data.Sources, SourceView{
					SourceID:  source.SourceID,
					Documents: source.Documents,
					Fetched:   humanWhen(source.FetchedAt),
				})
			}
		}
	}

	if backups, err := backup.List(s.backupDir); err != nil {
		log.Error("admin list backups failed", "err", err)
		data.Warnings = append(data.Warnings, "Could not read the backup directory.")
	} else {
		for _, info := range backups {
			data.Backups = append(data.Backups, BackupView{
				Name:    info.Name,
				Size:    humanBytes(info.Size),
				Written: humanWhen(info.ModTime),
			})
		}
		if len(backups) > 0 {
			data.HasBackup = true
			data.LastBackup = humanWhen(backups[0].ModTime)
			data.lastBackupAt = backups[0].ModTime
		}
	}

	data.Warnings = append(data.Warnings, s.statusWarnings(ctx, data)...)
	if s.environment.BetaMode {
		data.Notices = append(data.Notices, "Beta mode is on: new users get the one-time notice.")
	}
	if !s.environment.VectorSearch {
		data.Notices = append(data.Notices, "Vector search is off: retrieval uses keyword search only.")
	}
	return data, nil
}

func (s *Server) statusWarnings(ctx context.Context, data StatusData) []string {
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
	} else if time.Since(data.lastBackupAt) > 48*time.Hour {
		warnings = append(warnings, fmt.Sprintf("The newest backup is %s old.", humanWhen(data.lastBackupAt)))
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
