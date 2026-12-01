//go:build !linux && !darwin && !freebsd && !windows

package streaming

import (
	"os"
	"time"
)

func fileAccessTime(fi os.FileInfo) time.Time {
	return fi.ModTime()
}
