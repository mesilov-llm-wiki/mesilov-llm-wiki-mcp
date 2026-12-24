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

const testFiles = "https://wiki.example:8444/hr/"

func TestDownloadLinks(t *testing.T) {
	dir := testwiki.Copy(t)
	const limit = 1000
	contract := "raw/x/Договор [1] (2).docx"
	for name, body := range map[string]string{
		"raw/x/brief.xlsx": testwiki.Zip, contract: testwiki.Zip, "raw/x/plain.pdf": "%PDF-1.4\nonly text\n", "raw/x/a.zip": testwiki.Zip,
		"raw/x/over.pdf": testwiki.PDF + strings.Repeat("x", limit), "raw/x/scheme.png": testwiki.PNG,
	} {
		testwiki.Write(t, dir, name, body)
	}
	page := "---\ntype: Page\nsources:\n  - id: brief\n    resource: /raw/x/brief.xlsx\n---\n# A\n" +
		"[Договор](<../raw/x/Договор [1] (2).docx>) [архив](../raw/x/a.zip) [большой](../raw/x/over.pdf) [нет](missing.pdf)\n"
	testwiki.Write(t, dir, "knowledge/a.md", page)
	testwiki.Write(t, dir, "knowledge/b.md", strings.Replace(page, "# A", "# B", 1))
	server := files.New(dir, testFiles, []byte("0123456789abcdef0123456789abcdef"))
	server.DocumentLimit = limit
	plain := connect(t, dir, io.Discard, nil)
	shown := connectWith(t, Options{Root: dir, DocumentURL: server.DocumentURL})
	address := func(name string) string {
		w := openWiki(t, dir)
		url := server.DocumentURL(w, name)
		if !strings.HasPrefix(url, testFiles+"files/") {
			t.Fatal(name, url)
		}
		return url
	}
	// A model copies this address: letters instead of percent codes.
	if got := address(contract); !strings.HasSuffix(got, "/raw/x/Договор%20%5B1%5D%20%282%29.docx") {
		t.Error(got)
	}
	brief := "Download: [brief.xlsx](" + address("raw/x/brief.xlsx") + ")"
	docx := `Download: [Договор \[1\] (2).docx](` + address(contract) + ")"
	pdf := "Download: [plain.pdf](" + address("raw/x/plain.pdf") + ")"
	const refused, offered = "Binary content is not served.", "You cannot see its content, but the user can download the file."
	for _, tc := range []struct {
		in   args
		want []string
	}{
		{args{"path": "knowledge/a.md"}, []string{" — " + brief + "\n", " — " + docx + "\n"}},
		{args{"path": "knowledge/a.md", "offset": 8}, []string{" — " + docx + "\n"}},
		{args{"paths": []string{"knowledge/a.md", "knowledge/b.md"}}, []string{" — " + brief + "\n", " — " + docx + "\n", " — " + brief + "\n", " — " + docx + "\n"}},
		{args{"path": "raw/x/brief.xlsx"}, []string{"\n" + brief + "\n"}},
		{args{"path": "/" + contract}, []string{"\n" + docx + "\n"}},
		{args{"path": "raw/x/plain.pdf"}, []string{pdf + "\n"}},
		{args{"path": "raw/x/a.zip"}, nil},
		{args{"path": "raw/x/over.pdf"}, nil},
		{args{"path": "raw/x/scheme.png"}, nil},
		{args{"path": "raw/x"}, nil},
	} {
		before, after := invokeTool(t, plain, "wiki_read", tc.in, nil, false), invokeTool(t, shown, "wiki_read", tc.in, nil, false)
		got := body(after)
		if n := strings.Count(got, "Download: "); n != len(tc.want) {
			t.Errorf("%v: %d links, expected %d:\n%s", tc.in, n, len(tc.want), got)
		}
		// Without the links the answer is the old one.
		for _, link := range tc.want {
			if !strings.Contains(got, link) {
				t.Errorf("%v: no %q in\n%s", tc.in, link, got)
			}
			got = strings.Replace(got, link, "\n", 1)
		}
		if tc.in["path"] == "raw/x/plain.pdf" {
			got = strings.Replace(got, "\n\n", "\n", 1)
		}
		if strings.Contains(got, offered) != (strings.Contains(body(before), refused) && len(tc.want) > 0) {
			t.Errorf("%v: %s", tc.in, got)
		}
		got = strings.Replace(got, offered, refused, 1)
		if strings.TrimSpace(got) != strings.TrimSpace(body(before)) {
			t.Errorf("%v: the answer changed beyond links:\n%s\n---\n%s", tc.in, got, body(before))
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
	both := connectWith(t, Options{Root: dir, BaseURL: testBase, DocumentURL: server.DocumentURL})
	if got := body(invokeTool(t, both, "wiki_read", args{"path": "raw/x/brief.xlsx"}, nil, false)); !strings.HasSuffix(got, "\nURL: "+testBase+"raw/x/brief.xlsx\n"+brief+"\n") {
		t.Error(got)
	}
}

func TestDocumentInstructions(t *testing.T) {
	dir := testwiki.Copy(t)
	for _, rule := range []string{"copy that link into the final answer unchanged", "does not replace the Download link",
		"read that path with wiki_read", "link marked (missing)", "never build the address yourself", "cannot see the content", "only what the wiki pages say"} {
		if !strings.Contains(documentInstructions, rule) {
			t.Errorf("document instructions lack %q", rule)
		}
	}
	server := files.New(dir, testFiles, nil)
	plain := connectWith(t, Options{Root: dir, Gaps: io.Discard, BaseURL: testBase, ImageURL: rawImage})
	shown := connectWith(t, Options{Root: dir, Gaps: io.Discard, BaseURL: testBase, ImageURL: rawImage, DocumentURL: server.DocumentURL})
	manual := shown.InitializeResult().Instructions
	if strings.Replace(manual, "\n"+documentInstructions, "", 1) != plain.InitializeResult().Instructions {
		t.Error("manual changed beyond the document instructions")
	}
	at := strings.Index(manual, documentInstructions)
	if at < strings.Index(manual, imageInstructions) || at > strings.Index(manual, gapInstructions) {
		t.Error("document instructions must come after images and before the gap memo")
	}
	if n := strings.Count(body(invokeTool(t, shown, "wiki_overview", args{}, nil, false)), documentInstructions); n != 1 {
		t.Errorf("overview has the document instructions %d times", n)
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
