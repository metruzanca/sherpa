package discord

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/llm"
)

// replyContext splits the replied-to message into the part that may feed the
// answer and the part that may feed vision. A mention answers from the current
// message alone, so its replied text, links, and history are dropped, but an
// image on that message still reaches the model.
func replyContext(mentioned bool, referenced *discordgo.Message) (textSource, imageSource *discordgo.Message) {
	if mentioned {
		return nil, referenced
	}
	return referenced, referenced
}

// visionImages collects image attachments from the current message and the
// message it replies to, so the model can look at a screenshot of a build.
func (b *Bot) visionImages(current *discordgo.MessageCreate, referenced *discordgo.Message) []llm.Image {
	if !b.Config.VisionEnabled {
		return nil
	}

	maxImages := b.Config.VisionMaxImages
	if maxImages <= 0 {
		maxImages = 4
	}
	maxMB := b.Config.VisionMaxMB
	if maxMB <= 0 {
		maxMB = 8
	}
	maxBytes := int64(maxMB) * 1024 * 1024
	detail := strings.ToLower(strings.TrimSpace(b.Config.VisionDetail))
	switch detail {
	case "low", "high", "auto":
	default:
		detail = "auto"
	}

	images := 0
	result := make([]llm.Image, 0, maxImages)
	add := func(attachments []*discordgo.MessageAttachment, label string) {
		for _, attachment := range attachments {
			if images >= maxImages {
				return
			}
			if attachment == nil {
				continue
			}
			if !supportedImageType(attachment.ContentType) {
				log.Debug("skipping unsupported image attachment", "filename", attachment.Filename, "type", attachment.ContentType)
				continue
			}
			if attachment.Size <= 0 || int64(attachment.Size) > maxBytes {
				log.Debug("skipping oversized image attachment", "filename", attachment.Filename, "size", attachment.Size)
				continue
			}

			imageURL := attachmentURL(attachment)
			if imageURL == "" {
				log.Debug("skipping image attachment without a Discord URL", "filename", attachment.Filename)
				continue
			}

			result = append(result, llm.Image{
				Label:  fmt.Sprintf("%s: %s", label, attachment.Filename),
				URL:    imageURL,
				Detail: detail,
			})
			images++
		}
	}

	if current != nil {
		add(current.Attachments, "Current message image")
	}
	if referenced != nil {
		add(referenced.Attachments, "Referenced message image")
	}

	return result
}

func supportedImageType(contentType string) bool {
	contentType = strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch contentType {
	case "image/png", "image/jpeg", "image/jpg", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func attachmentURL(attachment *discordgo.MessageAttachment) string {
	for _, candidate := range []string{attachment.URL, attachment.ProxyURL} {
		if candidate == "" {
			continue
		}
		parsed, err := url.Parse(candidate)
		if err != nil || parsed.Scheme != "https" {
			continue
		}
		host := strings.ToLower(parsed.Hostname())
		if strings.HasSuffix(host, ".discordapp.com") || strings.HasSuffix(host, ".discordapp.net") {
			return candidate
		}
	}
	return ""
}
