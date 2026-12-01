//go:build windows

package streaming

import (
	"os"
	"syscall"
	"time"
)

func fileAccessTime(fi os.FileInfo) time.Time {
	if attr, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok && attr != nil {
		atime := time.Unix(0, attr.LastAccessTime.Nanoseconds())
		if !atime.IsZero() {
			return atime
		}
	}
	return fi.ModTime()
}
