//go:build !windows

package shell

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

func freeSpace(dir string) (int64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), true
}

func hiddenEntry(fs.DirEntry) bool { return false } // names with a dot are left out everywhere

// plainError explains an error in the language of the user.
func plainError(t *Text, err error) string {
	switch {
	case errors.Is(err, errMemory):
		return t.MemoryFull
	case errors.Is(err, errStopped):
		return t.FileStopped
	case errors.Is(err, ErrNotCDR):
		return t.NotCDR
	case errors.Is(err, os.ErrNotExist):
		return t.NotFound
	case errors.Is(err, syscall.ENOSPC):
		return t.DiskFull
	}
	return noteIn(t, err.Error())
}
