//go:build linux

package workspaces

import (
	"fmt"
	"os"
	"syscall"
)

func usageAllocation(info os.FileInfo) (int64, bool, string) {
	if s, ok := info.Sys().(*syscall.Stat_t); ok {
		return s.Blocks * 512, false, fmt.Sprintf("%d:%d", s.Dev, s.Ino)
	}
	return info.Size(), true, ""
}
func usageDisk(source string) (uint64, uint64, bool) {
	var s syscall.Statfs_t
	if syscall.Statfs(source, &s) != nil {
		return 0, 0, false
	}
	return s.Blocks * uint64(s.Bsize), s.Bavail * uint64(s.Bsize), true
}
