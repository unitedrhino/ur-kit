package utils

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"
)

// ResolveToIP 将 host 解析为 IP 地址
// 如果 host 本身是 IP 直接返回；如果是域名则通过 DNS 解析（Docker Compose/K8s 场景）
func ResolveToIP(host string) string {
	if host == "" {
		return ""
	}
	if net.ParseIP(host) != nil {
		return host
	}
	// 域名 → DNS 解析，3s 超时防止阻塞启动
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil || len(addrs) == 0 {
		return ""
	}
	for _, addr := range addrs {
		if ip := net.ParseIP(addr); ip != nil && ip.To4() != nil {
			return addr
		}
	}
	return addrs[0]
}

// ExtractHost 从 "host:port" 或 "scheme://host:port/path" 中提取 host 部分
func ExtractHost(addr string) string {
	if idx := strings.Index(addr, "://"); idx >= 0 {
		addr = addr[idx+3:]
	}
	if idx := strings.Index(addr, "/"); idx >= 0 {
		addr = addr[:idx]
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}

// IsLoopback 判断是否为回环地址
func IsLoopback(ip string) bool {
	return ip == "127.0.0.1" || ip == "localhost" || ip == "::1"
}

// IsPrivateIP 判断是否为私有地址（10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16）
func IsPrivateIP(ip net.IP) bool {
	privateRanges := []net.IPNet{
		{IP: net.IP{10, 0, 0, 0}, Mask: net.CIDRMask(8, 32)},
		{IP: net.IP{172, 16, 0, 0}, Mask: net.CIDRMask(12, 32)},
		{IP: net.IP{192, 168, 0, 0}, Mask: net.CIDRMask(16, 32)},
	}
	for _, r := range privateRanges {
		if r.Contains(ip) {
			return true
		}
	}
	return false
}

// GetFirstLanIP 获取本机第一个私有局域网 IP
func GetFirstLanIP() (string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP.To4()
			if ip == nil {
				continue
			}
			if IsPrivateIP(ip) {
				return ip.String(), nil
			}
		}
	}
	return "127.0.0.1", nil
}

// GetRegisterIP 获取本机用于服务自注册（协议网关、网关路由等）的可达 IP。
// 与协议网关注册保持一致（原 netx.InternalIp 语义）：取本机第一个 up 且非 loopback 的
// IPv4 地址；多网卡时与网关是否可达由部署网络自行保证，找不到则兜底 127.0.0.1。
func GetRegisterIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP.IsLoopback() {
				continue
			}
			if ip := ipNet.IP.To4(); ip != nil {
				return ip.String()
			}
		}
	}
	return "127.0.0.1"
}

// FindSameSubnetIP 找本机与 remoteIP 同网段的 IP
// 遍历本机网卡，找到与 remoteIP 在同一子网的地址；未找到则兜底返回第一个局域网 IP
func FindSameSubnetIP(remoteIP string) (string, error) {
	remote := net.ParseIP(remoteIP).To4()
	if remote == nil {
		return "", fmt.Errorf("无效的远端 IP: %s", remoteIP)
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP.To4()
			if ip == nil {
				continue
			}
			if ipNet.Contains(remote) {
				return ip.String(), nil
			}
		}
	}

	return GetFirstLanIP()
}

// ExtractRemoteIP 从 gRPC Target 或 Etcd Hosts 中提取远端 IP
// Target 格式: "192.168.1.100:7500" 或 "dns:///service-name"
// Etcd Hosts 格式: ["192.168.1.100:2379"] 或 ["etcd:2379"]（域名，Docker Compose/K8s）
func ExtractRemoteIP(target string, etcdHosts []string) string {
	if target != "" {
		if ip := ResolveToIP(ExtractHost(target)); ip != "" {
			return ip
		}
	}
	for _, h := range etcdHosts {
		if ip := ResolveToIP(ExtractHost(h)); ip != "" {
			return ip
		}
	}
	return ""
}
