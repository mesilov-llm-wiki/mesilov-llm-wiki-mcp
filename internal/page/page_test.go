package page

import (
	"fmt"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"strings"
	"testing"
	"time"
)

func TestPage(t *testing.T) {
	now := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	p := Parse("knowledge/a.md", "---\r\nstatus: deprecated\r\nsuperseded_by: b%20c.md#part\r\nstale_after: 2026-12-18\r\n---\r\n# My title\r\n")
	if p.Title != "My title" || !p.Stale(now) || p.Replacement() != "knowledge/b c.md" {
		t.Fatal(p)
	}
	for _, s := range []string{"---\nbad: [\n---\n# OK", "---\nbad: ["} {
		if Parse("knowledge/a.md", s).Err == nil {
			t.Error(s)
		}
	}
	if Parse("knowledge/a.txt", "# Header").Title != "a.txt" {
		t.Fatal("text")
	}
}

func TestReferences(t *testing.T) {
	w, e := corpus.Open(testwiki.Copy(t))
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	p := Parse("knowledge/a.md", "---\nresource: /index.md\nsources:\n- {id: a, resource: /index.md}\n- {id: b, resource: https://example.org}\n- {id: c, resource: область знаний}\n- {id: d}\n- {id: d}\ncomputation: x.sql\nexecutor: {resource: a.md}\nattester: {resource: /bin/tool}\n---\n"+
		"[page][g] ![x](p.png) [^a] [^b] [^c] [^d] [^e] \\[^skip] `[^skip]`\n[g]: GLOSSARY.md\n[^a]: description\n~~~\n[x](secret.md) [^skip]\n~~~")
	a := p.Links(w, 1, len(p.Lines))
	if len(a.Links) != 6 || len(a.Notes) != 5 || a.Notes[0].Line != 13 || a.Notes[0].Target != "index.md" {
		t.Fatalf("%+v", a)
	}
	for i, want := range []string{"text", "external", "description", "duplicate", "missing"} {
		if !strings.Contains(a.Notes[i].Kind, want) {
			t.Error(a.Notes[i])
		}
	}
	b := p.Links(w, 13, 13)
	if len(b.Links) != 2 || b.Links[0].Target != "knowledge/GLOSSARY.md" || b.Links[0].Kind != "text" {
		t.Fatal(b)
	}
	if Resolve("knowledge/a.md", "%2e%2e/%2e%2e/index.md") == "index.md" {
		t.Fatal("escaped")
	}
}

func TestBacklinks(t *testing.T) {
	dir := testwiki.Copy(t)
	for i := range 52 {
		testwiki.Write(t, dir, fmt.Sprintf("knowledge/%02d.md", i), "[ref](/"+testwiki.Source+")")
	}
	testwiki.Write(t, dir, "knowledge/big.md", strings.Repeat("x", corpus.ScanLimit+1))
	w, err := corpus.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	b, err := Backlinks(w, testwiki.Source)
	if err != nil || len(b.Links) != 50 || b.Count < 54 || b.Skipped != 1 || b.Links[0].Target != "knowledge/00.md" {
		t.Fatal(b, err)
	}
}
