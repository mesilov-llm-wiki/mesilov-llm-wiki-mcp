package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
)

func TestParse(t *testing.T) {
	dir := testwiki.Copy(t)
	env := map[string]string{"WIKI_ROOT": dir}
	get := func(k string) string { return env[k] }
	cfg, e := Parse(nil, get)
	if e != nil || cfg.Root != dir || cfg.Name != filepath.Base(dir) || cfg.Addr != "127.0.0.1:8080" || cfg.Transport != "http" || cfg.ReportGaps || cfg.AllowAnyHost {
		t.Fatal(cfg, e)
	}
	for _, k := range []string{"WIKI_ALLOW_ANY_HOST", "WIKI_REPORT_GAPS"} {
		for v, want := range map[string]bool{"tRuE": true, "1": true, "FALSE": false, "0": false, "": false} {
			env[k] = v
			cfg, e = Parse([]string{"--gap-log", filepath.Join(t.TempDir(), "gap")}, get)
			if e != nil || (cfg.AllowAnyHost || cfg.ReportGaps) != want {
				t.Fatal(k, v, e)
			}
		}
		env[k] = "yes"
		if _, e = Parse(nil, get); e == nil {
			t.Error(k)
		}
		delete(env, k)
	}
	env = map[string]string{"WIKI_NAME": "old", "WIKI_ROOT": "old", "WIKI_ADDR": ":90", "WIKI_REPORT_GAPS": "bad", "WIKI_ALLOW_ANY_HOST": "no", "WIKI_TRANSPORT": "no", "WIKI_DESCRIPTION": "desc"}
	cfg, e = Parse([]string{"--wiki", dir, "--addr", ":92", "--name", "new", "--allow-any-host", "--report-gaps=false", "--transport", "stdio"}, get)
	if e != nil || cfg.Root != dir || cfg.Addr != ":92" || cfg.Name != "new" || cfg.Description != "desc" || cfg.Transport != "stdio" || cfg.ReportGaps || !cfg.AllowAnyHost {
		t.Fatal(cfg, e)
	}
	env = map[string]string{}
	for _, args := range [][]string{nil, {"--wiki", dir, "--transport", "grpc"}, {"--wiki", dir, "--report-gaps"}, {"--wiki", t.TempDir()}} {
		if _, e := Parse(args, get); e == nil {
			t.Error(args)
		}
	}
}

func TestBaseURL(t *testing.T) {
	dir := testwiki.Copy(t)
	value := ""
	get := func(k string) string { return map[string]string{"WIKI_ROOT": dir, "WIKI_BASE_URL": value}[k] }
	for in, want := range map[string]string{
		"":                                       "",
		"https://github.com/team/wiki/blob/main": "https://github.com/team/wiki/blob/main/",
		"https://github.com/team/wiki/blob/main/":  "https://github.com/team/wiki/blob/main/",
		"http://git.local:8080":                    "http://git.local:8080/",
		"https://host/ветка/моя вики":              "https://host/%D0%B2%D0%B5%D1%82%D0%BA%D0%B0/%D0%BC%D0%BE%D1%8F%20%D0%B2%D0%B8%D0%BA%D0%B8/",
		"https://host/wiki%20(old)/blob/release/1": "https://host/wiki%20%28old%29/blob/release/1/",
	} {
		value = in
		if cfg, err := Parse(nil, get); err != nil || cfg.BaseURL != want {
			t.Errorf("%q: %q, %v", in, cfg.BaseURL, err)
		}
	}
	for _, in := range []string{"github.com/team/wiki", "file:///wiki", "https:///wiki", "https://host/wiki?ref=main", "https://host/wiki?", "https://host/wiki#main", "https://host/wiki#", "https://user:secret@host/wiki", "https://secret@host/%zz"} {
		value = in
		_, err := Parse(nil, get)
		if err == nil || !strings.Contains(err.Error(), "--base-url") || !strings.Contains(err.Error(), "WIKI_BASE_URL") || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: %v", in, err)
		}
	}
	if cfg, err := Parse([]string{"--base-url", "https://b.example"}, get); err != nil || cfg.BaseURL != "https://b.example/" {
		t.Error(cfg.BaseURL, err)
	}
}

func TestParseHealthCheck(t *testing.T) {
	env := map[string]string{"WIKI_REPORT_GAPS": "bad"}
	get := func(k string) string { return env[k] }
	for _, tc := range []struct {
		env, want string
		args      []string
	}{
		{"", "127.0.0.1:8080", nil},
		{"0.0.0.0:9000", "0.0.0.0:9000", nil},
		{"0.0.0.0:9000", ":9100", []string{"--addr", ":9100"}},
	} {
		env["WIKI_ADDR"] = tc.env
		cfg, err := Parse(append([]string{"--healthcheck"}, tc.args...), get)
		if err != nil || !cfg.HealthCheck || cfg.Addr != tc.want {
			t.Error(tc, cfg, err)
		}
	}
	if _, err := Parse([]string{"--healthcheck", "--transport", "stdio"}, get); err == nil || !strings.Contains(err.Error(), "http") {
		t.Error(err)
	}
	env["WIKI_TRANSPORT"] = "stdio"
	if _, err := Parse([]string{"--healthcheck"}, get); err == nil {
		t.Error("stdio from the environment accepted")
	}
}

func TestGapPath(t *testing.T) {
	dir := testwiki.Copy(t)
	dst := t.TempDir()
	for name, target := range map[string]string{"link": dir, "page": filepath.Join(dir, "index.md"), "dangling": filepath.Join(dir, "unknown")} {
		if err := os.Symlink(target, filepath.Join(dst, name)); err != nil {
			t.Skip(err)
		}
	}
	for _, p := range []string{dir, dir + "/knowledge/gap", dst + "/link/gap", dst + "/page", dst + "/dangling", dst + "/missing/gap", dst} {
		cfg := Config{Root: dir, ReportGaps: true, GapLog: p}
		if f, e := cfg.OpenGaps(); e == nil {
			f.Close()
			t.Error(p)
		}
	}
	for _, p := range []string{"knowledge/gap", "gap", "unknown"} {
		if _, e := os.Stat(filepath.Join(dir, p)); !os.IsNotExist(e) {
			t.Fatal(p)
		}
	}
	file := dst + "/log"
	cfg := Config{Root: dir, GapLog: file}
	if f, e := cfg.OpenGaps(); f != nil || e != nil {
		t.Fatal(f, e)
	}
	if _, e := os.Stat(file); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	cfg.ReportGaps = true
	for range 2 {
		f, e := cfg.OpenGaps()
		if e != nil {
			t.Fatal(e)
		}
		f.WriteString("x")
		f.Close()
	}
	if data, e := os.ReadFile(file); e != nil || string(data) != "xx" {
		t.Fatal(e)
	}
}
