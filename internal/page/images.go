package page

import (
	"regexp"
	"strings"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
)

// image finds ![description](path "title") and ![description][label], also
// inside a link, where marker sees only the link. Groups: description, path,
// label.
var image = regexp.MustCompile(`!\[((?:\\.|\[[^\]]*\]|[^\[\]\\])*)\](?:\(\s*(<[^>]+>|(?:[^()\s]|\([^()]*\))+)(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)|\[([^\]]+)\])`)

// LinkImages returns text, which starts at line first of the page, with every
// path to an image of this wiki replaced by its address. An image with a label
// gets the address in place: the line must make sense when copied alone, and
// other links may use the same definition. Everything else stays as it is.
func (p *Page) LinkImages(w *corpus.Wiki, text string, first int, address func(string) string) string {
	if !strings.HasSuffix(p.Path, ".md") || !strings.Contains(text, "![") {
		return text
	}
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		// Not a line of the window: the next one must stay out.
		lines = lines[:len(lines)-1]
	}
	body := p.Lines[p.Header.Lines:]
	refs := definitions(body)
	Prose(body, func(i int, s string) {
		at := i + p.Header.Lines + 1 - first
		if at < 0 || at >= len(lines) || definition.MatchString(s) {
			return
		}
		// Blank out code but keep every position.
		masked := inline.ReplaceAllStringFunc(s, func(code string) string { return strings.Repeat(" ", len(code)) })
		var out strings.Builder
		done := 0
		for _, pos := range image.FindAllStringSubmatchIndex(masked, -1) {
			if escaped(s, pos[0]) {
				continue
			}
			var raw string
			if pos[4] >= 0 {
				raw = strings.Trim(s[pos[4]:pos[5]], "<>")
			} else {
				raw = refs[strings.ToLower(s[pos[6]:pos[7]])]
			}
			target, err := corpus.Normalize(Resolve(p.Path, raw))
			if err != nil {
				continue
			}
			file, _, err := w.OpenImage(target)
			if err != nil {
				continue
			}
			file.Close()
			if pos[4] >= 0 {
				out.WriteString(s[done:pos[4]] + address(target))
				done = pos[5]
			} else {
				out.WriteString(s[done:pos[3]] + "](" + address(target) + ")")
				done = pos[1]
			}
		}
		if done > 0 {
			lines[at] = out.String() + s[done:] + lines[at][len(s):]
		}
	})
	return strings.Join(lines, "")
}
