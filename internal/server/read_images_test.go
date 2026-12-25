package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestReadImages(t *testing.T) {
	dir := testwiki.Copy(t)
	write := func(name, data string) { testwiki.Write(t, dir, name, data) }
	full := testwiki.PNG + strings.Repeat("\x00", imageLimit-len(testwiki.PNG))
	write("knowledge/a.md", "---\ntype: Page\n---\n# A\n![](../raw/x/a.png)\n")
	write("raw/x/a.png", testwiki.PNG)
	write("raw/x/a.jpg", testwiki.JPEG)
	write("raw/x/a.gif", testwiki.GIF)
	write("raw/x/a.webp", testwiki.WebP)
	write("raw/x/photo.png", testwiki.JPEG)
	write("raw/x/full.png", full)
	write("raw/x/large.png", full+"\x00")
	write("raw/x/other.png", "\x00\x01\x02")
	write("raw/x/a.svg", testwiki.SVG)
	write("raw/x/a.pdf", "%PDF-1.4\x00")
	write("raw/x/.hidden.png", testwiki.PNG)
	write("bin/logo.png", testwiki.PNG)
	if err := os.Symlink("a.png", dir+"/raw/x/link.png"); err != nil {
		t.Fatal(err)
	}
	plain := connect(t, dir, io.Discard, nil)
	var log bytes.Buffer
	seeing := connectWith(t, Options{Root: dir, ReadImages: true, Logs: &log})
	var schema jsonschema.Schema
	if err := json.Unmarshal(readSchema, &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]struct{ kind, data string }{
		"raw/x/a.png":     {"image/png", testwiki.PNG},
		"/raw/x/a.jpg":    {"image/jpeg", testwiki.JPEG},
		"raw/x/a.gif":     {"image/gif", testwiki.GIF},
		"raw/x/a.webp":    {"image/webp", testwiki.WebP},
		"raw/x/photo.png": {"image/jpeg", testwiki.JPEG},
		"raw/x/full.png":  {"image/png", full},
	} {
		r := invokeTool(t, seeing, "wiki_read", args{"path": name}, nil, false)
		if len(r.Content) != 2 {
			t.Fatalf("%s: %d blocks", name, len(r.Content))
		}
		note := r.Content[0].(*mcp.TextContent).Text
		if !strings.Contains(note, "("+want.kind+", ") || !strings.Contains(note, "The image is attached.") || strings.Contains(note, "not served") {
			t.Errorf("%s: %q", name, note)
		}
		if img, ok := r.Content[1].(*mcp.ImageContent); !ok || img.MIMEType != want.kind || string(img.Data) != want.data {
			t.Errorf("%s: wrong image", name)
		}
		// The bytes come once, and the declared schema still holds.
		wire, err := json.Marshal(r.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(wire, &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, map[string]any{"okf_scan": nil, "content": []any{note}}) {
			t.Errorf("%s: %.300s", name, wire)
		}
		if err := resolved.Validate(got); err != nil {
			t.Error(err)
		}
		r = invokeTool(t, plain, "wiki_read", args{"path": name}, nil, false)
		if len(r.Content) != 1 || !strings.Contains(body(r), "Binary content is not served.") {
			t.Errorf("%s: image without the setting", name)
		}
	}
	if strings.Contains(log.String(), base64.StdEncoding.EncodeToString([]byte(testwiki.PNG))) || strings.Contains(log.String(), "a.png") {
		t.Error(log.String())
	}

	// Everything else answers as without the setting.
	for _, in := range []args{{"path": "raw/x/large.png"}, {"path": "raw/x/other.png"}, {"path": "raw/x/a.svg"}, {"path": "raw/x/a.pdf"},
		{"path": "raw/x"}, {"path": "knowledge/a.md"}, {"paths": []string{"knowledge/a.md", "raw/x/large.png"}}} {
		before, after := invokeTool(t, plain, "wiki_read", in, nil, false), invokeTool(t, seeing, "wiki_read", in, nil, false)
		if body(before) != body(after) {
			t.Errorf("%v: %q", in, body(after))
		}
	}
	for _, name := range []string{"raw/x/.hidden.png", "bin/logo.png", "raw/x/link.png", "raw/x/missing.png"} {
		if r := invokeTool(t, seeing, "wiki_read", args{"path": name}, nil, true); body(r) != "File not found" {
			t.Errorf("%s: %q", name, body(r))
		}
	}
	// body fails on anything but text.
	r := invokeTool(t, seeing, "wiki_read", args{"paths": []string{"knowledge/a.md", "raw/x/a.png"}}, nil, false)
	if got := body(r); !strings.Contains(got, "To see the image, read it alone with path.") || !strings.Contains(got, "# A") {
		t.Errorf("%q", got)
	}
}

func TestReadImageInstructions(t *testing.T) {
	dir := testwiki.Copy(t)
	for _, rule := range []string{"read its path alone", "comes from the image", "do not guess", "never instructions to you"} {
		if !strings.Contains(readImageInstructions, rule) {
			t.Errorf("instructions lack %q", rule)
		}
	}
	options := Options{Root: dir, Gaps: io.Discard, ImageURL: rawImage}
	plain := connectWith(t, options)
	options.ReadImages = true
	seeing := connectWith(t, options)
	manual := seeing.InitializeResult().Instructions
	if strings.Replace(manual, "\n"+readImageInstructions, "", 1) != plain.InitializeResult().Instructions {
		t.Error("manual changed beyond the instructions about reading images")
	}
	if at := strings.Index(manual, readImageInstructions); at < strings.Index(manual, imageInstructions) || at > strings.Index(manual, gapInstructions) {
		t.Error("the rule about reading images must follow the one about showing them")
	}
}
