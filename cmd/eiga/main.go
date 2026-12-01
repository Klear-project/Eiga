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
	"syscall"
	"time"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/database"
	"github.com/Klear-project/Eiga/internal/server"
)

func main() {
	configPath := flag.String("config", "config.toml", "Path to TOML configuration file")
	addrOverride := flag.String("addr", "", "Override HTTP listen address (e.g. :8081)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, *configPath, *addrOverride, nil); err != nil {
		log.Fatalf("eiga error: %v", err)
	}
}

func run(ctx context.Context, configPath, addrOverride string, readyCh chan<- string) error {
	if _, err := os.Stat(configPath); errors.Is(err, os.ErrNotExist) {
		if err := config.SaveDefault(configPath); err != nil {
			return fmt.Errorf("create default config: %w", err)
		}
		log.Printf("Generated default configuration at %s", configPath)
	} else if err != nil {
		return fmt.Errorf("check config file: %w", err)
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if addrOverride != "" {
		cfg.Server.Address = addrOverride
	}
	if cfg.Server.Address == "" {
		cfg.Server.Address = ":8081"
	}

	if cfg.Plugins.Enabled && cfg.Plugins.Directory != "" {
		if err := os.MkdirAll(cfg.ResolvePath(cfg.Plugins.Directory), 0755); err != nil {
			log.Printf("warning: failed to create plugins directory: %v", err)
		}
	}

	db, err := database.Open(cfg.ResolvePath(cfg.Database.Path))
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	for id, lib := range cfg.Libraries {
		if !lib.Enabled {
			continue
		}
		resolved := cfg.ResolvePath(lib.Path)
		info, statErr := os.Stat(resolved)
		if statErr != nil || !info.IsDir() {
			log.Printf("warning: library %q path %q is not accessible (%v)", id, resolved, statErr)
		}
	}

	authSvc := auth.NewService(db, cfg.Media.TokenSecret)
	srv := server.NewServer(cfg, db, authSvc)

	ln, err := net.Listen("tcp", cfg.Server.Address)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.Server.Address, err)
	}
	defer ln.Close()

	httpServer := &http.Server{
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Start initial and periodic library scanning without blocking startup.
	scanDone := make(chan struct{})
	go func() {
		defer close(scanDone)
		_ = srv.Scanner.ScanAll()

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
				_ = srv.Scanner.ScanAll()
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
