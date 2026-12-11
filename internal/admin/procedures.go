package admin

import (
	"context"

	"github.com/metruzanca/gothic"
)

type procedures struct {
	server *Server
}

func (p procedures) session(ctx context.Context) error {
	if _, ok := p.server.requestSession(ctx); !ok {
		return gothic.Unauthorized("Session expired. Log in again.")
	}
	return nil
}

func (p procedures) SaveGuild(ctx context.Context, input GuildInput) (GuildSaveResult, error) {
	if err := p.session(ctx); err != nil {
		return GuildSaveResult{}, err
	}
	return p.server.saveGuild(ctx, input)
}

func (p procedures) DeleteGuild(ctx context.Context, id string) error {
	if err := p.session(ctx); err != nil {
		return err
	}
	return p.server.deleteGuild(ctx, id)
}

func (p procedures) TestGuildKey(ctx context.Context, id string) (KeyTestResult, error) {
	if err := p.session(ctx); err != nil {
		return KeyTestResult{}, err
	}
	return p.server.testGuildKey(ctx, id)
}

func (p procedures) BackupNow(ctx context.Context) (StatusModel, error) {
	if err := p.session(ctx); err != nil {
		return StatusModel{}, err
	}
	data, err := p.server.backupNow(ctx)
	if err != nil {
		return StatusModel{}, err
	}
	model := statusModel(data)
	model.Message = "Backup written."
	return model, nil
}

func (p procedures) ForgetUser(ctx context.Context, id, query string) (UsageModel, error) {
	if err := p.session(ctx); err != nil {
		return UsageModel{}, err
	}
	data, err := p.server.forgetUser(ctx, id, query)
	if err != nil {
		return UsageModel{}, err
	}
	model := usageModel(data)
	model.Message = "User record deleted."
	return model, nil
}

func (p procedures) LoadUsage(ctx context.Context, query string) (UsageModel, error) {
	if err := p.session(ctx); err != nil {
		return UsageModel{}, err
	}
	data, err := p.server.loadUsage(ctx, query)
	if err != nil {
		return UsageModel{}, err
	}
	return usageModel(data), nil
}

func (p procedures) ForgetMemoryFact(ctx context.Context, userID, fact string) (MemoryModel, error) {
	if err := p.session(ctx); err != nil {
		return MemoryModel{}, err
	}
	data, err := p.server.forgetMemoryFact(ctx, userID, fact)
	if err != nil {
		return MemoryModel{}, err
	}
	model := MemoryModel{Users: data.Users}
	model.Message = "Memory deleted."
	return model, nil
}

func (p procedures) ResolveRating(ctx context.Context, messageID string) (RatingsModel, error) {
	if err := p.session(ctx); err != nil {
		return RatingsModel{}, err
	}
	data, err := p.server.dismissRating(ctx, messageID)
	if err != nil {
		return RatingsModel{}, err
	}
	model := RatingsModel{Ratings: data.Ratings}
	model.Message = "Rating dismissed."
	return model, nil
}

func (p procedures) SaveIngestSettings(ctx context.Context, input IngestSettingsInput) (IngestSettingsModel, error) {
	if err := p.session(ctx); err != nil {
		return IngestSettingsModel{}, err
	}
	return p.server.saveIngestSettings(ctx, input)
}

func (p procedures) ResetIngestSettings(ctx context.Context) (IngestSettingsModel, error) {
	if err := p.session(ctx); err != nil {
		return IngestSettingsModel{}, err
	}
	return p.server.resetIngestSettings(ctx)
}

func (p procedures) TriggerIngest(ctx context.Context, kind string) (IngestSettingsModel, error) {
	if err := p.session(ctx); err != nil {
		return IngestSettingsModel{}, err
	}
	return p.server.triggerIngest(ctx, kind)
}
