package agent

import (
	"strings"
	"testing"
)

func TestValidateCitations(t *testing.T) {
	allowed := map[string]bool{
		"https://wiki.warframe.com/w/Serration":     true,
		"https://wiki.warframe.com/w/Heavy_Caliber": true,
	}

	text := "Serration adds [base damage](https://wiki.warframe.com/w/Serration). " +
		"Heavy Caliber also adds [base damage](https://wiki.warframe.com/w/Heavy_Caliber), but hurts accuracy."
	result := ValidateCitations(text, allowed)

	if result.Links != 2 {
		t.Fatalf("expected 2 links, got %d: %q", result.Links, result.Text)
	}
	if result.Invalid != 0 {
		t.Fatalf("expected 0 invalid links, got %d", result.Invalid)
	}
}

func TestValidateCitationsKeepsParenthesizedURL(t *testing.T) {
	allowed := map[string]bool{"https://wiki.warframe.com/w/Vinquibus_(Primary)": true}
	text := "Vinquibus leads at 3.2x ([Vinquibus](https://wiki.warframe.com/w/Vinquibus_(Primary)))."
	result := ValidateCitations(text, allowed)
	if result.Invalid != 0 {
		t.Fatalf("expected no invalid links, got %d: %q", result.Invalid, result.Text)
	}
	if result.Links != 1 {
		t.Fatalf("expected one link, got %d: %q", result.Links, result.Text)
	}
	if !strings.Contains(result.Text, "https://wiki.warframe.com/w/Vinquibus_(Primary)") {
		t.Fatalf("parenthesized URL was lost: %q", result.Text)
	}
}

func TestValidateCitationsStripsFooterLink(t *testing.T) {
	allowed := map[string]bool{"https://wiki.warframe.com/w/Critical_Deceleration": true}
	text := "Critical Deceleration is a Corrupted shotgun mod that raises critical chance but lowers fire rate. " +
		"See [Critical Deceleration](https://wiki.warframe.com/w/Critical_Deceleration)."
	result := ValidateCitations(text, allowed)
	if strings.Contains(result.Text, "See [") {
		t.Fatalf("footer link was not stripped: %q", result.Text)
	}
	if !strings.HasSuffix(result.Text, "fire rate.") {
		t.Fatalf("unexpected text: %q", result.Text)
	}
}

func TestValidateCitationsStripsStandaloneFooterLink(t *testing.T) {
	allowed := map[string]bool{"https://wiki.warframe.com/w/Focus": true}
	text := "Focus is the system where you spend Focus Points to unlock a school. " +
		"[Focus](https://wiki.warframe.com/w/Focus)"
	result := ValidateCitations(text, allowed)
	if strings.Contains(result.Text, "[Focus](") {
		t.Fatalf("standalone footer link was not stripped: %q", result.Text)
	}
	if !strings.HasSuffix(result.Text, "school.") {
		t.Fatalf("unexpected text: %q", result.Text)
	}
}

func TestValidateCitationsStripsInvalid(t *testing.T) {
	allowed := map[string]bool{"https://wiki.warframe.com/w/Serration": true}
	text := "Serration adds [base damage](https://wiki.warframe.com/w/Serration) and [a made up page](https://example.com/fake)."
	result := ValidateCitations(text, allowed)

	if result.Links != 1 {
		t.Fatalf("expected 1 link, got %d: %q", result.Links, result.Text)
	}
	if result.Invalid != 1 {
		t.Fatalf("expected 1 invalid link, got %d", result.Invalid)
	}
	if strings.Contains(result.Text, "https://example.com/fake") {
		t.Fatalf("invalid URL survived: %q", result.Text)
	}
	if !strings.Contains(result.Text, "a made up page") {
		t.Fatalf("invalid link text was removed: %q", result.Text)
	}
}

func TestValidateCitationsCapsDistinctLinks(t *testing.T) {
	allowed := map[string]bool{
		"https://wiki.warframe.com/w/A": true,
		"https://wiki.warframe.com/w/B": true,
		"https://wiki.warframe.com/w/C": true,
		"https://wiki.warframe.com/w/D": true,
	}
	text := "[A](https://wiki.warframe.com/w/A) [B](https://wiki.warframe.com/w/B) " +
		"[C](https://wiki.warframe.com/w/C) [D](https://wiki.warframe.com/w/D)"
	result := ValidateCitations(text, allowed)

	if result.Links != 3 {
		t.Fatalf("expected 3 links, got %d: %q", result.Links, result.Text)
	}
	if strings.Contains(result.Text, "](https://wiki.warframe.com/w/D)") {
		t.Fatalf("fourth link survived: %q", result.Text)
	}
}

func TestValidateCitationsAllowsSectionAnchors(t *testing.T) {
	allowed := map[string]bool{"https://wiki.warframe.com/w/Serration": true}
	text := "[Serration](https://wiki.warframe.com/w/Serration#Stats) adds base damage."
	result := ValidateCitations(text, allowed)

	if result.Links != 1 || result.Invalid != 0 {
		t.Fatalf("expected anchor to be allowed, got links=%d invalid=%d", result.Links, result.Invalid)
	}
}

func TestValidateCitationsStripsBareURLs(t *testing.T) {
	result := ValidateCitations("See https://example.com/fake for details.", nil)
	if strings.Contains(result.Text, "https://example.com/fake") {
		t.Fatalf("bare URL survived: %q", result.Text)
	}
}
