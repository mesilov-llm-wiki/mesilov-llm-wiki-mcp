// Package testwiki prepares independent copies of the pinned Hexlet sample.
package testwiki

import (
	"os"
	"path/filepath"
	"testing"
)

const (
	Article = "knowledge/analytics/results-review.md"
	Other   = "knowledge/operations/period-review-and-handover.md"
	Source  = "raw/2026-11-30-smm-bible-6786b39/docs/templates/report.md"
)

func Copy(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if dir == parent {
			t.Fatal("could not locate module root")
		}
		dir = parent
	}
	dst := t.TempDir()
	if err := os.CopyFS(dst, os.DirFS(filepath.Join(dir, "testdata", "wiki"))); err != nil {
		t.Fatal(err)
	}
	return dst
}

func Write(t testing.TB, root, name, body string) {
	t.Helper()
	f := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(f), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

// Image headers are enough to detect the type.
const (
	PNG  = "\x89PNG\r\n\x1a\n\x00png"
	JPEG = "\xff\xd8\xff\xe0\x00jpeg"
	GIF  = "GIF89a\x00\x00gif"
	WebP = "RIFF\x00\x00\x00\x00WEBPVP8 webp"
	SVG  = `<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`
)

// Document heads. A password turns an Office file into OLE, like old DOC.
const (
	PDF = "%PDF-1.7\n%\xe2\xe3\xcf\xd3\n\x00pdf"
	Zip = "PK\x03\x04\x14\x00\x00zip"
	OLE = "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1\x00ole"
)
