package jsonv

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Item holds one key and value of a JSON object in input order.
type Item struct {
	Key string
	Val any // string or bool
}

// DumpsObjects writes objects in order as an ASCII-only JSON array.
func DumpsObjects(rows [][]Item) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, row := range rows {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteByte('{')
		for j, it := range row {
			if j > 0 {
				b.WriteString(", ")
			}
			b.WriteString(DumpsString(it.Key))
			b.WriteString(": ")
			switch v := it.Val.(type) {
			case bool:
				if v {
					b.WriteString("true")
				} else {
					b.WriteString("false")
				}
			case string:
				b.WriteString(DumpsString(v))
			default:
				panic(fmt.Sprintf("jsonv.DumpsObjects: %T", v))
			}
		}
		b.WriteByte('}')
	}
	b.WriteByte(']')
	return b.String()
}

// DumpsString quotes s for JSON, escaping every non-ASCII character.
func DumpsString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i, r := range s {
		if r == utf8.RuneError {
			if _, size := utf8.DecodeRuneInString(s[i:]); size == 1 { // Keep an invalid byte so a filename can be written back unchanged.
				fmt.Fprintf(&b, `\udc%02x`, s[i])
				continue
			}
		}
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			switch {
			case r < 0x20 || (r > 0x7e && r <= 0xffff):
				fmt.Fprintf(&b, `\u%04x`, r)
			case r > 0xffff:
				r -= 0x10000
				fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
			default:
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
