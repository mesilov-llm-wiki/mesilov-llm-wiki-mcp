package search

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
)

func newIndex(t testing.TB) *Index {
	idx := &Index{}
	t.Cleanup(func() {
		if err := idx.Close(); err != nil {
			t.Error(err)
		}
	})
	return idx
}
func fixture(t *testing.T, dir, body string, when time.Time) {
	t.Helper()
	testwiki.Write(t, dir, "index.md", "---\nokf_version: 0.3\n---")
	testwiki.Write(t, dir, "knowledge/a.md", body)
	if err := os.Chtimes(filepath.Join(dir, "knowledge/a.md"), when, when); err != nil {
		t.Fatal(err)
	}
}
func TestRefresh(t *testing.T) {
	dir := t.TempDir()
	const a = "knowledge/a.md"
	const b = "knowledge/b.md"
	stamp := time.Unix(1700000000, 0)
	idx := newIndex(t)
	expect := func(query, want string) {
		t.Helper()
		w, e := corpus.Open(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer w.Close()
		r, e := idx.Search(w, query, "knowledge", 10, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		if want == "" {
			if r.Total != 0 {
				t.Errorf("%s matched %+v", query, r.Hits)
			}
			return
		}
		if r.Total != 1 || r.Hits[0].Path != want {
			t.Errorf("%s want %s, got %+v", query, want, r.Hits)
		}
	}
	fixture(t, dir, "apple", stamp)
	expect("apple", a)
	fixture(t, dir, "berry", stamp) // Same byte count and time intentionally leave the cache unchanged.
	expect("berry", "")
	expect("apple", a)
	stamp = stamp.Add(-time.Hour)
	fixture(t, dir, "berry", stamp)
	expect("berry", a)
	expect("apple", "")
	fixture(t, dir, "coconut", stamp)
	expect("coconut", a)
	expect("berry", "")
	if e := os.Rename(filepath.Join(dir, a), filepath.Join(dir, b)); e != nil {
		t.Fatal(e)
	}
	expect("coconut", b)
	fixture(t, dir, "yellow", stamp)
	expect("yellow", a)
	hidden := filepath.Join(dir, "knowledge/.hidden.md")
	if e := os.Rename(filepath.Join(dir, a), hidden); e != nil {
		t.Fatal(e)
	}
	expect("yellow", "")
	if e := os.Rename(hidden, filepath.Join(dir, a)); e != nil {
		t.Fatal(e)
	}
	expect("yellow", a)
	if e := os.Remove(filepath.Join(dir, b)); e != nil {
		t.Fatal(e)
	}
	expect("coconut", "")
	if e := os.Remove(filepath.Join(dir, a)); e != nil {
		t.Fatal(e)
	}
	testwiki.Write(t, dir, "bin/private", "yellow")
	if e := os.Symlink(filepath.Join(dir, "bin/private"), filepath.Join(dir, a)); e != nil {
		t.Skip(e)
	}
	expect("yellow", "")
}
func TestRootIsolation(t *testing.T) {
	link := filepath.Join(t.TempDir(), "current")
	words := []string{"apple", "berry"}
	stamp := time.Unix(1700000000, 0)
	var opened []*corpus.Wiki
	idx := newIndex(t)
	for i, word := range words {
		dir := t.TempDir()
		fixture(t, dir, word, stamp)
		if i != 0 {
			if e := os.Remove(link); e != nil {
				t.Fatal(e)
			}
		}
		if e := os.Symlink(dir, link); e != nil {
			t.Skip(e)
		}
		w, e := corpus.Open(link)
		if e != nil {
			t.Fatal(e)
		}
		defer w.Close()
		opened = append(opened, w)
		r, e := idx.Search(w, word, "", 5, stamp)
		if e != nil || r.Total != 1 {
			t.Fatal(i, r, e)
		}
	}
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			r, e := idx.Search(opened[i%2], "apple berry", "", 1, stamp)
			if e != nil || len(r.Hits) != 1 || !strings.Contains(fmt.Sprint(r.Hits[0].Snippets), words[i%2]) {
				t.Errorf("different snapshot: %v %v", r, e)
			}
		})
	}
	wg.Wait()
}
func TestFTS(t *testing.T) {
	dir := t.TempDir()
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	fixture(t, dir, "---\ntitle: Рекламные campaigns\nstatus: draft\nstale_after: 2026-01-02\n---\nAPI x-id_79", when)
	testwiki.Write(t, dir, "knowledge/b.md", "Рекламная campaign\nx-id_79")
	testwiki.Write(t, dir, "raw/a.txt", "API")
	w, e := corpus.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	idx := newIndex(t)
	for _, tc := range []struct {
		q, scope string
		n        int
	}{
		{"рекламный campaign", "knowledge", 2}, {"рекламный", "knowledge", 2}, {"campaign", "knowledge", 2},
		{"API", "raw", 1}, {"API", "all", 2}, {"API", "knowledge", 1},
		{"\"x-id_7\" API", "knowledge", 2}, {"\"x-id_79\" \"api\"", "knowledge", 1},
		{"\"x-id_79\" \"absent\"", "knowledge", 0}, {"api OR * -", "knowledge", 1},
	} {
		r, e := idx.Search(w, tc.q, tc.scope, 1, when)
		if e != nil || r.Total != tc.n || tc.n > 0 && (len(r.Hits) != 1 || tc.scope == "knowledge" && r.Hits[0].Path != "knowledge/a.md") {
			t.Errorf("%s %s: %+v %v", tc.q, tc.scope, r, e)
		}
	}
	for _, stale := range []bool{false, true} {
		r, e := idx.Search(w, "api", "knowledge", 1, when)
		if e != nil || len(r.Hits) != 1 || strings.Contains(r.Hits[0].Warnings, "stale") != stale {
			t.Fatal(r, e)
		}
		when = when.Add(24 * time.Hour)
	}
}
func TestOrder(t *testing.T) {
	dir := t.TempDir()
	testwiki.Write(t, dir, "index.md", "---\nokf_version: 0.3\n---")
	pages := map[string]string{
		"knowledge/body.md":   "# Заметки\n\nЗдесь упомянут тариф.\n",
		"knowledge/title.md":  "# Тариф\n\nЗдесь упомянут прайс.\n",
		"knowledge/both.md":   "# Заметки\n\nЛимит и квота вместе.\n",
		"knowledge/one.md":    "# Заметки\n\nЛимит без второго.\n",
		"knowledge/b-tie.md":  "# Заметки\n\nОдинаковый маркер.\n",
		"knowledge/a-tie.md":  "# Заметки\n\nОдинаковый маркер.\n",
		"knowledge/term.md":   "Поле stale_after задаёт срок.\n",
		"knowledge/nterm.md":  "Поле stale_after задаёт дату.\n",
		"knowledge/filler.md": "# Прочее\n\nПросто текст про другое.\n",
	}
	for name, body := range pages {
		testwiki.Write(t, dir, name, body)
	}
	before := tree(t, dir)
	w, e := corpus.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	idx := newIndex(t)
	defer func() {
		if after := tree(t, dir); after != before {
			t.Errorf("search changed the wiki:\n%s\n%s", before, after)
		}
	}()
	for _, tc := range []struct{ q, first, second string }{
		{"тариф", "knowledge/title.md", "knowledge/body.md"},
		{"лимит квота", "knowledge/both.md", "knowledge/one.md"},
		{"маркер", "knowledge/a-tie.md", "knowledge/b-tie.md"},
		{"\"stale_after\" срок", "knowledge/term.md", "knowledge/nterm.md"},
	} {
		r, e := idx.Search(w, tc.q, "knowledge", 10, time.Now())
		if e != nil || r.Total != 2 || r.Hits[0].Path != tc.first || r.Hits[1].Path != tc.second {
			t.Errorf("%s: %+v %v", tc.q, r.Hits, e)
		}
	}
}

// tree lists every entry with size, mode and modification time.
func tree(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s %d %v %d\n", p, info.Size(), info.Mode(), info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}
func TestGlossaryNames(t *testing.T) {
	dir := t.TempDir()
	stamp := time.Unix(1700000000, 0)
	testwiki.Write(t, dir, "index.md", "---\nokf_version: 0.3\n---")
	testwiki.Write(t, dir, "knowledge/a.md", "# Материалы за подписку\n\nТекст.\n")
	testwiki.Write(t, dir, "knowledge/b.md", "# Другое\n\nТекст.\n")
	glossaryEntry := func(target string) {
		testwiki.Write(t, dir, glossary, "# Глоссарий\n\n## Лид-магнит\n\nМатериал за контакт.\n\n_Avoid_: магнитик — жаргон\n\n**Контекст:** [Статья]("+target+")\n")
		if e := os.Chtimes(filepath.Join(dir, glossary), stamp, stamp); e != nil {
			t.Fatal(e)
		}
		stamp = stamp.Add(time.Hour)
	}
	glossaryEntry("a.md")
	idx := newIndex(t)
	expect := func(query, scope string, want ...string) {
		t.Helper()
		w, e := corpus.Open(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer w.Close()
		r, e := idx.Search(w, query, scope, 10, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		var got []string
		for _, h := range r.Hits {
			got = append(got, h.Path)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) || r.Total != len(want) {
			t.Errorf("%s %s: want %v, got %v total %d", query, scope, want, got, r.Total)
		}
	}
	expect("лид-магниты", "knowledge", glossary, "knowledge/a.md")
	expect("лид-магниты", "all", glossary, "knowledge/a.md")
	expect("магнитик", "knowledge", glossary)
	expect("материал контакт", "knowledge", glossary)
	glossaryEntry("b.md")
	expect("лид-магниты", "knowledge", glossary, "knowledge/b.md")
	if e := os.Remove(filepath.Join(dir, glossary)); e != nil {
		t.Fatal(e)
	}
	expect("лид-магниты", "knowledge")
	testwiki.Write(t, dir, glossary, "## Лид-магнит\n\n**Контекст:** [Статья](a.md)\n"+strings.Repeat("x", corpus.ScanLimit))
	expect("лид-магниты", "knowledge")
}
