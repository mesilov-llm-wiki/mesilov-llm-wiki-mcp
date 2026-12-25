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

func TestRawURL(t *testing.T) {
	dir := testwiki.Copy(t)
	value := ""
	get := func(k string) string { return map[string]string{"WIKI_ROOT": dir, "WIKI_RAW_URL": value}[k] }
	for in, want := range map[string]string{
		"":                               "",
		"https://raw.example/t/w/main":   "https://raw.example/t/w/main/",
		"https://raw.example/t/w/main//": "https://raw.example/t/w/main/",
	} {
		value = in
		for _, transport := range []string{"http", "stdio"} {
			if cfg, err := Parse([]string{"--transport", transport}, get); err != nil || cfg.RawURL != want {
				t.Errorf("%q: %q, %v", in, cfg.RawURL, err)
			}
		}
	}
	for _, in := range []string{"http://raw.example/wiki", "raw.example/wiki", "file:///wiki", "https://host/wiki?ref=main", "https://host/wiki#main", "https://user:secret@host/wiki"} {
		value = in
		_, err := Parse(nil, get)
		if err == nil || !strings.Contains(err.Error(), "--raw-url") || !strings.Contains(err.Error(), "WIKI_RAW_URL") || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: %v", in, err)
		}
	}
	if cfg, err := Parse([]string{"--raw-url", "https://b.example"}, get); err != nil || cfg.RawURL != "https://b.example/" {
		t.Error(cfg.RawURL, err)
	}
}

func TestFiles(t *testing.T) {
	dir := testwiki.Copy(t)
	secret := filepath.Join(t.TempDir(), "secret")
	full := map[string]string{"WIKI_ROOT": dir, "WIKI_FILES_URL": "https://wiki.example:8444/hr", "WIKI_FILES_SECRET_FILE": secret, "WIKI_FILES_ADDR": ":9"}
	parse := func(change map[string]string, args ...string) (Config, error) {
		return Parse(args, func(k string) string {
			if v, ok := change[k]; ok {
				return v
			}
			return full[k]
		})
	}
	cfg, err := parse(nil)
	if err != nil || cfg.FilesURL != "https://wiki.example:8444/hr/" || cfg.FilesAddr != ":9" || cfg.FilesSecretFile != secret {
		t.Fatal(cfg, err)
	}
	cfg, err = parse(map[string]string{"WIKI_FILES_ADDR": ""}, "--files-url", "https://b.example/", "--files-secret-file", "other")
	if err != nil || cfg.FilesURL != "https://b.example/" || cfg.FilesAddr != "127.0.0.1:8082" || cfg.FilesSecretFile != "other" {
		t.Fatal(cfg, err)
	}
	off := map[string]string{"WIKI_FILES_URL": "", "WIKI_FILES_SECRET_FILE": "", "WIKI_FILES_ADDR": ""}
	if cfg, err = parse(off); err != nil || cfg.FilesURL+cfg.FilesAddr != "" {
		t.Fatal(cfg, err)
	}
	for _, tc := range []struct {
		change map[string]string
		args   []string
		parts  string
	}{
		{map[string]string{"WIKI_FILES_SECRET_FILE": ""}, nil, "--files-secret-file WIKI_FILES_SECRET_FILE"},
		{map[string]string{"WIKI_FILES_URL": ""}, nil, "--files-url WIKI_FILES_URL"},
		{off, []string{"--files-url", "https://b.example"}, "--files-secret-file WIKI_FILES_SECRET_FILE"},
		{off, []string{"--files-secret-file", secret}, "--files-url WIKI_FILES_URL"},
		{off, []string{"--files-addr", ":9"}, "--files-url WIKI_FILES_URL"},
		{map[string]string{"WIKI_RAW_URL": "https://raw.example"}, nil, "--raw-url WIKI_RAW_URL --files-url WIKI_FILES_URL"},
		{nil, []string{"--transport", "stdio"}, "--files-url http"},
		{map[string]string{"WIKI_FILES_URL": "http://wiki.example"}, nil, "--files-url WIKI_FILES_URL https"},
		{map[string]string{"WIKI_FILES_URL": "wiki.example/hr"}, nil, "WIKI_FILES_URL"},
		{map[string]string{"WIKI_FILES_URL": "https://host/hr?x=1"}, nil, "WIKI_FILES_URL"},
		{map[string]string{"WIKI_FILES_URL": "https://user:hidden@host/hr"}, nil, "WIKI_FILES_URL"},
	} {
		_, err := parse(tc.change, tc.args...)
		if err == nil || strings.Contains(err.Error(), "hidden") {
			t.Errorf("%v: %v", tc, err)
			continue
		}
		for _, part := range strings.Fields(tc.parts) {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%v: %v", tc, err)
			}
		}
	}
	if _, err := parse(map[string]string{"WIKI_FILES_SECRET_FILE": ""}, "--healthcheck"); err != nil {
		t.Error("the probe checks file settings:", err)
	}
}

func TestFilesSecret(t *testing.T) {
	dir, dst := testwiki.Copy(t), t.TempDir()
	const value = "0123456789abcdef0123456789abcdef"
	write := func(name, body string) string {
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	for _, body := range []string{value, value + "\n", " " + value + "\r\n"} {
		if got, err := (Config{Root: dir, FilesSecretFile: write(dst+"/ok", body)}).FilesSecret(); err != nil || string(got) != value {
			t.Errorf("%q: %q, %v", body, got, err)
		}
	}
	if err := os.Symlink(dir, dst+"/link"); err != nil {
		t.Skip(err)
	}
	for _, name := range []string{write(dst+"/empty", ""), write(dst+"/short", value[:31]+"\n"), write(dir+"/raw/secret", value),
		dst + "/link/raw/secret", dst + "/missing", dst} {
		_, err := (Config{Root: dir, FilesSecretFile: name}).FilesSecret()
		if err == nil || !strings.Contains(err.Error(), "--files-secret-file") || !strings.Contains(err.Error(), "WIKI_FILES_SECRET_FILE") || strings.Contains(err.Error(), value[:31]) {
			t.Errorf("%s: %v", name, err)
		}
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

func TestParseAnalytics(t *testing.T) {
	dir := testwiki.Copy(t)
	env := map[string]string{"WIKI_ROOT": dir}
	get := func(k string) string { return env[k] }
	for _, tc := range []struct {
		level, log string
		args       []string
		want       string
	}{
		{"", "", nil, "off"},
		{"off", "log", nil, "off"},
		{"pages", "log", nil, "pages"},
		{"queries", "log", []string{"--analytics", "pages", "--analytics-log", "other"}, "pages"},
		{"queries", "log", []string{"--analytics", ""}, "off"},
	} {
		env["WIKI_ANALYTICS"], env["WIKI_ANALYTICS_LOG"] = tc.level, tc.log
		cfg, err := Parse(tc.args, get)
		if err != nil || cfg.Analytics != tc.want || len(tc.args) == 4 && cfg.AnalyticsLog != "other" {
			t.Error(tc, cfg, err)
		}
	}
	for level, parts := range map[string][]string{
		"full":  {"off", "pages", "queries"},
		"pages": {"--analytics-log", "WIKI_ANALYTICS_LOG"},
	} {
		env["WIKI_ANALYTICS"], env["WIKI_ANALYTICS_LOG"] = level, ""
		_, err := Parse(nil, get)
		if err == nil {
			t.Fatal(level)
		}
		for _, part := range parts {
			if !strings.Contains(err.Error(), part) {
				t.Error(err)
			}
		}
		if _, err := Parse([]string{"--healthcheck"}, get); err != nil {
			t.Error("the probe checks analytics settings:", err)
		}
	}
}

func TestAnalyticsPath(t *testing.T) {
	dir, dst := testwiki.Copy(t), t.TempDir()
	if err := os.Symlink(dir, dst+"/link"); err != nil {
		t.Skip(err)
	}
	page := filepath.Join(dir, "index.md")
	before, _ := os.ReadFile(page)
	if err := os.Link(page, dst+"/hard"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir + "/knowledge/log.jsonl", dst + "/link/log.jsonl", dst + "/hard", dst + "/missing/log", dst} {
		if f, err := (Config{Root: dir, Analytics: "pages", AnalyticsLog: p}).OpenAnalytics(nil); err == nil {
			f.Close()
			t.Error(p)
		}
	}
	if after, _ := os.ReadFile(page); string(after) != string(before) {
		t.Error("wiki changed")
	}

	file := dst + "/analytics.jsonl"
	for _, level := range []string{"", "off"} {
		if f, err := (Config{Root: dir, Analytics: level, AnalyticsLog: file}).OpenAnalytics(nil); f != nil || err != nil {
			t.Error(f, err)
		}
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal(err)
	}

	cfg := Config{Root: dir, ReportGaps: true, GapLog: dst + "/gaps.jsonl", Analytics: "queries", AnalyticsLog: file}
	gaps, err := cfg.OpenGaps()
	if err != nil {
		t.Fatal(err)
	}
	defer gaps.Close()
	if err := os.Link(cfg.GapLog, dst+"/same"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dst, dst+"/alias"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{cfg.GapLog, dst + "/alias/gaps.jsonl", dst + "/same"} {
		same := cfg
		same.AnalyticsLog = p
		if f, err := same.OpenAnalytics(gaps); err == nil {
			f.Close()
			t.Error("one file for two logs:", p)
		}
	}
	for range 2 {
		f, err := cfg.OpenAnalytics(gaps)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString("old")
		f.Close()
	}
	f, err := cfg.OpenAnalytics(gaps)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, _ := f.Stat()
	if data, _ := os.ReadFile(file); string(data) != "oldold" || info.Mode().Perm() != 0600 {
		t.Error(string(data), info.Mode())
	}
	// The operator clears the log under a running server.
	if err := os.Truncate(file, 0); err != nil {
		t.Fatal(err)
	}
	f.WriteString("new")
	if data, _ := os.ReadFile(file); string(data) != "new" {
		t.Errorf("%q", data)
	}
}

func TestDocuments(t *testing.T) {
	dir := testwiki.Copy(t)
	files := map[string]string{"WIKI_ROOT": dir, "WIKI_FILES_URL": "https://wiki.example:8444/hr", "WIKI_FILES_SECRET_FILE": "secret"}
	parse := func(change map[string]string, args ...string) (Config, error) {
		return Parse(args, func(k string) string {
			if v, ok := change[k]; ok {
				return v
			}
			return files[k]
		})
	}
	for _, tc := range []struct {
		change map[string]string
		args   []string
		on     bool
		mb     int64
	}{
		{nil, nil, false, 100},
		{map[string]string{"WIKI_SERVE_DOCUMENTS": "true", "WIKI_DOCUMENTS_MAX_MB": ""}, nil, true, 100},
		{map[string]string{"WIKI_SERVE_DOCUMENTS": "1", "WIKI_DOCUMENTS_MAX_MB": "20"}, nil, true, 20},
		{map[string]string{"WIKI_SERVE_DOCUMENTS": "true", "WIKI_DOCUMENTS_MAX_MB": "20"}, []string{"--serve-documents=false", "--documents-max-mb", "10000"}, false, 10000},
		{map[string]string{"WIKI_DOCUMENTS_MAX_MB": "1"}, nil, false, 1},
		{map[string]string{"WIKI_FILES_URL": "", "WIKI_FILES_SECRET_FILE": "", "WIKI_DOCUMENTS_MAX_MB": "5"}, nil, false, 5},
	} {
		cfg, err := parse(tc.change, tc.args...)
		if err != nil || cfg.ServeDocuments != tc.on || cfg.DocumentLimit != tc.mb<<20 {
			t.Errorf("%v: %v %d %v", tc, cfg.ServeDocuments, cfg.DocumentLimit, err)
		}
	}
	for _, value := range []string{"0", "-5", "+5", "1.5", "20MB", "10001", "99999999999999999999", " "} {
		if _, err := parse(map[string]string{"WIKI_DOCUMENTS_MAX_MB": value}); err == nil || !strings.Contains(err.Error(), "--documents-max-mb or WIKI_DOCUMENTS_MAX_MB") {
			t.Errorf("%q: %v", value, err)
		}
	}
	off := map[string]string{"WIKI_FILES_URL": "", "WIKI_FILES_SECRET_FILE": "", "WIKI_SERVE_DOCUMENTS": "true", "WIKI_RAW_URL": "https://raw.example"}
	if _, err := parse(off); err == nil || !strings.Contains(err.Error(), "WIKI_SERVE_DOCUMENTS") || !strings.Contains(err.Error(), "WIKI_FILES_URL") {
		t.Error("documents without the file port:", err)
	}
	if _, err := parse(map[string]string{"WIKI_SERVE_DOCUMENTS": "yes"}); err == nil || !strings.Contains(err.Error(), "WIKI_SERVE_DOCUMENTS") {
		t.Error(err)
	}
	if _, err := parse(map[string]string{"WIKI_DOCUMENTS_MAX_MB": "0"}, "--healthcheck"); err != nil {
		t.Error("the probe checks document settings:", err)
	}
}

func TestReadImages(t *testing.T) {
	dir := testwiki.Copy(t)
	for _, tc := range []struct {
		value string
		args  []string
		on    bool
	}{
		{"", nil, false},
		{"false", nil, false},
		{"true", nil, true},
		{"1", []string{"--transport", "stdio"}, true},
		{"true", []string{"--read-images=false"}, false},
		{"", []string{"--read-images"}, true},
	} {
		cfg, err := Parse(append(tc.args, "--wiki", dir), func(k string) string {
			return map[string]string{"WIKI_READ_IMAGES": tc.value}[k]
		})
		if err != nil || cfg.ReadImages != tc.on || cfg.RawURL != "" || cfg.FilesURL != "" {
			t.Errorf("%v: %v %v", tc, cfg.ReadImages, err)
		}
	}
	_, err := Parse([]string{"--wiki", dir}, func(k string) string { return map[string]string{"WIKI_READ_IMAGES": "yes"}[k] })
	if err == nil || !strings.Contains(err.Error(), "WIKI_READ_IMAGES") {
		t.Error(err)
	}
}
