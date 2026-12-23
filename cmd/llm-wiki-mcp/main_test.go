package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/config"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/server"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func binary(t *testing.T, buildArgs ...string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "mcp.exe")
	cmd := exec.CommandContext(t.Context(), "go", append(append([]string{"build"}, buildArgs...), "-o", bin, ".")...)
	// Release builds are static. Tests that search through this binary
	// prove SQLite FTS5 works without CGO.
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return bin
}
func client(t *testing.T, tr mcp.Transport) *mcp.ClientSession {
	t.Helper()
	cli, err := mcp.NewClient(&mcp.Implementation{Name: "transport-test", Version: "1.0"}, nil).Connect(t.Context(), tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close() })
	return cli
}
func TestHTTP(t *testing.T) {
	dir := testwiki.Copy(t)
	for _, allow := range []bool{false, true} {
		ts := httptest.NewServer(handler(config.Config{Root: dir, AllowAnyHost: allow}, server.New(server.Options{Root: dir, Name: "test"})))
		defer ts.Close()
		ready(t, ts.URL, 200)
		for range 2 {
			req, _ := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
			req.Host = "host.docker.internal:8080"
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("Content-Type", "application/json")
			r, e := http.DefaultClient.Do(req)
			if e != nil {
				t.Fatal(e)
			}
			b, _ := io.ReadAll(r.Body)
			r.Body.Close()
			if (!allow && r.StatusCode != 403) || (allow && (r.StatusCode != 200 || !bytes.Contains(b, []byte("wiki_overview")))) || r.Header.Get("Mcp-Session-Id") != "" {
				t.Errorf("%v %d %.150s", allow, r.StatusCode, b)
			}
		}
	}
}
func ready(t *testing.T, url string, want int) {
	t.Helper()
	r, e := http.Get(url + "/healthz")
	if e != nil {
		t.Fatal(e)
	}
	defer r.Body.Close()
	if r.StatusCode != want {
		t.Fatal(r.StatusCode, want)
	}
}
func TestStdio(t *testing.T) {
	dir := testwiki.Copy(t)
	bin := binary(t)
	cmd := exec.CommandContext(t.Context(), bin, "--transport", "stdio", "--wiki", dir)
	cmd.Env = []string{}
	var logs bytes.Buffer
	cmd.Stderr = &logs
	cli := client(t, &mcp.CommandTransport{Command: cmd})
	r, err := cli.CallTool(t.Context(), &mcp.CallToolParams{Name: "wiki_overview"})
	if err != nil || r.IsError || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, "knowledge/index.md") {
		t.Fatal(err)
	}
	cli.Close()
	if !json.Valid(logs.Bytes()) {
		t.Fatalf("%.180s", logs.String())
	}
	for _, tr := range []string{"http", "stdio"} {
		testwiki.Write(t, dir, "index.md", "---\nokf_version: 0.4\n---\n")
		gap := filepath.Join(t.TempDir(), "gap")
		cmd = exec.CommandContext(t.Context(), bin, "--transport", tr, "--wiki", dir, "--report-gaps", "--gap-log", gap)
		cmd.Env = []string{}
		logs.Reset()
		cmd.Stderr = &logs
		stdout, e := cmd.Output()
		if e == nil || len(stdout) != 0 || !strings.Contains(logs.String(), `okf_version: "0.3"`) || !strings.Contains(logs.String(), "0.4") {
			t.Fatal(e, logs.String())
		}
		if _, err := os.Stat(gap); !os.IsNotExist(err) {
			t.Error("log created before validation")
		}
	}
}

type args = map[string]any

func call(t *testing.T, c *mcp.ClientSession, name string, a args, id any, bad bool) *mcp.CallToolResult {
	t.Helper()
	p := &mcp.CallToolParams{Name: name, Arguments: a}
	if id != nil {
		p.Meta = mcp.Meta{"io.github.mesilov-llm-wiki/question-id": id}
	}
	r, e := c.CallTool(t.Context(), p)
	if e != nil {
		t.Fatal(e)
	}
	if r.IsError != bad {
		t.Fatalf("%s: isError=%t, %.160s", name, r.IsError, r.Content[0].(*mcp.TextContent).Text)
	}
	return r
}

func TestRootSwapAndLogs(t *testing.T) {
	bin := binary(t)
	for _, mode := range []string{"stdio", "http"} {
		t.Run(mode, func(t *testing.T) {
			valid, invalid, dir := testwiki.Copy(t), testwiki.Copy(t), t.TempDir()
			testwiki.Write(t, invalid, "index.md", "---\nokf_version: 0.4\n---")
			root, gap := dir+"/current", dir+"/gap"
			swap := func(target string) {
				if err := os.Symlink(target, dir+"/next"); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(dir+"/next", root); err != nil {
					t.Fatal(err)
				}
			}
			swap(valid)
			logs, err := os.Create(dir + "/logs")
			if err != nil {
				t.Fatal(err)
			}
			defer logs.Close()
			var tr mcp.Transport
			var url string
			if mode == "stdio" {
				cmd := exec.CommandContext(t.Context(), bin, "--wiki", root, "--transport", "stdio", "--report-gaps", "--gap-log", gap)
				cmd.Env = []string{}
				cmd.Stderr = logs
				tr = &mcp.CommandTransport{Command: cmd}
			} else {
				cfg := config.Config{Root: root, GapLog: gap, ReportGaps: true}
				f, e := cfg.OpenGaps()
				if e != nil {
					t.Fatal(e)
				}
				defer f.Close()
				ts := httptest.NewServer(handler(cfg, server.New(server.Options{Root: root, Name: "current", Logs: logs, Gaps: f})))
				defer ts.Close()
				url = ts.URL
				tr = &mcp.StreamableClientTransport{Endpoint: url + "/mcp", DisableStandaloneSSE: true}
			}
			cli := client(t, tr)
			for i, dst := range []string{valid, invalid, valid} {
				swap(dst)
				bad := i == 1
				if mode == "http" {
					code := 200
					if bad {
						code = 503
					}
					ready(t, url, code)
				}
				call(t, cli, "wiki_overview", args{}, "A", bad)
				call(t, cli, "wiki_search", args{"query": "no-such-result"}, "B", bad)
				call(t, cli, "wiki_read", args{"path": testwiki.Article}, "invalid id", bad)
				call(t, cli, "wiki_overview", args{}, nil, bad)
				call(t, cli, "report_gap", args{"question": "private", "reason": "not_found"}, "A", bad)
			}
			cli.Close()
			for file, n := range map[string]int{gap: 2, logs.Name(): 15} {
				data, e := os.ReadFile(file)
				if e != nil {
					t.Fatal(e)
				}
				lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
				if len(lines) != n {
					t.Fatalf("%d lines in %s, expected %d: %.180s", len(lines), file, n, data)
				}
				for j, line := range lines {
					var record args
					if e := json.Unmarshal(line, &record); e != nil {
						t.Fatal(e)
					}
					var want any = "A"
					if file != gap {
						want = []any{"A", "B", nil, nil, "A"}[j%5]
						if record["is_error"] != (j/5 == 1) || bytes.Contains(line, []byte("private")) || bytes.Contains(line, []byte("no-such-result")) {
							t.Fatal(record)
						}
					}
					if record["wiki"] != "current" || record["question_id"] != want {
						t.Fatal(record, want)
					}
				}
			}
		})
	}
}

func TestAnalyticsLog(t *testing.T) {
	bin, dir, log := binary(t), testwiki.Copy(t), filepath.Join(t.TempDir(), "analytics.jsonl")
	start := func(env ...string) *exec.Cmd {
		cmd := exec.CommandContext(t.Context(), bin, "--transport", "stdio", "--wiki", dir)
		cmd.Env = env
		return cmd
	}
	for want, env := range map[string][]string{
		"off, pages or queries":     {"WIKI_ANALYTICS=full", "WIKI_ANALYTICS_LOG=" + log},
		"WIKI_ANALYTICS_LOG":        {"WIKI_ANALYTICS=pages"},
		"cannot open analytics log": {"WIKI_ANALYTICS=pages", "WIKI_ANALYTICS_LOG=" + dir + "/knowledge/log"},
	} {
		cmd := start(env...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if stdout, err := cmd.Output(); err == nil || len(stdout) != 0 || !strings.Contains(stderr.String(), want) {
			t.Error(want, err, stderr.String())
		}
	}
	for _, level := range []string{"off", "pages", "queries"} {
		cli := client(t, &mcp.CommandTransport{Command: start("WIKI_ANALYTICS="+level, "WIKI_ANALYTICS_LOG="+log)})
		call(t, cli, "wiki_search", args{"query": "zzyzx"}, nil, false)
		cli.Close()
		data, err := os.ReadFile(log)
		if level == "off" {
			if !os.IsNotExist(err) {
				t.Fatal("log created at level off", err)
			}
			continue
		}
		if !bytes.Contains(data, []byte(`"matches":0`)) || bytes.Contains(data, []byte("zzyzx")) != (level == "queries") {
			t.Fatalf("%s: %s", level, data)
		}
	}
}
