package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connectWith(t *testing.T, o Options) *mcp.ClientSession {
	t.Helper()
	o.Name = "Team wiki"
	o.Now = func() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) }
	a, b := mcp.NewInMemoryTransports()
	ss, err := New(o).Connect(t.Context(), a, nil)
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

// take returns the only record written since the last call.
func take(t *testing.T, log *bytes.Buffer) args {
	t.Helper()
	if n := strings.Count(log.String(), "\n"); n != 1 {
		t.Fatalf("%d records: %s", n, log)
	}
	var r args
	if err := json.Unmarshal(log.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	log.Reset()
	return r
}

func same(t *testing.T, got, want args) {
	t.Helper()
	want["time"], want["wiki"] = "2026-12-19T12:00:00Z", "Team wiki"
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func TestAnalyticsSearch(t *testing.T) {
	dir := testwiki.Copy(t)
	for i := range 5 {
		testwiki.Write(t, dir, fmt.Sprintf("knowledge/%d.md", i), "---\ntitle: Page\n---\nsecretword\n")
	}
	var log bytes.Buffer
	for _, queries := range []bool{false, true} {
		c := connectWith(t, Options{Root: dir, Analytics: &log, LogQueries: queries})
		check := func(query string, want args) {
			t.Helper()
			if strings.Contains(log.String(), query) != queries {
				t.Error("query text at the wrong level:", log.String())
			}
			if queries {
				want["query"] = query
			}
			want["tool"] = "wiki_search"
			same(t, take(t, &log), want)
		}
		r := body(invokeTool(t, c, "wiki_search", args{"query": "secretword", "limit": 2}, "id", false))
		shown := []any{}
		for _, line := range strings.Split(r, "\n") {
			if name, ok := strings.CutPrefix(line, "## "); ok {
				name, _, _ = strings.Cut(name, " ")
				shown = append(shown, name)
			}
		}
		if len(shown) != 2 || !strings.Contains(r, "Matching files: 5") {
			t.Fatal(r)
		}
		check("secretword", args{"scope": "knowledge", "matches": 5.0, "shown": shown, "question_id": "id"})
		invokeTool(t, c, "wiki_search", args{"query": "криптокошелёк йети", "scope": "raw"}, "bad id", false)
		check("криптокошелёк йети", args{"scope": "raw", "matches": 0.0, "shown": []any{}})
		// A failed search is not an empty one.
		invokeTool(t, c, "wiki_search", args{"query": "§§§"}, nil, true)
		check("§§§", args{"scope": "knowledge", "error": "search_failed"})
	}

	c := connectWith(t, Options{Root: dir, Analytics: &log, LogQueries: true})
	long := "secretword " + strings.Repeat("ё", 5000)
	if r := invokeTool(t, c, "wiki_search", args{"query": long}, nil, false); !strings.Contains(body(r), "knowledge/0.md") {
		t.Error(body(r))
	}
	if q := take(t, &log)["query"]; q != string([]rune(long)[:2000]) {
		t.Error("long query", len([]rune(q.(string))))
	}
}

func TestAnalyticsRead(t *testing.T) {
	dir := testwiki.Copy(t)
	var log, gaps bytes.Buffer
	c := connectWith(t, Options{Root: dir, Analytics: &log, LogQueries: true, Gaps: &gaps})
	const xlsx = "raw/2026-11-30-smm-bible-6786b39/docs/public/downloads/report.xlsx"
	for _, tc := range []struct {
		in   args
		read []any
	}{
		{args{"path": "/" + testwiki.Article}, []any{testwiki.Article}},
		{args{"path": testwiki.Article, "offset": 10}, []any{testwiki.Article}},
		{args{"paths": []string{testwiki.Article, testwiki.Other, "/" + testwiki.Article}}, []any{testwiki.Article, testwiki.Other}},
		{args{"path": "knowledge/analytics"}, []any{"knowledge/analytics/"}},
		{args{"path": ""}, []any{"/"}},
		{args{"path": xlsx}, []any{xlsx}},
	} {
		invokeTool(t, c, "wiki_read", tc.in, "id", false)
		same(t, take(t, &log), args{"tool": "wiki_read", "read": tc.read, "question_id": "id"})
	}
	for code, in := range map[string]args{
		"not_found":      {"path": "knowledge/ivan-petrov-salary.md"},
		"invalid_offset": {"path": testwiki.Article, "offset": 99999},
		"invalid_page":   {"paths": []string{"knowledge/index.md", "raw/README.md"}},
	} {
		invokeTool(t, c, "wiki_read", in, nil, true)
		same(t, take(t, &log), args{"tool": "wiki_read", "error": code})
	}
	invokeTool(t, c, "wiki_read", args{"paths": []string{testwiki.Article, "knowledge/ivan-petrov-salary.md"}}, nil, true)
	same(t, take(t, &log), args{"tool": "wiki_read", "error": "not_found"})

	invokeTool(t, c, "wiki_read", args{"path": testwiki.Article, "private": 1}, nil, true)
	invokeTool(t, c, "wiki_search", args{"query": 1}, nil, true)
	invokeTool(t, c, "wiki_overview", args{}, nil, false)
	invokeTool(t, c, "report_gap", args{"question": "private", "reason": "not_found"}, nil, false)
	if log.Len() != 0 {
		t.Error(log.String())
	}
	testwiki.Write(t, dir, "index.md", "bad")
	invokeTool(t, c, "wiki_read", args{"path": testwiki.Article}, nil, true)
	same(t, take(t, &log), args{"tool": "wiki_read", "error": "wiki_unavailable"})
}

// The log changes nothing for clients. In the operational log it adds only
// analytics_error, and only when a record is lost.
func TestAnalyticsIsInvisible(t *testing.T) {
	dir := testwiki.Copy(t)
	type outcome struct {
		answers string
		logs    []args
	}
	run := func(w io.Writer) (o outcome) {
		var logs bytes.Buffer
		c := connectWith(t, Options{Root: dir, Logs: &logs, Analytics: w, LogQueries: true})
		tools, err := c.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		all := []any{c.InitializeResult().Instructions, tools.Tools,
			invokeTool(t, c, "wiki_search", args{"query": "secretword"}, "id", false),
			invokeTool(t, c, "wiki_read", args{"path": testwiki.Article}, nil, false),
			invokeTool(t, c, "wiki_read", args{"path": "knowledge/secretword.md"}, nil, true)}
		data, err := json.Marshal(all)
		if err != nil {
			t.Fatal(err)
		}
		o.answers = string(data)
		for _, private := range []string{"secretword", "knowledge/", "private failure"} {
			if strings.Contains(logs.String(), private) {
				t.Error(logs.String())
			}
		}
		for dec := json.NewDecoder(&logs); dec.More(); {
			var r args
			if err := dec.Decode(&r); err != nil {
				t.Fatal(err)
			}
			delete(r, "time")
			delete(r, "duration_ms")
			o.logs = append(o.logs, r)
		}
		return o
	}
	var log bytes.Buffer
	off, on, broken := run(nil), run(&log), run(failed{})
	if strings.Count(log.String(), "\n") != 3 {
		t.Error(log.String())
	}
	if !reflect.DeepEqual(off, on) || off.answers != broken.answers {
		t.Error("analytics changed answers or the operational log")
	}
	for i, r := range broken.logs {
		if r["analytics_error"] != "write_failed" {
			t.Error(r)
		}
		delete(r, "analytics_error")
		if !reflect.DeepEqual(r, off.logs[i]) {
			t.Error(r, off.logs[i])
		}
	}
}
