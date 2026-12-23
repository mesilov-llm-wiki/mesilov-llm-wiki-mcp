package main

import (
	"bytes"
	"os/exec"
	"testing"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The version set by the release build must reach both --version and clients.
func TestVersionCommand(t *testing.T) {
	const setVersion = "-ldflags=-X github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/server.Version=1.2.3"
	print := func(bin, want string, args, env []string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), bin, append(args, "--version")...)
		// Not nil: a nil Env would inherit the environment of the test.
		cmd.Env = append([]string{}, env...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil || stdout.String() != want+"\n" || stderr.Len() != 0 {
			t.Errorf("%v %v: %v, stdout %q, stderr %q", args, env, err, stdout.String(), stderr.String())
		}
	}
	print(binary(t), "llm-wiki-mcp dev", nil, nil)

	bin := binary(t, setVersion)
	print(bin, "llm-wiki-mcp 1.2.3", nil, nil)
	print(bin, "llm-wiki-mcp 1.2.3", nil, []string{"WIKI_TRANSPORT=bad", "WIKI_REPORT_GAPS=maybe"})
	print(bin, "llm-wiki-mcp 1.2.3", []string{"--healthcheck", "--wiki", "/missing"}, nil)

	cmd := exec.CommandContext(t.Context(), bin, "--transport", "stdio", "--wiki", testwiki.Copy(t))
	if got := client(t, &mcp.CommandTransport{Command: cmd}).InitializeResult().ServerInfo.Version; got != "1.2.3" {
		t.Errorf("initialize reports version %q", got)
	}
}
