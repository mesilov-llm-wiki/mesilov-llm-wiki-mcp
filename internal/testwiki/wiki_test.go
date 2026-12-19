package testwiki

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopy(t *testing.T) {
	root := Copy(t)
	for name, want := range map[string]string{
		"index.md": "okf_version: \"0.3\"",
		Article:    "resource: /" + Source,
		Other:      "resource: /" + Source,
		Source:     "#",
	} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || !strings.Contains(string(data), want) {
			t.Fatalf("%s: missing %q (%v)", name, want, err)
		}
	}
	if err := os.Remove(filepath.Join(root, Source)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(Copy(t), Source)); err != nil {
		t.Fatal(err)
	}
}
