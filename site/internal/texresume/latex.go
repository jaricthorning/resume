// Package texresume reads a resume written with the jakegut/resume LaTeX
// macros (\resumeSubheading, \resumeItem, ...) and turns it into structured
// data with small HTML fragments, so the website and the PDF come from the
// same .tex source.
package texresume

import (
	"html"
	"strings"
)

// stripComments removes LaTeX comments (an unescaped % to end of line).
func stripComments(src string) string {
	var b strings.Builder
	for _, line := range strings.Split(src, "\n") {
		cut := len(line)
		for i := 0; i < len(line); i++ {
			if line[i] == '\\' {
				i++ // skip escaped char, e.g. \%
				continue
			}
			if line[i] == '%' {
				cut = i
				break
			}
		}
		b.WriteString(line[:cut])
		b.WriteByte('\n')
	}
	return b.String()
}

// scanner walks LaTeX source.
type scanner struct {
	s   string
	pos int
}

func (sc *scanner) eof() bool { return sc.pos >= len(sc.s) }

func (sc *scanner) skipSpace() {
	for !sc.eof() {
		switch sc.s[sc.pos] {
		case ' ', '\t', '\n', '\r':
			sc.pos++
		default:
			return
		}
	}
}

// readCommand reads a control sequence name after a backslash at sc.pos.
// It returns "" for control symbols such as \% (and advances past them).
func (sc *scanner) readCommand() (name string, symbol byte) {
	sc.pos++ // backslash
	if sc.eof() {
		return "", 0
	}
	start := sc.pos
	for !sc.eof() && isLetter(sc.s[sc.pos]) {
		sc.pos++
	}
	if sc.pos == start {
		symbol = sc.s[sc.pos]
		sc.pos++
		return "", symbol
	}
	return sc.s[start:sc.pos], 0
}

func isLetter(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

// peekGroup reports whether the next non-space char is '{'.
func (sc *scanner) peekGroup() bool {
	p := sc.pos
	for p < len(sc.s) && strings.ContainsRune(" \t\n\r", rune(sc.s[p])) {
		p++
	}
	return p < len(sc.s) && sc.s[p] == '{'
}

// readGroup reads a balanced {...} group (after optional whitespace) and
// returns its inside. ok is false if no group follows.
func (sc *scanner) readGroup() (string, bool) {
	save := sc.pos
	sc.skipSpace()
	if sc.eof() || sc.s[sc.pos] != '{' {
		sc.pos = save
		return "", false
	}
	depth := 0
	start := sc.pos + 1
	for !sc.eof() {
		c := sc.s[sc.pos]
		switch c {
		case '\\':
			sc.pos += 2
			continue
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				inner := sc.s[start:sc.pos]
				sc.pos++
				return inner, true
			}
		}
		sc.pos++
	}
	sc.pos = save
	return "", false
}

// skipOptional skips a [...] optional argument if one follows directly.
func (sc *scanner) skipOptional() {
	if !sc.eof() && sc.s[sc.pos] == '[' {
		if end := strings.IndexByte(sc.s[sc.pos:], ']'); end >= 0 {
			sc.pos += end + 1
		}
	}
}

// Inline commands whose arguments are dropped entirely.
var dropWithArg = map[string]int{
	"vspace": 1, "hspace": 1, "label": 1, "color": 1, "vcenter": 1, "hbox": 1,
}

// ToHTML converts an inline LaTeX fragment (one resume line) to safe HTML.
func ToHTML(tex string) string {
	return strings.TrimSpace(collapseSpace(toHTML(stripComments(tex))))
}

// ToText converts an inline LaTeX fragment to plain text.
func ToText(tex string) string {
	h := ToHTML(tex)
	var b strings.Builder
	in := false
	for _, r := range h {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return html.UnescapeString(b.String())
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func toHTML(src string) string {
	sc := &scanner{s: src}
	var b strings.Builder
	text := func(t string) { b.WriteString(html.EscapeString(t)) }
	for !sc.eof() {
		c := sc.s[sc.pos]
		switch {
		case c == '\\':
			name, sym := sc.readCommand()
			if name == "" {
				switch sym {
				case '\\':
					b.WriteString("<br>")
				case ',':
					b.WriteString("&thinsp;")
				case ' ':
					b.WriteString(" ")
				default:
					text(string(sym)) // \% \& \_ \$ \# \{ \}
				}
				continue
			}
			b.WriteString(command(sc, name))
		case c == '{' || c == '}':
			sc.pos++ // bare grouping braces
		case c == '~':
			b.WriteString("&nbsp;")
			sc.pos++
		case c == '$':
			// Inline math: keep the plain content ($|$ -> |).
			end := strings.IndexByte(sc.s[sc.pos+1:], '$')
			if end < 0 {
				sc.pos++
				continue
			}
			b.WriteString(toHTML(sc.s[sc.pos+1 : sc.pos+1+end]))
			sc.pos += end + 2
		case strings.HasPrefix(sc.s[sc.pos:], "---"):
			b.WriteString("&mdash;")
			sc.pos += 3
		case strings.HasPrefix(sc.s[sc.pos:], "--"):
			b.WriteString("&ndash;")
			sc.pos += 2
		case strings.HasPrefix(sc.s[sc.pos:], "``"):
			b.WriteString("&ldquo;")
			sc.pos += 2
		case strings.HasPrefix(sc.s[sc.pos:], "''"):
			b.WriteString("&rdquo;")
			sc.pos += 2
		default:
			// copy a run of plain text
			start := sc.pos
			for !sc.eof() && !strings.ContainsRune("\\{}~$-`'", rune(sc.s[sc.pos])) {
				sc.pos++
			}
			if sc.pos == start { // a lone - ` or '
				sc.pos++
			}
			text(sc.s[start:sc.pos])
		}
	}
	return b.String()
}

func command(sc *scanner, name string) string {
	if n, ok := dropWithArg[name]; ok {
		for i := 0; i < n; i++ {
			sc.readGroup()
		}
		return ""
	}
	arg := func() string { g, _ := sc.readGroup(); return toHTML(g) }
	switch name {
	case "textbf":
		return "<strong>" + arg() + "</strong>"
	case "emph", "textit":
		return "<em>" + arg() + "</em>"
	case "texttt":
		return "<code>" + arg() + "</code>"
	case "underline", "small", "large", "Large", "Huge", "textsc", "mbox", "text":
		if sc.peekGroup() {
			return arg()
		}
		return ""
	case "href":
		u, _ := sc.readGroup()
		t := arg()
		u = strings.TrimSpace(u)
		if !safeURL(u) {
			return t
		}
		return `<a href="` + html.EscapeString(u) + `" rel="noopener">` + t + "</a>"
	case "url":
		u, _ := sc.readGroup()
		u = strings.TrimSpace(u)
		if !safeURL(u) {
			return html.EscapeString(u)
		}
		return `<a href="` + html.EscapeString(u) + `" rel="noopener">` + html.EscapeString(u) + "</a>"
	case "ldots", "dots":
		return "&hellip;"
	case "LaTeX":
		return "LaTeX"
	case "TeX":
		return "TeX"
	case "bullet":
		return "&bull;"
	case "item":
		sc.skipOptional()
		return ""
	}
	// Unknown command: keep any argument's text, drop the command itself.
	if sc.peekGroup() {
		return arg()
	}
	return ""
}

func safeURL(u string) bool {
	l := strings.ToLower(u)
	return strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "mailto:")
}
