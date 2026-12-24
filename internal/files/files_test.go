package files

import (
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
)

const secret = "0123456789abcdef0123456789abcdef"

func TestSignature(t *testing.T) {
	s := New("", "https://wiki.example:8444/hr/", []byte(secret))
	// printf 'image\0raw/a.png' | openssl dgst -sha256 -hmac "$secret"
	if got := s.ImageURL("raw/a.png"); got != "https://wiki.example:8444/hr/files/5406b27d2fe5643a73a0aebfd487dbd0/raw/a.png" {
		t.Error(got)
	}
	if got := s.ImageURL("raw/Рост/a b.png"); got != "https://wiki.example:8444/hr/files/ceade13acdfa72017031d2f76feee8c9/raw/Рост/a%20b.png" {
		t.Error(got)
	}
	one := s.sign(image, "raw/a.png")
	for name, other := range map[string]string{
		"path": s.sign(image, "raw/b.png"), "purpose": s.sign("other", "raw/a.png"),
		"secret": New("", "", []byte(strings.ToUpper(secret))).sign(image, "raw/a.png"),
	} {
		if one == other {
			t.Error("the signature ignores the", name)
		}
	}
}

// Models distort long runs of percent codes, so letters stay readable in the
// addresses they copy.
func TestReadablePath(t *testing.T) {
	for path, want := range map[string]string{
		"raw/x/Договор подряда.docx": "raw/x/Договор%20подряда.docx",
		"raw/ёЁйЙ/Größe 合同 ٣.pdf":    "raw/ёЁйЙ/Größe%20合同%20٣.pdf",
		"raw/план (1) 50%#?.png":     "raw/план%20%281%29%2050%25%23%3F.png",
		"raw/«Акт» №5 — [2].pdf":     "raw/%C2%ABАкт%C2%BB%20%E2%84%965%20%E2%80%94%20%5B2%5D.pdf",
		"raw/и\u0306.pdf":            "raw/и%CC%86.pdf", // A model may turn the pair into one letter.
		"raw/\u00a0\u200b\u202e.pdf": "raw/%C2%A0%E2%80%8B%E2%80%AE.pdf",
		"raw/\xd0\ufffd.pdf":         "raw/%D0%EF%BF%BD.pdf",
		"raw/a b.png":                "raw/a%20b.png",
	} {
		got := ReadablePath(path)
		if got != want {
			t.Errorf("%q: %q, expected %q", path, got, want)
		}
		if back, err := url.PathUnescape(got); err != nil || back != path {
			t.Errorf("%q does not lead back to %q: %q %v", got, path, back, err)
		}
	}
	const long = "raw/2026-12-24-contracts/Договор подряда.docx"
	if got := New("", "/", nil).ImageURL(long); strings.Contains(got, "%D0") || strings.Contains(got, "%D1") {
		t.Error("percent codes instead of letters:", got)
	}
}

// Browsers encode the letters, other clients may send them as they are.
func TestBothFormsOfAddress(t *testing.T) {
	dir := testwiki.Copy(t)
	const picture, contract = "raw/Рост/план 1.png", "raw/Рост/Договор подряда.docx"
	testwiki.Write(t, dir, picture, testwiki.PNG)
	testwiki.Write(t, dir, contract, testwiki.Zip)
	w, err := corpus.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	s := New(dir, "/", []byte(secret))
	s.DocumentLimit = 1000
	for path, address := range map[string]string{picture: s.ImageURL(picture), contract: s.DocumentURL(w, contract)} {
		encoded := strings.Replace(address, ReadablePath(path), EscapePath(path), 1)
		if encoded == address {
			t.Fatal(address)
		}
		for _, target := range []string{address, encoded} {
			if r := get(s, "GET", target); r.StatusCode != 200 {
				t.Error(target, r.StatusCode)
			}
		}
		// A distorted name must not open the file, nor any other one.
		for _, target := range []string{strings.Replace(address, "%20", "", 1), strings.Replace(address, "Рост", "Роост", 1)} {
			if r := get(s, "GET", target); r.StatusCode != 404 {
				t.Error(target, r.StatusCode)
			}
		}
	}
}

func TestDocumentSignature(t *testing.T) {
	dir := testwiki.Copy(t)
	testwiki.Write(t, dir, "raw/a.pdf", testwiki.PDF)
	w, err := corpus.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	s := New(dir, "https://wiki.example:8444/hr/", []byte(secret))
	if got := s.DocumentURL(w, "raw/a.pdf"); got != "" {
		t.Error("documents are off:", got)
	}
	s.DocumentLimit = 1000
	// printf 'document\0raw/a.pdf' | openssl dgst -sha256 -hmac "$secret"
	if got := s.DocumentURL(w, "raw/a.pdf"); got != "https://wiki.example:8444/hr/files/b97c3d611acdb118cd0363344e7949bb/raw/a.pdf" {
		t.Error(got)
	}
	for _, name := range []string{"raw/missing.pdf", testwiki.Article, "raw"} {
		if got := s.DocumentURL(w, name); got != "" {
			t.Error(name, got)
		}
	}
}

// get requests an address as is, without cleaning its path.
func get(s *Server, method, target string, header ...string) *http.Response {
	r := httptest.NewRequest(method, "http://"+"wiki.internal"+target, nil)
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w.Result()
}

func text(r *http.Response) string {
	b, _ := io.ReadAll(r.Body)
	return string(b)
}

func TestServeImages(t *testing.T) {
	dir := testwiki.Copy(t)
	odd := "raw/Рост/план (1) 50%#?.png"
	for name, body := range map[string]string{"raw/a.png": testwiki.PNG, "raw/photo.png": testwiki.JPEG, "raw/a.webp": testwiki.WebP, odd: testwiki.GIF} {
		testwiki.Write(t, dir, name, body)
	}
	s := New(dir, "http://wiki.internal/", []byte(secret))
	address := func(path string) string { return strings.TrimPrefix(s.ImageURL(path), "http://wiki.internal") }
	for path, want := range map[string][2]string{
		"raw/a.png": {"image/png", testwiki.PNG}, "raw/photo.png": {"image/jpeg", testwiki.JPEG}, "raw/a.webp": {"image/webp", testwiki.WebP}, odd: {"image/gif", testwiki.GIF},
	} {
		r := get(s, "GET", address(path))
		if r.StatusCode != 200 || text(r) != want[1] || r.Header.Get("Content-Type") != want[0] {
			t.Error(path, r.StatusCode, r.Header)
		}
		if r.Header.Get("X-Content-Type-Options") != "nosniff" || r.Header.Get("Cache-Control") != "private, max-age=300" || r.Header.Get("Last-Modified") != "" {
			t.Error(path, r.Header)
		}
	}

	target := address("raw/a.png")
	if r := get(s, "HEAD", target); r.StatusCode != 200 || text(r) != "" || r.ContentLength != int64(len(testwiki.PNG)) {
		t.Error("HEAD", r)
	}
	if r := get(s, "GET", target, "Range", "bytes=1-3"); r.StatusCode != 206 || text(r) != "PNG" {
		t.Error("Range", r)
	}
	tag := get(s, "GET", target).Header.Get("ETag")
	if r := get(s, "GET", target, "If-None-Match", tag); r.StatusCode != 304 || text(r) != "" || tag == "" {
		t.Error("If-None-Match", r)
	}
	testwiki.Write(t, dir, "raw/a.png", testwiki.PNG+"new")
	if err := os.Chtimes(filepath.Join(dir, "raw/a.png"), time.Time{}, time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	// Even a file with an older time is a new one.
	if r := get(s, "GET", target, "If-None-Match", tag, "If-Modified-Since", time.Now().UTC().Format(http.TimeFormat)); r.StatusCode != 200 || text(r) != testwiki.PNG+"new" {
		t.Error("replaced image", r)
	}
}

func TestRefusals(t *testing.T) {
	dir, outside := testwiki.Copy(t), t.TempDir()
	testwiki.Write(t, outside, "a.png", testwiki.PNG)
	for name, body := range map[string]string{
		"raw/a.png": testwiki.PNG, "raw/b.png": testwiki.PNG, "raw/svg.png": testwiki.SVG, "raw/doc.pdf": "%PDF-1.7\x00", "raw/html.png": "<html>",
		"knowledge/.draft.png": testwiki.PNG, "bin/a.png": testwiki.PNG,
	} {
		testwiki.Write(t, dir, name, body)
	}
	if err := os.Symlink(outside+"/a.png", dir+"/raw/link.png"); err != nil {
		t.Skip(err)
	}
	s := New(dir, "/", []byte(secret))
	signed := func(path string) string { return "/files/" + s.sign(image, path) + "/" + path }
	a := s.sign(image, "raw/a.png")
	if r := get(s, "GET", signed("raw/a.png")); r.StatusCode != 200 {
		t.Fatal(r)
	}
	want := http.Header{"Cache-Control": {"no-store"}, "Content-Length": {"0"}}
	refused := func(method, target string) {
		t.Helper()
		r := get(s, method, target)
		if body := text(r); r.StatusCode != 404 || body != "" || len(r.Header) != len(want) || r.Header.Get("Cache-Control") != "no-store" || r.Header.Get("Content-Length") != "0" {
			t.Errorf("%s %s: %d %v %q", method, target, r.StatusCode, r.Header, body)
		}
	}
	for _, target := range []string{
		// Right signatures of files that are not served.
		signed("raw/missing.png"), signed("raw/svg.png"), signed("raw/doc.pdf"), signed("raw/html.png"), signed(testwiki.Article),
		signed("knowledge/.draft.png"), signed("bin/a.png"), signed("raw/link.png"), signed("raw"), signed(""),
		signed("raw/a.png/"), signed("raw//a.png"), signed("/raw/a.png"), signed("raw/x/../a.png"), signed("raw/%2e%2e/raw/a.png"), signed("../a.png"),
		// Wrong signatures.
		"/files/" + a + "/raw/b.png", "/files/" + s.sign("other", "raw/a.png") + "/raw/a.png", "/files/" + strings.ToUpper(a) + "/raw/a.png",
		"/files/" + a[:31] + "/raw/a.png", "/files/" + a + "0/raw/a.png", "/files//raw/a.png", "/files/" + a, "/files/" + a + "/raw//a.png",
		"/files/" + a + "/raw/../raw/a.png", "/files/" + a + "/%2e%2e/raw/a.png",
		// Everything else.
		"/", "/files", "/files/", "/mcp", "/healthz", "/files/" + a + "/../../mcp", "/hr/files/" + a + "/raw/a.png", "/raw/a.png",
	} {
		refused("GET", target)
	}
	for _, method := range []string{"POST", "PUT", "DELETE", "OPTIONS"} {
		refused(method, signed("raw/a.png"))
		refused(method, "/mcp")
	}

	index, _ := os.ReadFile(dir + "/index.md")
	testwiki.Write(t, dir, "index.md", "# No OKF")
	refused("GET", signed("raw/a.png"))
	testwiki.Write(t, dir, "index.md", string(index))
	if r := get(s, "GET", signed("raw/a.png")); r.StatusCode != 200 {
		t.Error("OKF is back", r.StatusCode)
	}

	opened := 0
	s.open = func(root string) (*corpus.Wiki, error) { opened++; return corpus.Open(root) }
	refused("GET", "/files/"+a+"/raw/b.png")
	refused("GET", "/files/"+a+"/raw/missing.png")
	if opened != 0 {
		t.Error("the wiki was opened before the signature check")
	}
	get(s, "GET", signed("raw/a.png"))
	if opened != 1 {
		t.Error("the probe does not see the wiki being opened")
	}
}

func TestSwitchedRoot(t *testing.T) {
	old, next, link := testwiki.Copy(t), testwiki.Copy(t), filepath.Join(t.TempDir(), "current")
	testwiki.Write(t, old, "raw/a.png", testwiki.PNG)
	testwiki.Write(t, next, "raw/b.png", testwiki.PNG)
	s := New(link, "/", []byte(secret))
	for i, root := range []string{old, next, old} {
		os.Remove(link)
		if err := os.Symlink(root, link); err != nil {
			t.Skip(err)
		}
		a, b := get(s, "GET", s.ImageURL("raw/a.png")).StatusCode, get(s, "GET", s.ImageURL("raw/b.png")).StatusCode
		if i == 1 && (a != 404 || b != 200) || i != 1 && (a != 200 || b != 404) {
			t.Error(i, a, b)
		}
	}
}

func TestServeDocuments(t *testing.T) {
	dir := testwiki.Copy(t)
	const limit = 1000
	contract := "raw/x/Договор [2026] \"А\" (1).docx"
	for name, body := range map[string]string{
		"raw/a.pdf": testwiki.PDF, contract: testwiki.Zip, "raw/a.png": testwiki.PNG, "raw/html.pdf": "<html>", "raw/a.zip": testwiki.Zip,
		"raw/a.xlsm": testwiki.Zip, "raw/old.doc": testwiki.OLE, "raw/over.pdf": testwiki.PDF + strings.Repeat("x", limit),
	} {
		testwiki.Write(t, dir, name, body)
	}
	s := New(dir, "/", []byte(secret))
	s.DocumentLimit = limit
	signed := func(purpose, path string) string {
		return "/files/" + s.sign(purpose, path) + "/" + EscapePath(path)
	}
	for path, want := range map[string][2]string{
		"raw/a.pdf": {"application/pdf", testwiki.PDF},
		contract:    {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", testwiki.Zip},
	} {
		r := get(s, "GET", signed(document, path))
		if r.StatusCode != 200 || text(r) != want[1] || r.Header.Get("Content-Type") != want[0] {
			t.Error(path, r.StatusCode, r.Header)
		}
		how, params, err := mime.ParseMediaType(r.Header.Get("Content-Disposition"))
		if err != nil || how != "attachment" || params["filename"] != filepath.Base(path) {
			t.Error(path, how, params, err)
		}
		if r.Header.Get("X-Content-Type-Options") != "nosniff" || r.Header.Get("Cache-Control") != "private, no-cache" || r.Header.Get("Last-Modified") != "" {
			t.Error(path, r.Header)
		}
	}
	if r := get(s, "GET", signed(image, "raw/a.png")); r.StatusCode != 200 || r.Header.Get("Content-Disposition") != "" || r.Header.Get("Cache-Control") != "private, max-age=300" {
		t.Error("images changed", r)
	}

	target := signed(document, "raw/a.pdf")
	if r := get(s, "HEAD", target); r.StatusCode != 200 || text(r) != "" || r.ContentLength != int64(len(testwiki.PDF)) {
		t.Error("HEAD", r)
	}
	tag := get(s, "GET", target).Header.Get("ETag")
	if r := get(s, "GET", target, "If-None-Match", tag); r.StatusCode != 304 || tag == "" {
		t.Error("If-None-Match", r)
	}
	if r := get(s, "GET", target, "Range", "bytes=5-", "If-Range", tag); r.StatusCode != 206 || text(r) != testwiki.PDF[5:] {
		t.Error("resumed download", r)
	}
	testwiki.Write(t, dir, "raw/a.pdf", testwiki.PDF+"new")
	if r := get(s, "GET", target, "Range", "bytes=5-", "If-Range", tag); r.StatusCode != 200 || text(r) != testwiki.PDF+"new" {
		t.Error("a replaced file must come whole", r)
	}

	want := get(s, "GET", "/")
	refused := func(what, target string) {
		t.Helper()
		if r := get(s, "GET", target); r.StatusCode != 404 || text(r) != "" || !reflect.DeepEqual(r.Header, want.Header) {
			t.Error(what, target, r.StatusCode, r.Header)
		}
	}
	for _, path := range []string{"raw/over.pdf", "raw/html.pdf", "raw/a.zip", "raw/a.xlsm", "raw/old.doc", "raw/a.png", "raw/missing.pdf", testwiki.Article} {
		refused("not a document", signed(document, path))
	}
	refused("image signature", signed(image, "raw/a.pdf"))
	refused("another file", "/files/"+s.sign(document, "raw/a.pdf")+"/raw/over.pdf")
	s.DocumentLimit = 0
	refused("documents off", target)
	if r := get(s, "GET", signed(image, "raw/a.png")); r.StatusCode != 200 {
		t.Error("images stopped with documents", r.StatusCode)
	}
}
