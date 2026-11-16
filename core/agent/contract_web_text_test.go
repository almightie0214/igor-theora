package agent

import (
	"net/url"
	"testing"
)

func TestWebText(t *testing.T) {
	t.Parallel()
	base, err := url.Parse("https://ex.org/a/b")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, mediaType, body, want string
	}{
		{"script", "text/html", `before<script>secret <b>code</b></script>after`, "beforeafter"},
		{"style", "text/html", `before<style>secret { color: red }</style>after`, "beforeafter"},
		{"noscript", "text/html", `before<noscript><p>secret</p></noscript>after`, "beforeafter"},
		{"template", "text/html", `before<template><div>secret</div></template>after`, "beforeafter"},
		{"svg", "text/html", `before<svg><text>secret</text></svg>after`, "beforeafter"},
		{"iframe", "text/html", `before<iframe>secret</iframe>after`, "beforeafter"},
		{"comment", "text/html", `before<!-- secret <title>wrong</title> -->after`, "beforeafter"},
		{"nested hidden", "text/html", `a<template>x<template>y</template>z</template>b`, "ab"},
		{"raw hidden", "text/html", `a<svg><script>"</svg>"; x < y;</script><text>hidden</text></svg>b`, "ab"},
		{"raw incomplete markup", "text/html", `a<script>if (x < y) { '"'; }</script>b`, "ab"},
		{"raw unrelated closing quote", "text/html", `before<script>const s = "</div data-x='";</script><p>Visible '> tail</p>after`, "before\nVisible '> tail\nafter"},
		{"raw closing prefix quote", "text/html", `before<script>const s = "</scripted data-x='";</ScRiPt ><p>Visible '> tail</p>after`, "before\nVisible '> tail\nafter"},
		{"style unrelated closing quote", "text/html", `before<style>p::after { content: "</div data-x='"; }</style><p>Visible '> tail</p>after`, "before\nVisible '> tail\nafter"},
		{"noscript unrelated closing quote", "text/html", `before<noscript></div data-x='</noscript><p>Visible '> tail</p>after`, "before\nVisible '> tail\nafter"},
		{"iframe unrelated closing quote", "text/html", `before<iframe></div data-x='</iframe><p>Visible '> tail</p>after`, "before\nVisible '> tail\nafter"},
		{"nested raw unrelated closing quote", "text/html", `before<template><script>const s = "</div data-x='";</script></template><p>Visible '> tail</p>after`, "before\nVisible '> tail\nafter"},
		{"closing name boundary", "text/html", `a<script>secret</scripted>still secret</script>b`, "ab"},
		{"unicode hidden", "text/html", `a<script>Kİ본문</ScRiPt>b`, "ab"},
		{"unclosed hidden", "text/html", `safe<script>secret`, "safe"},
		{"unclosed comment", "text/html", `safe<!-- secret`, "safe"},
		{"title first", "text/html", `<p>body</p><title>  Page &amp; title </title><p>tail</p>`, "Page & title\nbody\ntail"},
		{"title only", "text/html", `<title>Page</title>`, "Page"},
		{"p", "text/html", `<p>one</p><p>two</p>`, "one\ntwo"},
		{"div", "text/html", `<div>one<div>two</div>three</div>`, "one\ntwo\nthree"},
		{"li", "text/html", `<ul><li>one</li><li>two</li></ul>`, "- one\n- two"},
		{"tr", "text/html", `<table><tr>one</tr><tr>two</tr></table>`, "one\ntwo"},
		{"br", "text/html", `one<br>two<br/>three`, "one\ntwo\nthree"},
		{"headings", "text/html", `<h1>one</h1><h2>two</h2><h3>three</h3><h4>four</h4><h5>five</h5><h6>six</h6>`, "# one\n## two\n### three\n#### four\n##### five\n###### six"},
		{"other blocks", "text/html", `<section>a</section><article>b</article><header>c</header><footer>d</footer><blockquote>e</blockquote>`, "a\nb\nc\nd\ne"},
		{"relative link", "text/html", `<a href="/rules#x">기준</a>`, "기준 <https://ex.org/rules#x>"},
		{"parent link", "text/html", `<a href='../rules'>기준</a>`, "기준 <https://ex.org/rules>"},
		{"absolute link", "text/html", `<a href=https://other.org/rules>기준</a>`, "기준 <https://other.org/rules>"},
		{"protocol relative", "text/html", `<a href="//other.org/rules">기준</a>`, "기준 <https://other.org/rules>"},
		{"javascript", "text/html", `<a href="javascript:alert(1)">기준</a>`, "기준"},
		{"encoded javascript", "text/html", `<a href="java&#115;cript:alert(1)">기준</a>`, "기준"},
		{"mailto", "text/html", `<a href="mailto:person@ex.org">이메일</a>`, "이메일"},
		{"invalid link", "text/html", `<a href="/%zz">기준</a>`, "기준"},
		{"link entities", "text/html", `<a class='a' disabled href="/r?a=1&amp;b=2">기준</a>`, "기준 <https://ex.org/r?a=1&b=2>"},
		{"quoted angle", "text/html", `<a title="a > b" href='/rules'>기준</a>`, "기준 <https://ex.org/rules>"},
		{"case", "text/html", `<P><A HREF='/rules'>기준</A></P><SCRIPT>secret</SCRIPT>`, "기준 <https://ex.org/rules>"},
		{"inline space", "text/html", ` a <b>b</b> c <i>d</i>e `, "a b c de"},
		{"entities", "text/html", `&amp; &lt; &#44277; &quot; &#x1F642;`, "& < 공 \" 🙂"},
		{"entity markup stays text", "text/html", `&lt;script&gt;article&lt;/script&gt;`, "<script>article</script>"},
		{"pre", "text/html", "<p> a  b </p><pre>  x\t y\n    z  </pre><p> c  d </p>", "a b\n  x\t y\n    z  \nc d"},
		{"pre boundaries", "text/html", "<pre>\n a \n\n\n b \n</pre>", "\n a \n\n\n b \n"},
		{"pre entities", "text/html", "<pre> &lt;x&gt;  &amp;\n</pre>", " <x>  &\n"},
		{"outside whitespace", "text/html", "  a\n\n\t b \r\n c  ", "a b c"},
		{"blank lines", "text/html", `a<br><br><br><br>b`, "a\n\nb"},
		{"empty blocks", "text/html", `<p>a</p><div></div><p></p><p>b</p>`, "a\nb"},
		{"unclosed tag", "text/html", `<p>article <b>bold`, "article bold"},
		{"unclosed anchor", "text/html", `<a href='/rules'>기준`, "기준 <https://ex.org/rules>"},
		{"broken angle", "text/html", `a < b > c <<p>d</p>`, "a < b > c <\nd"},
		{"unfinished tag", "text/html", `text <broken`, "text <broken"},
		{"unfinished attribute", "text/html", `text <a href="unterminated`, "text <a href=\"unterminated"},
		{"doctype", "text/html", `<!DOCTYPE html><p>article</p>`, "article"},
		{"xhtml", "application/xhtml+xml", `<h2>기준</h2><p>본문<br />끝</p>`, "## 기준\n본문\n끝"},
		{"plain", "text/plain", " <b>raw</b>\n  &amp;\t", " <b>raw</b>\n  &amp;\t"},
		{"json", "application/json", "{\n  \"x\": \"<b>&amp;</b>\"\n}\n", "{\n  \"x\": \"<b>&amp;</b>\"\n}\n"},
		{"invalid utf8 plain", "text/plain", "a\xff\xfeb", "a\uFFFDb"},
		{"invalid utf8 json", "application/json", "\"\xff\"", "\"\uFFFD\""},
		{"invalid utf8 html", "text/html", "<p>\xff</p>", "\uFFFD"},
		{"empty", "text/html", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := pageText(tc.mediaType, []byte(tc.body), base); got != tc.want {
				t.Fatalf("pageText() = %q, want %q", got, tc.want)
			}
		})
	}
}
