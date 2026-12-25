package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/config"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/corpus"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/files"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/search"
	"github.com/mesilov-llm-wiki/mesilov-llm-wiki-mcp/internal/server"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Parse(os.Args[1:], os.Getenv)
	if err != nil {
		return err
	}
	if cfg.Version {
		_, err := fmt.Println("llm-wiki-mcp", server.Version)
		return err
	}
	if cfg.HealthCheck {
		return healthcheck(cfg.Addr, healthTimeout)
	}
	index := &search.Index{}
	defer index.Close()
	opts := server.Options{Root: cfg.Root, Name: cfg.Name, Description: cfg.Description, BaseURL: cfg.BaseURL, ReadImages: cfg.ReadImages, Logs: os.Stderr, Searcher: index}
	if cfg.RawURL != "" {
		opts.ImageURL = func(path string) string { return cfg.RawURL + files.ReadablePath(path) }
	}
	var fileServer *files.Server
	if cfg.FilesURL != "" {
		secret, err := cfg.FilesSecret()
		if err != nil {
			return err
		}
		fileServer = files.New(cfg.Root, cfg.FilesURL, secret)
		opts.ImageURL = fileServer.ImageURL
		if cfg.ServeDocuments {
			fileServer.DocumentLimit = cfg.DocumentLimit
			opts.DocumentURL = fileServer.DocumentURL
		}
	}
	gaps, err := cfg.OpenGaps()
	if err != nil {
		return fmt.Errorf("cannot open gap log: %w", err)
	}
	if gaps != nil {
		defer gaps.Close()
		opts.Gaps = gaps
	}
	analytics, err := cfg.OpenAnalytics(gaps)
	if err != nil {
		return fmt.Errorf("cannot open analytics log: %w", err)
	}
	if analytics != nil {
		defer analytics.Close()
		opts.Analytics = analytics
		opts.LogQueries = cfg.Analytics == "queries"
	}
	srv := server.New(opts)
	if cfg.Transport == "stdio" {
		return srv.Run(context.Background(), &mcp.StdioTransport{})
	}
	// Both ports open before the first request, or the process ends.
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	failed := make(chan error, 2)
	if fileServer != nil {
		// A port of its own: browsers reach it, and it cannot lead to /mcp
		// whatever the proxy in front does.
		filesLn, err := net.Listen("tcp", cfg.FilesAddr)
		if err != nil {
			return fmt.Errorf("cannot open file port: %w", err)
		}
		defer filesLn.Close()
		h := &http.Server{Handler: fileServer, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
			DisableGeneralOptionsHandler: true}
		go func() { failed <- h.Serve(filesLn) }()
	}
	h := &http.Server{Handler: handler(cfg, srv), ReadHeaderTimeout: 10 * time.Second}
	go func() { failed <- h.Serve(ln) }()
	return <-failed
}

func handler(cfg config.Config, srv *mcp.Server) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, DisableLocalhostProtection: cfg.AllowAnyHost,
	}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		wiki, err := corpus.Open(cfg.Root)
		if err != nil {
			http.Error(w, "wiki unavailable", http.StatusServiceUnavailable)
			return
		}
		wiki.Close()
		w.WriteHeader(http.StatusOK)
	})
	return mux
}
