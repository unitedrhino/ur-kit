//go:build windows

// Package utils 磁盘用量检测的 Windows 实现，供 debug.go 的自动清理阈值判断使用。
// 生产环境统一运行在 Linux 上（见 debug_unix.go），本文件仅用于让调试日志工具能在
// Windows 本机开发环境下编译运行；未做真实磁盘用量统计，固定返回 0，即视为磁盘
// 空间充足，不触发调试日志自动清理。
package utils

// diskUsagePercentPlatform Windows 平台占位实现，始终返回 0（视为磁盘空间充足）。
func diskUsagePercentPlatform(target string) (float64, error) {
	return 0, nil
}
