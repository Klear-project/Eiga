package scanner

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Klear-project/Eiga/internal/media"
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

// DiscoverSubtitles searches the video's parent directory for sidecar .srt and .vtt
// files matching <stem>.<lang>.(srt|vtt) or <stem>.(srt|vtt).
func DiscoverSubtitles(videoPath string) []media.SubtitleInfo {
	dir := filepath.Dir(videoPath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	base := filepath.Base(videoPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	stemLower := strings.ToLower(stem)

	var subs []media.SubtitleInfo
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".srt" && ext != ".vtt" {
			continue
		}

		nameNoExt := strings.TrimSuffix(name, filepath.Ext(name))
		nameNoExtLower := strings.ToLower(nameNoExt)

		var lang string
		switch {
		case nameNoExtLower == stemLower:
			lang = "und"
		case strings.HasPrefix(nameNoExtLower, stemLower+"."):
			lang = nameNoExt[len(stem)+1:]
		default:
			continue
		}

		if lang == "" {
			lang = "und"
		}
		label := formatLangLabel(lang)
		sum := sha256.Sum256([]byte(name))
		subs = append(subs, media.SubtitleInfo{
			ID:       hex.EncodeToString(sum[:])[:12],
			Language: strings.ToLower(lang),
			Label:    label,
			Format:   strings.TrimPrefix(ext, "."),
			RelPath:  name,
		})
	}

	sort.Slice(subs, func(i, j int) bool {
		return subs[i].RelPath < subs[j].RelPath
	})
	return subs
}

func formatLangLabel(lang string) string {
	lower := strings.ToLower(strings.TrimSpace(lang))
	if label, ok := langLabels[lower]; ok {
		return label
	}
	return lang
}
