//go:build !windows && !linux && !darwin && !freebsd && !netbsd

package meta

import (
	"os"
	"syscall"
)

func platformFields(info os.FileInfo) []Field {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return unixOwner(st)
	}
	return nil
}
