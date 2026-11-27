package conf

import "github.com/zeromicro/go-zero/zrpc"

const (
	ClientModeGrpc   = "grpc"
	ClientModeDirect = "direct"
)

type RpcClientConf struct {
	Conf zrpc.RpcClientConf `json:",optional"`
	Mode string             `json:",default=direct,options=grpc|direct"` //direct如果服务没有使用则都是使用grpc
}

// IsConfigured 判断 RPC 客户端是否配置了实际连接信息（Target/Endpoints/Etcd.Hosts 任一非空）。
// 用于网关路由自注册等场景：仅当显式配置了远端 RPC 时才注册，避免未配置时误走
// sysdirect 内嵌服务（如独立部署的协议网关误内嵌 syssvr）。
func (c RpcClientConf) IsConfigured() bool {
	return c.Conf.Target != "" || len(c.Conf.Endpoints) > 0 || len(c.Conf.Etcd.Hosts) > 0
}

type ModeConf struct {
}
