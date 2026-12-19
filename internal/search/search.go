// Package search searches a per-server SQLite FTS5 index of visible files.
package search

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"

	"slices"
	"strings"

	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kljensen/snowball/english"
	"github.com/kljensen/snowball/russian"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
)

type Searcher interface {
	Search(*corpus.Wiki, string, string, int, time.Time) (Result, error)
}

type Result struct {
	Hits                      []Hit
	Hints                     []string
	Total, HintCount, Skipped int
}
type Hit struct {
	Path, Title, Type, Description, Warnings string
	Snippets                                 []string
}

var quotes = regexp.MustCompile(`"([^"]*)"`)

type query struct {
	terms    map[string]bool
	fallback bool
	phrases  []string
	cache    map[string]string
	norm     map[string]string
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
	for _, word := range strings.Fields(q.normalize(rest)) {
		q.terms[word] = true
	}
	if len(q.terms) == 0 && len(q.phrases) == 0 {
		q.fallback = true
		for _, word := range tokens(rest) {
			if utf8.RuneCountInString(word) >= 2 {
				q.terms[q.stem(word)] = true
			}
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

// normalize turns text into space-separated stems without stop words and
// one-letter words. Results are cached by the word as written, which skips
// lower-casing and stemming for repeated words during indexing.
func (q *query) normalize(s string) string {
	if q.norm == nil {
		q.norm = map[string]string{}
	}
	var b strings.Builder
	start := -1
	emit := func(word string) {
		v, ok := q.norm[word]
		if !ok {
			lower := strings.ToLower(word)
			if utf8.RuneCountInString(lower) >= 2 && !english.IsStopWord(lower) && !russian.IsStopWord(strings.ReplaceAll(lower, "ё", "е")) {
				v = q.stem(lower)
			}
			if len(q.norm) < 65536 {
				q.norm[word] = v
			}
		}
		if v != "" {
			b.WriteString(v)
			b.WriteByte(' ')
		}
	}
	for i, r := range s {
		if r < utf8.RuneSelf && ('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9') || r >= utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			emit(s[start:i])
			start = -1
		}
	}
	if start >= 0 {
		emit(s[start:])
	}
	return b.String()
}

func (q *query) position(line string) int {
	lower := strings.ToLower(line)
	pos := -1
	consider := func(i int) {
		if i >= 0 && (pos < 0 || i < pos) {
			pos = i
		}
	}
	if len(q.terms) > 0 {
		q.words(lower, func(word string, i int) {
			if q.terms[word] {
				consider(i)
			}
		})
	}
	for _, p := range q.phrases {
		consider(strings.Index(lower, p))
	}
	return pos
}

func (d document) matches(name string, q *query) bool {
	// Quoted text must also match punctuation and substrings within tokens.
	// FTS phrase matching alone cannot enforce that contract.
	contains := func(phrase string) bool {
		match := func(s string) bool {
			if q.fallback {
				return q.position(s) >= 0
			}
			return strings.Contains(strings.ToLower(s), phrase)
		}
		if q.fallback && match(pathWords(name)) || !q.fallback && match(name) {
			return true
		}
		if d.page == nil {
			return false
		}
		p := d.page
		if match(p.Title) || match(p.Description) {
			return true
		}
		return slices.ContainsFunc(p.Lines[p.Header.Lines:], match)
	}
	if q.fallback {
		return contains("")
	}
	for _, phrase := range q.phrases {
		if !contains(phrase) {
			return false
		}
	}
	return true
}

func (d document) hit(name string, w *corpus.Wiki, q *query, now time.Time) Hit {
	h := Hit{Path: name, Title: path.Base(name)}
	if d.kind == corpus.Binary {
		h.Warnings = " [binary file, content unavailable]"
	}
	if p := d.page; p != nil {
		h.Title, h.Description, h.Type = p.Title, p.Description, p.Type
		h.Warnings = p.Warnings(w, now)
		for i := p.Header.Lines; i < len(p.Lines) && len(h.Snippets) < 3; i++ {
			line := p.Lines[i]
			if pos := q.position(line); pos >= 0 {
				h.Snippets = append(h.Snippets, fmt.Sprintf("L%d: %s", i+1, snippet(line, min(pos, len(line)))))
			}
		}
	}
	return h
}

func (idx *Index) Search(w *corpus.Wiki, s, scope string, limit int, now time.Time) (Result, error) {
	var r Result
	if scope == "" {
		scope = "knowledge"
	}
	if scope != "knowledge" && scope != "raw" && scope != "all" {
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
	idx.mu.Lock()
	defer idx.mu.Unlock()
	v, err := idx.current(w, scope)
	if err != nil {
		return r, err
	}
	if g, ok := v.docs[glossary]; ok && g.page != nil {
		r.hints(w, q, strings.Join(g.page.Lines, "\n"))
	}
	for _, d := range v.docs {
		if d.skipped {
			r.Skipped++
		}
	}
	var names []string
	if !q.fallback {
		names, err = v.ranked(slices.Sorted(maps.Keys(q.terms)))
		if err != nil {
			return r, err
		}
	}
	if q.fallback || len(q.phrases) > 0 {
		// A phrase is mandatory but the unquoted words are optional. Files
		// matching only the phrases follow the ranked matches in path order.
		seen := make(map[string]bool, len(names))
		for _, name := range names {
			seen[name] = true
		}
		for _, name := range slices.Sorted(maps.Keys(v.docs)) {
			if !seen[name] {
				names = append(names, name)
			}
		}
	}
	for _, name := range names {
		d := v.docs[name]
		if !d.matches(name, q) {
			continue
		}
		r.Total++
		if len(r.Hits) < limit {
			r.Hits = append(r.Hits, d.hit(name, w, q, now))
		}
	}
	return r, nil
}
