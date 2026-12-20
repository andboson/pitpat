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
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/andboson/pitpat/internal/browser"
	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/elevation"
	"github.com/andboson/pitpat/internal/imgcache"
	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/nominatim"
	"github.com/andboson/pitpat/internal/osm"
	"github.com/andboson/pitpat/internal/server"
	"github.com/andboson/pitpat/internal/treadmill"
	"github.com/andboson/pitpat/internal/walk"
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
	addr := flag.String("addr", ":0", "listen address; port 0 picks a free port; all interfaces by default, for the phone remote; a loopback address such as 127.0.0.1:0 turns the remote off")
	noBrowser := flag.Bool("no-browser", false, "don't open the browser on start")

	flag.Parse()

	path, err := config.Path()
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}

	cfg, err := config.Load(path)
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}

	store := config.NewStore(path, cfg)

	slog.Info("config loaded", "path", path)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tm := treadmill.New(treadmill.NewBLE())

	var wg sync.WaitGroup

	wg.Go(func() { tm.Run(ctx) })

	events := server.NewEvents()

	wg.Go(func() { events.Run(ctx, tm.Frames(), tm.States()) })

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
	logServing(link, ln.Addr())

	userAgent := "pitpat/" + version + " (virtual walking app; https://github.com/andboson/pitpat)"
	mly := mapillary.NewClient()

	images, paths, ground, err := openCaches(store, mly, userAgent)
	if err != nil {
		return err
	}

	handler, closeWalk := server.Handler(events, store, mly, nominatim.NewClient(userAgent), images,
		walk.NewHistory(filepath.Join(filepath.Dir(path), "walks")), paths, ground)
	defer closeWalk()

	srv := &http.Server{
		Addr:              ln.Addr().String(),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		// Requests end with the app: Shutdown would otherwise wait on a slow path load.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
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

// openCaches opens the image cache (capped by the config), the map data client and the elevation client, all in the
// OS cache dir.
func openCaches(store *config.Store, mly *mapillary.Client, userAgent string) (*imgcache.Cache, *osm.Client, *elevation.Client, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("find cache dir: %w", err)
	}

	dir := filepath.Join(base, "pitpat")
	fetch := func(ctx context.Context, id string) ([]byte, error) {
		return mly.ImageBytes(ctx, store.Get().MapillaryToken, id)
	}

	images, err := imgcache.New(dir, int64(store.Get().CacheMaxMB)<<20, fetch)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("open image cache: %w", err)
	}

	paths := osm.NewClient(userAgent, filepath.Join(dir, "paths"))

	return images, paths, elevation.NewClient(userAgent, filepath.Join(dir, "elevation")), nil
}

// logServing logs the local URL, and the phone's when the app is reachable from the network.
func logServing(link string, listen net.Addr) {
	if lan, ok := server.LANURL(listen); ok {
		slog.Info("serving", "url", link, "phone", lan, "version", version)

		return
	}

	slog.Info("serving", "url", link, "version", version)
}
