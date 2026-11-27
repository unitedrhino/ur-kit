// 本文件为现有 pprof HTTP 服务提供只读连接池快照；只接受真实回环对端，不建立监听或访问数据库。
package stores

import (
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
)

// commonDBStats 只捕获成功初始化的主连接池，不跟随 SetConnForTest 或其他 GetConn 调用变化。
var commonDBStats dbStatsEndpoint

// dbStatsEndpoint 持有一次注册的池；原子指针允许 HTTP 请求与初始化安全并发。
type dbStatsEndpoint struct {
	once sync.Once              // 同一个入口只注册一次，避免 ServeMux 重复路径 panic。
	pool atomic.Pointer[sql.DB] // 已初始化的主池；空值代表入口尚未就绪。
}

// dbStatsResponse 只暴露进程标识、固定池名和标准库计数，不包含连接配置或 SQL。
type dbStatsResponse struct {
	PID   int         `json:"pid"`   // 供采样器核对当前服务进程。
	Pool  string      `json:"pool"`  // 固定为 common，避免混用时序或临时连接。
	Stats sql.DBStats `json:"stats"` // 标准库内存快照，WaitDuration 使用原生纳秒数。
}

// registerCommonDBStats 在主连接初始化并通过健康校验后注册到现有默认 mux，不主动启动 HTTP 服务。
func registerCommonDBStats(db *sql.DB) {
	commonDBStats.register(http.DefaultServeMux, db)
}

// register 首次绑定非空池和路径，重复调用保持原绑定；私有 mux 可用于无全局污染的测试。
func (h *dbStatsEndpoint) register(mux *http.ServeMux, db *sql.DB) {
	if db == nil {
		return
	}
	h.once.Do(func() {
		h.pool.Store(db)
		mux.Handle("/debug/dbstats", h)
	})
}

// ServeHTTP 仅允许实际 TCP 对端为回环地址的 GET；Stats 只读取内存计数，不等待池中可用连接。
func (h *dbStatsEndpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr) // RemoteAddr 由 HTTP 服务器给出，转发头不能提升访问权限。
	if err != nil || !net.ParseIP(host).IsLoopback() {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	db := h.pool.Load() // 保持初始化时的主池身份，不读取可被测试注入替换的全局 GORM 连接。
	if db == nil {
		http.Error(w, "database statistics unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	// 标准计数结构的编码不会失败；客户端断开只终止本次快照，不触发数据库或其他副作用。
	_ = json.NewEncoder(w).Encode(dbStatsResponse{PID: os.Getpid(), Pool: "common", Stats: db.Stats()})
}
