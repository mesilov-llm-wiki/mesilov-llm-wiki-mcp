package search

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"go.yaml.in/yaml/v3"
)

type question struct {
	ID, Kind, Query string
	Expect          struct {
		Any []string `yaml:"any_of"`
		All []string `yaml:"all_of"`
	}
}

func (q question) passed(paths []string) bool {
	top := paths[:min(5, len(paths))]
	for _, p := range q.Expect.Any {
		if slices.Contains(top, p) {
			return true
		}
	}
	for _, p := range q.Expect.All {
		if !slices.Contains(top, p) {
			return false
		}
	}
	return len(q.Expect.All) > 0
}
func threshold(n int) bool { return n*100 >= 80*60 }
func TestGolden(t *testing.T) {
	data, e := os.ReadFile("../../testdata/golden/hexlet-smm-bible.yaml")
	if e != nil {
		t.Fatal(e)
	}
	var bench struct{ Questions []question }
	if e = yaml.Unmarshal(data, &bench); e != nil {
		t.Fatal(e)
	}
	counts := map[string]int{}
	ids := map[string]bool{}
	for _, q := range bench.Questions {
		if ids[q.ID] || (len(q.Expect.Any) == 0) == (len(q.Expect.All) == 0) {
			t.Fatal(q)
		}
		ids[q.ID] = true
		counts[q.Kind]++
	}
	if len(ids) != 60 || !threshold(48) || threshold(47) {
		t.Fatal("benchmark threshold")
	}
	for _, kind := range []string{"direct", "paraphrase", "term", "synonym"} {
		if counts[kind] != 15 {
			t.Fatal(counts)
		}
	}
	root := os.Getenv("GOLDEN_WIKI_ROOT")
	if root == "" {
		t.Skip("set GOLDEN_WIKI_ROOT to pinned snapshot")
	}
	w, e := corpus.Open(root)
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	results := map[string][]string{}
	var missed []string
	index := newIndex(t)
	for _, q := range bench.Questions {
		r, e := index.Search(w, q.Query, "knowledge", 5, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		paths := []string{}
		for _, h := range r.Hits {
			paths = append(paths, h.Path)
		}
		results[q.ID] = paths
		if !q.passed(paths) {
			missed = append(missed, q.ID)
			counts[q.Kind]--
		}
	}
	if dest := os.Getenv("GOLDEN_RESULTS"); dest != "" {
		data, e := json.MarshalIndent(results, "", "  ")
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(dest, data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	n := len(ids) - len(missed)
	t.Logf("%d/60 (%.1f%%), %v, missed %v", n, float64(n)*100/60, counts, missed)
	if !threshold(n) {
		t.Fail()
	}
}
