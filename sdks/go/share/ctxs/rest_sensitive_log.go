// 本文件为协议配置、设备附件、面板和分享凭证路由在原 REST 链外附加可信日志标记；仅在启动时装配
// 选择性 Writer，不替换鉴权、限流、超时、恢复、CORS 或业务处理器。
package ctxs

import (
	"context"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/router"
)

// deviceContentLogKey 区分内部请求上下文，不能由 HTTP 字段创建。
type deviceContentLogKey struct{}

// deviceContentLogMark 是 Writer 可识别的私有非零标记，不接受字符串或布尔仿造。
type deviceContentLogMark struct{ trusted bool }

// deviceContentLogToken 只由精确路由的外层 Router 注入，不作为日志字段落盘。
var deviceContentLogToken = &deviceContentLogMark{trusted: true}

// deviceContentWriterMu 串行化启动装配；请求阶段不交换进程 Writer。
var deviceContentWriterMu sync.Mutex

// deviceContentLogField 是内部字段名；字段值仍须匹配私有标记指针。
const deviceContentLogField = "urDeviceContentPrivateLog"

// deviceContentSafeLog 是敏感请求唯一可落盘的固定正文，不包含输入、输出或异常。
const deviceContentSafeLog = "[HTTP] device content request log redacted"

// deviceContentDurationPattern 仅接受 go-zero ReprOfDuration 的有限毫秒格式。
var deviceContentDurationPattern = regexp.MustCompile(`^[0-9]{1,13}\.[0-9]ms$`)

// WithDeviceContentSafeLogs 在 go-zero 完成首次日志 SetUp 后装配脱敏 Writer 和原生 Router。
// 仅供 REST 启动创建点调用；后续 RPC/REST SetUp 按框架合同不替换首次 Writer。
func WithDeviceContentSafeLogs() rest.RunOption {
	return func(server *rest.Server) {
		installDeviceContentSafeWriter()
		rest.WithRouter(NewDeviceContentSafeRouter())(server)
	}
}

// NewDeviceContentSafeRouter 返回使用原 go-zero 匹配规则的路由器；调用方必须先由
// WithDeviceContentSafeLogs 装配 Writer。Handle 接受原完整链，不创建替代业务入口。
func NewDeviceContentSafeRouter() httpx.Router {
	return &deviceContentSafeRouter{Router: router.NewRouter()}
}

// deviceContentSafeRouter 仅在匹配敏感路由时传播标记，所有方法和查询参数均受保护。
type deviceContentSafeRouter struct{ httpx.Router }

// ServeHTTP 保留原 Router 的路径清理、404/405 和完整处理链；输入不能指定可信标记。
func (r *deviceContentSafeRouter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	cleanPath := path.Clean(req.URL.Path)
	// 协议配置、面板资源和设备附件均可能包含凭据，只记录固定安全正文。
	if privateShareCredentialPath(cleanPath) || strings.HasPrefix(cleanPath, "/api/v1/things/protocol/web/") || strings.HasPrefix(cleanPath, "/api/v1/things/protocol/scope-config/") || strings.HasPrefix(cleanPath, "/api/v1/things/protocol/config/") || cleanPath == "/api/v1/things/panel/launch/create" || cleanPath == "/api/v1/things/panel/launch/exchange" || cleanPath == "/api/v1/things/device/edge/content/prepare" || cleanPath == "/api/v1/things/device/edge/content/complete" || strings.HasPrefix(cleanPath, "/api/v1/things/panel/assets/") {
		ctx := context.WithValue(req.Context(), deviceContentLogKey{}, deviceContentLogToken)
		ctx = logx.ContextWithFields(ctx, logx.Field(deviceContentLogField, deviceContentLogToken))
		req = req.WithContext(ctx)
	}
	r.Router.ServeHTTP(w, req)
}

// installDeviceContentSafeWriter 保留首次配置的真实输出端；重复启动装配不叠加包装。
// go-zero 只提供 Reset/SetWriter 公共接口，因此交换只发生在服务启动、接收请求之前。
func installDeviceContentSafeWriter() {
	deviceContentWriterMu.Lock()
	defer deviceContentWriterMu.Unlock()
	previous := logx.Reset()
	if previous == nil {
		// 未启用日志时不另外创建输出端；正常 REST SetUp 已在 RunOption 前完成。
		return
	}
	if _, ok := previous.(*deviceContentSafeWriter); ok {
		logx.SetWriter(previous)
		return
	}
	logx.SetWriter(&deviceContentSafeWriter{Writer: previous})
}

// deviceContentSafeWriter 仅改写带可信标记的记录；其它路由、无上下文日志和关闭行为原样转发。
type deviceContentSafeWriter struct{ logx.Writer }

// safeDeviceContentLog 忽略原正文及任意字段，只保留合法追踪标识与原生有限毫秒时长。
// 返回 false 时表示普通记录，调用方必须原样转发，不能全局降级日志。
func safeDeviceContentLog(fields []logx.LogField) ([]logx.LogField, bool) {
	trusted := false
	for _, field := range fields {
		if mark, ok := field.Value.(*deviceContentLogMark); field.Key == deviceContentLogField && ok && mark == deviceContentLogToken {
			trusted = true
			break
		}
	}
	if !trusted {
		return nil, false
	}
	var safe []logx.LogField
	for _, field := range fields {
		switch field.Key {
		case "trace", "span":
			value, ok := field.Value.(string)
			length := 32
			if field.Key == "span" {
				length = 16
			}
			if ok && validDeviceContentTrace(value, length) {
				safe = append(safe, logx.Field(field.Key, value))
			}
		case "duration":
			if value, ok := field.Value.(time.Duration); ok && value >= 0 {
				safe = append(safe, logx.Field(field.Key, value))
			} else if value, ok := field.Value.(string); ok && deviceContentDurationPattern.MatchString(value) {
				safe = append(safe, logx.Field(field.Key, value))
			}
		}
	}
	return safe, true
}

// validDeviceContentTrace 只接受框架使用的固定长度小写十六进制标识，不调用自由值格式化。
func validDeviceContentTrace(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for _, ch := range value {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}

// Debug 保留普通调试记录，仅脱敏标记请求。
func (w *deviceContentSafeWriter) Debug(v any, fields ...logx.LogField) {
	if safe, marked := safeDeviceContentLog(fields); marked {
		w.Writer.Debug(deviceContentSafeLog, safe...)
		return
	}
	w.Writer.Debug(v, fields...)
}

// Error 同时保护业务错误、原生 Recover 和普通 5xx 的请求转储。
func (w *deviceContentSafeWriter) Error(v any, fields ...logx.LogField) {
	if safe, marked := safeDeviceContentLog(fields); marked {
		w.Writer.Error(deviceContentSafeLog, safe...)
		return
	}
	w.Writer.Error(v, fields...)
}

// Info 保护 Verbose 模式中的请求、响应和附带业务字段。
func (w *deviceContentSafeWriter) Info(v any, fields ...logx.LogField) {
	if safe, marked := safeDeviceContentLog(fields); marked {
		w.Writer.Info(deviceContentSafeLog, safe...)
		return
	}
	w.Writer.Info(v, fields...)
}

// Slow 保护慢调用日志，避免另一严重级别绕过敏感请求脱敏。
func (w *deviceContentSafeWriter) Slow(v any, fields ...logx.LogField) {
	if safe, marked := safeDeviceContentLog(fields); marked {
		w.Writer.Slow(deviceContentSafeLog, safe...)
		return
	}
	w.Writer.Slow(v, fields...)
}

// Stat 保护携带同一请求上下文的统计记录，普通全局统计保持不变。
func (w *deviceContentSafeWriter) Stat(v any, fields ...logx.LogField) {
	if safe, marked := safeDeviceContentLog(fields); marked {
		w.Writer.Stat(deviceContentSafeLog, safe...)
		return
	}
	w.Writer.Stat(v, fields...)
}
