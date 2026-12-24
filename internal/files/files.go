// Package files builds browser addresses of wiki files and serves the files
// behind signed ones.
package files

import (
	"net/url"
	"strings"
)

// EscapePath encodes a wiki path for a URL. The result also fits into a
// Markdown link as is: spaces and parentheses are encoded.
func EscapePath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}
