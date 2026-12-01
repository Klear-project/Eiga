//go:build darwin || freebsd

package streaming

import (
	"os"
	"syscall"
	"time"
)

func fileAccessTime(fi os.FileInfo) time.Time {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st != nil {
		atime := time.Unix(int64(st.Atimespec.Sec), int64(st.Atimespec.Nsec))
		if !atime.IsZero() {
			return atime
		}
	}
	return fi.ModTime()
}
