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
