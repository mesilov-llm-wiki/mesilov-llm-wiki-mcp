package page

import (
	"strings"
	"testing"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
)

func TestLinkImages(t *testing.T) {
	dir := testwiki.Copy(t)
	const odd = "raw/x/a#b?c%20(d).png"
	for name, body := range map[string]string{
		"knowledge/a.png": testwiki.PNG, "raw/x/план 1.png": testwiki.JPEG, odd: testwiki.GIF, "raw/x/a_(1).webp": testwiki.WebP,
		"knowledge/s.svg": testwiki.SVG, "knowledge/doc.pdf": "%PDF-1.7\x00", "bin/logo.png": testwiki.PNG, "knowledge/.d.png": testwiki.PNG,
	} {
		testwiki.Write(t, dir, name, body)
	}
	w, err := corpus.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	address := func(path string) string { return "{" + path + "}" }
	link := func(name, text string, first, last int) string {
		p := Parse(name, text)
		window := strings.Join(strings.SplitAfter(text, "\n")[first-1:last], "")
		return p.LinkImages(w, window, first, address)
	}
	for in, want := range map[string]string{
		"![A](a.png)": "![A]({knowledge/a.png})",
		"до ![A](a.png) и ![](./a.png), после":      "до ![A]({knowledge/a.png}) и ![]({knowledge/a.png}), после",
		"![С](../raw/x/план%201.png \"Рис. 1\")":    "![С]({raw/x/план 1.png} \"Рис. 1\")",
		"![С](</raw/x/план 1.png> 'Рис. 1')":        "![С]({raw/x/план 1.png} 'Рис. 1')",
		"![С](/raw/x/a%23b%3Fc%2520%28d%29.png)":    "![С]({" + odd + "})",
		"![С](/raw/x/a_(1).webp#part)":              "![С]({raw/x/a_(1).webp})",
		"![A [1] \\] `x`](a.png)":                   "![A [1] \\] `x`]({knowledge/a.png})",
		"[![A](a.png)](b.md) [a](a.png)":            "[![A]({knowledge/a.png})](b.md) [a](a.png)",
		"![A][S] [a][s]\r\n\n[s]: a.png \"t\"":      "![A]({knowledge/a.png}) [a][s]\r\n\n[s]: a.png \"t\"",
		"\\![A](a.png) \\\\![A](a.png)":             "\\![A](a.png) \\\\![A]({knowledge/a.png})",
		"`![A](a.png)` ![A](a.png) ``![A](a.png)``": "`![A](a.png)` ![A]({knowledge/a.png}) ``![A](a.png)``",
		"```md\n![A](a.png)\n```\n![A](a.png)\n":    "```md\n![A](a.png)\n```\n![A]({knowledge/a.png})\n",
		"\n    ![A](a.png)\n~~~\n![A](a.png)\n~~~":  "\n    ![A](a.png)\n~~~\n![A](a.png)\n~~~",
	} {
		if got := link("knowledge/a.md", in, 1, strings.Count(in, "\n")+1); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
	for _, in := range []string{
		"![A](https://upload.example/a.png)", "![A](//upload.example/a.png)", "![A](data:image/png;base64,AAAA)",
		"![A](%2e%2e/%2e%2e/secret.png)", "![A](/bin/logo.png)", "![A](../bin/logo.png)", "![A](.d.png)", "![A](missing.png)",
		"![A](s.svg)", "![A](doc.pdf)", "![A](.)", "![A][none]", "![A](a.png", "![A]", "<img src=\"a.png\">", "[A](a.png)", "",
	} {
		if got := link("knowledge/a.md", in, 1, 1); got != in {
			t.Errorf("%q became %q", in, got)
		}
	}
	if got := link("raw/a.txt", "![A](/knowledge/a.png)", 1, 1); got != "![A](/knowledge/a.png)" {
		t.Error("plain text changed:", got)
	}

	// Only shown lines change; the label may be defined after them, and the
	// frontmatter is not Markdown.
	text := "---\ntitle: '![A](a.png)'\n---\n![A](a.png)\n![B][s]\n![C](a.png)\n[s]: a.png\n"
	if got := link("knowledge/a.md", text, 5, 5); got != "![B]({knowledge/a.png})\n" {
		t.Errorf("window: %q", got)
	}
	if got := link("knowledge/a.md", text, 1, 4); got != "---\ntitle: '![A](a.png)'\n---\n![A]({knowledge/a.png})\n" {
		t.Errorf("frontmatter: %q", got)
	}
}
