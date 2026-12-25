package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A batch takes everything that path takes and answers the same.
func TestBatchOfAnyFiles(t *testing.T) {
	dir := testwiki.Copy(t)
	// Short, so that a share of the text limit does not cut it.
	const page = "knowledge/a.md"
	testwiki.Write(t, dir, page, "---\ntype: Page\n---\n# A\n[source](../raw/x/transcript.txt)\n")
	testwiki.Write(t, dir, "knowledge/sub/log.md", "# Log\n")
	testwiki.Write(t, dir, "raw/x/transcript.txt", "spoken words\n")
	testwiki.Write(t, dir, "raw/x/original.pdf", "%PDF-1.4\x00")
	testwiki.Write(t, dir, "bin/secret.md", "private")
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	c := connectWith(t, Options{Root: dir, Now: func() time.Time { return now }})
	texts := func(r *mcp.CallToolResult) (all []string) {
		for _, block := range r.Content {
			all = append(all, block.(*mcp.TextContent).Text)
		}
		return all
	}
	structured := func(r *mcp.CallToolResult) (scan string, content []string) {
		data, err := json.Marshal(r.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Scan    json.RawMessage `json:"okf_scan"`
			Content []string        `json:"content"`
		}
		if err = json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		return string(v.Scan), v.Content
	}

	article := invokeTool(t, c, "wiki_read", args{"path": page}, nil, false)
	label := texts(article)[0]
	pageScan, _ := structured(article)
	for _, paths := range [][]string{
		{page, "raw/x/transcript.txt", "raw/x/original.pdf"},
		{"raw/x/original.pdf", page, "knowledge/sub/log.md", "/raw/x/original.pdf", "raw/x"},
		{"raw/x/transcript.txt", "raw/x"},
		{"raw/x/original.pdf"},
	} {
		var want []string
		scan := "null"
		if slices.Contains(paths, page) {
			want, scan = []string{label}, pageScan
		}
		seen := map[string]bool{}
		for _, name := range paths {
			if name = strings.TrimPrefix(name, "/"); seen[name] {
				continue
			}
			seen[name] = true
			single := texts(invokeTool(t, c, "wiki_read", args{"path": name}, nil, false))
			want = append(want, single[len(single)-1])
		}
		r := invokeTool(t, c, "wiki_read", args{"paths": paths}, nil, false)
		if got := texts(r); !slices.Equal(got, want) {
			t.Errorf("%v:\n%q\nwant\n%q", paths, got, want)
		}
		if gotScan, content := structured(r); gotScan != scan || !slices.Equal(content, want) {
			t.Errorf("%v: %s\n%q", paths, gotScan, content)
		}
	}
	for _, name := range []string{"bin/secret.md", "raw/x/missing.txt", "knowledge/../bin/secret.md"} {
		r := invokeTool(t, c, "wiki_read", args{"paths": []string{page, "raw/x/transcript.txt", name}}, nil, true)
		if got := texts(r); !slices.Equal(got, []string{"File not found"}) || r.StructuredContent != nil {
			t.Errorf("%s: %q %v", name, got, r.StructuredContent)
		}
	}
	// Files without text count when the limit is divided.
	testwiki.Write(t, dir, "knowledge/long.md", strings.Repeat("123456789\n", 4000))
	r := invokeTool(t, c, "wiki_read", args{"paths": []string{"knowledge/long.md", "raw/x/original.pdf"}}, nil, false)
	if !strings.Contains(body(r), "Continue with path: knowledge/long.md, offset: 2501.") {
		t.Error("limit is not divided between all files")
	}
	list, err := c.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		if tool.Name == "wiki_read" && !strings.Contains(tool.Description, "wiki pages and their sources alike") {
			t.Error(tool.Description)
		}
	}
}
