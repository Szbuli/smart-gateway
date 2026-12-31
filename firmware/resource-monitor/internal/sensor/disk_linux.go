package sensor

import "golang.org/x/sys/unix"

func diskUsage(path string) (float64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return usedPercent(stat.Blocks, stat.Bfree, stat.Bavail), nil
}
