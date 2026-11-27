package utils

import (
	"net/http"
	_ "net/http/pprof"
	"os"
	"strings"
	"sync"

	"github.com/zeromicro/go-zero/core/logx"
)

var pprofOnce sync.Once

func StartPprofServer() {
	pprofOnce.Do(func() {
		if !pprofEnabled() {
			return
		}
		addr := os.Getenv("AI_PPROF_ADDR")
		if strings.TrimSpace(addr) == "" {
			addr = "127.0.0.1:6060"
		}
		go func() {
			logx.Infof("pprof listening on %s", addr)
			if err := http.ListenAndServe(addr, nil); err != nil {
				logx.Errorf("pprof listen failed addr=%s err=%v", addr, err)
			}
		}()
	})
}

func pprofEnabled() bool {
	// 默认关闭（等保最小化暴露原则）：诊断端点仅在显式设置 AI_PPROF_ENABLED=1/true/on 时启动。
	// 注意翻转了历史默认值（原未设置视为开启）；当前监听仅绑回环，现网无外部依赖。
	v := strings.TrimSpace(strings.ToLower(os.Getenv("AI_PPROF_ENABLED")))
	switch v {
	case "1", "true", "on", "yes":
		return true
	default:
		return false
	}
}
