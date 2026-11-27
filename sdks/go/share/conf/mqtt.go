// Package conf 提供后端服务共用的运行配置结构。
package conf

import "strings"

type MqttConf struct {
	ClientID                string      // 在 MQTT 中使用的客户端 ID。
	Brokers                 []string    // MQTT Broker 节点列表。
	User                    string      `json:",default=root"`                             // MQTT 用户名。
	Pass                    string      `json:",optional"`                                 // MQTT 密码。
	ConnNum                 int         `json:",default=1"`                                // MQTT 连接数量。
	SharedSubscriptionGroup string      `json:",optional,env=mqttSharedSubscriptionGroup"` // EMQX 共享订阅组；留空时由调用方使用原有组名。
	OpenApi                 *DevOpenApi `json:",optional"`                                 // 用于检查设备状态的管理接口。
	// OrderMatters 控制 paho 消息回调是否按到达顺序串行分发。
	// nil 保持 paho 默认(true,所有订阅回调在单 goroutine 串行)。
	// 高并发回环订阅(如 comqtt 内嵌 broker 的服务端消费者)应置 false:
	// 否则 $SYS 万级上下线通知与上行消息互相阻塞,逐条同步 Redis/DB 处理
	// 会将消息延迟放大到秒级。
	OrderMatters *bool `json:",optional"`
}

// SharedSubscriptionPrefix 返回当前配置对应的 EMQX 共享订阅前缀。
func (m *MqttConf) SharedSubscriptionPrefix(defaultGroup string) string {
	group := ""
	if m != nil {
		group = strings.TrimSpace(m.SharedSubscriptionGroup)
	}
	if group == "" {
		group = strings.TrimSpace(defaultGroup)
	}
	if group == "" {
		return ""
	}
	return "$share/" + group + "/"
}

// https://www.emqx.io/docs/zh/latest/admin/api.html#go
type DevOpenApi struct {
	Host      string `json:",env=devOpenApiHost"`
	ApiKey    string `json:",env=devOpenApiApiKey"`
	SecretKey string `json:",env=devOpenApiSecretKey"`
}
