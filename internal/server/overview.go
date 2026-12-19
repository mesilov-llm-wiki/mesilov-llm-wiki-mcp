package server

import (
	"fmt"
	"strings"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/page"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (s *service) overview(c *call, in object) *mcp.CallToolResult {
	return s.buildOverview(c, in, c.w.Read)
}

func (s *service) buildOverview(c *call, in object, read func(string) (corpus.File, error)) *mcp.CallToolResult {
	files, e := c.w.Files("knowledge")
	if e != nil {
		return c.fail("read_failed", "Cannot list knowledge")
	}
	n, sources, stale := 0, 0, 0
	counts := map[string]int{}
	for _, name := range files {
		if !strings.HasPrefix(name, "knowledge/") || !strings.HasSuffix(name, ".md") {
			continue
		}
		n++
		if in["include_status"] != true {
			continue
		}
		f, err := read(name)
		if err != nil {
			return c.fail("read_failed", "Cannot read status")
		}
		p := page.Parse(name, f.Text)
		switch {
		case p.Err != nil:
			counts["invalid frontmatter"]++
		case p.Header.Lines == 0:
			counts["no frontmatter"]++
		case p.Status == "stable" || p.Status == "draft" || p.Status == "deprecated":
			counts[p.Status]++
		default:
			counts["other"]++
		}
		if p.Stale(c.now) {
			stale++
		}
	}
	raw, _ := c.w.List("raw")
	for _, f := range raw {
		if f.Kind == corpus.Directory {
			sources++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n%s\nOKF 0.3 · Knowledge pages: %d · Source units: %d\n", s.Name, s.Description, n, sources)
	if in["include_status"] == true {
		b.WriteString("\n## Status counts\n")
		for _, k := range []string{"stable", "draft", "deprecated", "other", "no frontmatter", "invalid frontmatter"} {
			fmt.Fprintf(&b, "- %s: %d\n", k, counts[k])
		}
		fmt.Fprintf(&b, "- stale: %d (counted separately)\n", stale)
	}
	fmt.Fprintf(&b, "\n## Reading instructions\n%s\n", s.manual)
	for _, name := range []string{"index.md", "knowledge/index.md", "knowledge/SCHEMA.md", "knowledge/GLOSSARY.md", "knowledge/log.md"} {
		fmt.Fprintf(&b, "\n## %s\n", name)
		if name == "knowledge/GLOSSARY.md" || name == "knowledge/log.md" {
			if f, err := c.w.Inspect(name); err != nil || f.Kind != corpus.Text {
				b.WriteString("Missing. Use search.\n")
			}
			continue
		}
		f, err := read(name)
		if err != nil || f.Kind != corpus.Text {
			if name == "index.md" {
				return c.fail("wiki_unavailable", "Missing OKF index.md")
			}
			b.WriteString("Missing. Use search.\n")
			continue
		}
		x, _ := excerpt(f, 1, 0, budget)
		fmt.Fprintln(&b, x.text)
		if x.notice != "" {
			fmt.Fprintf(&b, "%s Read %s for details.\n", x.notice, name)
		}
	}
	return text(b.String())
}
