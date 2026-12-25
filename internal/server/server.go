// Package server exposes the read-only wiki and optional logs via MCP.
package server

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/files"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/search"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// readingPolicy is an exact copy of the policy that local wiki-query reads.
// reading-policy.source records the original path and commit.
//
//go:embed reading-policy.md
var readingPolicy string

//go:embed instructions.md
var instructions string

//go:embed links.md
var linkInstructions string

//go:embed images.md
var imageInstructions string

//go:embed read-images.md
var readImageInstructions string

//go:embed documents.md
var documentInstructions string

//go:embed gaps.md
var gapInstructions string

//go:embed wiki-read-output.schema.json
var readSchema []byte

const questionKey = "io.github.mesilov-llm-wiki/question-id"

// Version is set from the Git tag by the distribution build.
var Version = "dev"

var validID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

type Options struct {
	Root, Name, Description string
	// BaseURL is the web address of the wiki root with a trailing slash.
	// Empty means that responses carry no page URLs.
	BaseURL string
	// ImageURL returns the address of a wiki image that opens in a browser
	// without signing in. nil leaves pages and instructions unchanged.
	ImageURL func(path string) string
	// DocumentURL returns the address that downloads a wiki document, or
	// nothing for any other file. nil leaves answers and instructions unchanged.
	DocumentURL func(w *corpus.Wiki, path string) string
	// ReadImages adds the image itself when one image is read by path.
	ReadImages bool
	Logs, Gaps io.Writer
	// Analytics receives one record per search or read, nil disables it.
	Analytics io.Writer
	// LogQueries adds the search text to analytics records.
	LogQueries bool
	Now        func() time.Time
	Searcher   search.Searcher
}
type service struct {
	Options
	manual string
	log    *slog.Logger
	mu     sync.Mutex
}
type object = map[string]any
type call struct {
	w     *corpus.Wiki
	now   time.Time
	id    string
	stats object
	event object // analytics record, nil when none is due
}
type handler func(*call, object) *mcp.CallToolResult

func New(o Options) *mcp.Server {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logs == nil {
		o.Logs = io.Discard
	}
	if o.Searcher == nil {
		o.Searcher = &search.Index{}
	}
	title := strings.TrimSpace(o.Name + " " + o.Description)
	s := &service{Options: o, manual: title + "\n\n" + readingPolicy + "\n" + instructions, log: slog.New(slog.NewJSONHandler(o.Logs, nil))}
	if o.BaseURL != "" {
		s.manual += "\n" + linkInstructions
	}
	if o.ImageURL != nil {
		s.manual += "\n" + imageInstructions
	}
	if o.ReadImages {
		s.manual += "\n" + readImageInstructions
	}
	if o.DocumentURL != nil {
		s.manual += "\n" + documentInstructions
	}
	if o.Gaps != nil {
		s.manual += "\n" + gapInstructions
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "llm-wiki-mcp", Version: Version}, &mcp.ServerOptions{Instructions: s.manual})
	add := func(name, desc, input string, h handler) {
		var schema jsonschema.Schema
		if err := json.Unmarshal([]byte(input), &schema); err != nil {
			panic(err)
		}
		resolved, err := schema.Resolve(nil)
		if err != nil {
			panic(err)
		}
		no := false
		tool := &mcp.Tool{Name: name, Description: title + ". " + desc, InputSchema: json.RawMessage(input),
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: name != "report_gap", DestructiveHint: &no, OpenWorldHint: &no}}
		if name == "wiki_read" {
			tool.OutputSchema = json.RawMessage(readSchema)
		}
		srv.AddTool(tool, s.wrap(name, resolved, h))
	}
	add("wiki_overview", "Start here for the index, schema and reading instructions. Set include_status for status and stale counts.", `{"type":"object","properties":{"include_status":{"type":"boolean"}},"additionalProperties":false}`, s.overview)
	add("wiki_search", "Find words or exact phrases in double quotes. Search knowledge, raw sources or all. Knowledge and all include glossary hints with discouraged _Avoid_ names. Retry with synonyms.", `{"type":"object","properties":{"query":{"type":"string"},"scope":{"type":"string","enum":["knowledge","raw","all"]},"limit":{"type":"integer"}},"required":["query"],"additionalProperties":false}`, s.search)
	add("wiki_read", "Use path (offset starts at 1, limit counts lines) or paths for up to ten files together, wiki pages and their sources alike. Footnotes map to sources by ID. Set include_backlinks: true to find incoming links. structuredContent.okf_scan holds the assessment of the pages in this call; content starts with the same assessment as a separate Markdown block. The final answer needs exactly one such block, unchanged, covering all wiki pages it relies on: if they came from several calls, read them together once more with paths and copy the block of that call.", `{
 "type":"object","properties":{
 "path":{"type":"string"},"paths":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":10},
 "limit":{"type":"integer"},"offset":{"type":"integer"},"include_backlinks":{"type":"boolean"}},
 "additionalProperties":false,"oneOf":[{"required":["path"]},{"required":["paths"],"maxProperties":1}]}`, s.read)
	if o.Gaps != nil {
		add("report_gap", gapInstructions, `{"type":"object","properties":{"question":{"type":"string"},"reason":{"type":"string","enum":["not_found","incomplete","outdated","conflicting"]}},"required":["question","reason"],"additionalProperties":false}`, s.gap)
	}
	return srv
}

// urlLine returns the line with the web address of a file, or nothing when
// page URLs are off.
func (s *service) urlLine(path string) string {
	if s.BaseURL == "" {
		return ""
	}
	return "URL: " + s.BaseURL + files.EscapePath(path) + "\n"
}

var linkText = strings.NewReplacer("[", `\[`, "]", `\]`, "`", "\\`")

// download returns a Markdown link that saves the document, ready to copy into
// an answer, or nothing.
func (s *service) download(w *corpus.Wiki, name string) string {
	if s.DocumentURL == nil {
		return ""
	}
	address := s.DocumentURL(w, name)
	if address == "" {
		return ""
	}
	return "Download: [" + linkText.Replace(path.Base(name)) + "](" + address + ")"
}
func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}
func (c *call) fail(code, msg string) *mcp.CallToolResult {
	c.stats["error_code"] = code
	r := text(msg)
	r.IsError = true
	return r
}
func (s *service) wrap(name string, schema *jsonschema.Resolved, h handler) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		start := time.Now()
		c := &call{now: s.Now().UTC(), stats: object{"wiki": s.Name, "tool": name}}
		if id, ok := req.Params.Meta[questionKey].(string); ok && validID.MatchString(id) {
			c.id = id
			c.stats["question_id"] = id
		}
		if name == "wiki_search" {
			c.stats["matches"] = 0
		}
		if name == "wiki_read" {
			c.stats["paths"] = 0
		}
		r := s.invoke(c, schema, req.Params.Arguments, h)
		s.track(c, r.IsError)
		size := 0
		for _, block := range r.Content {
			if tc, ok := block.(*mcp.TextContent); ok {
				size += utf8.RuneCountInString(tc.Text)
			}
		}
		if r.StructuredContent != nil {
			data, _ := json.Marshal(r.StructuredContent)
			size += utf8.RuneCount(data)
		}
		c.stats["duration_ms"] = float64(time.Since(start)) / float64(time.Millisecond)
		c.stats["response_chars"] = size
		c.stats["is_error"] = r.IsError
		attrs := make([]slog.Attr, 0, len(c.stats))
		for k, v := range c.stats {
			attrs = append(attrs, slog.Any(k, v))
		}
		s.log.LogAttrs(ctx, slog.LevelInfo, "tool call", attrs...)
		return r, nil
	}
}
func (s *service) invoke(c *call, schema *jsonschema.Resolved, data json.RawMessage, h handler) *mcp.CallToolResult {
	in := object{}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &in); err != nil || in == nil {
			return c.fail("invalid_arguments", "Expected an arguments object")
		}
	}
	if err := schema.Validate(in); err != nil {
		if scope, ok := in["scope"]; ok && c.stats["tool"] == "wiki_search" && scope != "knowledge" && scope != "raw" && scope != "all" {
			return c.fail("invalid_arguments", "Expected scope to be knowledge, raw or all.")
		}
		if _, ok := in["include_status"]; ok {
			return c.fail("invalid_arguments", "Expected include_status to be a boolean and no extra arguments")
		}
		return c.fail("invalid_arguments", "Invalid arguments. Check the tool input schema.")
	}
	c.event = s.event(c, in)
	w, err := corpus.Open(s.Root)
	if err != nil {
		return c.fail("wiki_unavailable", "Wiki unavailable. Check root index.md and OKF 0.3.")
	}
	defer w.Close()
	c.w = w
	return h(c, in)
}
func (s *service) gap(c *call, in object) *mcp.CallToolResult {
	q := strings.TrimSpace(in["question"].(string))
	if q == "" || utf8.RuneCountInString(q) > 2000 {
		return c.fail("invalid_question", "Expected a question of 1–2000 characters")
	}
	record := object{"time": c.now, "wiki": s.Name, "question": q, "reason": in["reason"]}
	if c.id != "" {
		record["question_id"] = c.id
	}
	s.mu.Lock()
	err := json.NewEncoder(s.Gaps).Encode(record)
	s.mu.Unlock()
	if err != nil {
		return c.fail("gap_write_failed", "Could not record gap")
	}
	return text("Gap recorded.")
}
func number(v any) int {
	n, _ := v.(float64)
	if n > 1<<31-1 {
		return 1<<31 - 1
	}
	if n < 1 {
		return 0
	}
	return int(n)
}
func (s *service) search(c *call, in object) *mcp.CallToolResult {
	scope, _ := in["scope"].(string)
	r, e := s.Searcher.Search(c.w, in["query"].(string), scope, number(in["limit"]), c.now)
	if e != nil {
		return c.fail("search_failed", "Search failed. Provide words or a quoted phrase and check wiki availability.")
	}
	c.stats["matches"] = r.Total
	if c.event != nil {
		shown := make([]string, len(r.Hits))
		for i, h := range r.Hits {
			shown[i] = h.Path
		}
		c.event["matches"], c.event["shown"] = r.Total, shown
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Matching files: %d\n", r.Total)
	if r.Total == 0 {
		b.WriteString("No matches. Try other words, synonyms or the overview.\n")
	}
	if r.Skipped > 0 {
		fmt.Fprintf(&b, "Skipped content over 2 MiB: %d\n", r.Skipped)
	}
	for _, h := range r.Hits {
		fmt.Fprintf(&b, "\n## %s — %s%s\n", h.Path, h.Title, h.Warnings)
		b.WriteString(s.urlLine(h.Path))
		if h.Type != "" {
			fmt.Fprintf(&b, "Type: %s\n", h.Type)
		}
		if h.Description != "" {
			fmt.Fprintln(&b, h.Description)
		}
		for _, snippet := range h.Snippets {
			fmt.Fprintln(&b, snippet)
		}
	}
	if r.HintCount > 0 {
		fmt.Fprintf(&b, "\n## Glossary hints (%d of %d)\n%s\n", len(r.Hints), r.HintCount, strings.Join(r.Hints, "\n\n"))
	}
	return text(b.String())
}
