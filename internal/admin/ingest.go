package admin

import (
	"context"
	"fmt"
	"time"

	"github.com/metruzanca/sherpa/internal/settings"
)

func (s *Server) loadIngestSettings(ctx context.Context) (IngestSettingsModel, error) {
	if s.settings == nil {
		return IngestSettingsModel{HasSettings: false}, nil
	}
	values := s.settings.Current()
	model := IngestSettingsModel{
		Enabled:      values.Enabled,
		BusyMinutes:  values.BusyMinutes,
		QuietMinutes: values.QuietMinutes,
		BusyPages:    values.BusyPages,
		QuietCycles:  values.QuietCycles,
		RefreshHours: values.RefreshHours,
		MaxPerCycle:  values.MaxPerCycle,
		MinBytes:     values.MinBytes,
		LookbackDays: values.LookbackDays,
		HasSettings:  true,
		Mode:         "fixed",
		Overridden:   values != s.settings.Defaults(),
	}
	if !values.Fixed() {
		model.Mode = "adaptive"
	}
	model.CurrentInterval = humanInterval(time.Duration(values.BusyMinutes) * time.Minute)
	if s.ingest != nil {
		status := s.ingest.Snapshot()
		model.Running = status.Running
		if status.Mode != "" {
			model.RunningMode = status.Mode
		}
		if status.CurrentInterval > 0 {
			model.CurrentInterval = humanInterval(status.CurrentInterval)
		}
		model.NextChange = humanFuture(status.NextChange)
		model.NextFull = humanFuture(status.NextFull)
		model.LastChange = humanWhen(status.LastChange)
		model.LastChanged = status.LastChanged
		model.LastErrors = status.LastErrors
		model.Cursor = status.Cursor
		model.Backlog = status.Backlog
	}
	if !values.Enabled {
		model.NextChange = "disabled"
	}
	return model, nil
}

func (s *Server) saveIngestSettings(ctx context.Context, input IngestSettingsInput) (IngestSettingsModel, error) {
	if s.settings == nil {
		return IngestSettingsModel{}, fmt.Errorf("ingestion settings are unavailable")
	}
	values := settings.Ingest{
		Enabled:      input.Enabled,
		BusyMinutes:  input.BusyMinutes,
		QuietMinutes: input.QuietMinutes,
		BusyPages:    input.BusyPages,
		QuietCycles:  input.QuietCycles,
		RefreshHours: input.RefreshHours,
		MaxPerCycle:  input.MaxPerCycle,
		MinBytes:     input.MinBytes,
		LookbackDays: input.LookbackDays,
	}
	if err := s.settings.Save(ctx, values); err != nil {
		return IngestSettingsModel{}, err
	}
	model, err := s.loadIngestSettings(ctx)
	if err != nil {
		return model, err
	}
	model.Message = "Ingestion settings saved. The scheduler rescheduled now."
	return model, nil
}

func (s *Server) resetIngestSettings(ctx context.Context) (IngestSettingsModel, error) {
	if s.settings == nil {
		return IngestSettingsModel{}, fmt.Errorf("ingestion settings are unavailable")
	}
	if err := s.settings.Reset(ctx); err != nil {
		return IngestSettingsModel{}, err
	}
	model, err := s.loadIngestSettings(ctx)
	if err != nil {
		return model, err
	}
	model.Message = "Reverted to the environment defaults."
	return model, nil
}

func (s *Server) triggerIngest(ctx context.Context, kind string) (IngestSettingsModel, error) {
	if s.ingest == nil {
		return IngestSettingsModel{}, fmt.Errorf("the ingestion scheduler is unavailable")
	}
	var queued bool
	switch kind {
	case "change":
		queued = s.ingest.TriggerChange()
	case "full":
		queued = s.ingest.TriggerFull()
	default:
		return IngestSettingsModel{}, fmt.Errorf("unknown ingest trigger")
	}
	model, err := s.loadIngestSettings(ctx)
	if err != nil {
		return model, err
	}
	if !queued {
		model.Failure = "A run is already queued."
		return model, nil
	}
	if kind == "full" {
		model.Message = "Full ingest queued."
	} else {
		model.Message = "Change check queued."
	}
	return model, nil
}

func humanInterval(d time.Duration) string {
	if d <= 0 {
		return "off"
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return d.Round(time.Minute).String()
}

func humanFuture(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	delta := time.Until(t)
	if delta <= 0 {
		return "now"
	}
	if delta < time.Minute {
		return "in under a minute"
	}
	return "in " + delta.Round(time.Minute).String()
}
