package core

import (
	"strings"
	"testing"
	"time"
)

func TestRenderMarkdownSubset(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"paragraphs and line breaks", "one\ntwo\n\nthree", "<p>one<br>two</p><p>three</p>"},
		{"unordered list", "- a\n* b\n+ c", "<ul><li>a</li><li>b</li><li>c</li></ul>"},
		{"ordered list with start", "3. a\n4) b", `<ol start="3"><li>a</li><li>b</li></ol>`},
		{"list item continuation", "1. a\n   more\n2. b", "<ol><li>a<br>more</li><li>b</li></ol>"},
		{"list then paragraph", "- a\n\npara", "<ul><li>a</li></ul><p>para</p>"},
		{"emphasis", "*em* and **strong** and _em_ and __strong__", "<p><em>em</em> and <strong>strong</strong> and <em>em</em> and <strong>strong</strong></p>"},
		{"intraword underscores stay literal", "call decision_get and snake_case_name", "<p>call decision_get and snake_case_name</p>"},
		{"unmatched delimiters stay literal", "a * b ** c _ d `e", "<p>a * b ** c _ d `e</p>"},
		{"inline code", "run `koinon status` now", "<p>run <code>koinon status</code> now</p>"},
		{"inline code keeps emphasis literal", "`*x*`", "<p><code>*x*</code></p>"},
		{"double backtick code", "``a ` b``", "<p><code>a ` b</code></p>"},
		{"fenced code", "```sh\necho *x* <b>\n```\nafter", `<div class="command"><pre><code>echo *x* &lt;b&gt;</code></pre><button type="button" class="copy">Copy</button></div><p>after</p>`},
		{"tilde fence and unclosed fence", "~~~\na\n\nb", `<div class="command"><pre><code>a` + "\n\n" + `b</code></pre><button type="button" class="copy">Copy</button></div>`},
		{"non-ASCII code for reading", "```\nprint(\"héllo ✓\")\n```", `<div class="command"><pre><code>print(&#34;héllo ✓&#34;)</code></pre><button type="button" class="copy">Copy</button></div>`},
		{"raw HTML is inert", "<script>alert(1)</script><img src=x onerror=alert(1)>", "<p>&lt;script&gt;alert(1)&lt;/script&gt;&lt;img src=x onerror=alert(1)&gt;</p>"},
		{"non-http links and images stay literal", "[x](javascript:alert(1)) ![i](http://e/i.png)", "<p>[x](javascript:alert(1)) ![i](http://e/i.png)</p>"},
		{"https URL with trailing punctuation and underscores", "See https://example.com/a_b/pull/820.", `<p>See <span class="copy-link"><code>https://example.com/a_b/pull/820</code><button type="button" class="copy">Copy</button></span>.</p>`},
		{"bracketed markdown link keeps exact destination punctuation", "Review [example](https://example.invalid/path!) first.", `<p>Review [example](<span class="copy-link"><code>https://example.invalid/path!</code><button type="button" class="copy">Copy</button></span>) first.</p>`},
		{"unclosed outer destination does not break inner markdown link", "[outer](abc([inner](https://example.invalid/final!))", `<p>[outer](abc([inner](<span class="copy-link"><code>https://example.invalid/final!</code><button type="button" class="copy">Copy</button></span>))</p>`},
		{"unclosed outer destination does not break multiple later links", "[a](x([b](https://example.invalid/one?k=1!) and [c](https://example.invalid/two?k=2!)", `<p>[a](x([b](<span class="copy-link"><code>https://example.invalid/one?k=1!</code><button type="button" class="copy">Copy</button></span>) and [c](<span class="copy-link"><code>https://example.invalid/two?k=2!</code><button type="button" class="copy">Copy</button></span>)</p>`},
		{"bare URL stops at Unicode whitespace", "See https://example.invalid/a\u00a0prose", `<p>See <span class="copy-link"><code>https://example.invalid/a</code><button type="button" class="copy">Copy</button></span>` + "\u00a0prose</p>"},
		{"https URL with balanced parentheses", "Read (https://en.wikipedia.org/wiki/Foo_(bar)) now", `<p>Read (<span class="copy-link"><code>https://en.wikipedia.org/wiki/Foo_(bar)</code><button type="button" class="copy">Copy</button></span>) now</p>`},
		{"inline code URL stays literal", "run `curl https://example.com/a`", "<p>run <code>curl https://example.com/a</code></p>"},
		{"prefixed scheme stays literal", "javascript:https://example.com foohttp://example.com https://", "<p>javascript:https://example.com foohttp://example.com https://</p>"},
		{"HTML in emphasis and code is escaped", "**<i>x</i>** `<b>`", "<p><strong>&lt;i&gt;x&lt;/i&gt;</strong> <code>&lt;b&gt;</code></p>"},
		{"quotes and ampersands", `a "b" & 'c'`, "<p>a &#34;b&#34; &amp; &#39;c&#39;</p>"},
		{"tab is kept", "a\tb", "<p>a\tb</p>"},
	} {
		if got := string(renderMarkdown(tc.in)); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}

// TestRenderMarkdownOnlyEmitsSubsetTags renders hostile input and checks that every tag in
// the output is one the subset writes.
func TestRenderMarkdownOnlyEmitsSubsetTags(t *testing.T) {
	in := "<a href=\"javascript:x\">a</a>\n<iframe src=//e></iframe>\n- <svg onload=x>\n```\n</code></pre><script>x</script>\n```\n*<style>*\nhttps://example.com/a?b=1&c=<script>"
	allowed := map[string]bool{"p": true, "br": true, "ul": true, "ol": true, "li": true, "em": true, "strong": true, "code": true, "pre": true, "div": true, "span": true, "button": true}
	out := string(renderMarkdown(in))
	if strings.Contains(out, "<a") {
		t.Fatalf("anchor markup in output: %q", out)
	}
	for i := strings.IndexByte(out, '<'); i >= 0; i = strings.IndexByte(out, '<') {
		out = out[i+1:]
		name := strings.TrimPrefix(out[:strings.IndexAny(out, " >")], "/")
		if !allowed[name] {
			t.Fatalf("tag %q in output", name)
		}
	}
}

// TestRenderMarkdownLinearTime renders the largest context field filled with unmatched
// delimiters, repeated URLs, and trailing closing delimiters so this stays linear and fast.
func TestRenderMarkdownLinearTime(t *testing.T) {
	inputs := []string{
		"https://example.invalid/" + strings.Repeat(")", decisionContextLimit-32),
	}
	for _, unit := range []string{"*a ", "**a ", "_a ", "`a ", "``a ", "a_", "* ", "https:// ", "http:// ", "https:///a ", "https://a.b/x ", "[a](https://a.b/x) ", "![a](https://a.b/x) ", "[a ", "[a](x("} {
		inputs = append(inputs, strings.Repeat(unit, decisionContextLimit/len(unit)))
	}
	for _, in := range inputs {
		start := time.Now()
		renderMarkdown(in)
		if d := time.Since(start); d > time.Second {
			t.Fatalf("input prefix %q took %v", in[:min(len(in), 32)], d)
		}
	}
}
