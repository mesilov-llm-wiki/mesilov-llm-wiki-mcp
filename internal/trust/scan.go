// Package trust reproduces the pinned okf-scan report for a single read.
package trust

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/page"
)

type Result struct {
	Version     string    `json:"okf_version"`
	Now         string    `json:"now"`
	Label       string    `json:"label"`
	Pages       []Concept `json:"pages"`
	Others      []Other   `json:"not_concepts"`
	Summary     Summary   `json:"summary"`
	Limitations []string  `json:"limitations"`
	Markdown    string    `json:"-"`
}
type Other struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}
type Summary struct {
	Selected   int            `json:"selected"`
	Others     int            `json:"not_concepts"`
	Trust      map[string]int `json:"trust"`
	Stale      int            `json:"stale"`
	Deprecated int            `json:"deprecated"`
	NotCurrent int            `json:"not_current"`
}
type Concept struct {
	ID            string   `json:"id"`
	Path          string   `json:"path"`
	Type          string   `json:"type"`
	Title         string   `json:"title"`
	Description   *string  `json:"description"`
	Tags          []string `json:"tags"`
	Resource      *string  `json:"resource"`
	Status        string   `json:"status"`
	Current       bool     `json:"current"`
	Superseded    *string  `json:"superseded_by"`
	ReplacementID *string  `json:"replacement_id"`
	Trust         string   `json:"trust"`
	Before        bool     `json:"verified_before_change"`
	Generated     *string  `json:"generated_at"`
	Until         *string  `json:"stale_after"`
	Stale         bool     `json:"stale"`
	Runtime       any      `json:"runtime"`
	Notes         []string `json:"notes"`
	Replacement   *string  `json:"replacement"`
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func Eligible(name string) bool {
	if strings.HasPrefix(name, "knowledge/") {
		return strings.HasSuffix(name, ".md") && path.Base(name) != "index.md" && path.Base(name) != "log.md"
	}
	return strings.HasPrefix(name, "raw/") && path.Base(name) == "README.md" && strings.Count(name, "/") <= 2
}
func Scan(w *corpus.Wiki, pages []*page.Page, now time.Time) *Result {
	unique := map[string]*page.Page{}
	var paths []string
	for _, p := range pages {
		if Eligible(p.Path) && unique[p.Path] == nil {
			unique[p.Path] = p
			paths = append(paths, p.Path)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	slices.Sort(paths)
	r := &Result{Version: "0.3", Now: now.UTC().Format("2006-01-02T15:04:05.999999-07:00"), Pages: []Concept{}, Others: []Other{},
		Limitations: []string{"Уровень доверия и свежесть рассчитаны по frontmatter; истинность текста и источников не проверена.", "Заметки scan.py в pages приведены без перевода."}}
	s := &r.Summary
	s.Trust = map[string]int{"human-reviewed": 0, "machine-confirmed": 0, "unverified": 0}
	for _, name := range paths {
		p := unique[name]
		if p.Type == "" {
			reason := "no type"
			if p.Err != nil {
				reason = "frontmatter does not parse"
			} else if p.Header.Lines == 0 {
				reason = "no frontmatter"
			}
			r.Others = append(r.Others, Other{name, reason})
			s.Others++
			continue
		}
		c := describe(w, p, now)
		r.Pages = append(r.Pages, c)
		s.Selected++
		s.Trust[c.Trust]++
		if c.Stale {
			s.Stale++
		}
		if c.Status == "deprecated" {
			s.Deprecated++
		}
		if !c.Current {
			s.NotCurrent++
		}
	}
	r.render()
	return r
}

func list(v any) []any {
	if xs, ok := v.([]any); ok {
		return xs
	}
	if v == nil {
		return nil
	}
	return []any{v}
}
func describe(w *corpus.Wiki, p *page.Page, now time.Time) Concept {
	m := p.Fields
	generated := page.Field(page.Map(m["generated"]), "at")
	if generated == "" {
		generated = page.Field(m, "timestamp")
	}
	c := Concept{Path: p.Path, ID: strings.TrimSuffix(p.Path, ".md"), Type: p.Type, Title: page.Field(m, "title"),
		Description: nullable(p.Description), Tags: []string{}, Notes: []string{}, Resource: nullable(page.Field(m, "resource")),
		Runtime: m["runtime"], Status: p.Status, Current: p.Status == "stable" || p.Status == "draft",
		Superseded: nullable(page.Field(m, "superseded_by")), Trust: "unverified", Generated: nullable(generated),
		Until: nullable(page.Field(m, "stale_after")), Stale: p.Stale(now)}
	// YAML allows non-finite numbers and non-string map keys. The raw page
	// retains them, but they cannot be transported as JSON metadata.
	if c.Runtime != nil {
		if _, err := json.Marshal(c.Runtime); err != nil {
			c.Runtime = nil
		}
	}
	if c.Title == "" {
		c.Title = strings.NewReplacer("-", " ", "_", " ").Replace(path.Base(c.ID))
	}
	for _, v := range list(m["tags"]) {
		if tag := page.Value(v); tag != "" {
			c.Tags = append(c.Tags, tag)
		}
	}
	if name := p.Replacement(); strings.HasSuffix(name, ".md") {
		if f, e := w.Inspect(name); e == nil && f.Kind != corpus.Directory {
			c.Replacement = &name
			c.ReplacementID = nullable(strings.TrimSuffix(name, ".md"))
		}
	}
	edited, known := page.Date(generated)
	for _, v := range list(m["verified"]) {
		event := page.Map(v)
		by := page.Field(event, "by")
		at, valid := page.Date(page.Field(event, "at"))
		if by == "" || !valid {
			continue
		}
		if known && at.Before(edited) {
			c.Before = true
			continue
		}
		if strings.HasPrefix(by, "human:") {
			c.Trust = "human-reviewed"
		} else if c.Trust == "unverified" {
			c.Trust = "machine-confirmed"
		}
	}
	c.Before = c.Before && c.Trust == "unverified"
	if c.Until != nil {
		if _, ok := page.Date(*c.Until); !ok {
			c.Notes = append(c.Notes, fmt.Sprintf("stale_after '%s' is malformed, so the concept counts as stale", *c.Until))
		}
	}
	if c.Before {
		c.Notes = append(c.Notes, "verified only before the last change")
	}
	if !c.Current && p.Status != "deprecated" {
		c.Notes = append(c.Notes, fmt.Sprintf("unknown status '%s': not current", p.Status))
	}
	return c
}
