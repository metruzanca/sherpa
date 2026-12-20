package discord

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestAnswerComponents(t *testing.T) {
	components := answerComponents(true)
	if len(components) != 1 {
		t.Fatalf("expected one action row, got %d", len(components))
	}
	row, ok := components[0].(discordgo.ActionsRow)
	if !ok {
		t.Fatalf("expected an action row, got %T", components[0])
	}
	if len(row.Components) != 3 {
		t.Fatalf("expected three buttons, got %d", len(row.Components))
	}
	want := []string{answerUpID, answerDownID, answerTraceID}
	for index, id := range want {
		button, ok := row.Components[index].(discordgo.Button)
		if !ok {
			t.Fatalf("button %d is %T", index, row.Components[index])
		}
		if button.CustomID != id {
			t.Fatalf("button %d custom id = %q, want %q", index, button.CustomID, id)
		}
	}
	if button := row.Components[2].(discordgo.Button); button.Label != "Why this answer?" {
		t.Fatalf("trace button label = %q", button.Label)
	}
}

func TestAnswerComponentsWithoutRatings(t *testing.T) {
	components := answerComponents(false)
	row, ok := components[0].(discordgo.ActionsRow)
	if !ok {
		t.Fatalf("expected an action row, got %T", components[0])
	}
	if len(row.Components) != 1 {
		t.Fatalf("expected only the trace button, got %d", len(row.Components))
	}
	button, ok := row.Components[0].(discordgo.Button)
	if !ok || button.CustomID != answerTraceID {
		t.Fatalf("unexpected trace button: %#v", row.Components[0])
	}
}

func TestFeedbackPromptRow(t *testing.T) {
	row := feedbackPromptRow("123456789012345678")
	if len(row.Components) != 1 {
		t.Fatalf("expected one button, got %d", len(row.Components))
	}
	button, ok := row.Components[0].(discordgo.Button)
	if !ok {
		t.Fatalf("expected a button, got %T", row.Components[0])
	}
	if button.CustomID != feedbackOpenPrefix+"123456789012345678" {
		t.Fatalf("custom id = %q", button.CustomID)
	}
}

func TestFeedbackModal(t *testing.T) {
	response := feedbackModal("123456789012345678")
	if response.Type != discordgo.InteractionResponseModal {
		t.Fatalf("response type = %v", response.Type)
	}
	if response.Data.CustomID != feedbackModalPrefix+"123456789012345678" {
		t.Fatalf("modal custom id = %q", response.Data.CustomID)
	}
	if len([]rune(response.Data.Title)) > 45 {
		t.Fatalf("modal title too long: %d", len([]rune(response.Data.Title)))
	}
	if len(response.Data.Components) != 1 {
		t.Fatalf("expected one action row, got %d", len(response.Data.Components))
	}
	row, ok := response.Data.Components[0].(discordgo.ActionsRow)
	if !ok || len(row.Components) != 1 {
		t.Fatalf("unexpected modal row: %#v", response.Data.Components[0])
	}
	input, ok := row.Components[0].(discordgo.TextInput)
	if !ok {
		t.Fatalf("expected a text input, got %T", row.Components[0])
	}
	if input.CustomID != feedbackInputID || !input.Required || input.MaxLength != suggestionMaxChars {
		t.Fatalf("unexpected input: %#v", input)
	}
	if len([]rune(input.Label)) > 45 {
		t.Fatalf("input label too long: %d", len([]rune(input.Label)))
	}
}

func TestTraceComponents(t *testing.T) {
	components := traceComponents("123456789012345678")
	if len(components) != 1 {
		t.Fatalf("expected one action row, got %d", len(components))
	}
	row, ok := components[0].(discordgo.ActionsRow)
	if !ok || len(row.Components) != 1 {
		t.Fatalf("unexpected trace row: %#v", components[0])
	}
	button, ok := row.Components[0].(discordgo.Button)
	if !ok || button.CustomID != suggestionButtonPrefix+"123456789012345678" {
		t.Fatalf("unexpected trace button: %#v", row.Components[0])
	}
}
