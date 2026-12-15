package discord

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/kb"
)

const lookupCommandName = "lookup"

var effectMarkupPattern = regexp.MustCompile(`<[^>]+>`)

func lookupCommand() *discordgo.ApplicationCommand {
	return guildCommand(&discordgo.ApplicationCommand{
		Name:        lookupCommandName,
		Description: "Look up Warframe item stats",
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:         discordgo.ApplicationCommandOptionString,
				Name:         "item",
				Description:  "Item name, for example Primed Continuity",
				Required:     true,
				Autocomplete: true,
			},
		},
	})
}

type commandBatch struct {
	GuildID  string
	Commands []*discordgo.ApplicationCommand
}

// commandBatches groups commands by registration scope. /ask is always global
// because user-installable commands only work when registered globally, even
// when CommandGuildID is set to keep the other commands instant in one guild
// during development.
func commandBatches(guildID string) []commandBatch {
	guildID = strings.TrimSpace(guildID)
	if guildID == "" {
		return []commandBatch{{
			GuildID: "",
			Commands: []*discordgo.ApplicationCommand{
				lookupCommand(),
				aboutCommand(),
				memoryCommand(),
				askCommand(),
			},
		}}
	}
	return []commandBatch{
		{
			GuildID:  "",
			Commands: []*discordgo.ApplicationCommand{askCommand()},
		},
		{
			GuildID: guildID,
			Commands: commandsForScope([]*discordgo.ApplicationCommand{
				lookupCommand(),
				aboutCommand(),
				memoryCommand(),
			}, guildID),
		},
	}
}

func (b *Bot) registerCommands(s *discordgo.Session) {
	b.commandMu.Lock()
	defer b.commandMu.Unlock()
	if b.commandsOK {
		return
	}
	ok := true
	for _, batch := range commandBatches(b.Config.CommandGuildID) {
		if _, err := s.ApplicationCommandBulkOverwrite(s.State.User.ID, batch.GuildID, batch.Commands); err != nil {
			ok = false
			log.Error("cannot register slash commands", "err", err, "guild", batch.GuildID)
			continue
		}
		log.Info("slash commands registered", "guild", batch.GuildID)
	}
	if ok {
		b.commandsOK = true
	}
}

func (b *Bot) onInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	switch i.Type {
	case discordgo.InteractionMessageComponent:
		b.onMessageComponent(s, i)
		return
	case discordgo.InteractionModalSubmit:
		b.onModalSubmit(s, i)
		return
	case discordgo.InteractionApplicationCommand, discordgo.InteractionApplicationCommandAutocomplete:
	default:
		return
	}
	if interactionFromBot(i) {
		return
	}

	command := i.ApplicationCommandData().Name
	guildID := i.GuildID
	userAccessVerified := false
	var access kb.GuildAccess
	var ok bool
	var err error
	if command == askCommandName && i.Type == discordgo.InteractionApplicationCommand && strings.TrimSpace(i.GuildID) == "" {
		accessCtx, cancelAccess := context.WithTimeout(context.Background(), 3*time.Second)
		access, ok, err = b.userGuildAccess(accessCtx, s, interactionUserID(i))
		cancelAccess()
		if err != nil {
			log.Error("cannot check user app access", "err", err, "channel", i.ChannelID, "user", interactionUserID(i))
		}
		if ok {
			guildID = access.GuildID
			userAccessVerified = true
		}
	} else {
		accessCtx, cancelAccess := context.WithTimeout(context.Background(), 2*time.Second)
		access, ok, err = b.guildAccess(accessCtx, i.GuildID)
		cancelAccess()
		if err != nil {
			log.Error("cannot check guild access", "err", err, "guild", i.GuildID, "channel", i.ChannelID)
		}
	}
	if !ok {
		if i.Type == discordgo.InteractionApplicationCommandAutocomplete {
			b.respondAutocomplete(s, i, nil)
			return
		}
		b.denied.Add(1)
		log.Info("denied unauthorized guild command",
			"guild", i.GuildID,
			"name", guildName(s, i.GuildID),
			"user", interactionUserID(i),
			"channel", i.ChannelID,
			"command", command,
		)
		message := b.denialMessage()
		if strings.TrimSpace(i.GuildID) == "" {
			message = b.userDenialMessage()
		}
		b.respondInteractionError(s, i, message)
		return
	}

	// /about describes the bot without touching guild role data, so it skips the
	// role allowlist. It still requires an authorized guild and key.
	if command == aboutCommandName {
		useCtx, cancelUse := context.WithTimeout(context.Background(), 2*time.Second)
		notice := b.trackUse(useCtx, guildID, interactionUserID(i), interactionUserName(i), interactionDisplayName(i))
		cancelUse()
		b.handleAbout(s, i)
		if notice {
			b.sendBetaNoticeEphemeral(s, i)
		}
		return
	}

	if !userAccessVerified {
		allowed, err := b.memberAllowed(guildID, interactionUserID(i), i.Member, access.AllowedRoles)
		if err != nil {
			log.Error("cannot check member roles", "err", err, "guild", guildID, "user", interactionUserID(i))
			allowed = false
		}
		if !allowed {
			if i.Type == discordgo.InteractionApplicationCommandAutocomplete {
				b.respondAutocomplete(s, i, nil)
				return
			}
			b.denied.Add(1)
			log.Info("denied member role command",
				"guild", guildID,
				"name", guildName(s, guildID),
				"user", interactionUserID(i),
				"channel", i.ChannelID,
				"command", command,
			)
			b.respondInteractionError(s, i, roleDenialMessage)
			return
		}
	}

	if command == memoryCommandName {
		useCtx, cancelUse := context.WithTimeout(context.Background(), 2*time.Second)
		notice := b.trackUse(useCtx, guildID, interactionUserID(i), interactionUserName(i), interactionDisplayName(i))
		cancelUse()
		b.handleMemory(s, i)
		if notice {
			b.sendBetaNoticeEphemeral(s, i)
		}
		return
	}

	if i.Type == discordgo.InteractionApplicationCommandAutocomplete {
		if command == lookupCommandName {
			// Autocomplete fires on every keystroke. The database has a single
			// connection, so light throttling keeps one fast typist from
			// starving answer lookups for everyone else.
			if allow(b.autocomplete, interactionUserID(i)) {
				b.handleLookupAutocomplete(s, i)
				return
			}
			b.respondAutocomplete(s, i, nil)
		}
		return
	}

	if command == askCommandName {
		b.handleAsk(s, i, access, guildID)
		return
	}
	if command != lookupCommandName {
		return
	}
	if !allow(b.command, interactionUserID(i)) {
		log.Debug("lookup rate limited",
			"guild", guildID,
			"user", interactionUserID(i),
			"channel", i.ChannelID,
		)
		b.respondInteractionError(s, i, "One at a time. Try that again in a moment.")
		return
	}
	useCtx, cancelUse := context.WithTimeout(context.Background(), 2*time.Second)
	notice := b.trackUse(useCtx, guildID, interactionUserID(i), interactionUserName(i), interactionDisplayName(i))
	cancelUse()
	b.handleLookup(s, i)
	if notice {
		b.sendBetaNoticeEphemeral(s, i)
	}
}

func (b *Bot) handleLookupAutocomplete(s *discordgo.Session, i *discordgo.InteractionCreate) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var choices []*discordgo.ApplicationCommandOptionChoice
	query, _ := optionString(i.ApplicationCommandData().Options, "item")
	if query != "" && b.Store != nil {
		names, err := b.Store.SuggestItemNames(ctx, query, 25)
		if err != nil {
			log.Error("item autocomplete failed", "err", err, "channel", i.ChannelID)
		} else {
			for _, name := range names {
				choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
					Name:  name,
					Value: name,
				})
			}
		}
	}

	b.respondAutocomplete(s, i, choices)
}

func (b *Bot) respondAutocomplete(s *discordgo.Session, i *discordgo.InteractionCreate, choices []*discordgo.ApplicationCommandOptionChoice) {
	if choices == nil {
		choices = []*discordgo.ApplicationCommandOptionChoice{}
	}
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionApplicationCommandAutocompleteResult,
		Data: &discordgo.InteractionResponseData{Choices: choices},
	}); err != nil {
		log.Error("cannot respond to item autocomplete", "err", err, "channel", i.ChannelID)
	}
}

func (b *Bot) handleLookup(s *discordgo.Session, i *discordgo.InteractionCreate) {
	start := time.Now()
	name, _ := optionString(i.ApplicationCommandData().Options, "item")
	if name == "" {
		b.respondInteractionError(s, i, "Pick an item from the list and try again.")
		return
	}
	if b.Store == nil {
		b.respondInteractionError(s, i, "Item stats are not available right now.")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	item, found, err := b.Store.LookupItemByName(ctx, name)
	if err != nil {
		b.errors.Add(1)
		log.Error("item lookup failed", "err", err, "guild", i.GuildID, "channel", i.ChannelID, "user", interactionUserID(i), "item", name)
		b.respondInteractionError(s, i, "I hit a problem looking that up. Try again in a moment.")
		return
	}
	if !found {
		log.Info("lookup miss",
			"guild", i.GuildID,
			"name", guildName(s, i.GuildID),
			"channel", i.ChannelID,
			"user", interactionUserID(i),
			"item", name,
			"latency", time.Since(start),
		)
		b.respondInteractionError(s, i, "I couldn't find that item. Pick one from the list and try again.")
		return
	}

	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{itemEmbed(item)},
			AllowedMentions: &discordgo.MessageAllowedMentions{
				Parse: []discordgo.AllowedMentionType{},
			},
		},
	}); err != nil {
		log.Error("cannot send item card", "err", err, "channel", i.ChannelID)
		return
	}

	log.Info("lookup served",
		"guild", i.GuildID,
		"name", guildName(s, i.GuildID),
		"channel", i.ChannelID,
		"user", interactionUserID(i),
		"item", item.Name,
		"category", item.Category,
		"latency", time.Since(start),
	)
}

func (b *Bot) respondInteractionError(s *discordgo.Session, i *discordgo.InteractionCreate, message string) {
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: message,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	}); err != nil {
		log.Error("cannot send interaction error", "err", err, "channel", i.ChannelID)
	}
}

func optionString(options []*discordgo.ApplicationCommandInteractionDataOption, name string) (string, bool) {
	for _, option := range options {
		if option.Name != name {
			continue
		}
		value, ok := option.Value.(string)
		return strings.TrimSpace(value), ok
	}
	return "", false
}

func interactionUserID(i *discordgo.InteractionCreate) string {
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID
	}
	if i.User != nil {
		return i.User.ID
	}
	return ""
}

func interactionUserName(i *discordgo.InteractionCreate) string {
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.Username
	}
	if i.User != nil {
		return i.User.Username
	}
	return ""
}

func interactionDisplayName(i *discordgo.InteractionCreate) string {
	if i.Member != nil {
		if name := strings.TrimSpace(i.Member.Nick); name != "" {
			return name
		}
		if i.Member.User != nil && i.Member.User.GlobalName != "" {
			return i.Member.User.GlobalName
		}
	}
	if i.User != nil && i.User.GlobalName != "" {
		return i.User.GlobalName
	}
	return interactionUserName(i)
}

func interactionFromBot(i *discordgo.InteractionCreate) bool {
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.Bot
	}
	if i.User != nil {
		return i.User.Bot
	}
	return false
}

func itemEmbed(item kb.Item) *discordgo.MessageEmbed {
	if item.Category == "Mods" && item.ImageURL != "" {
		return &discordgo.MessageEmbed{
			Title:  item.Name,
			URL:    item.WikiURL,
			Color:  itemColor(item),
			Image:  &discordgo.MessageEmbedImage{URL: item.ImageURL},
			Footer: itemFooter(item),
		}
	}
	embed := &discordgo.MessageEmbed{
		Title:       item.Name,
		URL:         item.WikiURL,
		Color:       itemColor(item),
		Description: itemDescription(item),
		Footer:      &discordgo.MessageEmbedFooter{Text: itemFooterText(item)},
	}
	switch item.Category {
	case "Mods":
		addModFields(embed, item)
	case "Warframes":
		addWarframeFields(embed, item)
	default:
		addWeaponFields(embed, item)
	}
	if len(embed.Fields) == 0 {
		if embed.Description != "" {
			embed.Description += "\n\n"
		}
		embed.Description += "No stats available for this item."
	}
	return embed
}

// itemFooter labels unreleased items on image-only cards. Released image mods
// keep their plain card with no footer.
func itemFooter(item kb.Item) *discordgo.MessageEmbedFooter {
	if !item.Unreleased {
		return nil
	}
	return &discordgo.MessageEmbedFooter{Text: itemFooterText(item)}
}

func itemFooterText(item kb.Item) string {
	if item.Unreleased {
		return "WFCD item data · Unreleased, not obtainable in game"
	}
	return "WFCD item data"
}

func itemDescription(item kb.Item) string {
	parts := make([]string, 0, 3)
	switch item.Category {
	case "Mods":
		parts = appendNonEmpty(parts, item.ItemType, item.Rarity)
		if item.Tradable {
			parts = append(parts, "Tradable")
		}
	default:
		if item.Category != "" && item.Category != "Warframes" {
			parts = append(parts, item.Category)
		}
		parts = appendNonEmpty(parts, item.ItemType)
	}
	return strings.Join(parts, " · ")
}

func addModFields(embed *discordgo.MessageEmbed, item kb.Item) {
	if effects := cleanEffects(item.Effects); effects != "" {
		embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
			Name:  "At Max Rank",
			Value: truncateRunes(effects, 1024),
		})
	}
	if value, ok := itemStat(item, "max_rank"); ok {
		embed.Fields = append(embed.Fields, statField("Max Rank", value))
	}
	if value, ok := itemStat(item, "base_drain"); ok {
		embed.Fields = append(embed.Fields, statField("Base Drain", value))
	}
}

type itemStatField struct {
	key   string
	label string
}

var weaponStatFields = []itemStatField{
	{"total_damage", "Total Damage"},
	{"crit_chance", "Crit Chance"},
	{"crit_multiplier", "Crit Damage"},
	{"status_chance", "Status Chance"},
	{"fire_rate", "Fire Rate"},
	{"magazine_size", "Magazine"},
	{"reload_time", "Reload"},
	{"multishot", "Multishot"},
	{"accuracy", "Accuracy"},
}

func addWeaponFields(embed *discordgo.MessageEmbed, item kb.Item) {
	addFields(embed, item, weaponStatFields)
	addMasteryField(embed, item)
}

var warframeStatFields = []itemStatField{
	{"health", "Health"},
	{"shield", "Shield"},
	{"armor", "Armor"},
	{"energy", "Energy"},
	{"sprint_speed", "Sprint Speed"},
}

func addWarframeFields(embed *discordgo.MessageEmbed, item kb.Item) {
	addFields(embed, item, warframeStatFields)
	addMasteryField(embed, item)
}

func addFields(embed *discordgo.MessageEmbed, item kb.Item, fields []itemStatField) {
	for _, field := range fields {
		if value, ok := itemStat(item, field.key); ok {
			embed.Fields = append(embed.Fields, statField(field.label, value))
		}
	}
}

func addMasteryField(embed *discordgo.MessageEmbed, item kb.Item) {
	if item.MasteryRank != nil {
		embed.Fields = append(embed.Fields, statField("Mastery", strconv.Itoa(*item.MasteryRank)))
		return
	}
	if value, ok := itemStat(item, "mastery_rank"); ok {
		embed.Fields = append(embed.Fields, statField("Mastery", value))
	}
}

func statField(name, value string) *discordgo.MessageEmbedField {
	return &discordgo.MessageEmbedField{Name: name, Value: value, Inline: true}
}

func itemStat(item kb.Item, key string) (string, bool) {
	value, ok := item.Stats[key]
	if !ok {
		return "", false
	}
	text := formatItemNumber(value)
	switch unit := item.Units[key]; unit {
	case "":
	case "%":
		text += "%"
	case "x":
		text += "x"
	case "s":
		text += "s"
	default:
		text += " " + unit
	}
	return text, true
}

func formatItemNumber(value float64) string {
	rounded := math.Round(value*100) / 100
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

func cleanEffects(effects []string) string {
	cleaned := make([]string, 0, len(effects))
	for _, effect := range effects {
		effect = strings.TrimSpace(effectMarkupPattern.ReplaceAllString(effect, ""))
		if effect != "" {
			cleaned = append(cleaned, effect)
		}
	}
	return strings.Join(cleaned, "\n")
}

func truncateRunes(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	if max <= 1 {
		return string(runes[:max])
	}
	return string(runes[:max-1]) + "…"
}

func appendNonEmpty(values []string, candidates ...string) []string {
	for _, candidate := range candidates {
		if candidate != "" {
			values = append(values, candidate)
		}
	}
	return values
}

func itemColor(item kb.Item) int {
	if item.Category == "Mods" {
		switch item.Rarity {
		case "Legendary":
			return 0xE5E4E2
		case "Rare":
			return 0xE5C07B
		case "Uncommon":
			return 0xB8C4C9
		case "Common":
			return 0xB08D57
		default:
			return 0x5865F2
		}
	}
	switch item.Category {
	case "Primary":
		return 0xE67E22
	case "Secondary":
		return 0x3498DB
	case "Melee":
		return 0xE74C3C
	case "Warframes":
		return 0x9B59B6
	case "Arch-Gun":
		return 0x1ABC9C
	case "Arch-Melee":
		return 0x16A085
	default:
		return 0x5865F2
	}
}
