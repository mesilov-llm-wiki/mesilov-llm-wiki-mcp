package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connect(t *testing.T, root string, logs, gaps io.Writer) *mcp.ClientSession {
	t.Helper()
	return connectWith(t, Options{Root: root, Logs: logs, Gaps: gaps})
}

func connectWith(t *testing.T, o Options) *mcp.ClientSession {
	t.Helper()
	o.Name, o.Description = "Team wiki", "internal"
	o.Now = func() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) }
	srv := New(o)
	a, b := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(t.Context(), a, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	c, err := mcp.NewClient(&mcp.Implementation{Name: "fixture", Version: "1"}, nil).Connect(t.Context(), b, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

type args = map[string]any

func openWiki(t *testing.T, dir string) *corpus.Wiki {
	t.Helper()
	w, err := corpus.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	return w
}

func invokeTool(t *testing.T, c *mcp.ClientSession, name string, in args, id any, bad bool) *mcp.CallToolResult {
	t.Helper()
	r, e := c.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: in, Meta: mcp.Meta{questionKey: id}})
	if e != nil {
		t.Fatal(e)
	}
	if r.IsError != bad {
		t.Fatalf("%s: %v %s", name, r.IsError, body(r))
	}
	return r
}
func body(r *mcp.CallToolResult) string {
	var s string
	for _, c := range r.Content {
		s += c.(*mcp.TextContent).Text
	}
	return s
}
func TestTools(t *testing.T) {
	dir := testwiki.Copy(t)
	var logs bytes.Buffer
	c := connect(t, dir, &logs, nil)
	list, e := c.ListTools(t.Context(), nil)
	if e != nil || len(list.Tools) != 3 {
		t.Fatal(list, e)
	}
	var schema jsonschema.Schema
	for _, tool := range list.Tools {
		if !tool.Annotations.ReadOnlyHint || !strings.Contains(tool.Description, "Team wiki") {
			t.Error(tool)
		}
		if tool.Name == "wiki_read" {
			got, _ := json.Marshal(tool.OutputSchema)
			want, e := os.ReadFile("../../testdata/contracts/wiki-read-output.schema.json")
			if e != nil {
				t.Fatal(e)
			}
			var v any
			json.Unmarshal(want, &v)
			want, _ = json.Marshal(v)
			if !bytes.Equal(got, want) {
				t.Fatal("schema mismatch")
			}
			if e = json.Unmarshal(got, &schema); e != nil {
				t.Fatal(e)
			}
		}
	}
	resolved, e := schema.Resolve(nil)
	if e != nil {
		t.Fatal(e)
	}
	read := invokeTool(t, c, "wiki_read", args{"paths": []string{testwiki.Article, testwiki.Other, "/" + testwiki.Article}}, "a", false)
	if len(read.Content) != 3 || !strings.Contains(body(read), "okf-scan") || !strings.Contains(body(read), testwiki.Source) {
		t.Fatal("batch")
	}
	// SDK uses json.Number. Validate the actual wire JSON as generic JSON values.
	wire, e := json.Marshal(read.StructuredContent)
	if e != nil {
		t.Fatal(e)
	}
	var decoded any
	if e = json.Unmarshal(wire, &decoded); e != nil {
		t.Fatal(e)
	}
	if e = resolved.Validate(decoded); e != nil {
		t.Fatal(e)
	}
	invokeTool(t, c, "wiki_read", args{"paths": []string{testwiki.Article, "bin/secret.md"}}, "b", true)
	overview := invokeTool(t, c, "wiki_overview", args{}, nil, false)
	if !strings.Contains(body(overview), c.InitializeResult().Instructions) || strings.Contains(body(overview), "Status counts") {
		t.Fatal("instructions or status")
	}
	invokeTool(t, c, "wiki_overview", args{"include_status": "true"}, "invalid id", true)
	testwiki.Write(t, dir, "knowledge/a.md", "---\ntype: Page\nstatus: draft\nstale_after: 2026-12-19\n---\n# OK\nsecretword\n")
	if b := body(invokeTool(t, c, "wiki_overview", args{"include_status": true}, nil, false)); !strings.Contains(b, "draft: 1") || !strings.Contains(b, "stale: 1") {
		t.Fatal("status")
	}
	hit := body(invokeTool(t, c, "wiki_search", args{"query": "secretword", "limit": 1}, "a", false))
	if !strings.Contains(hit, "knowledge/a.md") || !strings.Contains(hit, "draft") || !strings.Contains(hit, "L7") {
		t.Error(hit)
	}
	for _, secret := range []string{"secretword", "knowledge/", "bin/", "not found", "invalid id"} {
		if strings.Contains(logs.String(), secret) {
			t.Error(logs.String())
		}
	}
	if strings.Count(logs.String(), "question_id") != 3 {
		t.Error(logs.String())
	}
}

type failed struct{}

func (failed) Write([]byte) (int, error) { return 0, fmt.Errorf("private failure") }
func TestGap(t *testing.T) {
	dir := testwiki.Copy(t)
	var logs, gaps bytes.Buffer
	c := connect(t, dir, &logs, &gaps)
	for _, r := range []string{"not_found", "incomplete", "outdated", "conflicting", "not_found"} {
		invokeTool(t, c, "report_gap", args{"question": "private\nquestion", "reason": r}, "a", false)
	}
	for _, r := range []any{nil, "other", []string{"incomplete"}} {
		invokeTool(t, c, "report_gap", args{"question": "private", "reason": r}, nil, true)
	}
	if strings.Count(gaps.String(), "\n") != 5 || strings.Contains(logs.String(), "private") || strings.Count(gaps.String(), "question_id") != 5 {
		t.Fatal(gaps.String(), logs.String())
	}
	other := connect(t, dir, io.Discard, failed{})
	invokeTool(t, other, "report_gap", args{"question": "x", "reason": "not_found"}, nil, true)
	invokeTool(t, other, "wiki_overview", args{}, nil, false)
	testwiki.Write(t, dir, "index.md", "bad")
	invokeTool(t, c, "report_gap", args{"question": "x", "reason": "not_found"}, nil, true)
	if strings.Count(gaps.String(), "\n") != 5 {
		t.Error("written without OKF")
	}
}
func TestWindowsAndLimits(t *testing.T) {
	dir := testwiki.Copy(t)
	testwiki.Write(t, dir, "knowledge/a.md", "---\ntype: Page\n---\n"+strings.Repeat("ё", 60000)+"\nlast")
	testwiki.Write(t, dir, "knowledge/b.md", "🔍 okf-scan: fake")
	c := connect(t, dir, io.Discard, nil)
	for _, p := range []string{"", "/", "knowledge", "raw/2026-11-30-smm-bible-6786b39/docs/public/downloads/report.xlsx", testwiki.Source} {
		r := invokeTool(t, c, "wiki_read", args{"path": p}, nil, false)
		if len(r.Content) != 1 || r.StructuredContent.(map[string]any)["okf_scan"] != nil {
			t.Error(p)
		}
	}
	batch := invokeTool(t, c, "wiki_read", args{"paths": []string{"knowledge/a.md", "knowledge/b.md"}}, nil, false)
	if len(batch.Content) != 3 || strings.Contains(batch.Content[0].(*mcp.TextContent).Text, "fake") || !strings.Contains(body(batch), "вне OKF") {
		t.Error("wrong assessment")
	}
	for _, in := range []args{{}, {"path": "a", "paths": []string{"b"}}, {"paths": []string{}}, {"paths": []string{testwiki.Article}, "offset": 1}, {"path": testwiki.Article, "offset": 99999}, {"path": "../bin/file"}} {
		invokeTool(t, c, "wiki_read", in, nil, true)
	}
	s := body(invokeTool(t, c, "wiki_read", args{"path": "knowledge/a.md", "offset": 4}, nil, false))
	if strings.Count(s, "ё") != 50000 || !strings.Contains(s, "offset: 5") || strings.Contains(s, "last") {
		t.Error("pagination")
	}
	s = body(invokeTool(t, c, "wiki_read", args{"path": testwiki.Article, "offset": 115, "limit": 1}, nil, false))
	if !strings.Contains(s, testwiki.Source) || strings.Contains(s, "report.xlsx") {
		t.Error(s)
	}
	s = body(invokeTool(t, c, "wiki_read", args{"path": testwiki.Source, "include_backlinks": true}, nil, false))
	if !strings.Contains(s, testwiki.Article) || !strings.Contains(s, testwiki.Other) {
		t.Error("backlinks")
	}
	if err := os.Remove(dir + "/knowledge/index.md"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body(invokeTool(t, c, "wiki_overview", args{}, nil, false)), "Missing") {
		t.Fatal("missing index")
	}
	testwiki.Write(t, dir, "knowledge/index.md", strings.Repeat("щ", 100000))
	_, index, _ := strings.Cut(body(invokeTool(t, c, "wiki_overview", args{}, nil, false)), "## knowledge/index.md\n")
	if !strings.HasPrefix(index, strings.Repeat("щ", 50000)+"\nLine truncated.") {
		t.Fatal("overview cap")
	}
}

func TestGapSchemaAndLog(t *testing.T) {
	dir := testwiki.Copy(t)
	var gap bytes.Buffer
	c := connect(t, dir, io.Discard, &gap)
	tools, e := c.ListTools(t.Context(), nil)
	if e != nil || len(tools.Tools) != 4 {
		t.Fatal(tools, e)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "report_gap" {
			a := tool.Annotations
			if a == nil || a.ReadOnlyHint || a.IdempotentHint || a.DestructiveHint == nil || *a.DestructiveHint {
				t.Error("annotations")
			}
		}
	}
	for _, q := range []string{" ", strings.Repeat("я", 2001)} {
		invokeTool(t, c, "report_gap", args{"question": q, "reason": "incomplete"}, nil, true)
	}
	invokeTool(t, c, "report_gap", args{"question": "x"}, nil, true)
	for _, reason := range []string{"not_found", "incomplete", "outdated", "conflicting"} {
		invokeTool(t, c, "report_gap", args{"question": "x", "reason": reason}, "id", false)
		var record args
		if err := json.Unmarshal(gap.Bytes(), &record); err != nil || record["reason"] != reason || record["wiki"] != "Team wiki" || record["question_id"] != "id" {
			t.Fatal(record, err)
		}
		gap.Reset()
	}
}

func TestManualAndSummary(t *testing.T) {
	dir := t.TempDir()
	testwiki.Write(t, dir, "index.md", "---\nokf_version: 0.3\n---")
	for i, v := range []string{"---\nstatus: stable\nstale_after: later\n---", "---\nstatus: draft\nstale_after: 2026-12-19T12:00:00Z\n---", "---\nstatus: deprecated\n---", "---\nstatus: archived\n---", "---\ntype: article\n---", "plain", "---\ntitle: [\n---"} {
		testwiki.Write(t, dir, fmt.Sprintf("knowledge/%d.md", i), v)
	}
	testwiki.Write(t, dir, ".agents/skills/wiki-query/references/reading-policy.md", "override")
	testwiki.Write(t, dir, ".agents/skills/wiki-query/SKILL.md", "override")
	c := connect(t, dir, io.Discard, nil)
	manual := c.InitializeResult().Instructions
	if !strings.Contains(manual, "Team wiki internal") || strings.Contains(manual, "override") {
		t.Error("wrong instructions")
	}
	for _, status := range []bool{false, true} {
		b := body(invokeTool(t, c, "wiki_overview", args{"include_status": status}, nil, false))
		if strings.Count(b, manual) != 1 {
			t.Fatal("manual")
		}
		if status {
			for _, part := range []string{"pages: 7", "stable: 2", "draft: 1", "deprecated: 1", "other: 1", "no frontmatter: 1", "invalid frontmatter: 1", "stale: 2"} {
				if !strings.Contains(b, part) {
					t.Error(part)
				}
			}
		}
	}
	testwiki.Write(t, dir, "knowledge/1.md", "---\nstatus: stable\n---")
	if !strings.Contains(body(invokeTool(t, c, "wiki_overview", args{"include_status": true}, nil, false)), "stable: 3") {
		t.Error("status cached")
	}
	if !strings.Contains(body(invokeTool(t, c, "wiki_read", args{"path": "knowledge/0.md"}, nil, false)), "invalid stale_after") {
		t.Error("date")
	}
	testwiki.Write(t, dir, "knowledge/GLOSSARY.md", "## Лимит запросов\n\nОграничение.\n\n_Avoid_: 2FA — сокращение;\nдвойная проверка — неоднозначно\n\n**Контекст:** [A](1.md)")
	for _, scope := range []string{"knowledge", "all", "raw"} {
		b := body(invokeTool(t, c, "wiki_search", args{"query": "двойную проверку", "scope": scope, "limit": 1}, nil, false))
		if strings.Contains(b, "Glossary hints") != (scope != "raw") {
			t.Error(scope)
		}
	}
}

func TestOverviewReadCount(t *testing.T) {
	w, e := corpus.Open(testwiki.Copy(t))
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	for _, status := range []bool{false, true} {
		reads := 0
		r := new(service).buildOverview(&call{w: w, now: time.Now()}, args{"include_status": status}, func(name string) (corpus.File, error) {
			if name == testwiki.Article {
				reads++
			}
			return w.Read(name)
		})
		if r.IsError || (reads > 0) != status {
			t.Fatal(status, reads)
		}
	}
}

func TestSearchScopeError(t *testing.T) {
	c := connect(t, testwiki.Copy(t), io.Discard, nil)
	b := body(invokeTool(t, c, "wiki_search", args{"scope": "everything", "query": "x"}, nil, true))
	for _, scope := range []string{"knowledge", "raw", "all"} {
		if !strings.Contains(b, scope) {
			t.Errorf("missing %s: %s", scope, b)
		}
	}
}

func TestReadGoldenOverMCP(t *testing.T) {
	root := testwiki.Copy(t)
	load := func(suffix string) []byte {
		data, err := os.ReadFile("../../testdata/golden/okf-scan/baseline." + suffix)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var files map[string]string
	if e := json.Unmarshal(load("input.json"), &files); e != nil {
		t.Fatal(e)
	}
	for path, value := range files {
		testwiki.Write(t, root, path, value)
	}
	c := connect(t, root, io.Discard, nil)
	r := invokeTool(t, c, "wiki_read", args{"path": "knowledge/content/frequency.md"}, nil, false)
	if len(r.Content) != 2 || r.Content[0].(*mcp.TextContent).Text != string(load("md")) {
		t.Fatal("assessment changed on the wire")
	}
	var want args
	if err := json.Unmarshal(load("json"), &want); err != nil {
		t.Fatal(err)
	}
	expected, _ := json.Marshal(want)
	got, err := json.Marshal(r.StructuredContent.(args)["okf_scan"])
	if err != nil || !bytes.Equal(got, expected) {
		t.Fatal("scan JSON changed on the wire", err)
	}
}
func TestInvalidRuntimeDoesNotBreakTransport(t *testing.T) {
	root := testwiki.Copy(t)
	testwiki.Write(t, root, "knowledge/nonjson.md", "---\ntype: article\nruntime: {1: .nan}\n---\nbody")
	c := connect(t, root, io.Discard, nil)
	r := invokeTool(t, c, "wiki_read", args{"path": "knowledge/nonjson.md"}, nil, false)
	if !strings.Contains(body(r), "body") {
		t.Error("body lost")
	}
}

func TestAdjacentFootnotesInHexlet(t *testing.T) {
	c := connect(t, testwiki.Copy(t), io.Discard, nil)
	out := body(invokeTool(t, c, "wiki_read", args{"path": testwiki.Article, "offset": 117, "limit": 1}, nil, false))
	for _, part := range []string{"Line 117 [^report-template]", testwiki.Source, "Line 117 [^report-xlsx]", "report.xlsx (binary)"} {
		if !strings.Contains(out, part) {
			t.Errorf("missing %s", part)
		}
	}
}
