// Package files builds browser addresses of wiki files and serves the files
// behind signed ones.
package files

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
)

const (
	prefix = "files/"
	// image is what an image signature is good for. Another kind of file needs
	// another word, so that one signature never opens both.
	image = "image"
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

// Server serves wiki images to browsers. The signature in the address is the
// only permission: it belongs to one file and never expires.
type Server struct {
	root, url string
	secret    []byte
	open      func(string) (*corpus.Wiki, error)
}

// New takes the wiki root and the public address of this server, which ends
// with a slash.
func New(root, url string, secret []byte) *Server {
	return &Server{root, url, secret, corpus.Open}
}

func (s *Server) sign(purpose, path string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(purpose + "\x00" + path)) // A path has no zero bytes.
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

// ImageURL returns the address of an image by its normalized path.
func (s *Server) ImageURL(path string) string {
	return s.url + prefix + s.sign(image, path) + "/" + EscapePath(path)
}

// ServeHTTP answers every refusal alike, so that it does not tell a wrong
// signature from a missing file. http.ServeMux would redirect unclean paths.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.serveImage(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(http.StatusNotFound)
}

// serveImage reports false, with nothing written, when there is nothing to show.
func (s *Server) serveImage(w http.ResponseWriter, r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/"+prefix)
	if !ok || r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	signature, path, _ := strings.Cut(rest, "/")
	// Nothing touches the wiki before this check.
	if !hmac.Equal([]byte(signature), []byte(s.sign(image, path))) {
		return false
	}
	if clean, err := corpus.Normalize(path); err != nil || clean != path {
		return false
	}
	wiki, err := s.open(s.root)
	if err != nil {
		return false
	}
	defer wiki.Close()
	file, kind, err := wiki.OpenImage(path)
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
	// Short enough for a replaced image and a new secret to take effect.
	h.Set("Cache-Control", "private, max-age=300")
	h.Set("ETag", fmt.Sprintf(`"%x-%x"`, info.ModTime().UnixNano(), info.Size()))
	// No Last-Modified: a wiki switched back to an older copy would look unchanged.
	http.ServeContent(w, r, "", time.Time{}, file)
	return true
}
