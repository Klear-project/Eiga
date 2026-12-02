package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"eiga/internal/auth"
	"eiga/internal/library"
	"eiga/internal/server"
)

type Config struct {
	Server   ServerConfig   `toml:"server"`
	Media    MediaConfig    `toml:"media"`
	Database DatabaseConfig `toml:"database"`
}

type ServerConfig struct {
	Address string `toml:"address"`
}

type MediaConfig struct {
	Root   string `toml:"root"`
	Movies string `toml:"movies"`
	TV     string `toml:"tv"`
	Anime  string `toml:"anime"`
	Videos string `toml:"videos"`
}

type DatabaseConfig struct {
	Path string `toml:"path"`
}

func main() {
	configPath := flag.String("config", "config.toml", "configuration file")
	mediaOverride := flag.String("media", "", "override shared media root")
	moviesOverride := flag.String("movies", "", "override movies directory")
	tvOverride := flag.String("tv", "", "override TV shows directory")
	animeOverride := flag.String("anime", "", "override anime directory")
	videosOverride := flag.String("videos", "", "override general videos directory")
	addrOverride := flag.String("addr", "", "override listen address")
	dbOverride := flag.String("db", "", "override SQLite database path")
	flag.Parse()

	cfg := Config{
		Server:   ServerConfig{Address: ":8082"},
		Media:    MediaConfig{Root: "./Media"},
		Database: DatabaseConfig{Path: "./data/eiga.db"},
	}
	if _, err := os.Stat(*configPath); err == nil {
		if _, err := toml.DecodeFile(*configPath, &cfg); err != nil {
			log.Fatalf("failed to read config %q: %v", *configPath, err)
		}
	} else if !os.IsNotExist(err) {
		log.Fatalf("cannot access config %q: %v", *configPath, err)
	}

	if *mediaOverride != "" {
		cfg.Media.Root = *mediaOverride
	}
	if *moviesOverride != "" {
		cfg.Media.Movies = *moviesOverride
	}
	if *tvOverride != "" {
		cfg.Media.TV = *tvOverride
	}
	if *animeOverride != "" {
		cfg.Media.Anime = *animeOverride
	}
	if *videosOverride != "" {
		cfg.Media.Videos = *videosOverride
	}
	if *addrOverride != "" {
		cfg.Server.Address = *addrOverride
	}
	if *dbOverride != "" {
		cfg.Database.Path = *dbOverride
	}

	roots, err := library.ResolveRoots(cfg.Media.Root, map[string]string{
		library.CategoryMovies: cfg.Media.Movies,
		library.CategoryTV:     cfg.Media.TV,
		library.CategoryAnime:  cfg.Media.Anime,
		library.CategoryVideos: cfg.Media.Videos,
	})
	if err != nil {
		log.Fatalf("media libraries: %v", err)
	}

	lib, err := library.Scan(roots)
	if err != nil {
		log.Fatalf("failed to scan media libraries: %v", err)
	}

	dbPath, err := filepath.Abs(cfg.Database.Path)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		log.Fatalf("create database directory: %v", err)
	}
	store, err := auth.Open(dbPath)
	if err != nil {
		log.Fatalf("open database %q: %v", dbPath, err)
	}
	defer store.Close()

	cacheDir := filepath.Join(filepath.Dir(dbPath), "remux-cache")
	s := server.New(lib, roots, cacheDir, store)
	log.Printf("Eiga listening on http://localhost%s", cfg.Server.Address)
	log.Printf("Libraries: movies=%d tv=%d anime=%d videos=%d", len(lib.Movies), len(lib.TV), len(lib.Anime), len(lib.Videos))
	log.Printf("SQLite database: %s", dbPath)
	log.Fatal(http.ListenAndServe(cfg.Server.Address, s))
}
