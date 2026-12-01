package media

import "time"

type MediaType string

const (
	TypeMovie   MediaType = "movie"
	TypeSeries  MediaType = "series"
	TypeSeason  MediaType = "season"
	TypeEpisode MediaType = "episode"
	TypeVideo   MediaType = "video"
	TypeFolder  MediaType = "folder"
)

// MediaItem represents a media file, series, season, or folder stored in SQLite.
type MediaItem struct {
	ID            string    `json:"id"`
	LibraryID     string    `json:"library_id"`
	ParentID      string    `json:"parent_id,omitempty"`
	Type          MediaType `json:"type"`
	Title         string    `json:"title"`
	RelativePath  string    `json:"relative_path"`
	FileSize      int64     `json:"file_size"`
	MTime         int64     `json:"mtime"`
	Duration      float64   `json:"duration,omitempty"`
	Year          int       `json:"year,omitempty"`
	SeasonNumber  int       `json:"season_number,omitempty"`
	EpisodeNumber int       `json:"episode_number,omitempty"`
	ArtworkPath   string    `json:"artwork_path,omitempty"`
	CreatedAt     time.Time `json:"created_at,omitempty"`
	UpdatedAt     time.Time `json:"updated_at,omitempty"`
}

// SubtitleInfo describes a discovered sidecar subtitle file for a media item.
type SubtitleInfo struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Label    string `json:"label"`
	Format   string `json:"format"` // "srt" or "vtt"
	RelPath  string `json:"-"`
}
