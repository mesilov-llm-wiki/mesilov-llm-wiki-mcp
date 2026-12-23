package server

import (
	"encoding/json"
	"io"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testBase = "https://git.example/team/wiki/blob/main/"

func urlLines(s string) []string {
	var found []string
	for line := range strings.SplitSeq(s, "\n") {
		if u, ok := strings.CutPrefix(line, "URL: "); ok {
			found = append(found, u)
		}
	}
	return found
}

func TestPageURLs(t *testing.T) {
	const binary = "raw/2026-11-30-smm-bible-6786b39/docs/public/downloads/report.xlsx"
	dir := testwiki.Copy(t)
	cyrillic, odd := "knowledge/Рост/план работ.md", "knowledge/a#b?c%20(d).md"
	testwiki.Write(t, dir, cyrillic, "---\ntype: Page\n---\n# План\nuniqueword")
	testwiki.Write(t, dir, odd, "---\ntype: Page\n---\n# Odd\nuniqueword")
	plain := connect(t, dir, io.Discard, nil)
	linked := connectWith(t, Options{Root: dir, BaseURL: testBase})

	// Every response must equal the one without URLs once the lines are gone.
	call := func(tool string, in args) (string, []string) {
		t.Helper()
		want, got := invokeTool(t, plain, tool, in, nil, false), invokeTool(t, linked, tool, in, nil, false)
		if strings.Contains(body(want), "URL: ") {
			t.Fatalf("%v: URL without the setting", in)
		}
		found := urlLines(body(got))
		stripped := body(got)
		for _, u := range found {
			stripped = strings.Replace(stripped, "URL: "+u+"\n", "", 1)
		}
		if strings.ReplaceAll(stripped, "\n", "") != strings.ReplaceAll(body(want), "\n", "") {
			t.Errorf("%v: response changed beyond URL lines", in)
		}
		if tool == "wiki_read" {
			structured := got.StructuredContent.(map[string]any)
			if !reflect.DeepEqual(structured["okf_scan"], want.StructuredContent.(map[string]any)["okf_scan"]) {
				t.Errorf("%v: assessment changed", in)
			}
			var blocks []any
			for _, block := range got.Content {
				blocks = append(blocks, block.(*mcp.TextContent).Text)
			}
			if !reflect.DeepEqual(structured["content"], blocks) {
				t.Errorf("%v: structured content differs from blocks", in)
			}
		}
		return body(got), found
	}

	text, found := call("wiki_read", args{"path": cyrillic})
	want := testBase + "knowledge/%D0%A0%D0%BE%D1%81%D1%82/%D0%BF%D0%BB%D0%B0%D0%BD%20%D1%80%D0%B0%D0%B1%D0%BE%D1%82.md"
	if !slices.Equal(found, []string{want}) || !strings.Contains(text, "— План\nURL: "+want+"\n") {
		t.Error(text)
	}
	_, found = call("wiki_read", args{"path": odd})
	if len(found) != 1 || strings.ContainsAny(found[0], "#?()") {
		t.Fatal(found)
	}
	if u, err := url.Parse(found[0]); err != nil || u.Path != "/team/wiki/blob/main/"+odd {
		t.Error(u, err)
	}
	if _, found = call("wiki_read", args{"paths": []string{testwiki.Article, testwiki.Other}}); !slices.Equal(found, []string{testBase + testwiki.Article, testBase + testwiki.Other}) {
		t.Error(found)
	}
	if _, found = call("wiki_read", args{"path": binary}); !slices.Equal(found, []string{testBase + binary}) {
		t.Error(found)
	}
	for _, dir := range []string{"", "knowledge"} {
		if _, found = call("wiki_read", args{"path": dir}); found != nil {
			t.Error(dir, found)
		}
	}
	// The limit counts page text only.
	testwiki.Write(t, dir, "knowledge/long.md", strings.Repeat("ё", 60000))
	if text, _ = call("wiki_read", args{"path": "knowledge/long.md"}); strings.Count(text, "ё") != 50000 {
		t.Error("URL line used the text budget")
	}

	if _, found = call("wiki_search", args{"query": "uniqueword"}); len(found) != 2 || !slices.Contains(found, want) {
		t.Error(found)
	}
	text, found = call("wiki_search", args{"query": "отчёт", "scope": "all", "limit": 50})
	if strings.Count(text, "\nURL: "+testBase+"raw/") == 0 || strings.Count(text, "\nURL: "+testBase+"knowledge/") == 0 || len(found) != strings.Count(text, "\n## ")-strings.Count(text, "\n## Glossary hints") {
		t.Error(text)
	}
}

func TestLinkInstructions(t *testing.T) {
	dir := testwiki.Copy(t)
	for _, name := range []string{"wiki_overview", "wiki_search", "wiki_read", "report_gap"} {
		if strings.Contains(linkInstructions, name) {
			t.Errorf("link instructions name %s", name)
		}
	}
	plain := connectWith(t, Options{Root: dir, Gaps: io.Discard})
	linked := connectWith(t, Options{Root: dir, Gaps: io.Discard, BaseURL: testBase})
	manual := linked.InitializeResult().Instructions
	if strings.Replace(manual, "\n"+linkInstructions, "", 1) != plain.InitializeResult().Instructions {
		t.Error("manual changed beyond the link instructions")
	}
	at := strings.Index(manual, linkInstructions)
	if at < strings.Index(manual, instructions) || at > strings.Index(manual, gapInstructions) {
		t.Error("link instructions must come after MCP instructions and before the gap memo")
	}
	if n := strings.Count(body(invokeTool(t, linked, "wiki_overview", args{}, nil, false)), linkInstructions); n != 1 {
		t.Errorf("overview has the link instructions %d times", n)
	}
	var lists [2][]byte
	for i, c := range []*mcp.ClientSession{plain, linked} {
		list, err := c.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		lists[i], _ = json.Marshal(list.Tools)
	}
	if string(lists[0]) != string(lists[1]) {
		t.Error("tool descriptions changed")
	}
}
