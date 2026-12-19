package trust

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/page"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"go.yaml.in/yaml/v3"
)

func TestGolden(t *testing.T) {
	read := func(name string) []byte {
		data, err := os.ReadFile("../../testdata/golden/okf-scan/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var suite struct {
		Now   time.Time
		Cases []struct {
			ID    string
			Paths []string
		}
	}
	if err := yaml.Unmarshal(read("cases.yaml"), &suite); err != nil {
		t.Fatal(err)
	}
	if len(suite.Cases) != 14 {
		t.Fatal("missing cases")
	}
	for _, tc := range suite.Cases {
		t.Run(tc.ID, func(t *testing.T) {
			var files map[string]string
			if err := json.Unmarshal(read(tc.ID+".input.json"), &files); err != nil {
				t.Fatal(err)
			}
			dir := testwiki.Copy(t)
			for name, text := range files {
				testwiki.Write(t, dir, name, text)
			}
			w, e := corpus.Open(dir)
			if e != nil {
				t.Fatal(e)
			}
			defer w.Close()
			var pages []*page.Page
			for _, name := range tc.Paths {
				pages = append(pages, page.Parse(name, files[name]))
			}
			got := Scan(w, pages, suite.Now)
			if got == nil {
				t.Fatal("no scan")
			}
			body, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var want, actual any
			if err = json.Unmarshal(read(tc.ID+".json"), &want); err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(body, &actual); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(actual, want) {
				t.Errorf("different JSON: %s", body)
			}
			if got.Markdown != string(read(tc.ID+".md")) {
				t.Errorf("markdown %q", got.Markdown)
			}
		})
	}
}
