/*
AI 调试日志工具 - 输出 JSON Lines 格式日志，便于 Claude 快速验证代码运行结果。

环境变量:
  - AI_DEBUG: 设置为 "true" 或 "1" 启用调试日志
  - AI_DEBUG_LOG_FILE: 日志文件路径（默认 .debug.log）

使用示例:

	// 格式化输出
	utils.DebugLog("mqtt.auth", "设备认证 productID=%s", productID)

	// 结构化数据
	utils.DebugLogData("device.down", "下行指令", map[string]any{"topic": topic})

	// 带 ctx 版本（支持 trace/span 串联，排查链路问题时优先使用）
	utils.DebugLogCtx(ctx, "api.request", "处理请求 path=%s", path)

日志过滤 (jq):

	cat .debug.log | jq .                                    # 查看所有日志
	cat .debug.log | jq 'select(.code=="mqtt.auth")'         # 按 code 精确过滤
	cat .debug.log | jq 'select(.code | startswith("mqtt"))' # 按 code 前缀过滤
	cat .debug.log | jq 'select(.caller | contains("dmsvr"))'# 按调用位置过滤
	cat .debug.log | jq 'select(.trace=="884c0fd9...")'      # 按链路追踪 ID 过滤
	cat .debug.log | jq '{code, msg, data}'                  # 只提取特定字段

常用 code 分类: mqtt.*, nats.*, device.*, rpc.*, db.*, api.*
*/
package utils

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"go.opentelemetry.io/otel/trace"
)

// debugEntry AI 调试日志条目
type debugEntry struct {
	Ts     string         `json:"ts"`
	Code   string         `json:"code"`
	Caller string         `json:"caller"`
	Trace  string         `json:"trace,omitempty"`
	Span   string         `json:"span,omitempty"`
	Msg    string         `json:"msg"`
	Data   map[string]any `json:"data,omitempty"`
}

var (
	debugFile            *os.File
	debugPath            string
	debugOnce            sync.Once
	debugMu              sync.Mutex
	debugLastHealthCheck time.Time
	debugLastWritable    = true

	debugNowFunc       = time.Now
	debugDiskUsageFunc = diskUsagePercent
)

// initDebugLog 初始化调试日志文件。
// 调用方必须已持有 debugMu；debugOnce 与 EnableDebugLogForTest 的重置互斥，
// 避免测试重置 Once 时与异步日志 goroutine 的 Once.Do 产生数据竞争。
func initDebugLogLocked() {
	debugOnce.Do(func() {
		env := os.Getenv("AI_DEBUG")
		if env != "true" && env != "1" {
			return
		}

		path := os.Getenv("AI_DEBUG_LOG_FILE")
		if path == "" {
			path = ".debug.log"
		}
		debugPath = path

		dir := filepath.Dir(path)
		if dir != "" && dir != "." {
			os.MkdirAll(dir, 0755)
		}

		f, _ := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|os.O_APPEND, 0644)
		debugFile = f
	})
}

// initDebugLog 供外部与历史测试调用的持锁包装。
func initDebugLog() {
	debugMu.Lock()
	defer debugMu.Unlock()
	initDebugLogLocked()
}

// debugCaller 获取调用位置
func debugCaller() string {
	pcs := [13]uintptr{}
	length := runtime.Callers(4, pcs[:])
	frames := runtime.CallersFrames(pcs[:length])
	frame, _ := frames.Next()
	return prettyCaller(frame.File, frame.Line)
}

func writeDebugLog(code, msg string, data map[string]any) {
	writeDebugLogCtx(context.Background(), code, msg, data)
}

func writeDebugLogCtx(ctx context.Context, code, msg string, data map[string]any) {
	// initDebugLog 与 debugFile 读取均在 debugMu 内，和 EnableDebugLogForTest
	// 的重置互斥，避免测试重置时与异步日志 goroutine 数据竞争。
	debugMu.Lock()
	initDebugLogLocked()
	if debugFile == nil {
		debugMu.Unlock()
		return
	}

	spanCtx := trace.SpanContextFromContext(ctx)
	var traceID, spanID string
	if spanCtx.HasTraceID() {
		traceID = spanCtx.TraceID().String()
		spanID = spanCtx.SpanID().String()
	}

	entry := debugEntry{
		Ts:     time.Now().Format("15:04:05.000"),
		Code:   code,
		Caller: debugCaller(),
		Trace:  traceID,
		Span:   spanID,
		Msg:    msg,
		Data:   data,
	}
	line, _ := json.Marshal(entry)
	if !prepareDebugWriteLocked() {
		debugMu.Unlock()
		return
	}
	debugFile.Write(line)
	debugFile.WriteString("\n")
	debugMu.Unlock()
}

func prepareDebugWriteLocked() bool {
	now := debugNowFunc()
	if !debugLastHealthCheck.IsZero() && now.Sub(debugLastHealthCheck) < time.Minute {
		return debugLastWritable
	}
	debugLastHealthCheck = now

	threshold := getDebugDiskCleanThresholdPercent()
	usage, err := debugDiskUsageFunc(debugPath)
	if err != nil {
		debugLastWritable = true
		return true
	}
	if usage <= threshold {
		debugLastWritable = true
		return true
	}

	if err := clearDebugLogLocked(); err != nil {
		log.Printf("debug log auto-clean failed path=%s usage=%.2f%% err=%v", debugPath, usage, err)
		debugLastWritable = false
		return false
	}
	log.Printf("debug log auto-clean triggered path=%s usage=%.2f%% threshold=%.2f%%", debugPath, usage, threshold)

	usage, err = debugDiskUsageFunc(debugPath)
	if err != nil {
		debugLastWritable = true
		return true
	}
	debugLastWritable = usage <= threshold
	if !debugLastWritable {
		log.Printf("debug log auto-clean skipped current write path=%s usage=%.2f%% threshold=%.2f%%", debugPath, usage, threshold)
	}
	return debugLastWritable
}

func clearDebugLogLocked() error {
	if debugFile == nil {
		return nil
	}
	if err := debugFile.Truncate(0); err != nil {
		return err
	}
	_, err := debugFile.Seek(0, 0)
	return err
}

func getDebugDiskCleanThresholdPercent() float64 {
	const defaultThreshold = 90
	v := os.Getenv("AI_DEBUG_DISK_CLEAN_THRESHOLD_PERCENT")
	if v == "" {
		return defaultThreshold
	}
	parsed, err := strconv.ParseFloat(v, 64)
	if err != nil || parsed <= 0 || parsed >= 100 {
		return defaultThreshold
	}
	return parsed
}

// diskUsagePercent 返回 path 所在磁盘的已用空间百分比。
// 具体系统调用因平台而异，实现见 debug_unix.go / debug_windows.go。
func diskUsagePercent(path string) (float64, error) {
	if path == "" {
		path = "."
	}
	target := path
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		target = filepath.Dir(path)
	}
	return diskUsagePercentPlatform(target)
}

// DebugLog 格式化输出（无 ctx）
func DebugLog(code string, format string, a ...any) {
	writeDebugLog(code, fmt.Sprintf(format, a...), nil)
}

// DebugLogCtx 格式化输出（带 ctx，支持链路追踪）
func DebugLogCtx(ctx context.Context, code string, format string, a ...any) {
	writeDebugLogCtx(ctx, code, fmt.Sprintf(format, a...), nil)
}

// DebugLogData 结构化数据输出
func DebugLogData(code string, msg string, data map[string]any) {
	writeDebugLog(code, msg, data)
}

// DebugLogDataCtx 结构化数据输出（带 ctx）
func DebugLogDataCtx(ctx context.Context, code string, msg string, data map[string]any) {
	writeDebugLogCtx(ctx, code, msg, data)
}

// DebugLogMsg 简单消息输出
func DebugLogMsg(code string, msg string) {
	writeDebugLog(code, msg, nil)
}

// DebugLogMsgCtx 简单消息输出（带 ctx）
func DebugLogMsgCtx(ctx context.Context, code string, msg string) {
	writeDebugLogCtx(ctx, code, msg, nil)
}

// EnableDebugLogForTest 重置调试日志状态并指向指定文件。
// 仅供测试使用，默认仍检查真实磁盘；返回的 cleanup 必须在测试结束时调用。
func EnableDebugLogForTest(path string) func() {
	return EnableDebugLogForTestWithDiskUsage(path, nil)
}

// EnableDebugLogForTestWithDiskUsage 为非磁盘合同测试显式注入磁盘采样源。
// path 为独立日志文件，diskUsage 返回该文件所在磁盘使用百分比及采样错误；nil 保留真实采样。
// 采样仍通过原90%清理策略，设置及 cleanup 与原写入互斥；cleanup 恢复真实源，不支持并行或嵌套测试配置。
func EnableDebugLogForTestWithDiskUsage(path string, diskUsage func(string) (float64, error)) func() {
	debugMu.Lock()
	if debugFile != nil {
		_ = debugFile.Close()
	}
	debugOnce = sync.Once{}
	debugFile = nil
	debugPath = ""
	debugLastHealthCheck = time.Time{}
	debugLastWritable = true
	debugNowFunc = time.Now
	debugDiskUsageFunc = diskUsagePercent
	if diskUsage != nil {
		debugDiskUsageFunc = diskUsage
	}
	debugMu.Unlock()

	if path != "" {
		_ = os.Setenv("AI_DEBUG", "true")
		_ = os.Setenv("AI_DEBUG_LOG_FILE", path)
		_ = os.Setenv("AI_DEBUG_DISK_CLEAN_THRESHOLD_PERCENT", "90")
	}

	return func() {
		debugMu.Lock()
		if debugFile != nil {
			_ = debugFile.Close()
		}
		debugOnce = sync.Once{}
		debugFile = nil
		debugPath = ""
		debugLastHealthCheck = time.Time{}
		debugLastWritable = true
		debugNowFunc = time.Now
		debugDiskUsageFunc = diskUsagePercent
		debugMu.Unlock()
		_ = os.Unsetenv("AI_DEBUG")
		_ = os.Unsetenv("AI_DEBUG_LOG_FILE")
		_ = os.Unsetenv("AI_DEBUG_DISK_CLEAN_THRESHOLD_PERCENT")
	}
}
