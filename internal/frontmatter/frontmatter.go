// Package frontmatter splits Markdown without altering the original line endings.
package frontmatter

import (
	"errors"
	"go.yaml.in/yaml/v3"
	"strings"
)

type Header struct {
	Fields map[string]any
	Lines  int
	Err    error
}

func Parse(s string) Header {
	s = strings.TrimPrefix(s, "\ufeff")
	line, rest, ok := strings.Cut(s, "\n")
	if !ok || strings.TrimSpace(line) != "---" {
		return Header{}
	}
	tail := rest
	for n := 2; ; n++ {
		line, next, more := strings.Cut(tail, "\n")
		if strings.TrimSpace(line) == "---" {
			h := Header{Lines: n}
			body := rest[:len(rest)-len(tail)]
			h.Err = yaml.Unmarshal([]byte(body), &h.Fields)
			if h.Err != nil {
				h.Fields = nil
			}
			return h
		}
		if !more {
			return Header{Err: errors.New("unterminated frontmatter")}
		}
		tail = next
	}
}
