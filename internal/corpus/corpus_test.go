package corpus

import (
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOKF(t *testing.T) {
	dir := testwiki.Copy(t)
	for _, v := range []string{"0.3 # ok", "'0.3'", "\"0.3\"", "0.30", "[", "null", "0.4", "0.3\r\nokf_version: 0.3", "", "0.3\r\nbad: ["} {
		testwiki.Write(t, dir, "index.md", "\ufeff---\r\nokf_version: "+v+"\r\n---\r\n")
		w, err := Open(dir)
		if w != nil {
			w.Close()
		}
		if (err == nil) != (v == "0.3 # ok" || v == "'0.3'" || v == "\"0.3\"") {
			t.Errorf("%q %v", v, err)
		}
	}
	for _, raw := range []string{"okf_version: 0.3", "---\nmeta:\n  okf_version: 0.3\n---", "---\nokf_version: 0.3\n---\n\x00"} {
		testwiki.Write(t, dir, "index.md", raw)
		if w, err := Open(dir); err == nil {
			w.Close()
			t.Fatal(raw)
		}
	}
}

func TestRootSwap(t *testing.T) {
	a, b := testwiki.Copy(t), testwiki.Copy(t)
	link := filepath.Join(t.TempDir(), "wiki")
	if err := os.Symlink(a, link); err != nil {
		t.Skip(err)
	}
	w, err := Open(link)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	testwiki.Write(t, b, "index.md", "bad")
	if err = os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(b, link); err != nil {
		t.Fatal(err)
	}
	if _, err = Open(link); err == nil {
		t.Fatal("accepted invalid replacement")
	}
	f, err := w.Read("index.md")
	if err != nil || !strings.Contains(f.Text, "0.3") {
		t.Fatal(f, err)
	}
	testwiki.Write(t, b, "index.md", f.Text)
	next, err := Open(link)
	if err != nil {
		t.Fatal(err)
	}
	next.Close()
}

func TestVisible(t *testing.T) {
	dir := testwiki.Copy(t)
	for _, p := range []string{"knowledge/.secret", "bin/file", "unlisted"} {
		testwiki.Write(t, dir, p, "secret")
	}
	if err := os.Symlink(filepath.Join(dir, "bin"), filepath.Join(dir, "knowledge/link")); err != nil {
		t.Skip(err)
	}
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, p := range []string{"knowledge/.secret", "knowledge/link/file", "bin/file", "unlisted", "knowledge/../index.md", "raw/../knowledge", "raw/..\\foo", "missing"} {
		if _, err := w.Read(p); err != ErrNotFound {
			t.Error(p, err)
		}
	}
	files, err := w.Files("all")
	if err != nil || len(files) != 13 {
		t.Fatalf("%v %v", files, err)
	}
	for _, p := range files {
		if strings.Contains(p, "secret") || strings.Contains(p, "link") {
			t.Error(p)
		}
	}
	for _, body := range []string{"\ufeffПривет", strings.Repeat("x", 8192) + "\x00secret", "\xff"} {
		testwiki.Write(t, dir, "raw/a.pdf", body)
		f, err := w.Read("/raw/a.pdf")
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(body, "\ufeff") {
			if f.Text != body || f.Kind != Text {
				t.Error(f)
			}
		} else if f.Kind != Binary || f.Text != "" || f.MIME != "application/pdf" {
			t.Error("binary leak")
		}
	}
	if err := os.Chmod(dir, 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0755)
	if f, err := w.Read(testwiki.Article); err != nil || f.Text == "" {
		t.Error(err)
	}
}

func TestCatalog(t *testing.T) {
	dir := testwiki.Copy(t)
	snapshot := func() string {
		var b strings.Builder
		err := filepath.WalkDir(dir, func(name string, d os.DirEntry, e error) error {
			if e != nil {
				return e
			}
			b.WriteString(name)
			if d.IsDir() {
				return nil
			}
			data, e := os.ReadFile(name)
			b.Write(data)
			return e
		})
		if err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	before := snapshot()
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	list, err := w.List("/")
	if err != nil || len(list) != 3 || list[0].Path != "index.md" || list[1].Path != "knowledge" || list[2].Path != "raw" {
		t.Fatal(list, err)
	}
	for scope, want := range map[string]int{"knowledge": 7, "raw": 6, "all": 13} {
		names, err := w.Files(scope)
		if err != nil || len(names) != want {
			t.Fatal(scope, names, err)
		}
		for _, p := range names {
			if _, err := w.Read(p); err != nil {
				t.Fatal(err)
			}
		}
	}
	if snapshot() != before {
		t.Fatal("wiki changed")
	}
	testwiki.Write(t, dir, "knowledge/new.md", "new")
	next, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	names, _ := next.Files("knowledge")
	if len(names) != 8 {
		t.Fatal(names)
	}
}
func TestRequiresRealIndexAndKnowledge(t *testing.T) {
	for _, name := range []string{"knowledge", "index.md"} {
		dir := testwiki.Copy(t)
		path := filepath.Join(dir, name)
		if err := os.Rename(path, path+".old"); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(dir); err == nil {
			t.Fatal(name)
		}
		if err := os.Symlink(path+".old", path); err != nil {
			t.Skip(err)
		}
		if _, err := Open(dir); err == nil {
			t.Fatal(name)
		}
	}
}

func TestOpenImage(t *testing.T) {
	dir := testwiki.Copy(t)
	outside := t.TempDir()
	testwiki.Write(t, outside, "a.png", testwiki.PNG)
	for name, body := range map[string]string{
		"raw/a.png": testwiki.PNG, "raw/b.png": testwiki.JPEG, "raw/c": testwiki.GIF, "raw/Рост/план 1.webp": testwiki.WebP,
		"raw/svg.png": testwiki.SVG, "raw/pdf.png": "%PDF-1.7\n\x00", "raw/html.png": "<html><script>", "raw/empty.png": "",
		"raw/.hidden.png": testwiki.PNG, "bin/a.png": testwiki.PNG, "logo.png": testwiki.PNG,
	} {
		testwiki.Write(t, dir, name, body)
	}
	for link, target := range map[string]string{"raw/inside.png": "a.png", "raw/outside.png": outside + "/a.png", "raw/dir": outside} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Skip(err)
		}
	}
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for name, want := range map[string]string{"/raw/a.png": "image/png", "raw/b.png": "image/jpeg", "raw/c": "image/gif", "raw/Рост/план 1.webp": "image/webp"} {
		f, kind, err := w.OpenImage(name)
		if err != nil || kind != want {
			t.Error(name, kind, err)
			continue
		}
		body, _ := io.ReadAll(f)
		f.Close()
		disk, _ := os.ReadFile(filepath.Join(dir, name))
		if string(body) != string(disk) {
			t.Errorf("%s: %q", name, body)
		}
	}
	for _, name := range []string{"raw/svg.png", "raw/pdf.png", "raw/html.png", "raw/empty.png", "raw/.hidden.png", "bin/a.png", "logo.png",
		"raw/inside.png", "raw/outside.png", "raw/dir/a.png", "raw", "", "raw/missing.png", "raw/../raw/a.png", testwiki.Article} {
		if f, _, err := w.OpenImage(name); err != ErrNotFound || f != nil {
			t.Error(name, err)
		}
	}
}

func TestReadHead(t *testing.T) {
	dir := testwiki.Copy(t)
	for name, tc := range map[string]struct{ body, kind string }{
		"raw/rune.txt":  {strings.Repeat("x", 8191) + "ё" + strings.Repeat("y", 9000), Text},
		"raw/wide.txt":  {strings.Repeat("x", 8190) + "😀", Text},
		"raw/exact.txt": {strings.Repeat("x", 8192), Text},
		"raw/cut.txt":   {strings.Repeat("x", 8191) + "\xd1", Binary},
		"raw/late.txt":  {strings.Repeat("x", 9000) + "\x00", Binary},
		"raw/bad.txt":   {strings.Repeat("x", 8192) + "\x80\x80\x80\x80\x80", Binary},
		"raw/empty.txt": {"", Text},
	} {
		testwiki.Write(t, dir, name, tc.body)
		w, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		f, err := w.Read(name)
		if err != nil || f.Kind != tc.kind || tc.kind == Text && f.Text != tc.body || tc.kind == Binary && f.Text != "" {
			t.Error(name, f.Kind, len(f.Text), err)
		}
		w.Close()
	}

	// The file takes no disk space: only its size is large.
	testwiki.Write(t, dir, "raw/big.pdf", testwiki.PDF)
	const size = 100 << 20
	if err := os.Truncate(filepath.Join(dir, "raw/big.pdf"), size); err != nil {
		t.Fatal(err)
	}
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f, err := w.Read("raw/big.pdf")
	runtime.ReadMemStats(&after)
	if err != nil || f.Kind != Binary || f.Size != size {
		t.Error(f.Kind, f.Size, err)
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > 1<<20 {
		t.Errorf("read %d bytes into memory to describe a binary file", used)
	}
}

func TestOpenDocument(t *testing.T) {
	dir, outside := testwiki.Copy(t), t.TempDir()
	testwiki.Write(t, outside, "a.pdf", testwiki.PDF)
	const limit = 1000
	office := "application/vnd.openxmlformats-officedocument."
	good := map[string][2]string{
		"raw/a.pdf": {testwiki.PDF, "application/pdf"}, "raw/B.PDF": {testwiki.PDF, "application/pdf"},
		"raw/Договор 1.docx": {testwiki.Zip, office + "wordprocessingml.document"}, "raw/a.dotx": {testwiki.Zip, office + "wordprocessingml.template"},
		"raw/a.xlsx": {testwiki.Zip, office + "spreadsheetml.sheet"}, "raw/a.pptx": {testwiki.Zip, office + "presentationml.presentation"},
		"raw/exact.pdf": {testwiki.PDF + strings.Repeat("x", limit-len(testwiki.PDF)), "application/pdf"},
	}
	bad := map[string]string{
		"raw/html.pdf": "<html><script>", "raw/zip.pdf": testwiki.Zip, "raw/pdf.docx": testwiki.PDF, "raw/empty.pdf": "",
		"raw/password.docx": testwiki.OLE, "raw/old.doc": testwiki.OLE, "raw/old.xls": testwiki.OLE,
		"raw/a.zip": testwiki.Zip, "raw/a.docm": testwiki.Zip, "raw/a.xlsm": testwiki.Zip, "raw/a.dotm": testwiki.Zip, "raw/a.pptm": testwiki.Zip,
		"raw/page.html": "<html>", "raw/a.svg": testwiki.SVG, "raw/a.png": testwiki.PNG, "raw/noext": testwiki.PDF,
		"raw/lfs.pdf":  "version https://git-lfs.github.com/spec/v1\noid sha256:0\nsize 5\n",
		"raw/over.pdf": testwiki.PDF + strings.Repeat("x", limit-len(testwiki.PDF)+1),
		"raw/.hid.pdf": testwiki.PDF, "bin/a.pdf": testwiki.PDF,
	}
	for name, file := range good {
		testwiki.Write(t, dir, name, file[0])
	}
	for name, body := range bad {
		testwiki.Write(t, dir, name, body)
	}
	if err := os.Mkdir(filepath.Join(dir, "raw/dir.pdf"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside+"/a.pdf", filepath.Join(dir, "raw/link.pdf")); err != nil {
		t.Skip(err)
	}
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for name, want := range good {
		f, kind, err := w.OpenDocument(name, limit)
		if err != nil || kind != want[1] {
			t.Error(name, kind, err)
			continue
		}
		if body, _ := io.ReadAll(f); string(body) != want[0] {
			t.Errorf("%s: %q", name, body)
		}
		f.Close()
	}
	names := []string{"raw/link.pdf", "raw/dir.pdf", "raw/missing.pdf", "raw/../raw/a.pdf", ""}
	for name := range bad {
		names = append(names, name)
	}
	for _, name := range names {
		if f, _, err := w.OpenDocument(name, limit); err != ErrNotFound || f != nil {
			t.Error(name, err)
		}
	}
	if f, _, err := w.OpenImage("raw/a.pdf"); err != ErrNotFound || f != nil {
		t.Error("a document opened as an image", err)
	}
}
