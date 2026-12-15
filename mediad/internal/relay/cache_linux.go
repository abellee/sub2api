package relay

import (
	"os"

	"golang.org/x/sys/unix"
)

// A hint only. A transport may close a request body concurrently with its
// caller, so hold the descriptor through Control, never across Close.
func discardFileCache(f *os.File, size int64) {
	if size < 1<<20 {
		return
	}
	if conn, err := f.SyscallConn(); err == nil {
		_ = conn.Control(func(fd uintptr) { _ = unix.Fadvise(int(fd), 0, 0, unix.FADV_DONTNEED) })
	}
}
