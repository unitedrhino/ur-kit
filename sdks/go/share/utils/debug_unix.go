//go:build !windows

// Package utils 磁盘用量检测的 Unix（Linux/macOS）实现，供 debug.go 的自动清理阈值判断使用。
package utils

import "syscall"

// diskUsagePercentPlatform 通过 syscall.Statfs 计算 target 所在磁盘的已用空间百分比。
// 生产环境统一运行在 Linux 上，此实现是线上实际生效的路径。
func diskUsagePercentPlatform(target string) (float64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(target, &stat); err != nil {
		return 0, err
	}
	if stat.Blocks == 0 {
		return 0, nil
	}
	used := stat.Blocks - stat.Bavail
	return float64(used) * 100 / float64(stat.Blocks), nil
}
