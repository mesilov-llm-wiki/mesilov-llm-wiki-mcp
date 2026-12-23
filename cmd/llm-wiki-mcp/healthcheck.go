package main

import (
	"fmt"
	"net"
	"net/http"
	"time"
)

// Shorter than the timeout in deploy/wiki/compose.yml, so that the reason reaches
// the container's health log.
const healthTimeout = 3 * time.Second

// healthcheck asks the server listening on addr for /healthz. The image has no
// shell or curl, so the binary probes itself.
func healthcheck(addr string, timeout time.Duration) error {
	target, err := probeAddr(addr)
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	client := &http.Client{
		Timeout: timeout,
		// A bare transport ignores HTTP_PROXY.
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Get("http://" + target + "/healthz")
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck: /healthz on %s answered %s", target, res.Status)
	}
	return nil
}

// probeAddr turns a listen address into one to connect to: a server on all
// interfaces is probed over loopback.
func probeAddr(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}
	if host == "" {
		host = "127.0.0.1"
	} else if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
		if ip.To4() == nil {
			host = "::1"
		}
	}
	return net.JoinHostPort(host, port), nil
}
