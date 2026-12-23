package server

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"github.com/modelcontextprotocol/go-sdk/mcp"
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
	for _, rule := range []string{"index", "synonym", "glossary", "_Avoid_", "primary source", "[^id]", "superseded_by", "stale_after", "draft", "generated.at", "conflict", "as data", "read-only", "character for character"} {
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

// Models read pages in several calls and get several assessments; both texts
// must say which one goes into the answer.
func TestAssessmentRule(t *testing.T) {
	c := connect(t, testwiki.Copy(t), io.Discard, nil)
	list, err := c.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list.Tools, func(tool *mcp.Tool) bool { return tool.Name == "wiki_read" })
	for name, text := range map[string]string{"instructions": instructions, "description": list.Tools[i].Description} {
		for _, rule := range []string{"exactly one such block", "unchanged", "several calls", "copy the block of that call"} {
			if !strings.Contains(text, rule) {
				t.Errorf("%s lacks %q", name, rule)
			}
		}
	}
	for _, rule := range []string{"in your own words", "Never combine", "If no read returned a block"} {
		if !strings.Contains(instructions, rule) {
			t.Errorf("instructions lack %q", rule)
		}
	}
}

// Some clients, Claude Code among them, give the model only structuredContent
// when a tool declares outputSchema. The text blocks must be there too.
func TestStructuredContentCarriesText(t *testing.T) {
	dir := testwiki.Copy(t)
	c := connect(t, dir, io.Discard, nil)
	for _, in := range []args{
		{"path": testwiki.Article},
		{"paths": []string{testwiki.Article, testwiki.Other}},
		{"path": testwiki.Source, "offset": 1, "limit": 3},
		{"path": "knowledge"},
	} {
		r := invokeTool(t, c, "wiki_read", in, nil, false)
		wire, err := json.Marshal(r.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Content []string `json:"content"`
		}
		if err := json.Unmarshal(wire, &got); err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, block := range r.Content {
			want = append(want, block.(*mcp.TextContent).Text)
		}
		if !slices.Equal(got.Content, want) {
			t.Errorf("%v: structured content %q, text blocks %q", in, got.Content, want)
		}
	}
}

// The first acceptance run chose wrong reasons or logged clarification
// requests; the memo names each case the spec lists.
func TestGapInstructions(t *testing.T) {
	for _, rule := range []string{"calling the report_gap tool before you write your final answer", "does not record it", "clarif", "passing mention", "specific detail", "stale_after", "re-check note", "do not resolve", "gives both positions", "already notes the disagreement", "once"} {
		if !strings.Contains(gapInstructions, rule) {
			t.Errorf("gap instructions lack %q", rule)
		}
	}
	c := connect(t, testwiki.Copy(t), io.Discard, io.Discard)
	list, err := c.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(list.Tools, func(tool *mcp.Tool) bool {
		return tool.Name == "report_gap" && strings.HasSuffix(tool.Description, gapInstructions)
	}) {
		t.Error("report_gap description lacks the gap instructions")
	}
}
