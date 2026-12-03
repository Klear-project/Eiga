package library

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const (
	CategoryMovies = "movies"
	CategoryTV     = "tv"
	CategoryAnime  = "anime"
	CategoryVideos = "videos"
)

var videoExt = map[string]bool{
	".mp4": true, ".m4v": true, ".webm": true, ".mkv": true,
	".mov": true, ".avi": true, ".ogv": true,
}

var (
	reSeasonEpisode = regexp.MustCompile(`(?i)(?:s\d+\s*e(\d+)|(?:^|[^a-z0-9])e(\d+)(?:[^a-z0-9]|$)|\d+x(\d+))`)
	reShortSeason   = regexp.MustCompile(`(?i)^s(\d+)$`)
)

type Library struct {
	Movies []Item `json:"movies"`
	TV     []Item `json:"tv"`
	Anime  []Item `json:"anime"`
	Videos []Item `json:"videos"`
}

type Item struct {
	ID       string    `json:"id"`
	Category string    `json:"category"`
	Title    string    `json:"title"`
	Poster   string    `json:"poster,omitempty"`
	Backdrop string    `json:"backdrop,omitempty"`
	Seasons  []Season  `json:"seasons,omitempty"`
	Movies   []Media   `json:"movies,omitempty"`
	OVA      []Media   `json:"ova,omitempty"`
	Specials []Special `json:"specials,omitempty"`
	Videos   []Media   `json:"videos,omitempty"`
}

type Season struct {
	Number   int     `json:"number"`
	Episodes []Media `json:"episodes"`
}

type Media struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Number    int        `json:"number"`
	Path      string     `json:"path"`
	Subtitles []Subtitle `json:"subtitles,omitempty"`
}

type Subtitle struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Label    string `json:"label"`
	Format   string `json:"format"`
	Path     string `json:"path"`
}

type Special struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Poster   string  `json:"poster,omitempty"`
	Backdrop string  `json:"backdrop,omitempty"`
	Episodes []Media `json:"episodes"`
}

// ResolveRoots determines the active category root directories from an optional
// shared mediaRoot (containing Movies/, TV Shows/, Anime/, Videos/) and explicit
// per-category path overrides.
func ResolveRoots(mediaRoot string, overrides map[string]string) (map[string]string, error) {
	roots := make(map[string]string)
	hasRoot := false

	if strings.TrimSpace(mediaRoot) != "" {
		absRoot, err := filepath.Abs(mediaRoot)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(absRoot); err == nil && info.IsDir() {
			hasRoot = true
			entries, err := os.ReadDir(absRoot)
			if err != nil {
				return nil, err
			}
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				if cat, ok := matchCategoryDir(e.Name()); ok {
					if _, exists := roots[cat]; !exists {
						roots[cat] = filepath.Join(absRoot, e.Name())
					}
				}
			}
		} else if err != nil && !os.IsNotExist(err) {
			return nil, err
		} else if err == nil && !info.IsDir() {
			return nil, errors.New("media root is not a directory")
		}
	}

	for _, cat := range []string{CategoryMovies, CategoryTV, CategoryAnime, CategoryVideos} {
		p := strings.TrimSpace(overrides[cat])
		if p == "" {
			continue
		}
		absPath, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(absPath)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New(cat + " path is not a directory")
		}
		roots[cat] = absPath
	}

	_ = hasRoot
	return roots, nil
}

func matchCategoryDir(name string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "movies", "movie":
		return CategoryMovies, true
	case "tv shows", "tv", "shows", "series":
		return CategoryTV, true
	case "anime":
		return CategoryAnime, true
	case "videos", "video", "general":
		return CategoryVideos, true
	default:
		return "", false
	}
}

func Scan(roots map[string]string) (Library, error) {
	return ScanWithCache(roots, "")
}

// ScanWithCache scans all configured category roots and also attaches cached
// subtitles from subCacheDir when present.
func ScanWithCache(roots map[string]string, subCacheDir string) (Library, error) {
	lib := Library{
		Movies: []Item{},
		TV:     []Item{},
		Anime:  []Item{},
		Videos: []Item{},
	}

	if dir := roots[CategoryMovies]; dir != "" {
		items, err := scanCollection(dir, CategoryMovies, false, subCacheDir)
		if err != nil {
			return Library{}, err
		}
		lib.Movies = items
	}
	if dir := roots[CategoryTV]; dir != "" {
		items, err := scanSeries(dir, CategoryTV, subCacheDir)
		if err != nil {
			return Library{}, err
		}
		lib.TV = items
	}
	if dir := roots[CategoryAnime]; dir != "" {
		items, err := scanSeries(dir, CategoryAnime, subCacheDir)
		if err != nil {
			return Library{}, err
		}
		lib.Anime = items
	}
	if dir := roots[CategoryVideos]; dir != "" {
		items, err := scanCollection(dir, CategoryVideos, true, subCacheDir)
		if err != nil {
			return Library{}, err
		}
		lib.Videos = items
	}

	return lib, nil
}

func (l Library) AllItems() []Item {
	out := make([]Item, 0, len(l.Movies)+len(l.TV)+len(l.Anime)+len(l.Videos))
	out = append(out, l.Movies...)
	out = append(out, l.TV...)
	out = append(out, l.Anime...)
	out = append(out, l.Videos...)
	return out
}

func scanCollection(root, category string, recursiveSubdirs bool, subCacheDir string) ([]Item, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}

	var out []Item
	for _, e := range entries {
		if e.IsDir() {
			dir := filepath.Join(root, e.Name())
			var videos []Media
			if recursiveSubdirs {
				videos = scanMediaRecursive(dir, root, category, subCacheDir)
			} else {
				videos = scanMedia(dir, root, category, subCacheDir)
			}
			if len(videos) == 0 {
				continue
			}
			out = append(out, Item{
				ID:       category + "/" + e.Name(),
				Category: category,
				Title:    e.Name(),
				Poster:   artwork(dir, "poster", root, category),
				Backdrop: artwork(dir, "backdrop", root, category),
				Videos:   videos,
			})
			continue
		}

		ext := strings.ToLower(filepath.Ext(e.Name()))
		if !videoExt[ext] {
			continue
		}
		fullPath := filepath.Join(root, e.Name())
		title := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		rel := category + "/" + e.Name()
		poster := artwork(root, title, root, category)
		if poster == "" {
			poster = artwork(root, title+"-poster", root, category)
		}
		backdrop := artwork(root, title+"-backdrop", root, category)

		out = append(out, Item{
			ID:       rel,
			Category: category,
			Title:    title,
			Poster:   poster,
			Backdrop: backdrop,
			Videos: []Media{{
				ID:        rel,
				Title:     title,
				Number:    1,
				Path:      rel,
				Subtitles: discoverSubtitles(fullPath, root, category, rel, subCacheDir),
			}},
		})
	}

	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out, nil
}

func scanSeries(root, category, subCacheDir string) ([]Item, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}

	var out []Item
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}

		showDir := filepath.Join(root, e.Name())
		item := Item{
			ID:       category + "/" + e.Name(),
			Category: category,
			Title:    e.Name(),
			Poster:   artwork(showDir, "poster", root, category),
			Backdrop: artwork(showDir, "backdrop", root, category),
			Seasons:  []Season{},
			Movies:   []Media{},
			OVA:      []Media{},
			Specials: []Special{},
		}

		children, err := os.ReadDir(showDir)
		if err != nil {
			return nil, err
		}
		seasonMap := make(map[int][]Media)
		for _, c := range children {
			if !c.IsDir() {
				continue
			}
			dir := filepath.Join(showDir, c.Name())
			switch strings.ToLower(c.Name()) {
			case "movies":
				item.Movies = scanMedia(dir, root, category, subCacheDir)
			case "ova":
				item.OVA = scanMedia(dir, root, category, subCacheDir)
			case "specials":
				item.Specials = scanSpecials(dir, root, category, subCacheDir)
			default:
				if n, ok := seasonNumber(c.Name()); ok {
					seasonMap[n] = append(seasonMap[n], scanMedia(dir, root, category, subCacheDir)...)
				}
			}
		}

		if direct := scanMedia(showDir, root, category, subCacheDir); len(direct) > 0 {
			seasonMap[1] = append(seasonMap[1], direct...)
		}

		for n, eps := range seasonMap {
			sortAndNumberMedia(eps)
			item.Seasons = append(item.Seasons, Season{Number: n, Episodes: eps})
		}
		sort.Slice(item.Seasons, func(i, j int) bool { return item.Seasons[i].Number < item.Seasons[j].Number })
		out = append(out, item)
	}

	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out, nil
}

func artwork(dir, base, root, category string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	want := strings.ToLower(base)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
			continue
		}
		if strings.ToLower(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))) != want {
			continue
		}
		path := filepath.Join(dir, e.Name())
		rel, err := filepath.Rel(root, path)
		if err == nil {
			return category + "/" + filepath.ToSlash(rel)
		}
	}
	return ""
}

func seasonNumber(name string) (int, bool) {
	trimmed := strings.TrimSpace(name)
	if m := reShortSeason.FindStringSubmatch(trimmed); len(m) == 2 {
		n, err := strconv.Atoi(m[1])
		return n, err == nil
	}
	f := strings.Fields(strings.ToLower(trimmed))
	if len(f) != 2 || f[0] != "season" {
		return 0, false
	}
	n, err := strconv.Atoi(f[1])
	return n, err == nil
}

func scanSpecials(dir, root, category, subCacheDir string) []Special {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var out []Special
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		specialDir := filepath.Join(dir, e.Name())
		relDir, err := filepath.Rel(root, specialDir)
		if err != nil {
			continue
		}

		out = append(out, Special{
			ID:       category + "/" + filepath.ToSlash(relDir),
			Title:    e.Name(),
			Poster:   artwork(specialDir, "poster", root, category),
			Backdrop: artwork(specialDir, "backdrop", root, category),
			Episodes: scanMedia(specialDir, root, category, subCacheDir),
		})
	}

	direct := scanMedia(dir, root, category, subCacheDir)
	if len(direct) > 0 {
		title := direct[0].Title
		if len(direct) > 1 {
			title = filepath.Base(dir)
		}
		relDir, err := filepath.Rel(root, dir)
		if err == nil {
			out = append(out, Special{
				ID:       category + "/" + filepath.ToSlash(relDir),
				Title:    title,
				Poster:   artwork(dir, "poster", root, category),
				Backdrop: artwork(dir, "backdrop", root, category),
				Episodes: direct,
			})
		}
	}

	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out
}

func scanMedia(dir, root, category, subCacheDir string) []Media {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Media
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if !videoExt[ext] {
			continue
		}
		fullPath := filepath.Join(dir, e.Name())
		rel, err := filepath.Rel(root, fullPath)
		if err != nil {
			continue
		}
		mediaPath := category + "/" + filepath.ToSlash(rel)
		title := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		out = append(out, Media{
			ID:        mediaPath,
			Title:     title,
			Path:      mediaPath,
			Subtitles: discoverSubtitles(fullPath, root, category, mediaPath, subCacheDir),
		})
	}
	sortAndNumberMedia(out)
	return out
}

func scanMediaRecursive(dir, root, category, subCacheDir string) []Media {
	var out []Media
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if !videoExt[ext] {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		mediaPath := category + "/" + filepath.ToSlash(rel)
		title := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
		out = append(out, Media{
			ID:        mediaPath,
			Title:     title,
			Path:      mediaPath,
			Subtitles: discoverSubtitles(path, root, category, mediaPath, subCacheDir),
		})
		return nil
	})
	sortAndNumberMedia(out)
	return out
}

func sortAndNumberMedia(items []Media) {
	sort.Slice(items, func(i, j int) bool { return mediaLess(items[i], items[j]) })
	for i := range items {
		if n, ok := episodeNumber(items[i].Title); ok && n > 0 {
			items[i].Number = n
		} else {
			items[i].Number = i + 1
		}
	}
}

func mediaLess(a, b Media) bool {
	an, aok := episodeNumber(a.Title)
	bn, bok := episodeNumber(b.Title)
	if aok && bok && an != bn {
		return an < bn
	}
	if aok != bok {
		return aok
	}
	return strings.ToLower(a.Title) < strings.ToLower(b.Title)
}

func episodeNumber(s string) (int, bool) {
	if m := reSeasonEpisode.FindStringSubmatch(s); len(m) == 4 {
		for _, g := range m[1:] {
			if g != "" {
				n, err := strconv.Atoi(g)
				return n, err == nil
			}
		}
	}
	return firstNumber(s)
}

func firstNumber(s string) (int, bool) {
	start := -1
	for i, r := range s {
		if unicode.IsDigit(r) {
			start = i
			break
		}
	}
	if start < 0 {
		return 0, false
	}
	end := start
	for i, r := range s[start:] {
		if !unicode.IsDigit(r) {
			end = start + i
			break
		}
		end = start + i + len(string(r))
	}
	n, err := strconv.Atoi(s[start:end])
	return n, err == nil
}
