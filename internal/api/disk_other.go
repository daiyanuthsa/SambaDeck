//go:build !linux

package api

func listMountDiskUsage(_ string) []DiskUsage {
	return []DiskUsage{}
}
