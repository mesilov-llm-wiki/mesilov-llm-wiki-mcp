// Package corpus exposes the public part of one wiki snapshot for a single call.
package corpus

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/frontmatter"
	"go.yaml.in/yaml/v3"
)

const (
	Text      = "text"
	Binary    = "binary"
	Directory = "directory"
	ScanLimit = 2 << 20
	// headSize is enough to tell a text file from a binary one in most cases.
	headSize = 8192
)

var imageTypes = []string{"image/jpeg", "image/png", "image/webp", "image/gif"}

// Documents are recognized by the extension and the first bytes together: DOCX
// starts like any other ZIP archive. Formats that hold macros have extensions
// of their own and are not here.
var documentTypes = map[string]struct{ start, kind string }{
	".pdf":  {"%PDF-", "application/pdf"},
	".docx": {zipStart, office + "wordprocessingml.document"},
	".dotx": {zipStart, office + "wordprocessingml.template"},
	".xlsx": {zipStart, office + "spreadsheetml.sheet"},
	".pptx": {zipStart, office + "presentationml.presentation"},
}

const (
	zipStart = "PK\x03\x04"
	office   = "application/vnd.openxmlformats-officedocument."
)

var ErrNotFound = errors.New("not found")

type Wiki struct{ root *os.Root }

type File struct {
	Path, Kind, MIME, Text string
	Size                   int64
}

func Open(dir string) (*Wiki, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("cannot open wiki: %w", err)
	}
	w := &Wiki{root}
	if err = w.check(); err != nil {
		root.Close()
		return nil, err
	}
	return w, nil
}

func (w *Wiki) Close() error { return w.root.Close() }

// RootInfo identifies the directory pinned by Open even if its symlink moves.
func (w *Wiki) RootInfo() (fs.FileInfo, error) { return w.root.Stat(".") }

func (w *Wiki) check() error {
	if info, err := w.stat("knowledge"); err != nil || !info.IsDir() {
		return errors.New("missing knowledge directory")
	}
	f, err := w.Read("index.md")
	invalid := errors.New("enable OKF 0.3 in root index.md frontmatter with okf_version: \"0.3\"")
	if err != nil || f.Kind != Text {
		return invalid
	}
	h := frontmatter.Parse(f.Text)
	if h.Err != nil || h.Lines == 0 {
		return invalid
	}
	// Keep the scalar spelling: decoding into a float would also accept 0.30.
	var meta struct {
		Version yaml.Node `yaml:"okf_version"`
	}
	header := strings.SplitN(f.Text, "\n", h.Lines+1)
	if yaml.Unmarshal([]byte(strings.Join(header[1:h.Lines-1], "\n")), &meta) != nil || meta.Version.Kind != yaml.ScalarNode {
		return invalid
	}
	if meta.Version.Value != "0.3" {
		return fmt.Errorf("unsupported OKF version %q in root index.md, expected okf_version: \"0.3\"", meta.Version.Value)
	}
	return nil
}

// Normalize accepts wiki paths, not host paths. Do not clean away traversal.
func Normalize(name string) (string, error) {
	if strings.ContainsAny(name, "\\:\x00") {
		return "", ErrNotFound
	}
	name = strings.Trim(name, "/")
	if name == "" {
		return ".", nil
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") {
			return "", ErrNotFound
		}
	}
	name = path.Clean(name)
	base, _, _ := strings.Cut(name, "/")
	if name != "index.md" && base != "knowledge" && base != "raw" {
		return "", ErrNotFound
	}
	return name, nil
}

func (w *Wiki) stat(name string) (fs.FileInfo, error) {
	// Lstat each component: even links pointing back inside the root are private.
	var info fs.FileInfo
	for i := 0; ; {
		j := strings.IndexByte(name[i:], '/')
		end := len(name)
		if j >= 0 {
			end = i + j
		}
		var err error
		info, err = w.root.Lstat(filepath.FromSlash(name[:end]))
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			return nil, ErrNotFound
		}
		if j < 0 {
			break
		}
		i = end + 1
	}
	if (name == "index.md" && info.IsDir()) || ((name == "knowledge" || name == "raw") && !info.IsDir()) {
		return nil, ErrNotFound
	}
	return info, nil
}

func (w *Wiki) Read(p string) (File, error)    { return w.read(p, -1) }
func (w *Wiki) Inspect(p string) (File, error) { return w.read(p, 0) }

func (w *Wiki) read(p string, limit int64) (File, error) {
	n, err := Normalize(p)
	if err != nil {
		return File{}, err
	}
	info, err := w.stat(n)
	if err != nil {
		return File{}, err
	}
	f := File{Path: n, Size: info.Size(), Kind: Directory}
	if info.IsDir() {
		return f, nil
	}
	fd, err := w.root.Open(filepath.FromSlash(n))
	if err != nil {
		return File{}, ErrNotFound
	}
	defer fd.Close()
	preview := limit >= 0 && f.Size > limit
	b, err := io.ReadAll(io.LimitReader(fd, headSize+utf8.UTFMax))
	if err != nil {
		return File{}, err
	}
	head := b
	if len(b) > headSize {
		end := headSize
		for end < len(b) && !utf8.RuneStart(b[end]) {
			end++
		}
		head = b[:end]
	}
	text := isText(head)
	// A binary file of any size is known by its head: the rest stays on disk.
	if text && !preview {
		if b, err = io.ReadAll(io.MultiReader(bytes.NewReader(b), fd)); err != nil {
			return File{}, err
		}
		if text = isText(b); text {
			f.Text = string(b)
		}
	}
	if text {
		f.Kind = Text
	} else {
		f.Kind = Binary
		f.MIME = mime.TypeByExtension(path.Ext(n))
		if f.MIME == "" {
			f.MIME = "application/octet-stream"
		}
	}
	return f, nil
}

func isText(b []byte) bool { return utf8.Valid(b) && !bytes.Contains(b, []byte{0}) }

// OpenImage opens a visible JPEG, PNG, WebP or GIF file for streaming and
// returns its type. The content decides, not the extension. SVG is not an
// image here: it can carry a script.
func (w *Wiki) OpenImage(p string) (*os.File, string, error) {
	return w.open(p, func(head []byte, _ int64) string {
		if kind := http.DetectContentType(head); slices.Contains(imageTypes, kind) {
			return kind
		}
		return ""
	})
}

// OpenDocument opens a visible PDF or Office file of at most limit bytes for
// streaming and returns its type.
func (w *Wiki) OpenDocument(p string, limit int64) (*os.File, string, error) {
	want, ok := documentTypes[strings.ToLower(path.Ext(p))]
	if !ok {
		return nil, "", ErrNotFound
	}
	return w.open(p, func(head []byte, size int64) string {
		if size <= limit && bytes.HasPrefix(head, []byte(want.start)) {
			return want.kind
		}
		return ""
	})
}

// open returns a visible file and its type, unless detect returns none for
// the first bytes and the size.
func (w *Wiki) open(p string, detect func(head []byte, size int64) string) (*os.File, string, error) {
	n, err := Normalize(p)
	if err != nil {
		return nil, "", err
	}
	info, err := w.stat(n)
	if err != nil || info.IsDir() {
		return nil, "", ErrNotFound
	}
	fd, err := w.root.Open(filepath.FromSlash(n))
	if err != nil {
		return nil, "", ErrNotFound
	}
	// The checked file must be the opened one: a link could have replaced it.
	if got, err := fd.Stat(); err == nil && os.SameFile(info, got) {
		head := make([]byte, 512)
		size, _ := io.ReadFull(fd, head)
		kind := detect(head[:size], got.Size())
		if _, err := fd.Seek(0, io.SeekStart); err == nil && kind != "" {
			return fd, kind, nil
		}
	}
	fd.Close()
	return nil, "", ErrNotFound
}

func (w *Wiki) entries(dir string) ([]string, error) {
	info, err := w.stat(dir)
	if err != nil || !info.IsDir() {
		return nil, ErrNotFound
	}
	file, err := w.root.Open(filepath.FromSlash(dir))
	if err != nil {
		return nil, ErrNotFound
	}
	defer file.Close()
	names, err := file.Readdirnames(-1)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range names {
		p, err := Normalize(path.Join(dir, name))
		if err == nil {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out, nil
}

func (w *Wiki) List(p string) ([]File, error) {
	n, err := Normalize(p)
	if err != nil {
		return nil, err
	}
	names, err := w.entries(n)
	if err != nil {
		return nil, err
	}
	var out []File
	for _, name := range names {
		if f, err := w.Inspect(name); err == nil {
			out = append(out, f)
		}
	}
	return out, nil
}

// Files walks metadata only. Large files can be skipped before opening them.
func (w *Wiki) Files(scope string) ([]string, error) {
	var files []string
	err := w.WalkFiles(scope, func(name string, _ fs.FileInfo) {
		files = append(files, name)
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	return files, nil
}

// WalkFiles visits visible files with the metadata already checked by the walk.
func (w *Wiki) WalkFiles(scope string, visit func(string, fs.FileInfo)) error {
	var walk func(string) error
	walk = func(dir string) error {
		names, err := w.entries(dir)
		if err != nil {
			return err
		}
		for _, n := range names {
			info, err := w.stat(n)
			if err != nil {
				continue
			}
			if info.IsDir() {
				if err := walk(n); err != nil {
					return err
				}
			} else {
				visit(n, info)
			}
		}
		return nil
	}
	if scope == "knowledge" || scope == "all" {
		index, err := w.stat("index.md")
		if err != nil {
			return err
		}
		visit("index.md", index)
		if err := walk("knowledge"); err != nil {
			return err
		}
	}
	if scope == "raw" || scope == "all" {
		if _, err := w.stat("raw"); err == nil {
			if err := walk("raw"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *Wiki) Scan(p string) (f File, skipped bool, err error) {
	f, err = w.read(p, ScanLimit)
	return f, f.Kind == Text && f.Size > ScanLimit, err
}
