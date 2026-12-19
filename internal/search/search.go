// Package search ranks visible files by distinct terms and best matching field.
package search

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kljensen/snowball/english"
	"github.com/kljensen/snowball/russian"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/page"
)

type Searcher interface {
	Search(*corpus.Wiki, string, string, int, time.Time) (Result, error)
}
type Scanner struct{}
type Result struct {
	Hits                      []Hit
	Hints                     []string
	Total, HintCount, Skipped int
}
type Hit struct {
	Path, Title, Type, Description, Warnings string
	Snippets                                 []string
	matches, weight                          int
}

var quotes = regexp.MustCompile(`"([^"]*)"`)

type query struct {
	terms    map[string]bool
	phrases  []string
	cache    map[string]string
	original string
}

func (q *query) stem(s string) string {
	if v, ok := q.cache[s]; ok {
		return v
	}
	var cyr, digit, other bool
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			digit = true
		case unicode.Is(unicode.Cyrillic, r):
			cyr = true
		case !unicode.Is(unicode.Latin, r):
			other = true
		}
	}
	v := s
	if !digit {
		if cyr {
			v = russian.Stem(strings.ReplaceAll(s, "ё", "е"), true)
		} else if !other {
			v = english.Stem(s, true)
		}
	}
	if len(q.cache) < 65536 {
		q.cache[s] = v
	}
	return v
}
func (q *query) words(s string, visit func(string, int)) {
	start := -1
	for i, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			visit(q.stem(s[start:i]), start)
			start = -1
		}
	}
	if start >= 0 {
		visit(q.stem(s[start:]), start)
	}
}
func parse(s string) *query {
	q := &query{terms: map[string]bool{}, cache: map[string]string{}, original: strings.ToLower(s)}
	rest := quotes.ReplaceAllStringFunc(q.original, func(s string) string {
		p := strings.TrimSpace(s[1 : len(s)-1])
		if p != "" && !slices.Contains(q.phrases, p) {
			q.phrases = append(q.phrases, p)
		}
		return " "
	})
	for _, word := range strings.FieldsFunc(rest, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if utf8.RuneCountInString(word) >= 2 {
			q.terms[q.stem(word)] = true
		}
	}
	return q
}
func pathWords(name string) string {
	dir, file := path.Split(name)
	_, dir, _ = strings.Cut(dir, "/")
	file = strings.TrimSuffix(file, path.Ext(file))
	if strings.EqualFold(file, "index") || strings.EqualFold(file, "readme") {
		file = ""
	}
	return dir + file
}
func snippet(s string, pos int) string {
	start := pos
	for i := 0; i < 100 && start > 0; i++ {
		_, size := utf8.DecodeLastRuneInString(s[:start])
		start -= size
	}
	end := start
	for i := 0; i < 240 && end < len(s); i++ {
		_, size := utf8.DecodeRuneInString(s[end:])
		end += size
	}
	return strings.TrimSpace(s[start:end])
}
func (q *query) rank(f corpus.File, w *corpus.Wiki, now time.Time) (Hit, bool) {
	hit := Hit{Path: f.Path, Title: path.Base(f.Path)}
	weights := map[string]int{}
	field := func(s string, weight int, terms bool) int {
		lower := strings.ToLower(s)
		pos := -1
		record := func(k string, i int) {
			weights[k] = max(weights[k], weight)
			if pos < 0 || i < pos {
				pos = i
			}
		}
		if terms && len(q.terms) > 0 {
			q.words(lower, func(word string, i int) {
				if q.terms[word] {
					record(word, i)
				}
			})
		}
		for _, p := range q.phrases {
			if i := strings.Index(lower, p); i >= 0 {
				record("#"+p, i)
			}
		}
		return pos
	}
	field(pathWords(f.Path), 4, true)
	field(f.Path, 4, false)
	if f.Kind == corpus.Binary {
		hit.Warnings = " [binary file, content unavailable]"
	}
	if f.Kind == corpus.Text && f.Text != "" {
		p := page.Parse(f.Path, f.Text)
		hit.Title, hit.Description, hit.Type = p.Title, p.Description, p.Type
		if strings.HasSuffix(f.Path, ".md") {
			if page.Field(p.Fields, "title") != "" || p.Title != path.Base(f.Path) {
				field(p.Title, 8, true)
			}
			field(p.Description, 4, true)
		}
		for i := p.Header.Lines; i < len(p.Lines); i++ {
			s := p.Lines[i]
			weight := 1
			if strings.HasPrefix(s, "##") {
				weight = 2
			}
			if pos := field(s, weight, true); pos >= 0 && len(hit.Snippets) < 3 {
				hit.Snippets = append(hit.Snippets, fmt.Sprintf("L%d: %s", i+1, snippet(s, min(pos, len(s)))))
			}
		}
		if len(weights) > 0 {
			hit.Warnings = p.Warnings(w, now)
		}
	}
	for _, phrase := range q.phrases {
		if weights["#"+phrase] == 0 {
			return hit, false
		}
	}
	hit.matches = len(weights)
	for _, n := range weights {
		hit.weight += n
	}
	return hit, hit.matches > 0
}

func (Scanner) Search(w *corpus.Wiki, s, scope string, limit int, now time.Time) (Result, error) {
	var r Result
	if scope == "" {
		scope = "knowledge"
	}
	if scope != "knowledge" && scope != "all" && scope != "raw" {
		return r, errors.New("invalid scope")
	}
	if limit < 1 {
		limit = 10
	}
	limit = min(limit, 50)
	q := parse(s)
	if len(q.terms)+len(q.phrases) == 0 {
		return r, errors.New("provide words to search for")
	}
	names, err := w.Files(scope)
	if err != nil {
		return r, err
	}
	workers := min(runtime.GOMAXPROCS(0), 8, len(names))
	parts := make([]Result, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			local := *q
			local.cache = make(map[string]string)
			r := &parts[i]
			for j := i; j < len(names); j += workers {
				name := names[j]
				f, skipped, err := w.Scan(name)
				if err != nil {
					continue
				}
				if skipped {
					r.Skipped++
				}
				if name == glossary && f.Kind == corpus.Text && !skipped {
					r.hints(w, &local, f.Text)
				}
				if h, ok := local.rank(f, w, now); ok {
					r.Hits = append(r.Hits, h)
				}
			}
		})
	}
	wg.Wait()
	for _, part := range parts {
		r.Hits = append(r.Hits, part.Hits...)
		r.Skipped += part.Skipped
		r.HintCount += part.HintCount
		r.Hints = append(r.Hints, part.Hints...)
	}
	slices.SortFunc(r.Hits, func(a, b Hit) int {
		return cmp.Or(cmp.Compare(b.matches, a.matches), cmp.Compare(b.weight, a.weight), cmp.Compare(a.Path, b.Path))
	})
	r.Total = len(r.Hits)
	r.Hits = r.Hits[:min(r.Total, limit)]
	return r, nil
}
