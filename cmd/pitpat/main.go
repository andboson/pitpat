// Command pitpat shows a virtual walk in the browser, paced by a PitPat treadmill.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/andboson/pitpat/internal/browser"
	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/server"
	"github.com/andboson/pitpat/internal/treadmill"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := run(); err != nil {
		slog.Error("pitpat stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", "127.0.0.1:0", "listen address; port 0 picks a free port")
	noBrowser := flag.Bool("no-browser", false, "don't open the browser on start")

	flag.Parse()

	path, err := config.Path()
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}

	if _, err := config.Load(path); err != nil {
		return fmt.Errorf("load settings: %w", err)
	}

	slog.Info("config loaded", "path", path)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tm := treadmill.New(treadmill.NewBLE())

	var wg sync.WaitGroup

	wg.Go(func() { tm.Run(ctx) })
	wg.Go(func() { logTreadmill(ctx, tm) })

	// Wait for Run so it closes the Bluetooth link before the process exits.
	defer func() {
		stop()
		wg.Wait()
	}()

	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", *addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	link := browser.URL(ln.Addr())
	slog.Info("serving", "url", link, "version", version)

	srv := &http.Server{Handler: server.Handler(), ReadHeaderTimeout: 5 * time.Second}
	shutdownDone := make(chan error, 1)

	go func() {
		<-ctx.Done()
		stop() // a second Ctrl-C now kills the process instead of waiting

		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()

		shutdownDone <- srv.Shutdown(shutdownCtx)
	}()

	if !*noBrowser {
		// WithoutCancel: the launcher may outlive a shutdown.
		if err := browser.Open(context.WithoutCancel(ctx), link); err != nil {
			slog.Warn("couldn't open the browser, open the URL yourself", "url", link, "err", err)
		}
	}

	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	// Serve returns as soon as Shutdown starts; wait for in-flight requests to finish.
	if err := <-shutdownDone; err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}

	return nil
}

// logTreadmill logs each state change and frame until ctx ends.
func logTreadmill(ctx context.Context, tm *treadmill.Client) {
	state := treadmill.Disconnected

	for {
		select {
		case <-ctx.Done():
			return
		case state = <-tm.States():
			slog.Info("treadmill", "state", state)
		case f := <-tm.Frames():
			slog.Info("treadmill frame", "state", state, "speed_kmh", f.SpeedKmh,
				"distance_m", f.DistanceM, "elapsed", f.Elapsed)
		}
	}
}
