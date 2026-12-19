package search

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/page"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
)

func TestSearch(t *testing.T) {
	dir := t.TempDir()
	testwiki.Write(t, dir, "index.md", "---\nokf_version: 0.3\n---\n")
	testwiki.Write(t, dir, "knowledge/a.md", "---\ntitle: Ёлки\nstatus: secretflag\n---\nлимиты запросов\n"+strings.Repeat("x ", 300)+" testing")
	testwiki.Write(t, dir, "raw/else/secretkey.pdf", "private\x00")
	testwiki.Write(t, dir, "raw/skip.md", strings.Repeat("x", corpus.ScanLimit+2))
	testwiki.Write(t, dir, glossary, "## Лимит запросов\n\nОграничение.\n\n_Avoid_: 2FA — сокращение;\nдвойная проверка — неоднозначно\n\n**Контекст:** [A](a.md)")
	w, e := corpus.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	idx := newIndex(t)
	for q, want := range map[string]int{"елка": 1, "tests": 1, "secretflag": 0, "secretkey": 1, "private": 0, "лимит запросов": 2, "\"лимиты запросов\"": 1, "\"лимит запросов\" \"missing\"": 0} {
		r, e := idx.Search(w, q, "all", 1, time.Now())
		if e != nil || r.Total != want || len(r.Hits) > 1 || r.Skipped != 1 {
			t.Errorf("%s %+v %v", q, r, e)
		}
	}
	for q, count := range map[string]int{"двойную проверку": 1, "сокращение": 0, "лимитами запросов": 1, "\"лимиты запросов\"": 0} {
		r, e := idx.Search(w, q, "knowledge", 1, time.Now())
		if e != nil || len(r.Hints) != count || count > 0 && !strings.Contains(r.Hints[0], "knowledge/a.md") {
			t.Errorf("%s %+v %v", q, r, e)
		}
	}
	for _, s := range []string{"", "а - 1", "\"\""} {
		if _, e := idx.Search(w, s, "", 0, time.Now()); e == nil {
			t.Fatalf("bad query %q", s)
		}
	}
}
func BenchmarkSearch(b *testing.B) {
	dir := b.TempDir()
	testwiki.Write(b, dir, "index.md", "---\nokf_version: 0.3\n---\n")
	for i := range 2000 {
		testwiki.Write(b, dir, fmt.Sprintf("knowledge/%04d.md", i), strings.Repeat("Пример для поиска документов на русском языке.\n", 115))
	}
	w, e := corpus.Open(dir)
	if e != nil {
		b.Fatal(e)
	}
	defer w.Close()
	for _, mode := range []string{"cold", "search", "read", "backlinks"} {
		b.Run(mode, func(b *testing.B) {
			index := newIndex(b)
			if mode == "search" {
				if _, e := index.Search(w, "поиск документов", "knowledge", 10, time.Now()); e != nil {
					b.Fatal(e)
				}
			}
			for b.Loop() {
				if mode == "search" || mode == "cold" {
					if mode == "cold" {
						if e := index.Close(); e != nil {
							b.Fatal(e)
						}
					}
					if _, e := index.Search(w, "поиск документов", "knowledge", 10, time.Now()); e != nil {
						b.Fatal(e)
					}
					continue
				}
				f, e := w.Read("knowledge/0000.md")
				if e != nil {
					b.Fatal(e)
				}
				p := page.Parse(f.Path, f.Text)
				p.Links(w, 1, len(p.Lines))
				if mode == "backlinks" {
					if _, e := page.Backlinks(w, f.Path); e != nil {
						b.Fatal(e)
					}
				}
			}
		})
	}
}
