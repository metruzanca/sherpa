package discord

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func visionBot(maxImages, maxMB int) *Bot {
	return &Bot{Config: Config{
		VisionEnabled:   true,
		VisionMaxImages: maxImages,
		VisionMaxMB:     maxMB,
		VisionDetail:    "auto",
	}}
}

func visionMessage(id, content string) *discordgo.MessageCreate {
	return &discordgo.MessageCreate{Message: &discordgo.Message{
		ID:      id,
		Content: content,
	}}
}

func TestVisionImagesIncludesCurrentAndReferencedImages(t *testing.T) {
	bot := visionBot(4, 8)
	current := visionMessage("1", "what is this?")
	current.Attachments = []*discordgo.MessageAttachment{
		{
			Filename:    "current.png",
			ContentType: "image/png",
			Size:        1000,
			URL:         "https://cdn.discordapp.com/attachments/1/2/current.png",
		},
	}
	referenced := &discordgo.Message{
		ID: "ref",
		Attachments: []*discordgo.MessageAttachment{
			{
				Filename:    "referenced.jpg",
				ContentType: "image/jpeg",
				Size:        2000,
				URL:         "https://media.discordapp.net/attachments/3/4/referenced.jpg",
			},
		},
	}

	images := bot.visionImages(current, referenced)

	if len(images) != 2 {
		t.Fatalf("expected 2 images, got %d", len(images))
	}
	if images[0].Label == "" || images[0].URL != "https://cdn.discordapp.com/attachments/1/2/current.png" {
		t.Fatalf("unexpected current image: %#v", images[0])
	}
	if images[0].Detail != "auto" {
		t.Fatalf("unexpected detail: %q", images[0].Detail)
	}
	if images[1].URL != "https://media.discordapp.net/attachments/3/4/referenced.jpg" {
		t.Fatalf("unexpected referenced image: %#v", images[1])
	}
}

func TestVisionImagesFiltersUnsupportedOversizedAndForeign(t *testing.T) {
	bot := visionBot(2, 1)
	current := visionMessage("1", "look")
	current.Attachments = []*discordgo.MessageAttachment{
		{Filename: "notes.txt", ContentType: "text/plain", Size: 100, URL: "https://cdn.discordapp.com/notes.txt"},
		{Filename: "huge.png", ContentType: "image/png", Size: 2 * 1024 * 1024, URL: "https://cdn.discordapp.com/huge.png"},
		{Filename: "external.png", ContentType: "image/png", Size: 100, URL: "https://example.com/external.png"},
		{Filename: "ok.webp", ContentType: "image/webp", Size: 100, URL: "https://cdn.discordapp.com/ok.webp"},
	}

	images := bot.visionImages(current, nil)

	if len(images) != 1 || images[0].URL != "https://cdn.discordapp.com/ok.webp" {
		t.Fatalf("expected only the webp, got %#v", images)
	}
}

func TestVisionImagesRespectsMaxImages(t *testing.T) {
	bot := visionBot(2, 8)
	current := visionMessage("1", "look")
	current.Attachments = []*discordgo.MessageAttachment{
		{Filename: "a.png", ContentType: "image/png", Size: 100, URL: "https://cdn.discordapp.com/a.png"},
		{Filename: "b.png", ContentType: "image/png", Size: 100, URL: "https://cdn.discordapp.com/b.png"},
		{Filename: "c.png", ContentType: "image/png", Size: 100, URL: "https://cdn.discordapp.com/c.png"},
	}

	if images := bot.visionImages(current, nil); len(images) != 2 {
		t.Fatalf("expected 2 images, got %d", len(images))
	}
}

func TestReplyContextKeepsReplyImagesOnMention(t *testing.T) {
	referenced := &discordgo.Message{
		ID: "ref",
		Attachments: []*discordgo.MessageAttachment{
			{
				Filename:    "build.png",
				ContentType: "image/png",
				Size:        1000,
				URL:         "https://cdn.discordapp.com/attachments/1/2/build.png",
			},
		},
	}

	text, imageSource := replyContext(true, referenced)
	if text != nil {
		t.Fatalf("mention should drop the replied text, got %#v", text)
	}

	bot := visionBot(4, 8)
	images := bot.visionImages(visionMessage("1", "<@bot>"), imageSource)
	if len(images) != 1 || images[0].URL != "https://cdn.discordapp.com/attachments/1/2/build.png" {
		t.Fatalf("expected the replied image, got %#v", images)
	}
}

func TestReplyContextKeepsReplyToBot(t *testing.T) {
	referenced := &discordgo.Message{ID: "ref"}

	text, imageSource := replyContext(false, referenced)
	if text != referenced || imageSource != referenced {
		t.Fatalf("reply to the bot should keep the reference: text=%#v images=%#v", text, imageSource)
	}
}

func TestVisionImagesDisabled(t *testing.T) {
	bot := &Bot{Config: Config{VisionEnabled: false}}
	current := visionMessage("1", "look")
	current.Attachments = []*discordgo.MessageAttachment{
		{Filename: "a.png", ContentType: "image/png", Size: 100, URL: "https://cdn.discordapp.com/a.png"},
	}

	if images := bot.visionImages(current, nil); len(images) != 0 {
		t.Fatalf("expected no images when disabled, got %#v", images)
	}
}

func TestAttachmentURLRequiresHTTPSDiscordHost(t *testing.T) {
	if got := attachmentURL(&discordgo.MessageAttachment{URL: "http://cdn.discordapp.com/a.png"}); got != "" {
		t.Fatalf("expected http to be rejected, got %q", got)
	}
	if got := attachmentURL(&discordgo.MessageAttachment{ProxyURL: "https://cdn.discordapp.com/a.png"}); got != "https://cdn.discordapp.com/a.png" {
		t.Fatalf("expected proxy fallback, got %q", got)
	}
}
