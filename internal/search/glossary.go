package search

import (
	"fmt"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/page"
	"regexp"
	"strings"
	"unicode"
)

const glossary = "knowledge/GLOSSARY.md"

var contextLink = regexp.MustCompile(`\]\(([^)]+)\)`)

func tokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsDigit(r) && !unicode.IsLetter(r) })
}
func (r *Result) hints(w *corpus.Wiki, q *query, text string) {
	title := ""
	line := 0
	var body []string
	sequence := tokens(q.original)
	matches := func(name string) bool {
		seq := tokens(name)
		if len(seq) == 0 {
			return false
		}
		// A stem can equal the full headword when Snowball over-stems the latter.
	next:
		for i := 0; i+len(seq) <= len(sequence); i++ {
			for j, a := range seq {
				b := sequence[i+j]
				if q.stem(a) != q.stem(b) && a != q.stem(b) && b != q.stem(a) {
					continue next
				}
			}
			return true
		}
		return false
	}
	flush := func() {
		if title == "" {
			return
		}
		entry := strings.ToLower(title + "\n" + strings.Join(body, "\n"))
		for _, phrase := range q.phrases {
			if !strings.Contains(entry, phrase) {
				return
			}
		}
		var def, avoid, context string
		section := "definition"
		for _, s := range body {
			switch {
			case strings.HasPrefix(s, "_Avoid_"):
				section = "avoid"
				s = strings.TrimSpace(strings.TrimLeft(strings.TrimPrefix(s, "_Avoid_"), ":"))
			case strings.HasPrefix(s, "**Контекст:**"):
				section = ""
				if m := contextLink.FindStringSubmatch(s); m != nil {
					target := page.Resolve(glossary, m[1])
					if target != "" {
						context = "Context: " + target
						if _, err := w.Inspect(target); err != nil {
							context += " (missing)"
						}
					}
				}
			case s == "":
				if section == "definition" && def != "" {
					section = ""
				}
				continue
			}
			switch section {
			case "definition":
				def += s + " "
			case "avoid":
				avoid += s + " "
			}
		}
		var warnings []string
		for part := range strings.SplitSeq(avoid, ";") {
			names, why, _ := strings.Cut(strings.TrimSpace(part), " — ")
			for name := range strings.SplitSeq(names, ",") {
				name = strings.Trim(strings.TrimSpace(name), "«»\"")
				if name != "" && matches(name) {
					warning := "Avoid: " + name
					if why != "" {
						warning += " — " + why
					}
					warnings = append(warnings, warning)
				}
			}
		}
		if !matches(title) && len(warnings) == 0 {
			return
		}
		r.HintCount++
		if len(r.Hints) < 3 {
			r.Hints = append(r.Hints, strings.TrimSpace(fmt.Sprintf("%s:%d **%s** %s\n%s\n%s", glossary, line, title, def, strings.Join(warnings, "\n"), context)))
		}
	}
	page.Prose(strings.Split(text, "\n"), func(i int, s string) {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "## ") || strings.HasPrefix(s, "# ") {
			flush()
			title = ""
			body = nil
			if strings.HasPrefix(s, "## ") {
				title = strings.TrimSpace(s[3:])
				line = i + 1
			}
		} else if title != "" {
			body = append(body, s)
		}
	})
	flush()
}

// glossaryNames maps each page named by an entry's **Контекст:** link to the
// entry's H2 headword. A headword is the canonical name of what the page
// describes, so it is indexed with the weight of a page title. _Avoid_ names
// are left out: the glossary rules allow them to name other concepts.
func glossaryNames(text string) map[string]string {
	out := map[string]string{}
	title := ""
	page.Prose(strings.Split(text, "\n"), func(_ int, s string) {
		s = strings.TrimSpace(s)
		switch {
		case strings.HasPrefix(s, "## "):
			title = strings.TrimSpace(s[3:])
		case strings.HasPrefix(s, "# "):
			title = ""
		case title != "" && strings.HasPrefix(s, "**Контекст:**"):
			if m := contextLink.FindStringSubmatch(s); m != nil {
				if target := page.Resolve(glossary, m[1]); target != "" {
					out[target] += title + "\n"
				}
			}
		}
	})
	return out
}
