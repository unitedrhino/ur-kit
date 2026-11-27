// 文件说明：系统配置和设备信令含敏感凭据，HTTP 脱敏之外还需保护内部 RPC 日志正文。
package interceptors

import (
	"github.com/unitedrhino/ur-kit/sdks/go/share/utils"
	"github.com/zeromicro/go-zero/zrpc"
)

// init 同时关闭敏感方法在 go-zero 服务端及客户端日志中的正文，包括错误和慢请求。
func init() {
	for _, method := range []string{"/sys.Common/sysConfigInfoGetOne", "/sys.Common/sysConfigInfoUpdate", "/sys.UserManage/userCheckToken", "/dm.ProtocolScopedRuntime/list", "/dm.ProtocolScopedRuntime/rotateToken", "/dm.ProtocolScopedRuntime/consumeCheckGrant", "/dm.ProtocolManage/protocolScopeCheckGrant", "/protocolcheck.ProtocolCheck/Check", "/dm.ProtocolManage/protocolInfoGetList", "/dm.ProtocolManage/protocolInfoGetOne", "/dm.ProtocolManage/protocolScopeConfigGet", "/dm.ProtocolManage/protocolScopeConfigSave", "/dm.ProtocolManage/protocolOAuthBegin", "/dm.ProtocolManage/protocolOAuthComplete", "/dm.ProtocolManage/protocolConfigGetList", "/dm.ProtocolManage/protocolConfigGetOne", "/dm.ProtocolManage/protocolConfigCreate", "/dm.ProtocolManage/protocolConfigUpdate", "/dm.ProtocolManage/protocolConfigDelete", "/im.DeviceDelivery/Publish", "/device.Access/ReadFact", "/device.Access/Push", "/im.DeviceSignaling/Handle", "/ai.Session/SessionContextSnapshot", "/ai.DeviceContent/Prepare", "/ai.DeviceContent/Complete", "/dm.DeviceManage/loginAuth", "/dm.DeviceManage/deviceInfoGetOne", "/dm.ProductManage/productInfoGetOne", "/ai.AgentAudio/AnalyzeCameraFrame", "/ai.AgentAudio/StopCameraFrame"} {
		zrpc.DontLogContentForMethod(method)
		zrpc.DontLogClientContentForMethod(method)
	}
}

// rpcResponseLogBody 屏蔽敏感配置及设备投递响应，其余 RPC 沿用原有截断行为。
func rpcResponseLogBody(method string, response any) string {
	switch method {
	case "/dm.ProtocolScopedRuntime/list", "/dm.ProtocolScopedRuntime/rotateToken", "/dm.ProtocolScopedRuntime/consumeCheckGrant", "/dm.ProtocolManage/protocolScopeCheckGrant", "/protocolcheck.ProtocolCheck/Check", "/dm.ProtocolManage/protocolInfoGetList", "/dm.ProtocolManage/protocolInfoGetOne", "/dm.ProtocolManage/protocolScopeConfigGet", "/dm.ProtocolManage/protocolScopeConfigSave", "/dm.ProtocolManage/protocolOAuthBegin", "/dm.ProtocolManage/protocolOAuthComplete", "/dm.ProtocolManage/protocolConfigGetList", "/dm.ProtocolManage/protocolConfigGetOne", "/dm.ProtocolManage/protocolConfigCreate", "/dm.ProtocolManage/protocolConfigUpdate", "/dm.ProtocolManage/protocolConfigDelete":
		return "[redacted protocol configuration]"
	case "/dm.DeviceManage/deviceInfoGetOne", "/dm.ProductManage/productInfoGetOne":
		return "[redacted product or device identity]"
	case "/sys.UserManage/userCheckToken":
		return "[redacted user authentication]"
	case "/sys.Common/sysConfigInfoGetOne", "/sys.Common/sysConfigInfoUpdate":
		return "[redacted system configuration]"
	case "/im.DeviceDelivery/Publish":
		return "[redacted device delivery]"
	case "/device.Access/ReadFact", "/device.Access/Push":
		return "[redacted device access]" // 事实、关联身份与透传正文即便编码为 Base64 也不得进入日志。
	case "/im.DeviceSignaling/Handle":
		return "[redacted device signaling]"
	case "/ai.Session/SessionContextSnapshot":
		return "[redacted completed device context]"
	case "/ai.DeviceContent/Prepare", "/ai.DeviceContent/Complete":
		return "[redacted device content upload]"
	case "/ai.AgentAudio/AnalyzeCameraFrame", "/ai.AgentAudio/StopCameraFrame":
		return "[redacted camera frame]" // JPEG、同意及模型关联身份均不进入内部RPC日志。
	}
	body := utils.MarshalNoErr(response)
	return utils.TruncateUTF8(body, 1024)
}
