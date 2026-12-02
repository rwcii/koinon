package core

import (
	"html/template"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// renderMarkdown renders the fixed Markdown subset of decision card text (#206, chunk 03; #820):
// paragraphs, line breaks, ordered and unordered lists, emphasis, inline code, fenced code
// blocks with one-click copy, and http/https URLs with one-click copy. Every byte of the
// input is escaped; the renderer writes only the tags of that subset. Raw HTML, non-http(s)
// links and images stay literal text, and no anchor tag is emitted.
func renderMarkdown(text string) template.HTML {
	var b strings.Builder
	lines := strings.Split(text, "\n")
	var para []string
	var list *markdownList
	flushPara := func() {
		if len(para) > 0 {
			b.WriteString("<p>")
			writeLines(&b, para)
			b.WriteString("</p>")
			para = nil
		}
	}
	flushList := func() {
		if list != nil {
			list.write(&b)
			list = nil
		}
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimLeft(line, " ")
		if fence := fenceOf(trimmed); fence != "" && len(line)-len(trimmed) < 4 {
			flushPara()
			flushList()
			var code []string
			for i++; i < len(lines); i++ {
				if close := strings.TrimSpace(lines[i]); strings.HasPrefix(close, fence) && strings.Trim(close, fence[:1]) == "" {
					break
				}
				code = append(code, lines[i])
			}
			b.WriteString(`<div class="command"><pre><code>`)
			template.HTMLEscape(&b, []byte(strings.Join(code, "\n")))
			b.WriteString(`</code></pre><button type="button" class="copy">Copy</button></div>`)
			continue
		}
		if strings.TrimSpace(line) == "" {
			flushPara()
			flushList()
			continue
		}
		if ordered, start, rest, ok := listItem(trimmed); ok && len(line)-len(trimmed) < 4 {
			flushPara()
			if list == nil || list.ordered != ordered {
				flushList()
				list = &markdownList{ordered: ordered, start: start}
			}
			list.items = append(list.items, []string{rest})
			continue
		}
		if list != nil {
			// A following line continues the last item.
			last := &list.items[len(list.items)-1]
			*last = append(*last, strings.TrimSpace(line))
			continue
		}
		para = append(para, line)
	}
	flushPara()
	flushList()
	return template.HTML(b.String())
}

type markdownList struct {
	ordered bool
	start   int
	items   [][]string
}

func (l *markdownList) write(b *strings.Builder) {
	if l.ordered {
		if l.start != 1 {
			b.WriteString(`<ol start="` + strconv.Itoa(l.start) + `">`)
		} else {
			b.WriteString("<ol>")
		}
	} else {
		b.WriteString("<ul>")
	}
	for _, item := range l.items {
		b.WriteString("<li>")
		writeLines(b, item)
		b.WriteString("</li>")
	}
	if l.ordered {
		b.WriteString("</ol>")
	} else {
		b.WriteString("</ul>")
	}
}

// writeLines writes the lines of one block with their line breaks kept.
func writeLines(b *strings.Builder, lines []string) {
	for i, line := range lines {
		if i > 0 {
			b.WriteString("<br>")
		}
		writeInline(b, line)
	}
}

// fenceOf returns the opening fence of a fenced code block line: three or more backticks or
// tildes. The info string after it is ignored.
func fenceOf(line string) string {
	for _, c := range "`~" {
		n := 0
		for n < len(line) && rune(line[n]) == c {
			n++
		}
		if n >= 3 && (c != '`' || !strings.Contains(line[n:], "`")) {
			return line[:n]
		}
	}
	return ""
}

// listItem recognizes "- ", "* ", "+ " and "N. " or "N) " list markers.
func listItem(line string) (ordered bool, start int, rest string, ok bool) {
	if len(line) >= 2 && strings.ContainsRune("-*+", rune(line[0])) && line[1] == ' ' {
		return false, 0, strings.TrimSpace(line[2:]), true
	}
	n := 0
	for n < len(line) && n < 9 && line[n] >= '0' && line[n] <= '9' {
		n++
	}
	if n > 0 && n+1 < len(line) && (line[n] == '.' || line[n] == ')') && line[n+1] == ' ' {
		start, _ = strconv.Atoi(line[:n])
		return true, start, strings.TrimSpace(line[n+2:]), true
	}
	return false, 0, "", false
}

// writeInline writes one line with inline code, emphasis and copyable http/https URLs in
// a single advancing scan. A delimiter without its match is literal text, and Markdown
// images stay literal text. Failed delimiter searches are remembered so a line takes
// linear time.
func writeInline(b *strings.Builder, s string) {
	missing := map[string]bool{}
	var prev rune
	plain := 0
	flush := func(to int) {
		if to > plain {
			template.HTMLEscape(b, []byte(s[plain:to]))
			prev, _ = utf8.DecodeLastRuneInString(s[plain:to])
			plain = to
		}
	}
	prevAt := func(pos int) rune {
		if pos > plain {
			r, _ := utf8.DecodeLastRuneInString(s[plain:pos])
			return r
		}
		return prev
	}
	for pos := 0; pos < len(s); {
		switch s[pos] {
		case '!':
			if pos+1 < len(s) && s[pos+1] == '[' {
				if _, _, consumed, ok := matchMarkdownLink(s[pos+1:], missing); ok {
					pos += 1 + consumed
					continue
				}
			}
			pos++
		case '[':
			if label, dest, consumed, ok := matchMarkdownLink(s[pos:], missing); ok {
				if hasHTTPURLHost(dest) {
					flush(pos)
					b.WriteByte('[')
					writeInline(b, label)
					b.WriteString("](")
					writeCopyLink(b, dest)
					b.WriteByte(')')
					pos += consumed
					plain = pos
					prev = ')'
					continue
				}
			}
			pos++
		case 'h':
			scheme := ""
			if strings.HasPrefix(s[pos:], "https://") {
				scheme = "https://"
			} else if strings.HasPrefix(s[pos:], "http://") {
				scheme = "http://"
			}
			if scheme != "" {
				if raw, ok := matchBareHTTPURL(s[pos:], scheme, prevAt(pos)); ok {
					flush(pos)
					writeCopyLink(b, raw)
					pos += len(raw)
					plain = pos
					prev, _ = utf8.DecodeLastRuneInString(raw)
					continue
				}
				pos += len(scheme)
				continue
			}
			pos++
		case '`':
			n := 1
			for pos+n < len(s) && s[pos+n] == '`' {
				n++
			}
			if end := closingTicks(s[pos+n:], n, missing); end >= 0 {
				flush(pos)
				code := s[pos+n : pos+n+end]
				if len(code) > 1 && code[0] == ' ' && code[len(code)-1] == ' ' && strings.Trim(code, " ") != "" {
					code = code[1 : len(code)-1]
				}
				b.WriteString("<code>")
				template.HTMLEscape(b, []byte(code))
				b.WriteString("</code>")
				pos += n + end + n
				plain = pos
				prev = '`'
				continue
			}
			pos += n
		case '*', '_':
			if n, end := emphasis(s[pos:], prevAt(pos), missing); n > 0 {
				flush(pos)
				tag := "em"
				if n == 2 {
					tag = "strong"
				}
				b.WriteString("<" + tag + ">")
				writeInline(b, s[pos+n:pos+n+end])
				b.WriteString("</" + tag + ">")
				prev = rune(s[pos])
				pos += n + end + n
				plain = pos
				continue
			}
			pos++
		default:
			pos++
		}
	}
	flush(len(s))
}

func writeCopyLink(b *strings.Builder, raw string) {
	b.WriteString(`<span class="copy-link"><code>`)
	template.HTMLEscape(b, []byte(raw))
	b.WriteString(`</code><button type="button" class="copy">Copy</button></span>`)
}

// closingTicks finds a run of exactly n backticks in s and returns its offset, or -1.
func closingTicks(s string, n int, missing map[string]bool) int {
	ticks := strings.Repeat("`", n)
	if missing[ticks] {
		return -1
	}
	for from := 0; ; {
		j := strings.Index(s[from:], ticks)
		if j < 0 {
			missing[ticks] = true
			return -1
		}
		j += from
		k := j + n
		for k < len(s) && s[k] == '`' {
			k++
		}
		if k-j == n {
			return j
		}
		from = k
	}
}

// emphasis matches "**text**", "__text__", "*text*" or "_text_" at the start of s and
// returns the delimiter length and the offset of the closing delimiter from the end of the
// opening one. The text must not start or end with a space. An underscore does not open or
// close inside a word, so names such as decision_get stay literal.
func emphasis(s string, prev rune, missing map[string]bool) (int, int) {
	c := s[0]
	for _, n := range []int{2, 1} {
		if len(s) < 2*n+1 || strings.Count(s[:n], string(c)) != n {
			continue
		}
		delim := s[:n]
		if missing[delim] || s[n] == ' ' || s[n] == c || (c == '_' && wordRune(prev)) {
			continue
		}
		end := strings.Index(s[n:], delim)
		if end < 0 {
			missing[delim] = true
			continue
		}
		if end == 0 || s[n+end-1] == ' ' {
			continue
		}
		if c == '_' {
			if next, _ := utf8.DecodeRuneInString(s[n+end+n:]); wordRune(next) {
				continue
			}
		}
		return n, end
	}
	return 0, 0
}

func wordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isURLStopRune(r rune) bool {
	return unicode.IsSpace(r) || r < 0x20 || r == 0x7f || strings.ContainsRune("<>\"'`", r)
}

func hasHTTPURLHost(raw string) bool {
	scheme := ""
	if strings.HasPrefix(raw, "https://") {
		scheme = "https://"
	} else if strings.HasPrefix(raw, "http://") {
		scheme = "http://"
	}
	if scheme == "" || len(raw) <= len(scheme) {
		return false
	}
	first := raw[len(scheme)]
	return first >= 'a' && first <= 'z' || first >= 'A' && first <= 'Z' || first >= '0' && first <= '9' || first == '['
}

// matchMarkdownLink parses [label](dest) at the start of s without trimming valid trailing
// punctuation from the explicitly delimited destination. Balanced parentheses inside dest
// stay part of dest. Unmatched closing delimiters are remembered so scanning stays linear.
func matchMarkdownLink(s string, missing map[string]bool) (label, dest string, consumed int, ok bool) {
	if missing["]"] || missing[")"] {
		return "", "", 0, false
	}
	closeBracket := -1
	for i := 1; i < len(s); i++ {
		if s[i] == '[' {
			return "", "", 0, false
		}
		if s[i] == ']' {
			closeBracket = i
			break
		}
	}
	if closeBracket < 0 {
		missing["]"] = true
		return "", "", 0, false
	}
	if closeBracket+1 >= len(s) || s[closeBracket+1] != '(' {
		return "", "", 0, false
	}
	start := closeBracket + 2
	depth := 0
	for i := start; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if isURLStopRune(r) {
			return "", "", 0, false
		}
		switch r {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				if i == start {
					return "", "", 0, false
				}
				return s[1:closeBracket], s[start:i], i + 1, true
			}
			depth--
		}
		i += size
	}
	missing[")"] = true
	return "", "", 0, false
}

// matchBareHTTPURL extracts a bare http:// or https:// URL at the start of s when preceded
// by a safe boundary and followed by a host character, stopping at any Unicode whitespace
// and trimming trailing sentence punctuation and unmatched closing delimiters in one pass.
func matchBareHTTPURL(s, scheme string, prev rune) (string, bool) {
	if prev != 0 && !unicode.IsSpace(prev) && !strings.ContainsRune("([<\"'", prev) {
		return "", false
	}
	end := len(scheme)
	var openParen, closeParen, openBracket, closeBracket, openBrace, closeBrace int
	for end < len(s) {
		r, size := utf8.DecodeRuneInString(s[end:])
		if isURLStopRune(r) {
			break
		}
		switch r {
		case '(':
			openParen++
		case ')':
			closeParen++
		case '[':
			openBracket++
		case ']':
			closeBracket++
		case '{':
			openBrace++
		case '}':
			closeBrace++
		}
		end += size
	}
	raw := s[:end]
	for len(raw) > len(scheme) {
		switch raw[len(raw)-1] {
		case '.', ',', ';', ':', '!', '?':
			raw = raw[:len(raw)-1]
		case ')':
			if closeParen > openParen {
				closeParen--
				raw = raw[:len(raw)-1]
			} else {
				goto done
			}
		case ']':
			if closeBracket > openBracket {
				closeBracket--
				raw = raw[:len(raw)-1]
			} else {
				goto done
			}
		case '}':
			if closeBrace > openBrace {
				closeBrace--
				raw = raw[:len(raw)-1]
			} else {
				goto done
			}
		default:
			goto done
		}
	}
done:
	if !hasHTTPURLHost(raw) {
		return "", false
	}
	return raw, true
}
