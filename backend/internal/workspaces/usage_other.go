//go:build !linux

package workspaces

import "os"

func usageAllocation(info os.FileInfo) (int64, bool, string) { return info.Size(), true, "" }
func usageDiskRoot(_ *os.Root) (uint64, uint64, bool)        { return 0, 0, false }
