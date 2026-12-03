package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/library"
	"github.com/Klear-project/Eiga/internal/server"
)

func main() {
	configPath := flag.String("config", "config.toml", "Path to TOML configuration file")
	addrOverride := flag.String("addr", "", "Override HTTP listen address (e.g. :8082)")
	mediaOverride := flag.String("media", "", "Override shared media root")
	moviesOverride := flag.String("movies", "", "Override movies directory")
	tvOverride := flag.String("tv", "", "Override TV shows directory")
	animeOverride := flag.String("anime", "", "Override anime directory")
	videosOverride := flag.String("videos", "", "Override general videos directory")
	dbOverride := flag.String("db", "", "Override SQLite database path")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	opts := runOptions{
		configPath:     *configPath,
		addrOverride:   *addrOverride,
		mediaOverride:  *mediaOverride,
		moviesOverride: *moviesOverride,
		tvOverride:     *tvOverride,
		animeOverride:  *animeOverride,
		videosOverride: *videosOverride,
		dbOverride:     *dbOverride,
	}

	if err := run(ctx, opts, nil); err != nil {
		log.Fatalf("eiga error: %v", err)
	}
}

type runOptions struct {
	configPath     string
	addrOverride   string
	mediaOverride  string
	moviesOverride string
	tvOverride     string
	animeOverride  string
	videosOverride string
	dbOverride     string
}

func run(ctx context.Context, opts runOptions, readyCh chan<- string) error {
	if _, err := os.Stat(opts.configPath); errors.Is(err, os.ErrNotExist) {
		if saveErr := config.SaveDefault(opts.configPath); saveErr != nil {
			log.Printf("warning: could not write default config at %s (%v); using built-in defaults", opts.configPath, saveErr)
		} else {
			log.Printf("Generated default configuration at %s", opts.configPath)
		}
	} else if err != nil {
		return fmt.Errorf("check config file: %w", err)
	}

	var cfg *config.Config
	if _, err := os.Stat(opts.configPath); err == nil {
		loaded, loadErr := config.Load(opts.configPath)
		if loadErr != nil {
			return fmt.Errorf("load config: %w", loadErr)
		}
		cfg = loaded
	} else {
		cfg = config.DefaultConfig()
		cfg.ApplyEnv()
	}

	if opts.mediaOverride != "" {
		cfg.Media.Root = opts.mediaOverride
	}
	if opts.moviesOverride != "" {
		cfg.Media.Movies = opts.moviesOverride
	}
	if opts.tvOverride != "" {
		cfg.Media.TV = opts.tvOverride
	}
	if opts.animeOverride != "" {
		cfg.Media.Anime = opts.animeOverride
	}
	if opts.videosOverride != "" {
		cfg.Media.Videos = opts.videosOverride
	}
	if opts.addrOverride != "" {
		cfg.Server.Address = opts.addrOverride
	}
	if cfg.Server.Address == "" {
		cfg.Server.Address = ":8082"
	}
	if opts.dbOverride != "" {
		cfg.Database.Path = opts.dbOverride
		if cfg.Media.CachePath == "./data/remux-cache" {
			cfg.Media.CachePath = filepath.Join(filepath.Dir(cfg.ResolvePath(cfg.Database.Path)), "remux-cache")
		}
		if cfg.Subtitles.CachePath == "./data/subtitles" {
			cfg.Subtitles.CachePath = filepath.Join(filepath.Dir(cfg.ResolvePath(cfg.Database.Path)), "subtitles")
		}
	}

	if cfg.Plugins.Enabled && cfg.Plugins.Directory != "" {
		if err := os.MkdirAll(cfg.ResolvePath(cfg.Plugins.Directory), 0755); err != nil {
			log.Printf("warning: failed to create plugins directory: %v", err)
		}
	}

	dbPath := cfg.ResolvePath(cfg.Database.Path)
	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		return fmt.Errorf("create database directory: %w", err)
	}
	store, err := auth.OpenWithSecret(dbPath, cfg.Auth.TokenSecret)
	if err != nil {
		return fmt.Errorf("open database %q: %w", dbPath, err)
	}
	defer store.Close()

	subCacheDir := ""
	if cfg.Subtitles.CachePath != "" {
		subCacheDir = cfg.ResolvePath(cfg.Subtitles.CachePath)
	}
	libMgr, err := library.NewManagerWithCache(cfg.Media.Root, cfg.Media.CategoryOverrides(), subCacheDir)
	if err != nil {
		return fmt.Errorf("initialize media library: %w", err)
	}
	initialLib := libMgr.Get()
	if len(initialLib.AllItems()) == 0 {
		log.Printf("warning: no media items found (root=%q); serving empty library until media is added", cfg.Media.Root)
	}

	srv := server.NewServer(cfg, store, libMgr)

	ln, err := net.Listen("tcp", cfg.Server.Address)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.Server.Address, err)
	}
	defer ln.Close()

	httpServer := &http.Server{
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	scanDone := make(chan struct{})
	go func() {
		defer close(scanDone)
		if cfg.Media.ScanIntervalSeconds <= 0 {
			return
		}
		ticker := time.NewTicker(time.Duration(cfg.Media.ScanIntervalSeconds) * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if lib, scanErr := libMgr.Rescan(); scanErr == nil && srv.Plugins != nil {
					_, _ = srv.Plugins.DispatchHook("on_scan_complete", map[string]any{
						"movies": len(lib.Movies),
						"tv":     len(lib.TV),
						"anime":  len(lib.Anime),
						"videos": len(lib.Videos),
					})
				}
			}
		}
	}()

	displayURL := formatListenURL(ln.Addr())
	fmt.Printf("================================================\n")
	fmt.Printf("  Eiga — Your media. Your space.\n")
	fmt.Printf("  Listening on %s\n", displayURL)
	if lanIP := detectLANIP(); lanIP != "" {
		if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
			fmt.Printf("  Network URL:  http://%s:%d\n", lanIP, tcpAddr.Port)
		}
	}
	fmt.Printf("  Libraries: movies=%d tv=%d anime=%d videos=%d\n", len(initialLib.Movies), len(initialLib.TV), len(initialLib.Anime), len(initialLib.Videos))
	fmt.Printf("================================================\n")

	if readyCh != nil {
		readyCh <- displayURL
	}

	serveErrCh := make(chan error, 1)
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErrCh <- err
		}
		close(serveErrCh)
	}()

	select {
	case err := <-serveErrCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	<-scanDone
	return nil
}

func formatListenURL(addr net.Addr) string {
	tcpAddr, ok := addr.(*net.TCPAddr)
	if !ok {
		return "http://" + addr.String()
	}
	host := "localhost"
	if tcpAddr.IP != nil && !tcpAddr.IP.IsUnspecified() {
		host = tcpAddr.IP.String()
		if tcpAddr.IP.To4() == nil {
			host = "[" + host + "]"
		}
	}
	return fmt.Sprintf("http://%s:%d", host, tcpAddr.Port)
}

func detectLANIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil {
				return ip4.String()
			}
		}
	}
	return ""
}
