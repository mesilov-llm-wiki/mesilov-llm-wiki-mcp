package server

import (
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/files"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testRaw = "https://raw.example/team/wiki/main/"

func rawImage(path string) string { return testRaw + files.EscapePath(path) }

func TestImageAddresses(t *testing.T) {
	dir := testwiki.Copy(t)
	testwiki.Write(t, dir, "raw/x/план 1.png", testwiki.PNG)
	const line, want = `![Схема](../raw/x/план%201.png "Рис. 1")`, `![Схема](` + testRaw + `raw/x/%D0%BF%D0%BB%D0%B0%D0%BD%201.png "Рис. 1")`
	page := "---\ntype: Page\n---\n# A\n" + line + "\n[файл](../raw/x/план%201.png)\n"
	testwiki.Write(t, dir, "knowledge/a.md", page)
	testwiki.Write(t, dir, "knowledge/b.md", strings.Replace(page, "# A", "# B", 1))
	testwiki.Write(t, dir, "knowledge/long.md", strings.Repeat(line+strings.Repeat("ё", 60)+"\n", 2000))
	testwiki.Write(t, dir, "knowledge/wide.md", line+strings.Repeat("ё", 49950-len([]rune(line)))+line+line)
	plain := connect(t, dir, io.Discard, nil)
	shown := connectWith(t, Options{Root: dir, ImageURL: rawImage})
	for _, tc := range []struct {
		in    args
		count int
	}{
		{args{"path": "knowledge/a.md"}, 1},
		{args{"path": "knowledge/a.md", "offset": 5, "limit": 1}, 1},
		{args{"path": "knowledge/a.md", "offset": 6}, 0},
		{args{"paths": []string{"knowledge/a.md", "knowledge/b.md"}}, 2},
		{args{"path": "raw/x/план 1.png"}, 0},
		{args{"path": "raw/x"}, 0},
		// The limit counts the source text: the same lines and offsets.
		{args{"path": "knowledge/long.md"}, 495},
		{args{"path": "knowledge/long.md", "offset": 1990}, 11},
		{args{"path": "knowledge/wide.md"}, 2},
	} {
		before, after := invokeTool(t, plain, "wiki_read", tc.in, nil, false), invokeTool(t, shown, "wiki_read", tc.in, nil, false)
		got := body(after)
		if n := strings.Count(got, want); n != tc.count {
			t.Errorf("%v: %d addresses, expected %d", tc.in, n, tc.count)
		}
		if strings.ReplaceAll(got, want, line) != body(before) {
			t.Errorf("%v: the answer changed beyond addresses", tc.in)
		}
		structured := after.StructuredContent.(map[string]any)
		if !reflect.DeepEqual(structured["okf_scan"], before.StructuredContent.(map[string]any)["okf_scan"]) {
			t.Errorf("%v: assessment changed", tc.in)
		}
		var blocks []any
		for _, block := range after.Content {
			blocks = append(blocks, block.(*mcp.TextContent).Text)
		}
		if !reflect.DeepEqual(structured["content"], blocks) {
			t.Errorf("%v: structured content differs from blocks", tc.in)
		}
	}
}

func TestImageInstructions(t *testing.T) {
	dir := testwiki.Copy(t)
	// The wording that models followed in docs/research/article-images.md.
	for _, rule := range []string{"copy its Markdown line, `![description](address)`, into the final answer unchanged",
		"only if the address starts with https://", "not the image itself", "never add details of your own"} {
		if !strings.Contains(imageInstructions, rule) {
			t.Errorf("image instructions lack %q", rule)
		}
	}
	plain := connectWith(t, Options{Root: dir, Gaps: io.Discard, BaseURL: testBase})
	shown := connectWith(t, Options{Root: dir, Gaps: io.Discard, BaseURL: testBase, ImageURL: rawImage})
	manual := shown.InitializeResult().Instructions
	if strings.Replace(manual, "\n"+imageInstructions, "", 1) != plain.InitializeResult().Instructions {
		t.Error("manual changed beyond the image instructions")
	}
	at := strings.Index(manual, imageInstructions)
	if at < strings.Index(manual, linkInstructions) || at > strings.Index(manual, gapInstructions) {
		t.Error("image instructions must come after links and before the gap memo")
	}
	if n := strings.Count(body(invokeTool(t, shown, "wiki_overview", args{}, nil, false)), imageInstructions); n != 1 {
		t.Errorf("overview has the image instructions %d times", n)
	}
	var lists [2][]byte
	for i, c := range []*mcp.ClientSession{plain, shown} {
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
