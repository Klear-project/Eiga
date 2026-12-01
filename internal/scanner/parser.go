package scanner

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	movieParenYearRe   = regexp.MustCompile(`[\(\[]\s*((?:19|20)\d{2})\s*[\)\]]`)
	movieLooseYearRe   = regexp.MustCompile(`(?:^|[.\s_-])((?:19|20)\d{2})(?:[.\s_-]|$)`)
	episodeSxxExxRe    = regexp.MustCompile(`(?i)S(\d{1,3})[\s._-]*E(\d{1,4})(.*)$`)
	episodeNxNRe       = regexp.MustCompile(`(?i)(?:^|[^0-9])(\d{1,3})x(\d{1,4})(.*)$`)
	episodeOnlyERe     = regexp.MustCompile(`(?i)^E(\d{1,4})(.*)$`)
	episodeLeadingNum  = regexp.MustCompile(`^\s*(\d{1,4})(?:\s*[-._\s]\s*(.*))?$`)
	seasonDirRe        = regexp.MustCompile(`(?i)(?:^|/)Season[\s._-]*(\d{1,3})(?:$|/)`)
	seasonShortDirRe   = regexp.MustCompile(`(?i)(?:^|/)S(\d{1,3})(?:$|/)`)
)

// ParseMovie extracts a clean movie title and optional release year from filename and foldername.
func ParseMovie(filename, foldername string) (title string, year int) {
	stem := stripExtension(filepath.Base(filename))
	title, year = extractTitleYear(stem)

	if year == 0 && foldername != "" {
		folderTitle, folderYear := extractTitleYear(filepath.Base(foldername))
		year = folderYear
		if title == "" {
			title = folderTitle
		}
	}

	if title == "" {
		title = cleanTitle(stem)
	}
	return title, year
}

func extractTitleYear(raw string) (string, int) {
	if loc := movieParenYearRe.FindStringSubmatchIndex(raw); loc != nil {
		y, _ := strconv.Atoi(raw[loc[2]:loc[3]])
		prefix := strings.TrimSpace(raw[:loc[0]])
		if prefix == "" {
			prefix = strings.TrimSpace(raw[loc[1]:])
		}
		return cleanTitle(prefix), y
	}

	if loc := movieLooseYearRe.FindStringSubmatchIndex(raw); loc != nil {
		y, _ := strconv.Atoi(raw[loc[2]:loc[3]])
		prefix := strings.TrimSpace(raw[:loc[2]])
		if prefix == "" {
			prefix = strings.TrimSpace(raw[loc[3]:])
		}
		return cleanTitle(prefix), y
	}

	return cleanTitle(raw), 0
}

// ParseEpisode extracts season number, episode number, and optional episode title
// from a filename or relative path such as "Season 02/05 - Ozymandias.mkv".
func ParseEpisode(filename string) (season int, episode int, title string) {
	norm := strings.ReplaceAll(filename, "\\", "/")
	dir := path.Dir(norm)
	dirSeason := parseSeasonFromPath(dir)

	stem := stripExtension(path.Base(norm))

	if m := episodeSxxExxRe.FindStringSubmatch(stem); m != nil {
		season, _ = strconv.Atoi(m[1])
		episode, _ = strconv.Atoi(m[2])
		title = cleanEpisodeTitle(m[3])
		return season, episode, title
	}

	if m := episodeNxNRe.FindStringSubmatch(stem); m != nil {
		season, _ = strconv.Atoi(m[1])
		episode, _ = strconv.Atoi(m[2])
		title = cleanEpisodeTitle(m[3])
		return season, episode, title
	}

	if m := episodeOnlyERe.FindStringSubmatch(stem); m != nil {
		episode, _ = strconv.Atoi(m[1])
		season = dirSeason
		title = cleanEpisodeTitle(m[2])
		return season, episode, title
	}

	if m := episodeLeadingNum.FindStringSubmatch(stem); m != nil {
		episode, _ = strconv.Atoi(m[1])
		season = dirSeason
		title = cleanEpisodeTitle(m[2])
		return season, episode, title
	}

	return dirSeason, 0, cleanTitle(stem)
}

func parseSeasonFromPath(dir string) int {
	if dir == "" || dir == "." {
		return 0
	}
	if m := seasonDirRe.FindStringSubmatch(dir); m != nil {
		s, _ := strconv.Atoi(m[1])
		return s
	}
	if m := seasonShortDirRe.FindStringSubmatch(dir); m != nil {
		s, _ := strconv.Atoi(m[1])
		return s
	}
	return 0
}

// ParseSeasonNumber extracts a numeric season from a folder name like "Season 02" or "S2".
func ParseSeasonNumber(folderName string) int {
	if m := seasonDirRe.FindStringSubmatch("/" + folderName + "/"); m != nil {
		s, _ := strconv.Atoi(m[1])
		return s
	}
	if m := seasonShortDirRe.FindStringSubmatch("/" + folderName + "/"); m != nil {
		s, _ := strconv.Atoi(m[1])
		return s
	}
	return 0
}

func stripExtension(name string) string {
	ext := filepath.Ext(name)
	if ext == "" {
		return name
	}
	return strings.TrimSuffix(name, ext)
}

func cleanTitle(s string) string {
	if !strings.Contains(s, " ") && strings.Contains(s, ".") {
		s = strings.ReplaceAll(s, ".", " ")
	}
	if !strings.Contains(s, " ") && strings.Contains(s, "_") {
		s = strings.ReplaceAll(s, "_", " ")
	}
	return strings.Trim(s, " \t.-_")
}

func cleanEpisodeTitle(s string) string {
	s = strings.TrimLeft(s, " \t.-_")
	s = strings.TrimRight(s, " \t.-_")
	if s == "" {
		return ""
	}
	return cleanTitle(s)
}

// DiscoverArtwork scans dirPath for standard artwork files (poster, cover, backdrop, fanart)
// with jpg, jpeg, png, or webp extensions (case-insensitive) and returns the full path of the best match.
func DiscoverArtwork(dirPath string) string {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return ""
	}

	byLower := make(map[string]string, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		byLower[strings.ToLower(e.Name())] = e.Name()
	}

	names := []string{"poster", "cover", "backdrop", "fanart"}
	exts := []string{".jpg", ".jpeg", ".png", ".webp"}
	for _, base := range names {
		for _, ext := range exts {
			if actual, ok := byLower[base+ext]; ok {
				return filepath.Join(dirPath, actual)
			}
		}
	}
	return ""
}
