// Package config validates a single wiki before a transport starts.
package config

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
)

type Config struct {
	Root, Name, Description, BaseURL, Transport, Addr, GapLog string
	// RawURL is the public address of the wiki files. Like BaseURL, it ends
	// with a slash or is empty.
	RawURL string
	// FilesURL is the public address of the file server, FilesAddr the one it
	// listens on. Both are empty when the server serves no files.
	FilesURL, FilesAddr, FilesSecretFile string
	// ServeDocuments adds documents of at most DocumentLimit bytes.
	ServeDocuments bool
	DocumentLimit  int64
	// ReadImages lets the model see images, not only their type and size.
	ReadImages                                     bool
	ReportGaps, AllowAnyHost, HealthCheck, Version bool
	// Analytics is off, pages or queries.
	Analytics, AnalyticsLog string
}

func Parse(args []string, env func(string) string) (Config, error) {
	var c Config
	flags := flag.NewFlagSet("llm-wiki-mcp", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&c.Root, "wiki", env("WIKI_ROOT"), "OKF wiki root")
	flags.StringVar(&c.Name, "name", env("WIKI_NAME"), "wiki name")
	flags.StringVar(&c.Description, "description", env("WIKI_DESCRIPTION"), "wiki description")
	flags.StringVar(&c.BaseURL, "base-url", env("WIKI_BASE_URL"), "web address of the wiki root, including the branch")
	flags.StringVar(&c.RawURL, "raw-url", env("WIKI_RAW_URL"), "public address of the raw wiki files, including the branch")
	flags.StringVar(&c.FilesURL, "files-url", env("WIKI_FILES_URL"), "public address of the file port, turns on signed images")
	flags.StringVar(&c.FilesSecretFile, "files-secret-file", env("WIKI_FILES_SECRET_FILE"), "file with the secret for signatures")
	flags.StringVar(&c.FilesAddr, "files-addr", env("WIKI_FILES_ADDR"), "HTTP address of the file port")
	flags.BoolVar(&c.ServeDocuments, "serve-documents", false, "serve documents on the file port too")
	flags.BoolVar(&c.ReadImages, "read-images", false, "let the model see images")
	maxMB := flags.String("documents-max-mb", env("WIKI_DOCUMENTS_MAX_MB"), "largest document to serve, in megabytes")
	flags.StringVar(&c.Transport, "transport", env("WIKI_TRANSPORT"), "http or stdio")
	flags.StringVar(&c.Addr, "addr", env("WIKI_ADDR"), "HTTP address")
	flags.StringVar(&c.GapLog, "gap-log", env("WIKI_GAP_LOG"), "external log file")
	flags.StringVar(&c.Analytics, "analytics", env("WIKI_ANALYTICS"), "off, pages or queries")
	flags.StringVar(&c.AnalyticsLog, "analytics-log", env("WIKI_ANALYTICS_LOG"), "external analytics log file")
	flags.BoolVar(&c.ReportGaps, "report-gaps", false, "enable gap reports")
	flags.BoolVar(&c.AllowAnyHost, "allow-any-host", false, "disable Host check")
	// No environment variable: set for the container, it would turn the server
	// itself into a probe.
	flags.BoolVar(&c.HealthCheck, "healthcheck", false, "probe a running HTTP server and exit")
	flags.BoolVar(&c.Version, "version", false, "print the version and exit")
	if err := flags.Parse(args); err != nil {
		return c, err
	}
	if c.Version {
		// Nothing else matters: broken settings must not hide the version.
		return c, nil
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
	for name, dst := range map[string]*bool{"allow-any-host": &c.AllowAnyHost, "report-gaps": &c.ReportGaps, "serve-documents": &c.ServeDocuments, "read-images": &c.ReadImages} {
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
	var err error
	if c.BaseURL, err = webAddress(c.BaseURL, "--base-url or WIKI_BASE_URL", "http", "https"); err != nil {
		return c, err
	}
	// A chat page on HTTPS does not show an image from plain HTTP.
	if c.RawURL, err = webAddress(c.RawURL, "--raw-url or WIKI_RAW_URL", "https"); err != nil {
		return c, err
	}
	if err = c.checkFiles(); err != nil {
		return c, err
	}
	if c.DocumentLimit, err = megabytes(*maxMB); err != nil {
		return c, err
	}
	if c.ReportGaps && c.GapLog == "" {
		return c, errors.New("--gap-log or WIKI_GAP_LOG required for gap reporting")
	}
	switch c.Analytics {
	case "":
		c.Analytics = "off"
	case "off":
	case "pages", "queries":
		if c.AnalyticsLog == "" {
			return c, errors.New("--analytics-log or WIKI_ANALYTICS_LOG required for usage analytics")
		}
	default:
		return c, errors.New("--analytics or WIKI_ANALYTICS must be off, pages or queries")
	}
	w, err := corpus.Open(c.Root)
	if err != nil {
		return c, err
	}
	return c, w.Close()
}

// checkFiles rejects settings that would leave images silently broken.
func (c *Config) checkFiles() error {
	const address, secret = "--files-url or WIKI_FILES_URL", "--files-secret-file or WIKI_FILES_SECRET_FILE"
	if c.ServeDocuments && c.FilesURL == "" {
		return errors.New("--serve-documents or WIKI_SERVE_DOCUMENTS requires " + address)
	}
	if c.FilesURL == "" && c.FilesSecretFile == "" && c.FilesAddr == "" {
		return nil
	}
	if c.FilesURL == "" {
		return errors.New(address + " required to serve files")
	}
	if c.FilesSecretFile == "" {
		return errors.New(secret + " required to serve files")
	}
	if c.RawURL != "" {
		return errors.New("set either --raw-url (WIKI_RAW_URL) or --files-url (WIKI_FILES_URL), not both")
	}
	if c.Transport != "http" {
		return errors.New("--files-url (WIKI_FILES_URL) works only with the http transport")
	}
	if c.FilesAddr == "" {
		c.FilesAddr = "127.0.0.1:8082"
	}
	var err error
	c.FilesURL, err = webAddress(c.FilesURL, address, "https")
	return err
}

// megabytes returns the document limit in bytes, 100 MB by default.
func megabytes(value string) (int64, error) {
	if value == "" {
		value = "100"
	}
	n, err := strconv.ParseUint(value, 10, 16)
	if err != nil || n < 1 || n > 10000 {
		return 0, errors.New("--documents-max-mb or WIKI_DOCUMENTS_MAX_MB must be a whole number from 1 to 10000")
	}
	return int64(n) << 20, nil
}

// FilesSecret reads the signing secret. Errors never repeat the content.
func (c Config) FilesSecret() ([]byte, error) {
	const setting = "--files-secret-file or WIKI_FILES_SECRET_FILE"
	// A secret inside the wiki could be read like any page.
	file, err := filepath.EvalSymlinks(c.FilesSecretFile)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", setting, err)
	}
	root, err := filepath.EvalSymlinks(c.Root)
	if err != nil {
		return nil, err
	}
	if root, err = filepath.Abs(root); err != nil {
		return nil, err
	}
	if file, err = filepath.Abs(file); err != nil {
		return nil, err
	}
	if rel, err := filepath.Rel(root, file); err == nil && filepath.IsLocal(rel) {
		return nil, errors.New(setting + " must be outside the wiki")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", setting, err)
	}
	if data = bytes.TrimSpace(data); len(data) < 32 {
		return nil, errors.New(setting + " must hold at least 32 bytes, for example from openssl rand -hex 32")
	}
	return data, nil
}

// webAddress returns the address with one trailing slash, ready to append an
// encoded path. The error never repeats the value: it may hold a token.
func webAddress(value, setting string, schemes ...string) (string, error) {
	if value == "" {
		return "", nil
	}
	u, err := url.Parse(value)
	if err != nil || !slices.Contains(schemes, u.Scheme) || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(value, "#") {
		return "", fmt.Errorf("%s must be an %s URL without credentials, query or fragment", setting, strings.Join(schemes, " or "))
	}
	// Parentheses are valid in a URL but end a Markdown link early.
	escaped := strings.NewReplacer("(", "%28", ")", "%29").Replace(u.String())
	return strings.TrimRight(escaped, "/") + "/", nil
}

// OpenGaps returns nil when gap reports are disabled.
func (c Config) OpenGaps() (*os.File, error) {
	if !c.ReportGaps {
		return nil, nil
	}
	return openLog(c.Root, c.GapLog, "gap log")
}

// OpenAnalytics returns nil when analytics is off. The gap log, if open, must
// be another file: the two logs hold different records and retention terms.
func (c Config) OpenAnalytics(gaps *os.File) (*os.File, error) {
	if c.Analytics == "" || c.Analytics == "off" {
		return nil, nil
	}
	f, err := openLog(c.Root, c.AnalyticsLog, "analytics log")
	if err != nil || gaps == nil {
		return f, err
	}
	a, err := f.Stat()
	if err == nil {
		var b fs.FileInfo
		if b, err = gaps.Stat(); err == nil && os.SameFile(a, b) {
			err = errors.New("analytics log and gap log must be different files")
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// openLog resolves the parent before creating anything. Keep the final open
// relative to that directory, and never follow a link at the destination.
// O_APPEND lets the operator truncate the file while the server runs.
func openLog(wiki, name, what string) (*os.File, error) {
	invalid := errors.New(what + " must be a regular file outside the wiki")
	root, err := filepath.EvalSymlinks(wiki)
	if err != nil {
		return nil, err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	parent, base := filepath.Split(name)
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
