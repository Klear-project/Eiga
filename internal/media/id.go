package media

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strings"
)

// NormalizeRelPath converts backslashes to forward slashes, cleans redundant
// segments, and strips leading slashes so paths produce identical IDs across OSes.
func NormalizeRelPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = path.Clean(p)
	p = strings.TrimPrefix(p, "/")
	if p == "." {
		return ""
	}
	return p
}

// GenerateMediaID returns a deterministic 16-character hex ID derived from
// libraryID and the normalized relative path.
func GenerateMediaID(libraryID, relPath string) string {
	norm := NormalizeRelPath(relPath)
	sum := sha256.Sum256([]byte(libraryID + "/" + norm))
	return hex.EncodeToString(sum[:])[:16]
}
