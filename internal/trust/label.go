package trust

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

var marks = []string{"🛑", "⚠️", "⚪", "✅🤖", "✅🧐"}
var states = []string{"", "", "не проверена", "подтверждена процессом", "проверена человеком"}
var tiers = map[string]int{"unverified": 2, "machine-confirmed": 3, "human-reviewed": 4}

func short(name string, depth int) string {
	parts := strings.Split(strings.TrimSuffix(name, ".md"), "/")
	if tail := parts[len(parts)-1]; tail == "README" || tail == "index" {
		depth++
	}
	return strings.Join(parts[max(0, len(parts)-depth):], "/")
}
func (c Concept) target() string {
	if c.Replacement != nil {
		return *c.Replacement
	}
	if c.Superseded != nil {
		return *c.Superseded
	}
	return ""
}
func (c Concept) freshness() string {
	if c.Until == nil {
		return "без stale_after"
	}
	if !c.Stale {
		return "свежая до " + *c.Until
	}
	if len(c.Notes) > 0 && strings.Contains(c.Notes[0], "malformed") {
		return "устарела (stale_after не разбирается: " + *c.Until + ")"
	}
	return "устарела с " + *c.Until
}
func (c Concept) class() (int, string) {
	switch {
	case c.Status == "deprecated":
		if t := c.target(); t != "" {
			return 0, "deprecated, замена → " + short(t, 1)
		}
		return 0, "deprecated"
	case !c.Current:
		return 0, "статус " + c.Status
	case c.Stale:
		if strings.Contains(c.freshness(), "не разбирается") {
			return 0, "срок не читается"
		}
		return 0, c.freshness()
	case c.Status == "draft":
		return 1, "draft"
	case c.Before:
		return 1, "проверка до последней правки"
	}
	k := tiers[c.Trust]
	s := states[k]
	if c.Until != nil {
		s += ", " + c.freshness()
	}
	return k, s
}
func plural(n int) string {
	word := "статей"
	if n%100 < 11 || n%100 > 14 {
		switch n % 10 {
		case 1:
			word = "статья"
		case 2, 3, 4:
			word = "статьи"
		}
	}
	return fmt.Sprint(n, " ", word)
}

type item struct {
	path, name, state string
	class             int
	concept           *Concept
	reason            string
}

func (it item) details(folded bool) []string {
	c := it.concept
	var lines []string
	if c == nil {
		if folded {
			return []string{it.path + ": не концепция OKF (" + it.reason + ")"}
		}
		return nil
	}
	prefix := it.path + ": "
	if folded {
		s := fmt.Sprintf("%s [%s] %s, %s, %s", it.path, c.Type, states[tiers[c.Trust]], c.Status, c.freshness())
		if c.Status == "deprecated" && c.target() != "" {
			s += ", заменена " + c.target()
		}
		lines = append(lines, s)
		prefix = "    заметка: "
	}
	for _, note := range c.Notes {
		switch {
		case strings.HasPrefix(note, "stale_after"):
			note = "stale_after «" + *c.Until + "» не разбирается, страница считается устаревшей"
		case strings.HasPrefix(note, "verified only"):
			if it.state == "проверка до последней правки" {
				continue
			}
			note = "проверки старше последней правки не учтены"
		case strings.HasPrefix(note, "unknown status"):
			continue
		}
		lines = append(lines, prefix+note)
	}
	return lines
}
func (r *Result) render() {
	var items []*item
	for i := range r.Pages {
		c := &r.Pages[i]
		k, state := c.class()
		items = append(items, &item{path: c.Path, concept: c, class: k, state: state})
	}
	for _, n := range r.Others {
		items = append(items, &item{path: n.Path, class: 1, state: "вне OKF", reason: n.Reason})
	}
	slices.SortFunc(items, func(a, b *item) int { return cmp.Or(cmp.Compare(a.class, b.class), cmp.Compare(a.path, b.path)) })
	counts := map[string]int{}
	for depth := 1; depth <= 3; depth++ {
		next := map[string]int{}
		for _, it := range items {
			if depth == 1 || counts[it.name] > 1 {
				it.name = short(it.path, depth)
			}
			next[it.name]++
		}
		counts = next
	}
	var rows, details, otherDetails []string
	head := []string{plural(len(items))}
	for k, mark := range marks {
		var group []*item
		for _, it := range items {
			if it.class == k {
				group = append(group, it)
			}
		}
		n := len(group)
		if n == 0 {
			continue
		}
		head = append(head, fmt.Sprintf("%s %d", mark, n))
		foldAll := n > 5 && k >= 2
		if foldAll {
			rows = append(rows, fmt.Sprintf("- %s %d — %s", mark, n, states[k]))
		}
		for i, it := range group {
			folded := foldAll || i >= 5
			if !folded {
				rows = append(rows, fmt.Sprintf("- %s %s — %s", mark, it.name, it.state))
			}
			if it.concept == nil {
				otherDetails = append(otherDetails, it.details(folded)...)
			} else {
				details = append(details, it.details(folded)...)
			}
		}
		if n > 5 && !foldAll {
			rows = append(rows, fmt.Sprintf("- %s ещё %d", mark, n-5))
		}
	}
	r.Label = "🔍 okf-scan: "
	if len(items) == 1 {
		it := items[0]
		r.Label += marks[it.class] + " " + it.name + " " + it.state
	} else {
		r.Label += strings.Join(head, " · ")
		if len(rows) > 1 {
			r.Label += "\n\n" + strings.Join(rows, "\n")
		}
	}
	r.Markdown = r.Label + "\n"
	details = append(details, otherDetails...)
	if len(details) > 0 {
		r.Markdown += "\n```text\n" + strings.Join(details, "\n") + "\n```\n"
	}
	if items[0].class != 0 && items[len(items)-1].class >= 3 {
		r.Markdown += "\n✅ значит только, что механические проверки OKF чисты, а не что верен смысл.\n"
	}
}
