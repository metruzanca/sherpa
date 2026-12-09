package mediawiki

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/metruzanca/sherpa/internal/source"
	"golang.org/x/net/html"
)

var (
	citationSuffix   = regexp.MustCompile(`\s*\[\d+\]`)
	spaceBeforePunct = regexp.MustCompile(`\s+([,.;:!?])`)
)

type tableCell struct {
	text    string
	header  bool
	colspan int
}

type wikiTable struct {
	headers []string
	rows    [][]string
}

// emitTable turns a wiki table into one section per first-column value. The
// first column is the thing a reader asks about, such as a weapon name. Cells
// keep their column labels so a later chunk does not need the header row.
func (e *extractor) emitTable(n *html.Node, note string) bool {
	table, ok := parseWikiTable(n)
	if !ok {
		return false
	}
	note = tableNote(note)

	heading := strings.Join(nonEmpty(e.path), " > ")
	if heading == "" {
		heading = "Overview"
	}

	type group struct {
		key  string
		rows [][]string
	}
	var groups []*group
	byKey := make(map[string]*group)
	for index, row := range table.rows {
		key := ""
		if len(row) > 0 {
			key = strings.TrimSpace(row[0])
		}
		if key == "" {
			key = fmt.Sprintf("Row %d", index+1)
		}
		g := byKey[key]
		if g == nil {
			g = &group{key: key}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.rows = append(g.rows, row)
	}

	emitted := false
	for _, g := range groups {
		lines := make([]string, 0, len(g.rows)+1)
		for _, row := range g.rows {
			fields := make([]string, 0, len(row))
			for index, cell := range row {
				cell = strings.TrimSpace(cell)
				if cell == "" {
					continue
				}
				label := ""
				if index < len(table.headers) {
					label = table.headers[index]
				}
				if label == "" {
					label = fmt.Sprintf("Column %d", index+1)
				}
				fields = append(fields, label+": "+cell)
			}
			if len(fields) == 0 {
				continue
			}
			lines = append(lines, strings.Join(fields, ". ")+".")
		}
		if len(lines) == 0 {
			continue
		}
		if note != "" {
			lines = append(lines, "Table note: "+note)
		}
		sectionHeading := heading
		if g.key != "" {
			sectionHeading += " > " + g.key
		}
		e.sections = append(e.sections, source.Section{
			Heading: sectionHeading,
			Text:    strings.Join(lines, "\n"),
		})
		emitted = true
	}
	return emitted
}

// emitTableList turns a wiki table into one ordered section, with one labeled
// line per row. Grouping rows by first column would lose the source order, and
// a release or vault table is asked about in order.
func (e *extractor) emitTableList(n *html.Node, note string) bool {
	table, ok := parseWikiTable(n)
	if !ok {
		return false
	}
	note = tableNote(note)

	heading := strings.Join(nonEmpty(e.path), " > ")
	if heading == "" {
		heading = "Overview"
	}

	lines := make([]string, 0, len(table.rows)+1)
	if note != "" {
		lines = append(lines, "Table note: "+note)
	}
	for index, row := range table.rows {
		fields := make([]string, 0, len(row))
		for col, cell := range row {
			cell = strings.TrimSpace(cell)
			if cell == "" {
				continue
			}
			label := ""
			if col < len(table.headers) {
				label = table.headers[col]
			}
			if label == "" {
				label = fmt.Sprintf("Column %d", col+1)
			}
			fields = append(fields, label+": "+cell)
		}
		if len(fields) == 0 {
			continue
		}
		lines = append(lines, fmt.Sprintf("%d. %s.", index+1, strings.Join(fields, ". ")))
	}
	if len(lines) == 0 {
		return false
	}
	e.sections = append(e.sections, source.Section{
		Heading: heading,
		Text:    strings.Join(lines, "\n"),
	})
	return true
}

func parseWikiTable(n *html.Node) (wikiTable, bool) {
	var table wikiTable
	headerSeen := false
	for _, row := range directTableRows(n) {
		cells := tableCells(row)
		if len(cells) == 0 {
			continue
		}
		if !headerSeen && allHeaderCells(cells) {
			table.headers = expandCells(cells, true)
			headerSeen = true
			continue
		}
		if allHeaderCells(cells) {
			continue
		}
		table.rows = append(table.rows, expandCells(cells, false))
	}
	if len(table.headers) < 2 || len(table.rows) == 0 {
		return wikiTable{}, false
	}
	return table, true
}

// directTableRows returns rows owned by this table, not rows in nested tables.
func directTableRows(n *html.Node) []*html.Node {
	var rows []*html.Node
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type != html.ElementNode {
				continue
			}
			switch child.Data {
			case "table":
				continue
			case "tr":
				rows = append(rows, child)
			default:
				walk(child)
			}
		}
	}
	walk(n)
	return rows
}

func tableCells(tr *html.Node) []tableCell {
	var cells []tableCell
	for child := tr.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || (child.Data != "td" && child.Data != "th") {
			continue
		}
		cells = append(cells, tableCell{
			text:    cleanTableCell(child),
			header:  child.Data == "th",
			colspan: tableColspan(child),
		})
	}
	return cells
}

func allHeaderCells(cells []tableCell) bool {
	for _, cell := range cells {
		if !cell.header {
			return false
		}
	}
	return len(cells) > 0
}

func expandCells(cells []tableCell, header bool) []string {
	var out []string
	for _, cell := range cells {
		text := strings.TrimSpace(cell.text)
		out = append(out, text)
		for i := 1; i < cell.colspan; i++ {
			if header {
				out = append(out, text)
			} else {
				out = append(out, "")
			}
		}
	}
	if header {
		for index := range out {
			if out[index] == "" {
				out[index] = fmt.Sprintf("Column %d", index+1)
			}
		}
	}
	return out
}

func tableColspan(n *html.Node) int {
	raw := strings.TrimSpace(nodeAttr(n, "colspan"))
	if raw == "" {
		return 1
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		return 1
	}
	if value > 12 {
		return 12
	}
	return value
}

func cleanTableCell(n *html.Node) string {
	text := cleanNodeText(n)
	text = stripURLs(text)
	text = citationSuffix.ReplaceAllString(text, "")
	text = spaceBeforePunct.ReplaceAllString(text, "$1")
	return strings.TrimSpace(text)
}

// tableNote keeps the end of the paragraph above a table. That is where wiki
// tables usually state their default and their exceptions.
func tableNote(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	text = spaceBeforePunct.ReplaceAllString(text, "$1")
	if text == "" {
		return ""
	}
	runes := []rune(text)
	if len(runes) > 900 {
		text = string(runes[len(runes)-900:])
		if index := strings.IndexByte(text, ' '); index >= 0 && index < 40 {
			text = text[index+1:]
		}
		text = "... " + text
	}
	return strings.TrimSpace(text)
}
