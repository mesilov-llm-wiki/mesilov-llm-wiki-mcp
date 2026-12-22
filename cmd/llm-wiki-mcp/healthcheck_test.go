package main

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/config"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/server"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/testwiki"
)

func TestProbeAddr(t *testing.T) {
	for addr, want := range map[string]string{
		":8080":          "127.0.0.1:8080",
		"0.0.0.0:8080":   "127.0.0.1:8080",
		"[::]:8080":      "[::1]:8080",
		"127.0.0.1:9000": "127.0.0.1:9000",
		"10.0.0.5:8080":  "10.0.0.5:8080",
		"localhost:8080": "localhost:8080",
	} {
		if got, err := probeAddr(addr); err != nil || got != want {
			t.Error(addr, got, err)
		}
	}
	if err := healthcheck("8080", time.Second); err == nil {
		t.Error("address without a port separator accepted")
	}
}

func TestHealthcheckAnswers(t *testing.T) {
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ok", http.StatusFound)
	})
	mux.HandleFunc("/ok", func(http.ResponseWriter, *http.Request) {})
	redirect := httptest.NewServer(mux)
	defer redirect.Close()
	if err := healthcheck(redirect.Listener.Addr().String(), time.Second); err == nil || !strings.Contains(err.Error(), "302") {
		t.Error("redirect", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer slow.Close()
	defer close(release)
	if err := healthcheck(slow.Listener.Addr().String(), 50*time.Millisecond); err == nil {
		t.Error("no timeout")
	}

	closed := httptest.NewServer(nil)
	addr := closed.Listener.Addr().String()
	closed.Close()
	if err := healthcheck(addr, time.Second); err == nil {
		t.Error("closed port")
	}
}

// Runs the binary the way Docker does: in the server's environment, on all
// interfaces, with no wiki root of its own.
func TestHealthcheckCommand(t *testing.T) {
	bin, dir := binary(t), testwiki.Copy(t)
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(handler(config.Config{Root: dir}, server.New(server.Options{Root: dir, Name: "test"})))
	ts.Listener.Close()
	ts.Listener = listener
	ts.Start()
	defer ts.Close()
	_, port, _ := net.SplitHostPort(listener.Addr().String())

	probe := func(wantCode int, wantErr string, env ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), bin, "--healthcheck")
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); cmd.ProcessState == nil {
			t.Fatal(err)
		}
		if code := cmd.ProcessState.ExitCode(); code != wantCode || stdout.Len() != 0 || !strings.Contains(stderr.String(), wantErr) || (wantErr == "") != (stderr.Len() == 0) {
			t.Errorf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
		}
	}
	probe(0, "", "WIKI_ADDR=0.0.0.0:"+port)
	probe(1, "http", "WIKI_ADDR=0.0.0.0:"+port, "WIKI_TRANSPORT=stdio")
	// Go never proxies loopback, so only another local address proves that
	// the probe ignores the proxy.
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
			probe(0, "", "WIKI_ADDR="+n.IP.String()+":"+port, "HTTP_PROXY=http://127.0.0.1:1")
			break
		}
	}
	testwiki.Write(t, dir, "index.md", "# no OKF\n")
	probe(1, "503", "WIKI_ADDR=0.0.0.0:"+port, "WIKI_ROOT="+dir)
	testwiki.Write(t, dir, "index.md", "---\nokf_version: \"0.3\"\n---\n")
	probe(0, "", "WIKI_ADDR=0.0.0.0:"+port, "WIKI_ROOT="+dir)
}
