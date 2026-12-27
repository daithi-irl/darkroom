package library

import (
	"os"

	"golang.org/x/sys/unix"
)

// noCache asks macOS to bypass its memory cache, so that checking a copy
// reads the disk. It is only a hint, so errors are ignored.
func noCache(f *os.File) { unix.FcntlInt(f.Fd(), unix.F_NOCACHE, 1) }
