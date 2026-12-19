package search

import (
	"io/fs"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/page"
	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/ext/fts5"
)

// Index belongs to one MCP server. The mutex covers refresh and lookup so
// searches pinned to different roots never observe each other's rows.
type Index struct {
	mu    sync.Mutex
	root  fs.FileInfo
	views map[string]*view
}

// Each scope has independent BM25 document frequencies. Build only on demand.
type view struct {
	db   *sqlite3.Conn
	docs map[string]document
	// names maps a page to the H2 headwords of glossary entries whose
	// context link points to it.
	names map[string]string
}
type stamp struct {
	size     int64
	modified time.Time
}
type document struct {
	stamp
	id      int64
	kind    string
	skipped bool
	page    *page.Page
	names   string
}

func (idx *Index) Close() error {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.reset()
}
func (idx *Index) reset() error {
	var first error
	for _, v := range idx.views {
		if err := v.db.Close(); err != nil && first == nil {
			first = err
		}
	}
	idx.views = nil
	idx.root = nil
	return first
}

func newView() (*view, error) {
	db, err := sqlite3.Open(":memory:")
	if err != nil {
		return nil, err
	}
	if err = fts5.Register(db); err == nil {
		// Keep original pages in Go for exact substring checks and line numbers.
		// SQLite only needs postings and the unindexed path. Columns already
		// hold lower-case stems separated by spaces, so the ASCII tokenizer
		// splits them exactly and avoids Unicode tables in the hot path.
		err = db.Exec(`PRAGMA temp_store=MEMORY;
 CREATE VIRTUAL TABLE docs USING fts5(
 path UNINDEXED, title, description, filename, glossary, headings, body,
 content='', contentless_delete=1, contentless_unindexed=1,
 tokenize='ascii'
 )`)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &view{db: db, docs: map[string]document{}}, nil
}

func (idx *Index) current(w *corpus.Wiki, scope string) (*view, error) {
	root, err := w.RootInfo()
	if err != nil {
		return nil, err
	}
	if idx.root == nil || !os.SameFile(idx.root, root) {
		if err := idx.reset(); err != nil {
			return nil, err
		}
		idx.root = root
		idx.views = make(map[string]*view)
	}
	v := idx.views[scope]
	if v == nil {
		v, err = newView()
		if err != nil {
			return nil, err
		}
		idx.views[scope] = v
	}
	if err = v.refresh(w, scope); err != nil {
		// Never reuse a partially refreshed view or serve stale hits on failure.
		delete(idx.views, scope)
		v.db.Close()
		return nil, err
	}
	return v, nil
}

func (v *view) refresh(w *corpus.Wiki, scope string) (err error) {
	all := make(map[string]stamp, len(v.docs))
	err = w.WalkFiles(scope, func(name string, info fs.FileInfo) {
		all[name] = stamp{info.Size(), info.ModTime()}
	})
	if err != nil {
		return err
	}
	files := maps.Clone(all)
	var remove []string
	for path, old := range v.docs {
		if now, ok := files[path]; ok && now.size == old.size && now.modified.Equal(old.modified) {
			delete(files, path)
		} else {
			remove = append(remove, path)
		}
	}
	// A glossary edit changes the headword field of the pages it links to,
	// so those pages are indexed again although their own files are intact.
	names := v.names
	if _, ok := all[glossary]; !ok || v.names == nil {
		names = map[string]string{}
	}
	if _, changed := files[glossary]; changed {
		names = map[string]string{}
		if f, skip, e := w.Scan(glossary); e == nil && f.Kind == corpus.Text && !skip {
			names = glossaryNames(f.Text)
		}
	}
	for path, d := range v.docs {
		_, exists := all[path]
		if _, changed := files[path]; exists && !changed && d.names != names[path] {
			remove = append(remove, path)
			files[path] = d.stamp
		}
	}
	v.names = names
	if len(files) == 0 && len(remove) == 0 {
		return nil
	}
	tx, err := v.db.BeginImmediate()
	if err != nil {
		return err
	}
	defer tx.End(&err)
	del, _, err := v.db.Prepare("DELETE FROM docs WHERE rowid = ?")
	if err != nil {
		return err
	}
	defer del.Close()
	for _, path := range remove {
		if err = del.BindInt64(1, v.docs[path].id); err != nil {
			return err
		}
		if err = del.Exec(); err != nil {
			return err
		}
		delete(v.docs, path)
	}
	ins, _, err := v.db.Prepare("INSERT INTO docs(path,title,description,filename,glossary,headings,body) VALUES(?,?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer ins.Close()
	// Reading, parsing and stemming dominate a cold build, so they run in
	// parallel. SQLite inserts stay on this goroutine.
	paths := slices.Sorted(maps.Keys(files))
	rows := make([]row, len(paths))
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(paths)) {
		wg.Go(func() {
			analyzer := &query{cache: map[string]string{}}
			for i := range next {
				rows[i] = analyze(w, paths[i], files[paths[i]], names[paths[i]], analyzer)
			}
		})
	}
	for i := range paths {
		next <- i
	}
	close(next)
	wg.Wait()
	for i, r := range rows {
		if !r.ok {
			continue
		}
		for j, value := range r.columns {
			if err = ins.BindText(j+1, value); err != nil {
				return err
			}
		}
		if err = ins.Exec(); err != nil {
			return err
		}
		r.doc.id = v.db.LastInsertRowID()
		v.docs[paths[i]] = r.doc
	}
	return nil
}

type row struct {
	ok      bool
	doc     document
	columns [7]string
}

// A file that disappears or becomes unreadable after the walk is left out,
// exactly as if the walk had not seen it.
func analyze(w *corpus.Wiki, name string, st stamp, names string, analyzer *query) row {
	f, skip, err := w.Scan(name)
	if err != nil {
		return row{}
	}
	r := row{ok: true, doc: document{stamp: st, kind: f.Kind, skipped: skip, names: names}}
	var title, desc string
	var body, heads strings.Builder
	if f.Kind == corpus.Text && !skip {
		p := page.Parse(name, f.Text)
		r.doc.page = p
		title, desc = p.Title, p.Description
		for _, line := range p.Lines[p.Header.Lines:] {
			out := &body
			if strings.HasPrefix(line, "##") {
				out = &heads
			}
			out.WriteString(line)
			out.WriteByte('\n')
		}
	}
	r.columns[0] = name
	for i, value := range []string{title, desc, pathWords(name), names, heads.String(), body.String()} {
		r.columns[i+1] = analyzer.normalize(value)
	}
	return r
}

// FTS5 bm25 returns smaller scores for stronger matches. Quote each stem
// separately so a query cannot introduce operators into the MATCH expression.
func (v *view) ranked(terms []string) ([]string, error) {
	if len(terms) == 0 {
		return nil, nil
	}
	stm, _, err := v.db.Prepare(`SELECT path FROM docs WHERE docs MATCH ?
 ORDER BY bm25(docs,0,8,4,4,8,2,1), path`)
	if err != nil {
		return nil, err
	}
	defer stm.Close()
	if err = stm.BindText(1, "\""+strings.Join(terms, "\" OR \"")+"\""); err != nil {
		return nil, err
	}
	var names []string
	for stm.Step() {
		names = append(names, stm.ColumnText(0))
	}
	return names, stm.Err()
}
