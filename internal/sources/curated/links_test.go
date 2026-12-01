package curated

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// bannedHosts are hosts that must never appear in curated guidance. The Fandom
// wiki is retired and diverged from the live game. Video hosts cannot be cited
// or watched by the bot.
var bannedHosts = []string{
	"fandom.com",
	"youtube.com",
	"youtu.be",
	"medal.tv",
	"twitch.tv",
}

var anyURL = regexp.MustCompile(`https?://[^\s)<>"']+`)

// TestGuidesLinkToLiveWikiOnly keeps the wiki migration from regressing. It walks
// the real guidance directory so a bad link fails the build, not the bot.
func TestGuidesLinkToLiveWikiOnly(t *testing.T) {
	root := filepath.Join("..", "..", "..", "curated", "warframe")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("cannot read curated guides: %v", err)
	}
	guides := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		guides++
		path := filepath.Join(root, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v", entry.Name(), err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			for _, link := range anyURL.FindAllString(line, -1) {
				lower := strings.ToLower(link)
				for _, host := range bannedHosts {
					if strings.Contains(lower, host) {
						t.Errorf("%s links to banned host %q: %s", entry.Name(), host, link)
					}
				}
				if strings.Contains(lower, "warframe.com") && !strings.HasPrefix(lower, "https://wiki.warframe.com/") {
					t.Errorf("%s links to non-wiki warframe host: %s", entry.Name(), link)
				}
			}
		}
	}
	if guides == 0 {
		t.Fatal("no curated guides found, the path is wrong")
	}
}
