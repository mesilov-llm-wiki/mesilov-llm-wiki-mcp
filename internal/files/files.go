// Package files builds browser addresses of wiki files and serves the files
// behind signed ones.
package files

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
)

const (
	prefix = "files/"
	// What a signature is good for. The words differ, so that one signature
	// never opens both an image and a document.
	image    = "image"
	document = "document"
)

// EscapePath encodes a wiki path for a URL. The result also fits into a
// Markdown link as is: spaces and parentheses are encoded.
func EscapePath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// ReadablePath encodes a wiki path for an address that a model copies into its
// answer. Letters and digits of any alphabet stay as they are: models lose and
// repeat characters in long runs of percent codes. Everything else is encoded
// as in EscapePath, including combining marks, which a model may compose.
func ReadablePath(path string) string {
	var b strings.Builder
	for len(path) > 0 {
		r, size := utf8.DecodeRuneInString(path)
		char := path[:size]
		path = path[size:]
		if r == '/' || size > 1 && r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteString(char)
		} else {
			b.WriteString(url.PathEscape(char))
		}
	}
	return b.String()
}

// Server serves wiki images and documents to browsers. The signature in the
// address is the only permission: it belongs to one file and never expires.
type Server struct {
	// DocumentLimit is the largest document in bytes. Zero turns documents
	// off, also at the addresses given out before.
	DocumentLimit int64

	root, url string
	secret    []byte
	open      func(string) (*corpus.Wiki, error)
}

// New takes the wiki root and the public address of this server, which ends
// with a slash.
func New(root, url string, secret []byte) *Server {
	return &Server{root: root, url: url, secret: secret, open: corpus.Open}
}

func (s *Server) sign(purpose, path string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(purpose + "\x00" + path)) // A path has no zero bytes.
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

// ImageURL returns the address of an image by its normalized path.
func (s *Server) ImageURL(path string) string {
	return s.url + prefix + s.sign(image, path) + "/" + ReadablePath(path)
}

// DocumentURL returns the address of a document by its normalized path, or
// nothing when the server would not serve this file.
func (s *Server) DocumentURL(w *corpus.Wiki, path string) string {
	if s.DocumentLimit <= 0 {
		return ""
	}
	file, _, err := w.OpenDocument(path, s.DocumentLimit)
	if err != nil {
		return ""
	}
	file.Close()
	return s.url + prefix + s.sign(document, path) + "/" + ReadablePath(path)
}

// ServeHTTP answers every refusal alike, so that it does not tell a wrong
// signature from a missing file. http.ServeMux would redirect unclean paths.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.serve(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(http.StatusNotFound)
}

// serve reports false, with nothing written, when there is nothing to show.
func (s *Server) serve(w http.ResponseWriter, r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/"+prefix)
	if !ok || r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	signature, name, _ := strings.Cut(rest, "/")
	signed := func(purpose string) bool { return hmac.Equal([]byte(signature), []byte(s.sign(purpose, name))) }
	// Nothing touches the wiki before this check.
	download := s.DocumentLimit > 0 && signed(document)
	if !download && !signed(image) {
		return false
	}
	if clean, err := corpus.Normalize(name); err != nil || clean != name {
		return false
	}
	wiki, err := s.open(s.root)
	if err != nil {
		return false
	}
	defer wiki.Close()
	var file *os.File
	var kind string
	if download {
		file, kind, err = wiki.OpenDocument(name, s.DocumentLimit)
	} else {
		file, kind, err = wiki.OpenImage(name)
	}
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("X-Content-Type-Options", "nosniff")
	if download {
		// Saved, never opened at this address. The browser asks for a newer
		// version every time.
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(name)}))
		h.Set("Cache-Control", "private, no-cache")
	} else {
		// Short enough for a replaced image and a new secret to take effect.
		h.Set("Cache-Control", "private, max-age=300")
	}
	h.Set("ETag", fmt.Sprintf(`"%x-%x"`, info.ModTime().UnixNano(), info.Size()))
	// No Last-Modified: a wiki switched back to an older copy would look unchanged.
	http.ServeContent(w, r, "", time.Time{}, file)
	return true
}
