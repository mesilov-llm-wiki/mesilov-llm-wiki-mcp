package server

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/page"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/trust"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	budget = 50000
	// imageLimit is 4 MB in base64: below the 5 MB that the strictest known
	// model API takes.
	imageLimit = 3 << 20
)

type window struct {
	text, notice string
	first, last  int
	partial      bool
}

func excerpt(f corpus.File, offset, limit, size int) (window, error) {
	first := max(1, offset)
	lines := strings.SplitAfter(f.Text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if first > max(1, len(lines)) {
		return window{}, fmt.Errorf("offset out of bounds, total lines: %d", len(lines))
	}
	x := window{first: first, last: first - 1}
	rest := lines[first-1:]
	if limit > 0 {
		rest = rest[:min(limit, len(rest))]
	}
	for _, s := range rest {
		n := utf8.RuneCountInString(s)
		if n > size {
			if x.last < first {
				x.partial = true
				x.last++
				x.text = string([]rune(s)[:size])
				x.notice = "Line truncated. "
			}
			break
		}
		size -= n
		x.last++
	}
	if !x.partial {
		x.text = strings.Join(lines[first-1:x.last], "")
	}
	if x.last < len(lines) {
		x.notice += fmt.Sprintf("Partial file (%d lines). Continue with path: %s, offset: %d.", len(lines), f.Path, x.last+1)
	}
	return x, nil
}
func directory(w *corpus.Wiki, name string) (string, error) {
	dir := name
	if dir == "." {
		dir = "/"
	}
	files, e := w.List(dir)
	if e != nil {
		return "", e
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Directory %s (%d entries)\n", dir, len(files))
	for _, f := range files[:min(500, len(files))] {
		fmt.Fprintf(&b, "- %s (%s, %d bytes)\n", f.Path, f.Kind, f.Size)
	}
	if len(files) > 500 {
		b.WriteString("First 500 shown. Use search for other files.\n")
	}
	return b.String(), nil
}
func (s *service) writeRefs(b *strings.Builder, w *corpus.Wiki, refs page.References) {
	if len(refs.Links) > 0 {
		b.WriteString("\n\n### Links\n")
	}
	for _, l := range refs.Links {
		fmt.Fprintf(b, "- %s (%s) — %s", l.Target, l.Kind, strings.Join(l.Roles, ", "))
		if link := s.download(w, l.Target); link != "" {
			b.WriteString(" — " + link)
		}
		b.WriteString("\n")
	}
	if len(refs.Notes) > 0 {
		b.WriteString("\n### Evidence\n")
	}
	for _, n := range refs.Notes {
		fmt.Fprintf(b, "- Line %d [^%s] → sources[].resource → %s (%s)\n", n.Line, n.ID, n.Target, n.Kind)
	}
}
func (s *service) readText(c *call, f corpus.File, p *page.Page, x window, back bool) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "## %s — %s%s\n", f.Path, p.Title, p.Warnings(c.w, c.now))
	b.WriteString(s.urlLine(f.Path))
	// A PDF without binary data counts as text.
	if link := s.download(c.w, f.Path); link != "" {
		fmt.Fprintln(&b, link)
	}
	if x.notice != "" {
		fmt.Fprintln(&b, x.notice)
	}
	if x.partial {
		// Exclude links beyond the visible prefix of an oversized line.
		copyPage := *p
		copyPage.Lines = slices.Clone(p.Lines)
		copyPage.Lines[x.last-1] = x.text
		p = &copyPage
	}
	// The window is cut from the source text first, so image addresses change
	// neither the limit nor the offset to continue from.
	if s.ImageURL != nil {
		x.text = p.LinkImages(c.w, x.text, x.first, s.ImageURL)
	}
	b.WriteString(x.text)
	s.writeRefs(&b, c.w, p.Links(c.w, x.first, x.last))
	if back {
		refs, e := page.Backlinks(c.w, f.Path)
		if e != nil {
			return "", e
		}
		fmt.Fprintf(&b, "\n\n### Backlinks (%d of %d, skipped over 2 MiB: %d)\n", len(refs.Links), refs.Count, refs.Skipped)
		for _, l := range refs.Links {
			fmt.Fprintf(&b, "- %s — %s\n", l.Target, strings.Join(l.Roles, ", "))
		}
	}
	return b.String(), nil
}

// openImage opens an image that the model may see, or returns nil. The caller
// closes the file.
func (s *service) openImage(w *corpus.Wiki, f corpus.File) (*os.File, string) {
	if !s.ReadImages || f.Size > imageLimit {
		return nil, ""
	}
	file, kind, err := w.OpenImage(f.Path)
	if err != nil {
		return nil, ""
	}
	return file, kind
}
func (s *service) read(c *call, in object) *mcp.CallToolResult {
	many, batch := in["paths"].([]any)
	if !batch {
		many = []any{in["path"]}
	}
	c.stats["paths"] = len(many)
	var names []string
	for _, arg := range many {
		name, e := corpus.Normalize(arg.(string))
		if e != nil {
			return c.fail("not_found", "File not found")
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	var pages []*page.Page
	var blocks []mcp.Content
	var image *mcp.ImageContent
	var served []string
	for _, name := range names {
		if name == "." {
			name = "/"
		}
		f, e := c.w.Read(name)
		if e != nil {
			return c.fail("not_found", "File not found")
		}
		var body string
		switch f.Kind {
		case corpus.Directory:
			body, e = directory(c.w, name)
			// The slash separates browsing from reading a page in analytics.
			served = append(served, strings.TrimPrefix(f.Path, ".")+"/")
		case corpus.Binary:
			link, note := s.download(c.w, f.Path), "Binary content is not served."
			if link != "" {
				note = "You cannot see its content, but the user can download the file."
			}
			if file, kind := s.openImage(c.w, f); file != nil {
				f.MIME, note = kind, "To see the image, read it alone with path."
				if !batch {
					note = "The image is attached."
					var data []byte
					data, e = io.ReadAll(io.LimitReader(file, imageLimit))
					image = &mcp.ImageContent{Data: data, MIMEType: kind}
				}
				file.Close()
			}
			body = fmt.Sprintf("%s (%s, %d bytes). %s", name, f.MIME, f.Size, note)
			served = append(served, f.Path)
			if line := s.urlLine(name); line != "" {
				body += "\n" + line
			}
			if link != "" {
				body = strings.TrimSuffix(body, "\n") + "\n" + link + "\n"
			}
		case corpus.Text:
			p := page.Parse(name, f.Text)
			pages = append(pages, p)
			x, err := excerpt(f, number(in["offset"]), number(in["limit"]), budget/len(names))
			if err != nil {
				return c.fail("invalid_offset", err.Error())
			}
			served = append(served, f.Path)
			body, e = s.readText(c, f, p, x, in["include_backlinks"] == true)
		}
		if e != nil {
			return c.fail("read_failed", "Could not read wiki")
		}
		blocks = append(blocks, &mcp.TextContent{Text: body})
	}
	if c.event != nil {
		c.event["read"] = served
	}
	scan := trust.Scan(c.w, pages, c.now)
	if scan != nil {
		blocks = append([]mcp.Content{&mcp.TextContent{Text: scan.Markdown}}, blocks...)
	}
	// Clients may give the model only structuredContent when outputSchema is
	// declared (Claude Code does), so it repeats every text block in order.
	texts := make([]string, len(blocks))
	for i, block := range blocks {
		texts[i] = block.(*mcp.TextContent).Text
	}
	if image != nil {
		blocks = append(blocks, image)
	}
	return &mcp.CallToolResult{Content: blocks, StructuredContent: object{"okf_scan": scan, "content": texts}}
}
