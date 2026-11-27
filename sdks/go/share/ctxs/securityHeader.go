package ctxs

import (
	"net/http"
	"strings"
	"sync"
)

// 安全响应头相关常量
const (
	headerFrameOptions   = "X-Frame-Options"
	headerCSP            = "Content-Security-Policy"
	headerContentType    = "X-Content-Type-Options"
	headerReferrerPolicy = "Referrer-Policy"
	headerPermissions    = "Permissions-Policy"
	headerCacheControl   = "Cache-Control"
	headerNoStorePrivate = "no-store, private"
	headerCSPValue       = "default-src 'self'; frame-ancestors 'self'; object-src 'none'; base-uri 'self'"
	// 内联豁免版 CSP：协议接入页为自包含单文件 HTML，需放行内联脚本/样式；
	// media-src 放行 blob: 是因为 WS-FLV/HLS 播放器（mpegts.js/hls.js）经 MSE 以 blob: URL 供流，
	// 缺省 default-src 'self' 不含 blob: 会导致视频无法解码渲染；
	// img-src 放行 data:/blob: 是因为场景包/工具页普遍使用 base64 内联贴图与 canvas 导出的 blob: 图片，
	// 缺省会被 default-src 'self' 拦截产生 CSP 告警且图片不渲染
	headerCSPValueInline = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; frame-ancestors 'self'; object-src 'none'; base-uri 'self'"
	headerPermissionsVal = "camera=(), microphone=(), geolocation=()"
)

// CSP 豁免路径注册表（hook）：命中前缀的响应使用允许内联脚本/样式的 CSP。
// 协议接入页等内嵌工具页为自包含单文件 HTML（内联 <script>/<style>），
// 强 CSP default-src 'self' 会拒绝内联脚本导致页面空白，故由归属服务（如 things）
// 注册需要放行内联的路径前缀；其余接口保持强 CSP。
var (
	cspInlineMu     sync.RWMutex
	cspInlinePrefix = map[string]struct{}{}
)

// RegisterCspInlinePrefix 注册需要放行内联脚本/样式的路径前缀（由归属服务调用，
// 如 things 注册协议接入页 /api/v1/things/protocol/web/）。可多次调用，前缀去重。
func RegisterCspInlinePrefix(prefix string) {
	cspInlineMu.Lock()
	defer cspInlineMu.Unlock()
	cspInlinePrefix[prefix] = struct{}{}
}

// cspPathNeedsInline 判断路径是否命中任一豁免前缀（匹配任一前缀即放行内联）。
func cspPathNeedsInline(path string) bool {
	cspInlineMu.RLock()
	defer cspInlineMu.RUnlock()
	for p := range cspInlinePrefix {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// SecurityHeaderMiddleware 全局安全响应头中间件
// 为所有经过网关的响应统一附加安全响应头与 no-store/private 缓存策略，
// 避免认证态敏感接口（用户/成员列表等）被浏览器或中间代理缓存。
// 说明：
//   - 流式响应（text/event-stream，如 AI 对话 SSE）跳过 no-store，避免破坏长连接语义；
//   - 静态资源（前端 dist 文件）的缓存策略由 proxy 的 AddHeaders/IndexAddHeaders 单独控制，
//     此处设置的是全局兜底，两者可叠加（后写者覆盖）；
//   - 命中 RegisterCspInlinePrefix 注册前缀的响应（如协议接入页）使用允许内联的 CSP，
//     其余接口保持强 CSP。
func SecurityHeaderMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		// 安全响应头基线
		header.Set(headerFrameOptions, "SAMEORIGIN")
		if cspPathNeedsInline(r.URL.Path) {
			header.Set(headerCSP, headerCSPValueInline)
		} else {
			header.Set(headerCSP, headerCSPValue)
		}
		header.Set(headerContentType, "nosniff")
		header.Set(headerReferrerPolicy, "strict-origin-when-cross-origin")
		header.Set(headerPermissions, headerPermissionsVal)
		// 认证态响应统一禁止缓存
		header.Set(headerCacheControl, headerNoStorePrivate)
		next(w, r)
		// 流式/SSE 响应不需要 no-store，保持原有语义
		if strings.Contains(header.Get("Content-Type"), "text/event-stream") {
			header.Del(headerCacheControl)
		}
	}
}
