package mediawiki

import (
	"strings"

	"github.com/metruzanca/sherpa/internal/source"
	"golang.org/x/net/html"
)

// ExtractOptions controls optional extraction behavior.
type ExtractOptions struct {
	// TablesAsRecords turns wiki tables into one section per first-column
	// value, with each cell labeled by its column header. It is used for
	// pages whose tables carry per-item facts that must stay self-contained.
	TablesAsRecords bool
	// TabTables names the tabs whose tables should be read as one ordered
	// list. A tabber repeats its content across tabs, so it is skipped by
	// default. A release or vault table needs the source order, which grouping
	// by first column would destroy, so these tabs keep one labeled row per
	// line in table order.
	TabTables []string
}

// ExtractSections turns rendered wiki HTML into headed text sections. The
// intro before the first heading becomes the Overview section, with infobox
// stats appended so exact numbers are always retrieved with the intro.
// Navigation boxes, edit links, and scripts are skipped.
func ExtractSections(pageHTML string) []source.Section {
	return ExtractSectionsWithOptions(pageHTML, ExtractOptions{})
}

// ExtractSectionsWithOptions is ExtractSections with per-page extraction
// options.
func ExtractSectionsWithOptions(pageHTML string, opts ExtractOptions) []source.Section {
	root, err := html.Parse(strings.NewReader(pageHTML))
	if err != nil {
		return nil
	}
	stats := extractInfobox(root)
	e := &extractor{
		tablesAsRecords: opts.TablesAsRecords,
		tabTables:       tabTableSet(opts.TabTables),
	}
	e.walk(root)
	e.flush()
	sections := e.sections
	if stats.Text == "" {
		return sections
	}
	for i := range sections {
		if sections[i].Heading == "Overview" {
			sections[i].Text = strings.TrimSpace(sections[i].Text + "\n\nKey stats:\n" + stats.Text)
			return sections
		}
	}
	return append([]source.Section{stats}, sections...)
}

// extractInfobox turns the first infobox into key/value stat lines.
func extractInfobox(root *html.Node) source.Section {
	box := findClass(root, "infobox")
	if box == nil {
		return source.Section{}
	}
	lines := make([]string, 0, 16)
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type != html.ElementNode || shouldSkipInfobox(n) {
			return
		}
		switch {
		case hasClass(n, "title"):
			return
		case hasClass(n, "header"):
			if text := cleanNodeText(n); text != "" {
				lines = append(lines, text+":")
			}
			return
		case hasClass(n, "row"):
			label := childClassText(n, "label")
			value := childClassText(n, "value")
			switch {
			case label != "" && value != "":
				lines = append(lines, label+": "+value)
			case value != "":
				lines = append(lines, value)
			}
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(box)

	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.Join(strings.Fields(stripURLs(line)), " ")
		if line == "" || strings.Contains(line, "Update Infobox Data") {
			continue
		}
		cleaned = append(cleaned, line)
	}
	text := strings.Join(cleaned, "\n")
	if len([]rune(text)) < 20 {
		return source.Section{}
	}
	return source.Section{Heading: "Stats", Text: text}
}

func findClass(n *html.Node, class string) *html.Node {
	if n.Type == html.ElementNode && hasClass(n, class) {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := findClass(child, class); found != nil {
			return found
		}
	}
	return nil
}

func childClassText(n *html.Node, class string) string {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.ElementNode && hasClass(child, class) {
			return cleanNodeText(child)
		}
	}
	return ""
}

func cleanNodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
			b.WriteByte(' ')
			return
		}
		if node.Type != html.ElementNode {
			return
		}
		if hasClass(node, "tooltip") {
			if name := nodeAttr(node, "data-param-name"); name != "" {
				b.WriteString(name)
				b.WriteByte(' ')
			}
			return
		}
		if shouldSkipInfobox(node) {
			return
		}
		if node.Data == "br" {
			b.WriteByte(' ')
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func shouldSkipInfobox(n *html.Node) bool {
	switch n.Data {
	case "script", "style", "noscript", "svg", "canvas", "img", "button":
		return true
	}
	return hasClass(n, "main-image", "button-c-pre", "tabber", "icon", "noSelect", "mw-customtoggle", "mw-collapsible-toggle")
}

func nodeAttr(n *html.Node, key string) string {
	for _, attr := range n.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func stripURLs(text string) string {
	fields := strings.Fields(text)
	out := fields[:0]
	for _, field := range fields {
		if strings.HasPrefix(field, "http://") || strings.HasPrefix(field, "https://") {
			continue
		}
		out = append(out, field)
	}
	return strings.Join(out, " ")
}

type extractor struct {
	sections        []source.Section
	path            []string
	buf             strings.Builder
	started         bool
	tablesAsRecords bool
	tabTables       map[string]bool
	listTable       bool
}

func (e *extractor) walk(n *html.Node) {
	if n.Type == html.ElementNode {
		// A tabber repeats its content across tabs, so it is skipped unless
		// the caller selected a tab whose table carries order.
		if n.Data == "div" && hasClass(n, "tabber") {
			e.walkTabber(n)
			return
		}
		if shouldSkip(n) {
			return
		}
		if isHeading(n.Data) {
			e.flush()
			e.updatePath(level(n.Data), headingText(n))
			return
		}
		if n.Data == "table" && (e.listTable || hasClass(n, "wikitable")) {
			if e.tablesAsRecords || e.listTable {
				note := e.takeProse()
				if e.listTable && e.emitTableList(n, note) {
					return
				}
				if e.tablesAsRecords && e.emitTable(n, note) {
					return
				}
			}
		}
		if isBlock(n.Data) {
			e.newline()
		}
		if n.Data == "td" || n.Data == "th" {
			e.sep(" | ")
		}
	}
	if n.Type == html.TextNode {
		e.add(n.Data)
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		e.walk(child)
	}
	if n.Type == html.ElementNode && isBlock(n.Data) {
		e.newline()
	}
}

// walkTabber descends into the configured tabs of a tabber widget. Every other
// tab is skipped, because a tabbed page repeats the same content in each tab.
func (e *extractor) walkTabber(n *html.Node) {
	if len(e.tabTables) == 0 {
		return
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || !hasClass(child, "tabbertab") {
			continue
		}
		title := strings.TrimSpace(nodeAttr(child, "data-title"))
		if title == "" || !e.tabTables[normalizeTab(title)] {
			continue
		}
		pathLen := len(e.path)
		e.path = append(e.path, title)
		wasList := e.listTable
		e.listTable = true
		e.walk(child)
		e.flush()
		e.listTable = wasList
		e.path = e.path[:pathLen]
	}
}

// normalizeTab makes a tab title comparable across the rendered HTML and the
// profile. The wiki often leaves a trailing space in data-title.
func normalizeTab(title string) string {
	return strings.Join(strings.Fields(strings.ToLower(title)), " ")
}

func tabTableSet(tabs []string) map[string]bool {
	if len(tabs) == 0 {
		return nil
	}
	set := make(map[string]bool, len(tabs))
	for _, tab := range tabs {
		if key := normalizeTab(tab); key != "" {
			set[key] = true
		}
	}
	return set
}

func (e *extractor) add(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	e.started = true
	if e.buf.Len() > 0 {
		last := e.buf.String()[e.buf.Len()-1]
		if last != ' ' && last != '\n' {
			e.buf.WriteByte(' ')
		}
	}
	e.buf.WriteString(text)
}

func (e *extractor) newline() {
	if e.buf.Len() == 0 {
		return
	}
	if e.buf.String()[e.buf.Len()-1] != '\n' {
		e.buf.WriteByte('\n')
	}
}

func (e *extractor) sep(separator string) {
	if e.buf.Len() == 0 {
		return
	}
	last := e.buf.String()[e.buf.Len()-1]
	if last != '\n' && last != ' ' {
		e.buf.WriteString(separator)
	}
}

func (e *extractor) updatePath(headingLevel int, heading string) {
	heading = strings.TrimSpace(heading)
	if heading == "" {
		return
	}
	keep := headingLevel - 2
	if keep < 0 {
		keep = 0
	}
	if keep < len(e.path) {
		e.path = e.path[:keep]
	}
	for len(e.path) < keep {
		e.path = append(e.path, "")
	}
	e.path = append(e.path, heading)
}

func (e *extractor) flush() {
	e.takeProse()
}

// takeProse flushes the current buffer and returns its normalized text. Table
// extraction uses it to reuse the paragraph above a table as table context.
func (e *extractor) takeProse() string {
	text := normalize(e.buf.String())
	e.buf.Reset()
	if len([]rune(text)) < 40 {
		return text
	}
	heading := strings.Join(nonEmpty(e.path), " > ")
	if heading == "" {
		heading = "Overview"
	}
	e.sections = append(e.sections, source.Section{Heading: heading, Text: text})
	return text
}

func headingText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return strings.TrimSpace(b.String())
}

func shouldSkip(n *html.Node) bool {
	switch n.Data {
	case "script", "style", "noscript", "svg", "canvas", "nav", "footer", "iframe", "audio", "video":
		return true
	}
	if hasClass(n, "mw-editsection", "navbox", "toc", "catlinks", "printfooter", "noprint",
		"metadata", "ambox", "messagebox", "infobox", "tabber", "mw-references-wrap", "reference",
		"noexcerpt", "warframenavbox") {
		return true
	}
	return false
}

func hasClass(n *html.Node, classes ...string) bool {
	var class string
	for _, attr := range n.Attr {
		if attr.Key == "class" {
			class = attr.Val
			break
		}
	}
	if class == "" {
		return false
	}
	tokens := strings.Fields(strings.ToLower(class))
	for _, want := range classes {
		want = strings.ToLower(want)
		for _, token := range tokens {
			if token == want {
				return true
			}
		}
	}
	return false
}

func isHeading(tag string) bool {
	return len(tag) == 2 && tag[0] == 'h' && tag[1] >= '2' && tag[1] <= '6'
}

func level(tag string) int {
	return int(tag[1] - '0')
}

func isBlock(tag string) bool {
	switch tag {
	case "p", "li", "tr", "div", "section", "article", "header", "blockquote", "pre", "table",
		"ul", "ol", "dl", "dd", "dt", "br", "hr":
		return true
	default:
		return false
	}
}

func normalize(text string) string {
	text = strings.ReplaceAll(text, "\u00a0", " ")
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" || junkLine(line) {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func junkLine(line string) bool {
	lower := strings.ToLower(line)
	switch lower {
	case "edit", "v", "d", "e", "navigation", "contents":
		return true
	}
	if strings.HasPrefix(lower, "v • d • e") || strings.HasPrefix(lower, "v · d · e") {
		return true
	}
	return false
}

func nonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			out = append(out, value)
		}
	}
	return out
}
