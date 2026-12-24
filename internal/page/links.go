package page

import (
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

type Link struct {
	Target, Kind string
	Roles        []string
}
type Note struct {
	Line             int
	ID, Target, Kind string
}
type References struct {
	Links          []Link
	Notes          []Note
	Count, Skipped int
}

var (
	external   = regexp.MustCompile(`^(?:[a-zA-Z][a-zA-Z0-9+.-]*:|//)`)
	inline     = regexp.MustCompile("`+[^`]*`+")
	definition = regexp.MustCompile(`^\s{0,3}\[([^\]]+)\]:\s*<?([^ >\t]+)`)
	// Match a footnote before [label][ref] so [^a][^b] yields two sources.
	marker = regexp.MustCompile(`\[\^([^\]\s]+)\]|(!?)\[[^\]]*\](?:\((<[^>]+>|(?:[^()\s]|\([^()]*\))+)(?:\s+"[^"]*")?\)|\[([^\]]+)\])`)
)

func Resolve(from, raw string) string {
	raw, _, _ = strings.Cut(strings.TrimSpace(raw), "#")
	if raw == "" || external.MatchString(raw) {
		return ""
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil {
		return raw
	}
	if strings.HasPrefix(decoded, "/") {
		return path.Clean(strings.TrimLeft(decoded, "/"))
	}
	return path.Join(path.Dir(from), decoded)
}

// Prose skips fenced blocks while preserving original line numbers.
func Prose(lines []string, visit func(int, string)) {
	fence := ""
	for i, s := range lines {
		trimmed := strings.TrimSpace(s)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:len(trimmed)-len(strings.TrimLeft(trimmed, trimmed[:1]))]
			continue
		}
		if strings.HasPrefix(s, "    ") || strings.HasPrefix(s, "\t") {
			continue
		}
		visit(i, s)
	}
}

// definitions maps lower-cased labels to their targets.
func definitions(body []string) map[string]string {
	refs := map[string]string{}
	Prose(body, func(_ int, s string) {
		if def := definition.FindStringSubmatch(s); def != nil {
			refs[strings.ToLower(def[1])] = def[2]
		}
	})
	return refs
}

// escaped reports whether an odd number of backslashes precedes position at.
func escaped(s string, at int) bool {
	slashes := 0
	for j := at - 1; j >= 0 && s[j] == '\\'; j-- {
		slashes++
	}
	return slashes%2 == 1
}

func (p *Page) Links(w *corpus.Wiki, first, last int) References {
	return p.references(w, first, last, "")
}
func (p *Page) references(w *corpus.Wiki, first, last int, filter string) References {
	var out References
	if !strings.HasSuffix(p.Path, ".md") {
		return out
	}
	byPath := map[string]int{}
	link := func(raw, role string, source bool) (string, string) {
		if raw == "" {
			return "", "missing resource"
		}
		if external.MatchString(raw) {
			return "", "external"
		}
		if source && !strings.ContainsAny(raw, "/.") && strings.ContainsAny(raw, " \t") {
			return "", "description"
		}
		target := Resolve(p.Path, raw)
		if target == "" || filter != "" && target != filter {
			return "", "missing"
		}
		kind := "missing"
		if filter != "" {
			kind = corpus.Text
		} else if f, err := w.Inspect(target); err == nil {
			kind = f.Kind
		}
		if role != "" {
			if idx, ok := byPath[target]; ok {
				l := &out.Links[idx]
				if !slices.Contains(l.Roles, role) {
					l.Roles = append(l.Roles, role)
				}
			} else {
				byPath[target] = len(out.Links)
				out.Links = append(out.Links, Link{target, kind, []string{role}})
			}
		}
		return target, kind
	}
	if first == 1 {
		for _, k := range []string{"resource", "superseded_by", "computation"} {
			link(Field(p.Fields, k), k, false)
		}
		for _, k := range []string{"executor", "attester"} {
			link(Field(Map(p.Fields[k]), "resource"), k+".resource", false)
		}
	}
	sources := map[string][]string{}
	list, _ := p.Fields["sources"].([]any)
	for _, src := range list {
		m := Map(src)
		id, raw := Field(m, "id"), Field(m, "resource")
		role := "sources[].resource"
		if id != "" {
			sources[id] = append(sources[id], raw)
			role += " id=" + id
		}
		if first == 1 {
			link(raw, role, true)
		}
	}
	body := p.Lines[p.Header.Lines:]
	refs := definitions(body)
	Prose(body, func(i int, s string) {
		line := i + p.Header.Lines + 1
		if line < first || line > last || definition.MatchString(s) {
			return
		}
		s = inline.ReplaceAllString(s, "")
		for _, pos := range marker.FindAllStringSubmatchIndex(s, -1) {
			if escaped(s, pos[0]) {
				continue
			}
			group := func(n int) string {
				if pos[2*n] < 0 {
					return ""
				}
				return s[pos[2*n]:pos[2*n+1]]
			}
			if id := group(1); id != "" {
				if filter != "" {
					continue
				}
				note := Note{Line: line, ID: id}
				switch {
				case p.Err != nil:
					note.Kind = "invalid frontmatter"
				case len(sources[id]) == 0:
					note.Kind = "missing source"
				case len(sources[id]) > 1:
					note.Kind = "duplicate source ID"
				default:
					note.Target, note.Kind = link(sources[id][0], "", true)
				}
				out.Notes = append(out.Notes, note)
				continue
			}
			role := "Markdown"
			if group(2) != "" {
				role = "image"
			}
			raw := strings.Trim(group(3), "<>")
			if group(4) != "" {
				raw = refs[strings.ToLower(group(4))]
			}
			link(raw, role, false)
		}
	})
	return out
}

func Backlinks(w *corpus.Wiki, target string) (References, error) {
	var out References
	files, err := w.Files("all")
	if err != nil {
		return out, err
	}
	for _, name := range files {
		if name == target || !strings.HasSuffix(name, ".md") {
			continue
		}
		f, skipped, err := w.Scan(name)
		if skipped {
			out.Skipped++
			continue
		}
		if err != nil || f.Kind != corpus.Text {
			continue
		}
		p := Parse(name, f.Text)
		refs := p.references(w, 1, len(p.Lines), target)
		if len(refs.Links) == 0 {
			continue
		}
		out.Count++
		if len(out.Links) < 50 {
			out.Links = append(out.Links, Link{name, corpus.Text, refs.Links[0].Roles})
		}
	}
	return out, nil
}
