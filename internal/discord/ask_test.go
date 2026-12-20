package discord

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestAskCommand(t *testing.T) {
	command := askCommand()
	if command.Name != askCommandName {
		t.Fatalf("command name = %q", command.Name)
	}
	if command.Description == "" {
		t.Fatal("ask command needs a description")
	}
	if len(command.Options) != 1 {
		t.Fatalf("expected one option, got %d", len(command.Options))
	}
	option := command.Options[0]
	if option.Name != "question" || option.Type != discordgo.ApplicationCommandOptionString {
		t.Fatalf("unexpected option: %#v", option)
	}
	if !option.Required {
		t.Fatal("question option must be required")
	}
	if command.IntegrationTypes == nil {
		t.Fatal("ask command needs integration types")
	}
	integrationTypes := *command.IntegrationTypes
	if !hasIntegrationType(integrationTypes, discordgo.ApplicationIntegrationGuildInstall) ||
		!hasIntegrationType(integrationTypes, discordgo.ApplicationIntegrationUserInstall) {
		t.Fatalf("unexpected integration types: %#v", integrationTypes)
	}
	if command.Contexts == nil {
		t.Fatal("ask command needs contexts")
	}
	contexts := *command.Contexts
	for _, want := range []discordgo.InteractionContextType{
		discordgo.InteractionContextGuild,
		discordgo.InteractionContextBotDM,
		discordgo.InteractionContextPrivateChannel,
	} {
		if !hasContext(contexts, want) {
			t.Fatalf("missing context %v in %#v", want, contexts)
		}
	}
}

func TestGuildCommandsStayGuildOnly(t *testing.T) {
	for _, command := range []*discordgo.ApplicationCommand{lookupCommand(), aboutCommand(), memoryCommand()} {
		if command.IntegrationTypes == nil || len(*command.IntegrationTypes) != 1 ||
			(*command.IntegrationTypes)[0] != discordgo.ApplicationIntegrationGuildInstall {
			t.Errorf("%s integration types = %#v", command.Name, command.IntegrationTypes)
		}
		if command.Contexts == nil || len(*command.Contexts) != 1 ||
			(*command.Contexts)[0] != discordgo.InteractionContextGuild {
			t.Errorf("%s contexts = %#v", command.Name, command.Contexts)
		}
	}
}

func TestCommandsForScope(t *testing.T) {
	commands := []*discordgo.ApplicationCommand{askCommand(), lookupCommand()}
	global := commandsForScope(commands, "")
	if global[0].IntegrationTypes == nil || global[0].Contexts == nil {
		t.Fatal("global commands should keep their installation contexts")
	}
	guild := commandsForScope(commands, testGuildID)
	if len(guild) != len(commands) {
		t.Fatalf("expected %d guild commands, got %d", len(commands), len(guild))
	}
	for _, command := range guild {
		if command.IntegrationTypes != nil || command.Contexts != nil {
			t.Fatalf("guild command %s should not carry global contexts", command.Name)
		}
	}
	if commands[0].IntegrationTypes == nil {
		t.Fatal("scoping must not mutate the original command")
	}
}

func TestCommandBatchesKeepAskGlobal(t *testing.T) {
	batches := commandBatches(testGuildID)
	if len(batches) != 2 {
		t.Fatalf("expected global and guild batches, got %d", len(batches))
	}
	if batches[0].GuildID != "" || len(batches[0].Commands) != 1 || batches[0].Commands[0].Name != askCommandName {
		t.Fatalf("unexpected global batch: %#v", batches[0])
	}
	if batches[0].Commands[0].IntegrationTypes == nil || batches[0].Commands[0].Contexts == nil {
		t.Fatal("global ask command should keep its installation contexts")
	}
	if batches[1].GuildID != testGuildID {
		t.Fatalf("unexpected guild batch scope: %q", batches[1].GuildID)
	}
	for _, command := range batches[1].Commands {
		if command.Name == askCommandName {
			t.Fatal("/ask should not be duplicated as a guild command")
		}
		if command.IntegrationTypes != nil || command.Contexts != nil {
			t.Fatalf("guild command %s should not carry global contexts", command.Name)
		}
	}

	global := commandBatches("")
	if len(global) != 1 || global[0].GuildID != "" || len(global[0].Commands) != 4 {
		t.Fatalf("expected one global batch with all commands: %#v", global)
	}
}

func TestAskEphemeral(t *testing.T) {
	dm := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		Context: discordgo.InteractionContextBotDM,
	}}
	if askEphemeral(dm) {
		t.Fatal("bot DM answers should be visible")
	}

	guildInstall := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		Context: discordgo.InteractionContextGuild,
		AuthorizingIntegrationOwners: map[discordgo.ApplicationIntegrationType]string{
			discordgo.ApplicationIntegrationGuildInstall: testGuildID,
		},
	}}
	if askEphemeral(guildInstall) {
		t.Fatal("guild-installed answers should be public")
	}

	userInstallOnly := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		Context: discordgo.InteractionContextGuild,
		AuthorizingIntegrationOwners: map[discordgo.ApplicationIntegrationType]string{
			discordgo.ApplicationIntegrationUserInstall: testUserID,
		},
	}}
	if !askEphemeral(userInstallOnly) {
		t.Fatal("user-installed answers in a guild should be ephemeral")
	}

	private := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		Context: discordgo.InteractionContextPrivateChannel,
	}}
	if askEphemeral(private) {
		t.Fatal("private channel answers should be visible to everyone in the DM")
	}
}

func TestUserInstallLink(t *testing.T) {
	link := userInstallLink(testUserID)
	if !strings.Contains(link, "client_id="+testUserID) {
		t.Fatalf("link missing client id: %q", link)
	}
	if !strings.Contains(link, "integration_type=1") {
		t.Fatalf("link missing user install integration type: %q", link)
	}
	if !strings.Contains(link, "scope=applications.commands") {
		t.Fatalf("link missing commands scope: %q", link)
	}
	if strings.Contains(link, "bot") {
		t.Fatalf("user install link should not request the bot scope: %q", link)
	}
}

func hasIntegrationType(types []discordgo.ApplicationIntegrationType, want discordgo.ApplicationIntegrationType) bool {
	for _, value := range types {
		if value == want {
			return true
		}
	}
	return false
}

func hasContext(contexts []discordgo.InteractionContextType, want discordgo.InteractionContextType) bool {
	for _, value := range contexts {
		if value == want {
			return true
		}
	}
	return false
}
