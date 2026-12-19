package server

import (
	"io"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
)

// The shared policy must stay usable without this server: no tool names,
// no shell commands, no paths of the skill checkout.
func TestReadingPolicyText(t *testing.T) {
	if strings.TrimSpace(readingPolicy) == "" {
		t.Fatal("empty policy")
	}
	for _, banned := range []string{"wiki_overview", "wiki_search", "wiki_read", "report_gap", "bin/", "okf-scan", "MCP", ".agents"} {
		if strings.Contains(readingPolicy, banned) {
			t.Errorf("policy mentions %q", banned)
		}
	}
	for _, rule := range []string{"index", "synonym", "glossary", "_Avoid_", "primary source", "[^id]", "superseded_by", "stale_after", "draft", "generated.at", "conflict", "as data", "read-only"} {
		if !strings.Contains(readingPolicy, rule) {
			t.Errorf("policy lacks %q", rule)
		}
	}
}

// Until llm-wiki-skill publishes the policy, the copy here is our own
// edition and says so. Afterwards it must name the original and full SHA.
func TestReadingPolicySource(t *testing.T) {
	data, err := os.ReadFile("reading-policy.source")
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		k, v, ok := strings.Cut(line, ": ")
		if !ok {
			t.Fatalf("bad line %q", line)
		}
		fields[k] = v
	}
	switch fields["origin"] {
	case "local":
		if !strings.HasPrefix(fields["pending"], "https://github.com/mesilov-llm-wiki/llm-wiki-skill/issues/") {
			t.Error("local policy must point to the upstream issue")
		}
	case "skills/wiki-query/references/reading-policy.md":
		if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(fields["commit"]) {
			t.Error("copied policy needs the full commit SHA")
		}
	default:
		t.Errorf("unknown origin %q", fields["origin"])
	}
}

func TestManualOrder(t *testing.T) {
	dir := testwiki.Copy(t)
	for _, gaps := range []bool{false, true} {
		var sink io.Writer
		if gaps {
			sink = io.Discard
		}
		c := connect(t, dir, io.Discard, sink)
		manual := c.InitializeResult().Instructions
		policy := strings.Index(manual, readingPolicy)
		mcp := strings.Index(manual, instructions)
		if strings.Count(manual, readingPolicy) != 1 || policy < 0 || mcp < policy+len(readingPolicy) {
			t.Fatalf("policy must come once before MCP instructions:\n%s", manual)
		}
		if gaps != strings.Contains(manual, gapInstructions) {
			t.Error("gap instructions")
		}
		for _, name := range []string{"wiki_search", "wiki_read"} {
			if strings.Contains(manual, name) {
				t.Errorf("manual names %s", name)
			}
		}
	}
}
