// Package browser opens the UI in the default web browser.
package browser

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"runtime"
)

// Open starts the default browser at link without waiting for it.
//
//nolint:gosec // G204: link is our own loopback URL, and no shell is involved.
func Open(ctx context.Context, link string) error {
	var cmd *exec.Cmd

	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", link)
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", link)
	default:
		cmd = exec.CommandContext(ctx, "xdg-open", link)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open browser: %w", err)
	}

	go func() { _ = cmd.Wait() }() // reap the launcher process

	return nil
}

// URL turns a listen address into a URL a browser can open:
// a wildcard host (":8080", "0.0.0.0", "::") becomes 127.0.0.1.
func URL(addr net.Addr) string {
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		return "http://" + addr.String() + "/"
	}

	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}

	return "http://" + net.JoinHostPort(host, port) + "/"
}
