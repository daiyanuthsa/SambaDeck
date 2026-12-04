//go:build linux

package api

import (
	"os"
	"path/filepath"
	"syscall"
)

func listMountDiskUsage(root string) []DiskUsage {
	entries, err := os.ReadDir(root)
	if err != nil {
		return []DiskUsage{}
	}

	var result []DiskUsage
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		mountPath := filepath.Join(root, entry.Name())
		var stat syscall.Statfs_t
		if err := syscall.Statfs(mountPath, &stat); err != nil {
			continue
		}
		total := stat.Blocks * uint64(stat.Bsize)
		free := stat.Bavail * uint64(stat.Bsize)
		used := total - free
		result = append(result, DiskUsage{
			Path:       mountPath,
			TotalBytes: total,
			UsedBytes:  used,
			FreeBytes:  free,
		})
	}
	return result
}
