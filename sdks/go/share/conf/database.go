// 本文件定义关系数据库、时序数据库、向量数据库与图数据库连接配置。
package conf

const (
	Mysql    = "mysql"
	Pgsql    = "pgsql"
	Sqlite   = "sqlite"
	Tdengine = "tdengine"
)

// Database 定义关系数据库连接与连接池配置。
type Database struct {
	// DBType 指定关系数据库驱动，可选 mysql、pgsql、sqlite。
	DBType string `json:",default=mysql,env=dbType,options=mysql|pgsql|sqlite"`
	//IsInitTable bool   `json:",default=false"`
	// IsInitTable 控制服务启动时是否执行关系数据库表结构初始化。
	IsInitTable bool `json:",env=dbIsInitTable,default=true"`
	// DSN 保存所选驱动原生的连接字符串；PostgreSQL 的 sslrootcert 等 TLS 参数也写在这里。
	DSN string `json:",env=dbDSN"`
	// TLSCAFile 仅供 MySQL 自定义 CA 模式使用，必须是容器内可读的绝对路径，并与 DSN 的 tls=cynosdb-ca-chain 同时配置。
	// PostgreSQL 应在 DSN 中使用 sslrootcert，SQLite 不使用网络 TLS。
	TLSCAFile string `json:",optional,env=dbTLSCAFile"`
	// MaxIdleConns 限制连接池最大空闲连接数。
	MaxIdleConns int `json:",default=10,env=dbMaxIdleConns,optional"`
	// MaxOpenConns 限制连接池最大打开连接数;默认 20 在万级设备高并发写入时
	// 会让配额检查等按需查询排队超时(fail-closed 拒绝消息),可用
	// 环境变量 dbMaxOpenConns 调大(不超过 PG max_connections 余量)。
	MaxOpenConns int `json:",default=20,env=dbMaxOpenConns,optional"`
}

// 时序数据库（Time Series Database）
type TSDB struct {
	// MaxOpenConns 限制时序库连接池最大连接数;仅对 SQL 系时序库(pgsql/mysql/sqlite)
	// 生效,tdengine 走 share/clients 独立连接池(固定 50,不受此值影响)。
	// 该值同时是属性异步入库 worker 的上限来源(见 schemaDataRepo.resolveInsertPropsWorkerBounds),
	// 取 20 会把万级设备并发写入锁死在 20 条并发入库上(实测 3500 msg/s 档队列持续
	// 打满、大面积明确拒绝),故默认取 60。
	// 默认值的取舍:PG 出厂 max_connections=100,而本池与业务主库连接池(默认 20)
	// 是两个独立连接池、连接数相加,故默认取 60 使「未做 PG 调优的部署」总量 ≈80,
	// 仍留 20 条给运维/内部连接;连接数敏感的环境可用 tsDBMaxOpenConns 调小。
	// 反之,资源充足的部署(PG max_connections 已提升,如 urops edge compose 的 200)
	// 可用 tsDBMaxOpenConns 调到 100,把入库 worker 上限一并放开。
	MaxOpenConns int `json:",default=60,env=tsDBMaxOpenConns,optional"`
	// MaxIdleConns 限制时序库连接池最大空闲连接数。取上限的一半(与业务主库
	// 「10/20」同口径):空闲池过小会让持续高并发下的连接反复关闭重建(池内
	// 释放超出空闲上限的连接会被立即关闭),过大则长时间占着 PG 连接位。
	MaxIdleConns int `json:",default=30,env=tsDBMaxIdleConns,optional"`
	DBType string `json:",default=tdengine,env=tsDBType,options=tdengine|mysql|pgsql|sqlite"` //
	Driver string `json:",default=taosWS,env=tsDBDriver,options=taosRestful|taosWS|taosSql"`  //
	DSN    string `json:",env=tsDBDSN"`                                                       //dsn
}

// 向量数据库类型常量
const (
	Pgvector = "pgvector" // PostgreSQL pgvector 扩展
	Redis    = "redis"    // Redis + RediSearch
	Milvus   = "milvus"   // Milvus 向量数据库
)

// VectorDB 向量数据库配置
type VectorDB struct {
	DBType      string `json:",default=pgvector,env=vectorDBType,options=pgvector|redis|milvus"` // 向量数据库类型
	DSN         string `json:",env=vectorDBDSN"`                                                  // 连接字符串（pgvector: 留空，redis: host:port）
	Dimension   int    `json:",default=1536"`                                                     // 向量维度（Redis需要）
	IndexPrefix string `json:",default=clone_memory_vec"`                                         // 索引前缀（Redis需要）
	MaxConns    int    `json:",default=20"`                                                       // 最大连接数
	MaxIdle     int    `json:",default=10"`                                                       // 最大空闲连接数
}
