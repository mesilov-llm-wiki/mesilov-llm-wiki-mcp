// Package config validates a single wiki before a transport starts.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
)

type Config struct {
	Root, Name, Description, BaseURL, Transport, Addr, GapLog string
	ReportGaps, AllowAnyHost, HealthCheck                     bool
}

func Parse(args []string, env func(string) string) (Config, error) {
	var c Config
	flags := flag.NewFlagSet("llm-wiki-mcp", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&c.Root, "wiki", env("WIKI_ROOT"), "OKF wiki root")
	flags.StringVar(&c.Name, "name", env("WIKI_NAME"), "wiki name")
	flags.StringVar(&c.Description, "description", env("WIKI_DESCRIPTION"), "wiki description")
	flags.StringVar(&c.BaseURL, "base-url", env("WIKI_BASE_URL"), "web address of the wiki root, including the branch")
	flags.StringVar(&c.Transport, "transport", env("WIKI_TRANSPORT"), "http or stdio")
	flags.StringVar(&c.Addr, "addr", env("WIKI_ADDR"), "HTTP address")
	flags.StringVar(&c.GapLog, "gap-log", env("WIKI_GAP_LOG"), "external log file")
	flags.BoolVar(&c.ReportGaps, "report-gaps", false, "enable gap reports")
	flags.BoolVar(&c.AllowAnyHost, "allow-any-host", false, "disable Host check")
	// No environment variable: set for the container, it would turn the server
	// itself into a probe.
	flags.BoolVar(&c.HealthCheck, "healthcheck", false, "probe a running HTTP server and exit")
	if err := flags.Parse(args); err != nil {
		return c, err
	}
	if flags.NArg() != 0 {
		return c, errors.New("unexpected positional arguments")
	}
	if c.Transport == "" {
		c.Transport = "http"
	}
	if c.Addr == "" {
		c.Addr = "127.0.0.1:8080"
	}
	if c.HealthCheck {
		// The probe reports what the server answers, so it must not fail
		// earlier on the wiki or on settings it does not use.
		if c.Transport != "http" {
			return c, errors.New("--healthcheck works only with the http transport")
		}
		return c, nil
	}
	seen := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { seen[f.Name] = true })
	for name, dst := range map[string]*bool{"allow-any-host": &c.AllowAnyHost, "report-gaps": &c.ReportGaps} {
		if seen[name] {
			continue
		}
		key := "WIKI_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
		switch strings.ToLower(env(key)) {
		case "1", "true":
			*dst = true
		case "", "0", "false":
		default:
			return c, fmt.Errorf("%s must be true, false, 1, 0 or empty", key)
		}
	}
	if c.Root == "" {
		return c, errors.New("wiki path required (--wiki or WIKI_ROOT)")
	}
	if c.Name == "" {
		abs, err := filepath.Abs(c.Root)
		if err != nil {
			return c, err
		}
		c.Name = filepath.Base(abs)
	}
	if c.Transport != "http" && c.Transport != "stdio" {
		return c, errors.New("--transport must be http or stdio")
	}
	base, err := baseURL(c.BaseURL)
	if err != nil {
		return c, err
	}
	c.BaseURL = base
	if c.ReportGaps && c.GapLog == "" {
		return c, errors.New("--gap-log or WIKI_GAP_LOG required for gap reporting")
	}
	w, err := corpus.Open(c.Root)
	if err != nil {
		return c, err
	}
	return c, w.Close()
}

// baseURL returns the address with one trailing slash, ready to append an
// encoded path. The error never repeats the value: it may hold a token.
func baseURL(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(value, "#") {
		return "", errors.New("--base-url or WIKI_BASE_URL must be an http(s) URL without credentials, query or fragment")
	}
	// Parentheses are valid in a URL but end a Markdown link early.
	escaped := strings.NewReplacer("(", "%28", ")", "%29").Replace(u.String())
	return strings.TrimRight(escaped, "/") + "/", nil
}

// OpenGaps resolves the parent before creating anything. Keep the final open
// relative to that directory, and never follow a link at the destination.
func (c Config) OpenGaps() (*os.File, error) {
	if !c.ReportGaps {
		return nil, nil
	}
	invalid := errors.New("gap log must be a regular file outside the wiki")
	root, err := filepath.EvalSymlinks(c.Root)
	if err != nil {
		return nil, err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	parent, base := filepath.Split(c.GapLog)
	if parent == "" {
		parent = "."
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return nil, err
	}
	parent, err = filepath.Abs(parent)
	if err != nil {
		return nil, err
	}
	if rel, e := filepath.Rel(root, parent); e == nil && filepath.IsLocal(rel) {
		return nil, invalid
	}
	dir, err := os.OpenRoot(parent)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Lstat(base)
	if errors.Is(err, fs.ErrNotExist) {
		return dir.OpenFile(base, os.O_CREATE|os.O_EXCL|os.O_APPEND|os.O_WRONLY, 0600)
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, invalid
	}
	// An existing regular file can also be a hard link to a wiki page.
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if os.SameFile(info, fi) {
			return invalid
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	f, err := dir.OpenFile(base, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return nil, err
	}
	if got, e := f.Stat(); e != nil || !os.SameFile(got, info) {
		f.Close()
		return nil, invalid
	}
	return f, nil
}
