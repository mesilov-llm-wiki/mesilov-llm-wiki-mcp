package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/config"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/server"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestVersions(t *testing.T) {
	versions := []string{"2026-07-28", "2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}
	if got := mcp.SupportedProtocolVersions(); !slices.Equal(got, versions) {
		t.Fatalf("review transport support for SDK versions %v", got)
	}
	ts := httptest.NewServer(handler(config.Config{}, server.New(server.Options{Root: testwiki.Copy(t), Name: "test"})))
	defer ts.Close()
	cli := client(t, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", DisableStandaloneSSE: true})
	discovery, e := cli.Discover(t.Context(), &mcp.DiscoverParams{})
	if e != nil || !slices.Equal(discovery.SupportedVersions, versions) {
		t.Fatal(discovery, e)
	}
	const unknown = "2099-01-01"
	for _, v := range append(versions, unknown) {
		params := args{}
		if v >= versions[0] {
			params["_meta"] = args{mcp.MetaKeyProtocolVersion: v, mcp.MetaKeyClientInfo: args{"name": "test", "version": "1"}, mcp.MetaKeyClientCapabilities: args{}}
		}
		b, e := json.Marshal(args{"jsonrpc": "2.0", "method": "tools/list", "id": 1, "params": params})
		if e != nil {
			t.Fatal(e)
		}
		req, e := http.NewRequest("POST", ts.URL+"/mcp", bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Mcp-Method", "tools/list")
		req.Header.Set("MCP-Protocol-Version", v)
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		var got struct {
			Result mcp.ListToolsResult
			Error  struct {
				Code int64
				Data mcp.UnsupportedProtocolVersionData
			}
		}
		e = json.NewDecoder(resp.Body).Decode(&got)
		resp.Body.Close()
		if e != nil {
			t.Fatal(v, resp.Status, e)
		}
		if v == unknown {
			if got.Error.Code != mcp.CodeUnsupportedProtocolVersion || !slices.Equal(got.Error.Data.Supported, versions) || got.Error.Data.Requested != unknown {
				t.Fatal(got.Error)
			}
		} else if len(got.Result.Tools) != 3 {
			t.Fatal(v, got.Error)
		}
	}
}
func TestHexletTransports(t *testing.T) {
	bin := binary(t)
	for _, mode := range []string{"memory", "http", "stdio"} {
		t.Run(mode, func(t *testing.T) {
			root := testwiki.Copy(t)
			srv := server.New(server.Options{Root: root, Name: "test"})
			var tr mcp.Transport
			switch mode {
			case "memory":
				a, b := mcp.NewInMemoryTransports()
				conn, e := srv.Connect(t.Context(), a, nil)
				if e != nil {
					t.Fatal(e)
				}
				defer conn.Close()
				tr = b
			case "http":
				ts := httptest.NewServer(handler(config.Config{Root: root}, srv))
				defer ts.Close()
				tr = &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", DisableStandaloneSSE: true}
			case "stdio":
				cmd := exec.CommandContext(t.Context(), bin, "--transport", "stdio", "--wiki", root)
				cmd.Env = []string{}
				tr = &mcp.CommandTransport{Command: cmd}
			}
			c := client(t, tr)
			list, e := c.ListTools(t.Context(), nil)
			if e != nil || len(list.Tools) != 3 {
				t.Fatal(e)
			}
			first := func(r *mcp.CallToolResult) string { return r.Content[0].(*mcp.TextContent).Text }
			overview := first(call(t, c, "wiki_overview", args{}, nil, false))
			if !strings.Contains(overview, "knowledge/index.md") {
				t.Fatal("index")
			}
			pair := call(t, c, "wiki_read", args{"paths": []string{testwiki.Article, testwiki.Other}}, nil, false)
			scan := pair.StructuredContent.(args)["okf_scan"].(args)
			pages := scan["pages"].([]any)
			if len(pair.Content) != 3 || len(pages) != 2 || !strings.Contains(first(pair), "okf-scan") || !strings.Contains(first(pair), scan["label"].(string)) {
				t.Fatal("assessment")
			}
			for i, name := range []string{testwiki.Article, testwiki.Other} {
				if pages[i].(args)["path"] != name || !strings.Contains(pair.Content[i+1].(*mcp.TextContent).Text, name) {
					t.Fatalf("page %d", i)
				}
			}
			page := call(t, c, "wiki_read", args{"path": testwiki.Article, "offset": 119, "limit": 1}, nil, false)
			if !strings.Contains(page.Content[1].(*mcp.TextContent).Text, testwiki.Source) {
				t.Fatal("footnote")
			}
			if !strings.Contains(first(call(t, c, "wiki_read", args{"path": testwiki.Source, "include_backlinks": true}, nil, false)), testwiki.Article) {
				t.Fatal("backlinks")
			}
			for _, scope := range []string{"all", "raw"} {
				if !strings.Contains(first(call(t, c, "wiki_search", args{"query": "\"Шаблон отчёта по SMM\"", "scope": scope}, nil, false)), testwiki.Source) {
					t.Fatal(scope)
				}
			}
		})
	}
}
