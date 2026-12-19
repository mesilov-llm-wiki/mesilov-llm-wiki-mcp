// Package page parses metadata and navigation without executing wiki content.
package page

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/frontmatter"
)

type Page struct {
	frontmatter.Header
	Path, Title, Status, Type, Description string
	Lines                                  []string
}

func Value(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case time.Time:
		return x.Format(time.RFC3339Nano)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}
func Field(m map[string]any, k string) string { return Value(m[k]) }
func Map(v any) map[string]any                { m, _ := v.(map[string]any); return m }
func Parse(name, text string) *Page {
	p := &Page{Path: name, Title: path.Base(name), Status: "stable"}
	if text != "" {
		p.Lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	if !strings.HasSuffix(name, ".md") {
		return p
	}
	p.Header = frontmatter.Parse(text)
	if title := Field(p.Fields, "title"); title != "" {
		p.Title = title
	} else {
		for _, line := range p.Lines[p.Header.Lines:] {
			if s, ok := strings.CutPrefix(strings.TrimPrefix(line, "\ufeff"), "# "); ok {
				p.Title = strings.TrimSpace(s)
				break
			}
		}
	}
	p.Type, _ = p.Fields["type"].(string)
	p.Type = strings.TrimSpace(p.Type)
	p.Description = Field(p.Fields, "description")
	if status := Field(p.Fields, "status"); status != "" {
		p.Status = status
	}
	return p
}
func Date(s string) (time.Time, bool) {
	d, e := time.Parse(time.RFC3339Nano, s)
	if e != nil {
		d, e = time.Parse("2006-01-02", s)
	}
	return d, e == nil
}
func (p *Page) Stale(now time.Time) bool {
	raw := Field(p.Fields, "stale_after")
	if raw == "" {
		return false
	}
	stamp, ok := Date(raw)
	return !ok || !stamp.After(now)
}
func (p *Page) Replacement() string {
	if p.Status != "deprecated" {
		return ""
	}
	return Resolve(p.Path, Field(p.Fields, "superseded_by"))
}
func (p *Page) Warnings(w *corpus.Wiki, now time.Time) string {
	var tags []string
	if p.Err != nil {
		tags = append(tags, "invalid frontmatter")
	}
	if p.Status != "stable" {
		tags = append(tags, "status: "+p.Status)
	}
	if p.Status == "deprecated" {
		label := "superseded"
		if raw := Field(p.Fields, "superseded_by"); raw != "" {
			n := p.Replacement()
			if _, err := w.Inspect(n); err != nil || n == "" {
				if _, err := w.Inspect(n + ".md"); err == nil {
					n += ".md"
				} else {
					n = raw
				}
			}
			label += " by " + n
		}
		tags = append(tags, label)
	}
	if p.Stale(now) {
		raw := Field(p.Fields, "stale_after")
		if _, ok := Date(raw); !ok {
			tags = append(tags, "stale (invalid stale_after)")
		} else {
			tags = append(tags, "stale since "+raw)
		}
	}
	if len(tags) == 0 {
		return ""
	}
	return " [" + strings.Join(tags, ", ") + "]"
}
