// 文件说明：设备分享链接和微信跳转承载短期凭证，统一按精确路由屏蔽日志正文。
package ctxs

// privateShareCredentialPath 判断请求或响应是否可能包含设备分享凭证。
func privateShareCredentialPath(path string) bool {
	switch path {
	case "/api/v1/things/user/device/share/batch-create", "/api/v1/things/user/device/share/batch-get-list", "/api/v1/things/user/device/share/batch-accept", "/api/v1/things/user/device/share/batch-get-token-list", "/api/v1/things/user/device/share/batch-delete-token", "/api/v1/things/user/device/share/token/check", "/api/v1/system/app/info/wx-mini/get-url-link":
		return true
	default:
		return false
	}
}
