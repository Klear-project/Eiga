package library

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var langLabels = map[string]string{
	"en":  "English",
	"eng": "English",
	"ja":  "Japanese",
	"jp":  "Japanese",
	"jpn": "Japanese",
	"es":  "Spanish",
	"spa": "Spanish",
	"fr":  "French",
	"fre": "French",
	"fra": "French",
	"de":  "German",
	"ger": "German",
	"deu": "German",
	"zh":  "Chinese",
	"chi": "Chinese",
	"zho": "Chinese",
	"ko":  "Korean",
	"kor": "Korean",
	"pt":  "Portuguese",
	"por": "Portuguese",
	"it":  "Italian",
	"ita": "Italian",
	"ru":  "Russian",
	"rus": "Russian",
	"ar":  "Arabic",
	"ara": "Arabic",
	"hi":  "Hindi",
	"hin": "Hindi",
	"und": "Default",
}

// MediaHash returns a stable hex key for a media path (used for fallback subtitle cache).
func MediaHash(mediaPath string) string {
	sum := sha256.Sum256([]byte(mediaPath))
	return hex.EncodeToString(sum[:])[:24]
}

// discoverSubtitles searches videoPath's directory and optional subCacheDir/<hash>
// for sidecar .srt and .vtt files matching <stem>.<lang>.(srt|vtt) or <stem>.(srt|vtt).
func discoverSubtitles(videoPath, root, category, mediaPath, subCacheDir string) []Subtitle {
	base := filepath.Base(videoPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))

	var subs []Subtitle
	seen := make(map[string]bool)

	scanDir := func(dir string, pathBuilder func(fileName string) (string, bool)) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			lang, format, ok := matchSubtitleFile(stem, name)
			if !ok {
				continue
			}
			subPath, ok := pathBuilder(name)
			if !ok || seen[subPath] {
				continue
			}
			seen[subPath] = true
			sum := sha256.Sum256([]byte(subPath))
			subs = append(subs, Subtitle{
				ID:       hex.EncodeToString(sum[:])[:12],
				Language: strings.ToLower(lang),
				Label:    formatLangLabel(lang),
				Format:   format,
				Path:     subPath,
			})
		}
	}

	dir := filepath.Dir(videoPath)
	scanDir(dir, func(name string) (string, bool) {
		rel, err := filepath.Rel(root, filepath.Join(dir, name))
		if err != nil {
			return "", false
		}
		return category + "/" + filepath.ToSlash(rel), true
	})

	if subCacheDir != "" && mediaPath != "" {
		hash := MediaHash(mediaPath)
		cacheSubDir := filepath.Join(subCacheDir, hash)
		scanDir(cacheSubDir, func(name string) (string, bool) {
			return "subcache/" + hash + "/" + name, true
		})
	}

	sort.Slice(subs, func(i, j int) bool {
		return subs[i].Path < subs[j].Path
	})
	return subs
}

func matchSubtitleFile(videoStem, fileName string) (lang, format string, ok bool) {
	ext := strings.ToLower(filepath.Ext(fileName))
	if ext != ".srt" && ext != ".vtt" {
		return "", "", false
	}

	stemLower := strings.ToLower(videoStem)
	nameNoExt := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	nameNoExtLower := strings.ToLower(nameNoExt)

	switch {
	case nameNoExtLower == stemLower:
		lang = "und"
	case strings.HasPrefix(nameNoExtLower, stemLower+"."):
		lang = nameNoExt[len(videoStem)+1:]
	default:
		return "", "", false
	}

	if lang == "" {
		lang = "und"
	}
	return lang, strings.TrimPrefix(ext, "."), true
}

func formatLangLabel(lang string) string {
	lower := strings.ToLower(strings.TrimSpace(lang))
	if label, ok := langLabels[lower]; ok {
		return label
	}
	return lang
}

// SaveSubtitle writes downloaded subtitle bytes beside videoAbsPath as
// <stem>.<lang>.<format>, falling back to subCacheDir/<MediaHash(mediaPath)>/
// when the media directory is not writable.
func SaveSubtitle(videoAbsPath, mediaPath, subCacheDir, lang, format string, data []byte) (Subtitle, bool, error) {
	if len(data) == 0 {
		return Subtitle{}, false, errors.New("subtitle data is empty")
	}

	cleanFormat := strings.ToLower(strings.TrimSpace(format))
	if cleanFormat != "vtt" {
		cleanFormat = "srt"
	}

	cleanLang := sanitizeLangTag(lang)
	base := filepath.Base(videoAbsPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))

	var fileName string
	if cleanLang == "und" {
		fileName = stem + "." + cleanFormat
	} else {
		fileName = stem + "." + cleanLang + "." + cleanFormat
	}

	sidecarTarget := filepath.Join(filepath.Dir(videoAbsPath), fileName)
	if err := writeFileAtomic(sidecarTarget, data); err == nil {
		// Derive category/<rel> path from mediaPath's directory.
		mediaDirSlash := filepath.ToSlash(filepath.Dir(mediaPath))
		subPath := mediaDirSlash + "/" + fileName
		if mediaDirSlash == "." {
			subPath = fileName
		}
		sum := sha256.Sum256([]byte(subPath))
		return Subtitle{
			ID:       hex.EncodeToString(sum[:])[:12],
			Language: cleanLang,
			Label:    formatLangLabel(cleanLang),
			Format:   cleanFormat,
			Path:     subPath,
		}, false, nil
	} else if subCacheDir == "" {
		return Subtitle{}, false, err
	}

	hash := MediaHash(mediaPath)
	cacheDir := filepath.Join(subCacheDir, hash)
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		return Subtitle{}, false, err
	}
	cacheTarget := filepath.Join(cacheDir, fileName)
	if err := writeFileAtomic(cacheTarget, data); err != nil {
		return Subtitle{}, false, err
	}

	subPath := "subcache/" + hash + "/" + fileName
	sum := sha256.Sum256([]byte(subPath))
	return Subtitle{
		ID:       hex.EncodeToString(sum[:])[:12],
		Language: cleanLang,
		Label:    formatLangLabel(cleanLang),
		Format:   cleanFormat,
		Path:     subPath,
	}, true, nil
}

func writeFileAtomic(target string, data []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".eiga-sub-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, 0644); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func sanitizeLangTag(lang string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(lang)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	s := b.String()
	if s == "" {
		return "und"
	}
	return s
}
