package corpus

import (
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"io"
	"os"
	"path/filepath"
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
