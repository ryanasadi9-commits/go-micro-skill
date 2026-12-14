package doccheck

import (
	"iter"
	"regexp"
	"strings"
	"testing"
)

var heading = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)

// Section returns the text under the heading titled title, up to the next
// heading of the same or a higher level. It fails the test if there is no
// such heading.
func Section(t testing.TB, doc, title string) string {
	t.Helper()
	var b strings.Builder
	level := 0
	for line := range outsideFences(doc) {
		m := heading.FindStringSubmatch(line.text)
		switch {
		case m != nil && level > 0 && len(m[1]) <= level:
			return b.String()
		case m != nil && level == 0 && m[2] == title:
			level = len(m[1])
			continue
		}
		if level > 0 {
			b.WriteString(line.raw)
			b.WriteByte('\n')
		}
	}
	if level == 0 {
		t.Fatalf("no heading %q", title)
	}
	return b.String()
}

// Headings returns the titles of the headings at level (1 for #, 2 for ##).
func Headings(doc string, level int) []string {
	var titles []string
	for line := range outsideFences(doc) {
		if m := heading.FindStringSubmatch(line.text); m != nil && len(m[1]) == level {
			titles = append(titles, m[2])
		}
	}
	return titles
}

type line struct {
	raw  string
	text string // "" inside a fenced block, so a # there is no heading
}

// outsideFences yields every line of doc, blanking the text of the lines
// inside fenced code blocks.
func outsideFences(doc string) iter.Seq[line] {
	return func(yield func(line) bool) {
		fenced := false
		for raw := range strings.Lines(doc) {
			raw = strings.TrimRight(raw, "\r\n")
			if strings.HasPrefix(strings.TrimSpace(raw), "```") {
				fenced = !fenced
				if !yield(line{raw: raw}) {
					return
				}
				continue
			}
			text := raw
			if fenced {
				text = ""
			}
			if !yield(line{raw: raw, text: text}) {
				return
			}
		}
	}
}

type Fence struct {
	Lang string // the info string, such as "json" or "http"
	Body string
}

func Fences(doc string) []Fence {
	var fences []Fence
	var b strings.Builder
	lang, in := "", false
	for raw := range strings.Lines(doc) {
		trimmed := strings.TrimSpace(raw)
		switch {
		case !in && strings.HasPrefix(trimmed, "```"):
			lang, in = strings.TrimPrefix(trimmed, "```"), true
			b.Reset()
		case in && trimmed == "```":
			in = false
			fences = append(fences, Fence{Lang: lang, Body: b.String()})
		case in:
			b.WriteString(raw)
		}
	}
	return fences
}

func Blocks(doc, lang string) []string {
	var blocks []string
	for _, f := range Fences(doc) {
		if f.Lang == lang {
			blocks = append(blocks, f.Body)
		}
	}
	return blocks
}

// Table returns the rows of the first Markdown table in doc. Each row maps
// a column's header to the cell's text, trimmed.
func Table(t testing.TB, doc string) []map[string]string {
	t.Helper()
	var header []string
	var rows []map[string]string
	for line := range outsideFences(doc) {
		text := strings.TrimSpace(line.text)
		if !strings.HasPrefix(text, "|") {
			if header != nil {
				break // the table ended
			}
			continue
		}
		cells := splitRow(text)
		switch {
		case header == nil:
			header = cells
		case strings.Trim(strings.Join(cells, ""), "-: ") == "":
			// the separator line
		default:
			if len(cells) != len(header) {
				t.Fatalf("table row %q has %d cells, the header %d", text, len(cells), len(header))
			}
			row := make(map[string]string, len(cells))
			for i, c := range cells {
				row[header[i]] = c
			}
			rows = append(rows, row)
		}
	}
	if header == nil {
		t.Fatal("no table")
	}
	return rows
}

// splitRow splits a table row at the pipes that are not inside a code span
// or escaped.
func splitRow(row string) []string {
	row = strings.TrimSuffix(strings.TrimPrefix(row, "|"), "|")
	var cells []string
	var b strings.Builder
	code := false
	for i := 0; i < len(row); i++ {
		c := row[i]
		switch {
		case c == '\\' && i+1 < len(row) && row[i+1] == '|':
			b.WriteByte('|')
			i++
		case c == '`':
			code = !code
			b.WriteByte(c)
		case c == '|' && !code:
			cells = append(cells, strings.TrimSpace(b.String()))
			b.Reset()
		default:
			b.WriteByte(c)
		}
	}
	return append(cells, strings.TrimSpace(b.String()))
}

func CodeSpans(s string) []string {
	var spans []string
	for {
		start := strings.IndexByte(s, '`')
		if start < 0 {
			return spans
		}
		end := strings.IndexByte(s[start+1:], '`')
		if end < 0 {
			return spans
		}
		spans = append(spans, s[start+1:start+1+end])
		s = s[start+1+end+1:]
	}
}

// Text returns a table cell without its code-span backticks, so that
// "`orders.read`" and "orders.read" read the same.
func Text(cell string) string {
	return strings.TrimSpace(strings.ReplaceAll(cell, "`", ""))
}
