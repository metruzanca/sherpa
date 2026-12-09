package agent

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/metruzanca/sherpa/internal/kb"
)

const noSourceReply = "I don't have a sourced answer for that, so I won't guess."

func noTestedBuildReply(item string) string {
	return fmt.Sprintf("I don't have a tested %s build, so I won't invent one. Ask me for its stats or the general modding pattern.", item)
}

// groundingIssue is what a source check found wrong with one answer.
type groundingIssue struct {
	unsourced       []DetectedName
	untestedLoadout bool
	buildItem       string
	uncitedStat     bool
}

func (i groundingIssue) any() bool {
	return i.untestedLoadout || len(i.unsourced) > 0 || i.uncitedStat
}

func (i groundingIssue) reason() string {
	switch {
	case i.untestedLoadout:
		return "untested-loadout"
	case len(i.unsourced) > 0:
		return "unsourced-name"
	case i.uncitedStat:
		return "uncited-stat"
	default:
		return ""
	}
}

func (i groundingIssue) refusal() string {
	if i.untestedLoadout && i.buildItem != "" {
		return noTestedBuildReply(i.buildItem)
	}
	return noSourceReply
}

func (i groundingIssue) directive() string {
	var b strings.Builder
	b.WriteString("Source check failed. Rewrite the answer now. Do not call any tools.\n")
	if i.untestedLoadout {
		fmt.Fprintf(&b, "- No guide gives a %s loadout. Remove the mod list. Say you have no tested %s build, then give at most the general pattern in words.\n", i.buildItem, i.buildItem)
	}
	if len(i.unsourced) > 0 {
		fmt.Fprintf(&b, "- These names are not in any source: %s. Remove them, or use only names that appear in GUIDANCE, FACTS, item_data, or a tool result.\n", joinDetected(i.unsourced))
	}
	if i.uncitedStat {
		b.WriteString("- The answer states a number without a source link. Add an inline link to the source for that number, or remove the number.\n")
	}
	b.WriteString("If the answer cannot be supported, say you do not have a sourced answer.")
	return b.String()
}

// groundingExempt lists the answer kinds that do not need a source check.
func (a *Agent) groundingExempt(req Request) bool {
	return req.Myth ||
		len(req.Images) > 0 ||
		req.AllowPrice ||
		req.FactType == "meta" ||
		isSocialPrompt(req.Prompt) ||
		isFashionPrompt(req.Prompt)
}

// searchExempt reports requests where a knowledge search is not the answer
// path: prices come from the market tools, and social, fashion, and screenshot
// prompts are not game facts. Myth and meta still search, because their guides
// are the only source.
func searchExempt(req Request) bool {
	return req.AllowPrice ||
		len(req.Images) > 0 ||
		isSocialPrompt(req.Prompt) ||
		isFashionPrompt(req.Prompt)
}

// refuseBeforeModel returns a canned no-source reply when the request has no
// usable source at all. Social, fashion, meta, myth, screenshot, and price
// requests are handled by the model instead.
func (a *Agent) refuseBeforeModel(req Request) (string, bool) {
	if a.groundingExempt(req) {
		return "", false
	}
	// Model-driven retrieval has not happened yet, so an empty pack is not a
	// missing source. The search tools decide that.
	if req.ModelRetrieval {
		return "", false
	}
	if len(req.Facts)+len(req.Guidance)+len(req.Items)+len(req.Deprecated) > 0 {
		return "", false
	}
	if a.Items != nil && looksLikeItemLookup(req.Prompt) {
		return "", false
	}
	return noSourceReply, true
}

// looksLikeItemLookup keeps the no-source gate from blocking a question the
// item tool can answer, such as a ranking or a stat filter.
func looksLikeItemLookup(prompt string) bool {
	lower := strings.ToLower(prompt)
	for _, term := range []string{
		"which", "highest", "lowest", "most", "least", "rank", "stats", "stat",
		"armor", "health", "shield", "energy", "damage", "crit", "status",
		"multishot", "fire rate", "range", "duration", "efficiency", "strength",
		"speed", "mastery rank", "magazine", "reload",
	} {
		if strings.Contains(lower, term) {
			return true
		}
	}
	return false
}

// groundingIssues compares an answer against the source text that produced it.
// A specific loadout needs a guide for that item. Every named item and every
// stat number needs to appear in a source.
func (a *Agent) groundingIssues(req Request, text, toolText string, names *NameSet, allowed map[string]bool) groundingIssue {
	var issue groundingIssue
	if names == nil || strings.TrimSpace(text) == "" {
		return issue
	}
	detected := names.Find(text)
	grounding := normalizeText(a.groundingText(req, toolText))
	refusal := isRefusal(text)

	seen := make(map[string]bool, len(detected))
	for _, name := range detected {
		if name.Words < 2 || seen[name.Key] {
			continue
		}
		seen[name.Key] = true
		if containsKey(grounding, name.Key) {
			continue
		}
		issue.unsourced = append(issue.unsourced, name)
	}

	if item, ok := buildItem(req); ok && hasBuildIntent(req.Prompt) {
		mods := modNames(detected)
		if len(mods) >= 3 && !loadoutSupported(item, mods, req.Guidance) {
			issue.untestedLoadout = true
			issue.buildItem = item.Name
		}
	}

	if !refusal && hasStatClaim(text) && len(allowed) > 0 {
		if ValidateCitations(text, allowed).Links == 0 {
			issue.uncitedStat = true
		}
	}
	return issue
}

// groundingText is everything the answer is allowed to draw a name or number
// from. It deliberately excludes the system prompt, so a name that only appears
// in an instruction does not count as sourced.
func (a *Agent) groundingText(req Request, toolText string) string {
	var b strings.Builder
	for _, fact := range req.Facts {
		b.WriteString(fact.Title)
		b.WriteString(" ")
		b.WriteString(fact.Heading)
		b.WriteString(" ")
		b.WriteString(fact.Text)
		b.WriteString("\n")
	}
	for _, guide := range req.Guidance {
		b.WriteString(guide.Title)
		b.WriteString(" ")
		b.WriteString(guide.Text)
		b.WriteString("\n")
	}
	b.WriteString(a.itemDataBlock(req))
	for _, page := range req.Deprecated {
		b.WriteString(page.Title)
		b.WriteString(" ")
		b.WriteString(page.SupersededBy)
		b.WriteString("\n")
	}
	b.WriteString(req.Prompt)
	b.WriteString("\n")
	b.WriteString(req.ReplyToText)
	b.WriteString("\n")
	for _, turn := range req.History {
		if turn.Role == "assistant" {
			continue
		}
		b.WriteString(turn.Content)
		b.WriteString("\n")
	}
	for _, fact := range req.Memory {
		b.WriteString(fact)
		b.WriteString("\n")
	}
	b.WriteString(toolText)
	return b.String()
}

var buildCategories = map[string]bool{
	"Warframes":  true,
	"Primary":    true,
	"Secondary":  true,
	"Melee":      true,
	"Arch-Gun":   true,
	"Arch-Melee": true,
}

func buildItem(req Request) (kb.Item, bool) {
	for _, item := range req.Items {
		if buildCategories[item.Category] {
			return item, true
		}
	}
	return kb.Item{}, false
}

func hasBuildIntent(prompt string) bool {
	lower := strings.ToLower(prompt)
	for _, term := range []string{
		"build", "loadout", "setup", "mod it", "mods", "how to mod",
		"how do i mod", "how should i mod", "modding", "forma",
	} {
		if strings.Contains(lower, term) {
			return true
		}
	}
	return false
}

func modNames(names []DetectedName) []DetectedName {
	var mods []DetectedName
	seen := make(map[string]bool)
	for _, name := range names {
		if name.Words < 2 {
			continue
		}
		if name.Category != "Mods" && name.Category != "Arcanes" {
			continue
		}
		if seen[name.Key] {
			continue
		}
		seen[name.Key] = true
		mods = append(mods, name)
	}
	return mods
}

// loadoutSupported reports whether a guide names the item and most of the
// answer's mods. A tested build guide for the item is enough on its own.
func loadoutSupported(item kb.Item, mods []DetectedName, guides []kb.Guidance) bool {
	itemKey, _ := nameKey(item.Name)
	if itemKey == "" {
		return false
	}
	for _, guide := range guides {
		guideText := normalizeText(guide.Title + " " + guide.Text)
		if !containsKey(guideText, itemKey) {
			continue
		}
		if guide.Build {
			return true
		}
		hits := 0
		for _, mod := range mods {
			if containsKey(guideText, mod.Key) {
				hits++
			}
		}
		if hits*2 > len(mods) {
			return true
		}
	}
	return false
}

var statClaimPattern = regexp.MustCompile(`(?i)\b\d+(?:\.\d+)?\s*(?:%|x|×|attacks?/sec|seconds?|s\b)|\b\d+\s+(?:weakpoint|headshot)\s+hits?\b`)

func hasStatClaim(text string) bool {
	return statClaimPattern.MatchString(text)
}

// IsRefusal reports whether a reply is one of the canned refusal phrasings.
// The trace uses it to mark an answer as a refusal without re-deriving the
// phrase list.
func IsRefusal(text string) bool {
	return isRefusal(text)
}

func isRefusal(text string) bool {
	lower := strings.ToLower(text)
	for _, phrase := range []string{
		"no sourced",
		"not have a sourced",
		"don't have a sourced",
		"do not have a sourced",
		"no tested build",
		"not have a tested",
		"don't have a tested",
		"do not have a tested",
		"no source",
		"won't guess",
		"will not guess",
		"can't confirm",
		"cannot confirm",
		"don't have a build",
		"do not have a build",
	} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func joinDetected(names []DetectedName) string {
	seen := make(map[string]bool, len(names))
	parts := make([]string, 0, len(names))
	for _, name := range names {
		if seen[name.Name] {
			continue
		}
		seen[name.Name] = true
		parts = append(parts, name.Name)
		if len(parts) >= 6 {
			break
		}
	}
	return strings.Join(parts, ", ")
}

func isSocialPrompt(prompt string) bool {
	lower := strings.ToLower(strings.TrimSpace(prompt))
	lower = strings.Trim(lower, "!?., ")
	if lower == "" {
		return false
	}
	words := strings.Fields(lower)
	if len(words) > 6 {
		return false
	}
	exact := map[string]bool{
		"hi": true, "hello": true, "hey": true, "yo": true, "sup": true,
		"whats up": true, "what's up": true, "how are you": true,
		"how's it going": true, "good morning": true, "good night": true,
		"thanks": true, "thank you": true, "ty": true, "cheers": true,
		"nice": true, "lol": true, "lmao": true, "gg": true,
		"good bot": true, "who are you": true, "what are you": true,
		"what do you run on": true, "who made you": true, "are you real": true,
	}
	if exact[lower] {
		return true
	}
	for _, prefix := range []string{
		"hi ", "hello ", "hey ", "thanks ", "thank you ", "how are you ",
		"what's up ", "whats up ", "good morning ", "good night ",
		"what do you run on ",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func isFashionPrompt(prompt string) bool {
	lower := strings.ToLower(prompt)
	for _, term := range []string{
		"fashion", "color", "colour", "skin", "syandana", "cape",
		"cosmetic", "look good", "looks good", "ephemera", "sigil",
		"armor set", "attachment",
	} {
		if strings.Contains(lower, term) {
			return true
		}
	}
	return false
}
