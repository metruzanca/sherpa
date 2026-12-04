// Package worldstate answers live game-state and vendor-catalog questions.
package worldstate

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// luaTable is the subset of a Lua table that the vendor module uses. Array
// items keep their source order, and named fields keep their keys as strings.
type luaTable struct {
	items  []any
	fields map[string]any
}

func newLuaTable() *luaTable {
	return &luaTable{fields: make(map[string]any)}
}

func (t *luaTable) setField(key string, value any) {
	if t.fields == nil {
		t.fields = make(map[string]any)
	}
	t.fields[key] = value
}

func (t *luaTable) field(key string) (any, bool) {
	value, ok := t.fields[key]
	return value, ok
}

func (t *luaTable) stringField(key string) string {
	value, ok := t.field(key)
	if !ok {
		return ""
	}
	s, _ := value.(string)
	return strings.TrimSpace(s)
}

func (t *luaTable) numberField(key string) (float64, bool) {
	value, ok := t.field(key)
	if !ok {
		return 0, false
	}
	n, ok := value.(float64)
	return n, ok
}

// parseLuaTable parses the restricted table literal returned by a wiki data
// module. It accepts only literals and comments. It never executes Lua, so a
// remote page cannot run code in Sherpa.
func parseLuaTable(src string) (any, error) {
	p := &luaParser{src: src, line: 1}
	p.skipSpace()
	if strings.HasPrefix(p.src[p.pos:], "return") && p.identBoundary(p.pos+len("return")) {
		p.pos += len("return")
		p.skipSpace()
	}
	value, err := p.parseValue()
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.pos < len(p.src) {
		return nil, p.errorf("unexpected trailing input")
	}
	return value, nil
}

type luaParser struct {
	src  string
	pos  int
	line int
}

func (p *luaParser) errorf(format string, args ...any) error {
	return fmt.Errorf("lua line %d: %s", p.line, fmt.Sprintf(format, args...))
}

func (p *luaParser) identBoundary(pos int) bool {
	if pos >= len(p.src) {
		return true
	}
	return !isIdentByte(p.src[pos])
}

func (p *luaParser) skipSpace() {
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == '\n' {
			p.line++
			p.pos++
			continue
		}
		if c == ' ' || c == '\t' || c == '\r' || c == '\f' || c == '\v' {
			p.pos++
			continue
		}
		if c == '-' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '-' {
			p.pos += 2
			if strings.HasPrefix(p.src[p.pos:], "[[") {
				p.pos += 2
				for p.pos < len(p.src) && !strings.HasPrefix(p.src[p.pos:], "]]") {
					if p.src[p.pos] == '\n' {
						p.line++
					}
					p.pos++
				}
			} else {
				for p.pos < len(p.src) && p.src[p.pos] != '\n' {
					p.pos++
				}
			}
			continue
		}
		return
	}
}

func (p *luaParser) parseValue() (any, error) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return nil, p.errorf("unexpected end of input")
	}
	switch c := p.src[p.pos]; {
	case c == '{':
		return p.parseTable()
	case c == '"' || c == '\'':
		return p.parseString(c)
	case c == '-' || c == '.' || (c >= '0' && c <= '9'):
		return p.parseNumber()
	case isIdentByte(c):
		ident := p.parseIdent()
		switch ident {
		case "true":
			return true, nil
		case "false":
			return false, nil
		case "nil":
			return nil, nil
		default:
			return nil, p.errorf("unsupported identifier %q", ident)
		}
	default:
		return nil, p.errorf("unexpected character %q", c)
	}
}

func (p *luaParser) parseTable() (*luaTable, error) {
	table := newLuaTable()
	p.pos++ // {
	for {
		p.skipSpace()
		if p.pos >= len(p.src) {
			return nil, p.errorf("unterminated table")
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return table, nil
		}
		if err := p.parseField(table); err != nil {
			return nil, err
		}
		p.skipSpace()
		if p.pos >= len(p.src) {
			return nil, p.errorf("unterminated table")
		}
		switch p.src[p.pos] {
		case ',', ';':
			p.pos++
		case '}':
			// The next loop handles it.
		default:
			return nil, p.errorf("expected a table separator, got %q", p.src[p.pos])
		}
	}
}

func (p *luaParser) parseField(table *luaTable) error {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return p.errorf("unterminated table")
	}
	if p.src[p.pos] == '[' {
		p.pos++
		key, err := p.parseValue()
		if err != nil {
			return err
		}
		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != ']' {
			return p.errorf("expected ] after table key")
		}
		p.pos++
		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != '=' {
			return p.errorf("expected = after table key")
		}
		p.pos++
		value, err := p.parseValue()
		if err != nil {
			return err
		}
		table.setField(luaKey(key), value)
		return nil
	}
	if isIdentByte(p.src[p.pos]) {
		save := p.pos
		ident := p.parseIdent()
		p.skipSpace()
		if p.pos < len(p.src) && p.src[p.pos] == '=' {
			p.pos++
			value, err := p.parseValue()
			if err != nil {
				return err
			}
			table.setField(ident, value)
			return nil
		}
		p.pos = save
	}
	value, err := p.parseValue()
	if err != nil {
		return err
	}
	table.items = append(table.items, value)
	return nil
}

func (p *luaParser) parseIdent() string {
	start := p.pos
	for p.pos < len(p.src) && isIdentByte(p.src[p.pos]) {
		p.pos++
	}
	return p.src[start:p.pos]
}

func (p *luaParser) parseString(quote byte) (string, error) {
	p.pos++ // quote
	var b strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == quote {
			p.pos++
			return b.String(), nil
		}
		if c == '\n' {
			p.line++
		}
		if c != '\\' {
			b.WriteByte(c)
			p.pos++
			continue
		}
		p.pos++
		if p.pos >= len(p.src) {
			break
		}
		switch escaped := p.src[p.pos]; escaped {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '\\', '"', '\'':
			b.WriteByte(escaped)
		default:
			b.WriteByte(escaped)
		}
		p.pos++
	}
	return "", p.errorf("unterminated string")
}

func (p *luaParser) parseNumber() (float64, error) {
	start := p.pos
	if p.src[p.pos] == '-' {
		p.pos++
	}
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if (c >= '0' && c <= '9') || c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-' {
			p.pos++
			continue
		}
		break
	}
	value, err := strconv.ParseFloat(p.src[start:p.pos], 64)
	if err != nil {
		return 0, p.errorf("invalid number %q", p.src[start:p.pos])
	}
	return value, nil
}

func isIdentByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c >= 0x80
}

func luaKey(value any) string {
	switch key := value.(type) {
	case string:
		return key
	case float64:
		return strconv.FormatFloat(key, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(key)
	default:
		return fmt.Sprint(key)
	}
}

// normalizeName folds a name for matching. It keeps letters and digits, so
// "Baro Ki'Teer" and "baro kiteer" match.
func normalizeName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
