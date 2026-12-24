package main

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// ask sends a request whose Host is the public name, as a proxy does.
func ask(t *testing.T, method, target, body string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "wiki.example:8444"
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(data), res.Header
}

func TestFilePort(t *testing.T) {
	const secret = "0123456789abcdef0123456789abcdef"
	bin, dir, tmp := binary(t), testwiki.Copy(t), t.TempDir()
	testwiki.Write(t, dir, "raw/x/план 1.png", testwiki.PNG)
	testwiki.Write(t, dir, "raw/x/Договор 1.docx", testwiki.Zip)
	testwiki.Write(t, dir, "knowledge/a.md", "---\ntype: Page\n---\n# A\n![Схема](../raw/x/план%201.png)\n[Договор](<../raw/x/Договор 1.docx>)\n")
	secretFile, analytics := filepath.Join(tmp, "secret"), filepath.Join(tmp, "analytics.jsonl")
	if err := os.WriteFile(secretFile, []byte(secret+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	addr, filesAddr := freeAddr(t), freeAddr(t)
	settings := []string{"WIKI_ROOT=" + dir, "WIKI_ADDR=" + addr, "WIKI_FILES_ADDR=" + filesAddr, "WIKI_FILES_URL=https://wiki.example:8444/hr",
		"WIKI_FILES_SECRET_FILE=" + secretFile, "WIKI_ANALYTICS=queries", "WIKI_ANALYTICS_LOG=" + analytics,
		"WIKI_SERVE_DOCUMENTS=true", "WIKI_DOCUMENTS_MAX_MB=1"}

	fails := func(want string, change ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), bin)
		cmd.Env = append(append([]string{}, settings...), change...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if stdout, err := cmd.Output(); err == nil || len(stdout) != 0 || !strings.Contains(stderr.String(), want) || strings.Contains(stderr.String(), secret) {
			t.Errorf("%v: %v %s", change, err, stderr.String())
		}
	}
	fails("http transport", "WIKI_TRANSPORT=stdio")
	fails("WIKI_FILES_SECRET_FILE", "WIKI_FILES_SECRET_FILE=")
	fails("WIKI_FILES_SECRET_FILE", "WIKI_FILES_SECRET_FILE="+tmp+"/missing")
	fails("cannot open file port", "WIKI_FILES_ADDR="+addr)
	fails("WIKI_DOCUMENTS_MAX_MB", "WIKI_DOCUMENTS_MAX_MB=0")
	fails("WIKI_SERVE_DOCUMENTS", "WIKI_FILES_URL=")

	var logs bytes.Buffer
	cmd := exec.CommandContext(t.Context(), bin)
	cmd.Env, cmd.Stderr = settings, &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := func() { cmd.Process.Kill(); cmd.Wait() }
	defer stop()
	for i := 0; ; i++ {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			break
		}
		if i == 100 {
			t.Fatal("server did not start")
		}
		time.Sleep(50 * time.Millisecond)
	}
	fails("cannot open file port", "WIKI_ADDR="+freeAddr(t))

	cli := client(t, &mcp.StreamableClientTransport{Endpoint: "http://" + addr + "/mcp", DisableStandaloneSSE: true})
	read := call(t, cli, "wiki_read", args{"path": "knowledge/a.md"}, nil, false)
	page := read.Content[len(read.Content)-1].(*mcp.TextContent).Text
	image := regexp.MustCompile(`!\[Схема\]\((https://wiki\.example:8444/hr/(files/[0-9a-f]{32}/raw/x/[^)]+))\)`).FindStringSubmatch(page)
	if image == nil {
		t.Fatal(page)
	}
	target := "http://" + filesAddr + "/" + image[2]
	if code, body, header := ask(t, "GET", target, ""); code != 200 || body != testwiki.PNG || header.Get("Content-Type") != "image/png" {
		t.Error(code, body, header)
	}
	document := regexp.MustCompile(`Download: \[Договор 1\.docx\]\((https://wiki\.example:8444/hr/(files/[0-9a-f]{32}/raw/x/[^)]+))\)`).FindStringSubmatch(page)
	if document == nil {
		t.Fatal(page)
	}
	if code, body, header := ask(t, "GET", "http://"+filesAddr+"/"+document[2], ""); code != 200 || body != testwiki.Zip || !strings.HasPrefix(header.Get("Content-Disposition"), "attachment;") {
		t.Error(code, body, header)
	}
	signature, documentSignature := strings.Split(image[2], "/")[1], strings.Split(document[2], "/")[1]
	if code, _, _ := ask(t, "GET", "http://"+filesAddr+strings.Replace("/"+document[2], documentSignature, signature, 1), ""); code != 404 {
		t.Error("an image signature opened a document", code)
	}
	for _, path := range []string{"/files/" + strings.Repeat("0", 32) + "/raw/x/1.png", "/mcp", "/healthz", "/"} {
		if code, body, _ := ask(t, "GET", "http://"+filesAddr+path, ""); code != 404 || body != "" {
			t.Error(path, code, body)
		}
	}
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`
	if code, body, _ := ask(t, "POST", "http://"+filesAddr+"/mcp", list); code != 404 || body != "" {
		t.Error("tools on the file port", code, body)
	}
	if code, _, _ := ask(t, "POST", "http://"+addr+"/mcp", list); code != 403 {
		t.Error("Host check on the MCP port", code)
	}
	if code, _, _ := ask(t, "GET", "http://"+addr+"/"+image[2], ""); code != 404 {
		t.Error("files on the MCP port", code)
	}
	if err := healthcheck(addr, time.Second); err != nil {
		t.Error(err)
	}

	cli.Close()
	stop()
	records, err := os.ReadFile(analytics)
	if err != nil || bytes.Count(records, []byte("\n")) != 1 {
		t.Errorf("%s %v", records, err)
	}
	if strings.Count(logs.String(), "\n") != 1 {
		t.Error(logs.String())
	}
	name, _ := url.PathUnescape(image[2])
	documentName, _ := url.PathUnescape(document[2])
	for _, private := range []string{secret, signature, image[1], name, documentSignature, document[1], documentName} {
		if strings.Contains(logs.String()+string(records), private) {
			t.Errorf("%q in logs:\n%s%s", private, logs.String(), records)
		}
	}
}
