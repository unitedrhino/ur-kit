// 本文件负责关系数据库连接初始化、连接池配置与租户连接上下文管理。
package stores

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/unitedrhino/ur-kit/sdks/go/share/conf"
	"github.com/unitedrhino/ur-kit/sdks/go/share/errors"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"github.com/spf13/cast"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

type DB = gorm.DB

var (
	commonConn *gorm.DB
	tsConn     *gorm.DB
	vectorConn VectorStore // 向量数据库连接
	once       sync.Once
	tsOnce     sync.Once
	vectorOnce sync.Once
	tenantConn sync.Map
	rlDBType   string                 //关系型数据库类型
	tsDBType   string = conf.Tdengine //时序数据库类型
)

func GetTsDBType() string {
	return tsDBType
}
func GetDBType() string {
	return rlDBType
}

// InitConn 初始化全局关系数据库连接并验证其可用性。
func InitConn(database conf.Database) {
	var err error
	once.Do(func() {
		commonConn, err = GetConn(database)
		if err != nil {
			logx.Error(databaseInitErrorMessage(database, err))
			os.Exit(-1)
		}
		rlDBType = database.DBType
		// 验证连接是否可用
		if sqlDB, err := commonConn.DB(); err == nil {
			if err := sqlDB.Ping(); err != nil {
				logx.Errorf("数据库连接ping失败: %v", err)
				os.Exit(-1)
			}
			registerCommonDBStats(sqlDB)
		}
	})
	return
}

// databaseErrorContext 返回不包含 DSN、密码或证书路径的数据库日志上下文。
func databaseErrorContext(database conf.Database) string {
	return fmt.Sprintf("dbType=%s", database.DBType)
}

// databaseInitErrorMessage 生成不包含 DSN、密码或证书路径的初始化错误日志。
func databaseInitErrorMessage(database conf.Database, err error) string {
	return fmt.Sprintf("InitConn 失败 %s err:%v", databaseErrorContext(database), err)
}

// SetConnForTest 测试专用注入口：用内存数据库连接（如 sqlite :memory:）替换全局 commonConn
// 解决 InitConn 的 sync.Once 在测试进程中只能初始化一次、且失败会 os.Exit(-1) 的问题
// 实现上将 once 标记为已执行，防止后续 InitConn 再次覆盖注入的连接
// 仅供测试代码（*_test.go、share/testkit）调用，生产代码禁止使用
func SetConnForTest(db *gorm.DB, dbType string) {
	once.Do(func() {}) // 标记 once 已执行，阻止后续 InitConn 覆盖
	commonConn = db
	rlDBType = dbType
}

func InitTsConn(database conf.TSDB) {
	var err error
	tsOnce.Do(func() {
		tsConn, err = GetConn(conf.Database{
			DBType:      database.DBType,
			IsInitTable: true,
			DSN:         database.DSN,
			// 连接池必须显式传递:GetConn 对 0 值兜底为 20 连接,而属性异步入库
			// worker 上限由连接池大小夹取(见 resolveInsertPropsWorkerBounds),
			// 不传会让万级并发写入被锁在 20 条并发入库上。
			MaxOpenConns: database.MaxOpenConns,
			MaxIdleConns: database.MaxIdleConns,
		})
		if err != nil {
			logx.Errorf("InitTsConn 失败: %v", err)
			os.Exit(-1)
		}
		// 打印实际生效的池参数:时序库池与业务库池是两套独立配置
		// (env 分别为 tsDBMaxOpenConns/tsDBMaxIdleConns 与 dbMaxOpenConns/dbMaxIdleConns),
		// 历史上多次把 dbMaxOpenConns 当成入库并发调优,实际未作用于时序库池;
		// 入库 worker 上限也被该池夹取,启动日志显式输出避免配错环境变量。
		logx.Infof("InitTsConn pool: maxOpenConns=%d maxIdleConns=%d (env tsDBMaxOpenConns/tsDBMaxIdleConns)", database.MaxOpenConns, database.MaxIdleConns)
		// 验证时序数据库连接是否可用
		if sqlDB, err := tsConn.DB(); err == nil {
			if err := sqlDB.Ping(); err != nil {
				logx.Errorf("时序数据库连接ping失败: %v", err)
				os.Exit(-1)
			}
		}
		tsDBType = database.DBType
	})
	return
}

// InitVectorConn 初始化向量数据库连接
func InitVectorConn(vectorDB conf.VectorDB, redisClient ...redis.UniversalClient) {
	vectorOnce.Do(func() {
		switch vectorDB.DBType {
		case conf.Pgvector:
			// pgvector: 复用 PostgreSQL 主数据库连接
			if commonConn == nil {
				logx.Errorf("向量数据库初始化失败: 主数据库未初始化（pgvector 依赖 PostgreSQL）")
				os.Exit(-1)
			}
			vectorConn = NewPgVectorStore(commonConn)
			logx.Infof("向量数据库连接成功 [pgvector]: 复用 PostgreSQL 连接")

		case conf.Redis:
			// Redis + RediSearch
			if len(redisClient) == 0 || redisClient[0] == nil {
				logx.Errorf("向量数据库初始化失败: Redis 客户端未提供")
				os.Exit(-1)
			}

			vectorConn = NewRedisVectorStore(redisClient[0], vectorDB.Dimension, vectorDB.IndexPrefix)
			logx.Infof("向量数据库连接成功 [Redis]: dimension=%d, indexPrefix=%s", vectorDB.Dimension, vectorDB.IndexPrefix)

		case conf.Milvus:
			// TODO: 未来实现 Milvus 支持
			logx.Errorf("暂不支持 Milvus 向量数据库")
			os.Exit(-1)

		default:
			logx.Errorf("不支持的向量数据库类型: %s", vectorDB.DBType)
			os.Exit(-1)
		}
	})
}

// GetConn 根据数据库配置创建关系数据库连接。
func GetConn(database conf.Database) (conn *gorm.DB, err error) {
	cfg := gorm.Config{DisableForeignKeyConstraintWhenMigrating: true, PrepareStmt: false, Logger: NewLog(logger.Warn),
		NamingStrategy: schema.NamingStrategy{SingularTable: true}}
	switch database.DBType {
	case conf.Pgsql:
		conn, err = gorm.Open(postgres.New(postgres.Config{DSN: database.DSN}), &cfg)
	case conf.Sqlite:
		conn, err = gorm.Open(sqlite.Open(database.DSN), &cfg)
	default:
		connector, connectorConfig, usesTLSConnector, connectorErr := newMySQLTLSConnector(database)
		if connectorErr != nil {
			return nil, connectorErr
		}
		if !usesTLSConnector {
			conn, err = gorm.Open(mysql.Open(database.DSN), &cfg)
			break
		}
		sqlDB := sql.OpenDB(connector)
		conn, err = gorm.Open(mysql.New(mysql.Config{Conn: sqlDB, DSNConfig: connectorConfig}), &cfg)
		if err != nil {
			_ = sqlDB.Close()
			return nil, err
		}
	}
	if err != nil {
		return nil, err
	}
	db, _ := conn.DB()
	if database.MaxOpenConns == 0 {
		database.MaxOpenConns = 20
	}
	if database.MaxIdleConns == 0 {
		database.MaxIdleConns = 10
	}
	db.SetMaxIdleConns(database.MaxIdleConns)
	db.SetMaxOpenConns(database.MaxOpenConns)
	db.SetConnMaxIdleTime(time.Minute * 10)
	db.SetConnMaxLifetime(time.Minute * 30)
	return
}

const (
	dbCtxDebugKey      = "db.debug.type"
	dbCtxTenantCodeKey = "db.tenantCode"
)

// SetIsDebug 设置上下文中的 SQL 调试开关;true 时 Get*Conn 返回带
// Debug() 的连接,逐条打印 SQL(traceSql)。
func SetIsDebug(ctx context.Context, isDebug bool) context.Context {
	return context.WithValue(ctx, dbCtxDebugKey, isDebug)
}

// isDbDebugEnabled 判断是否显式开启 SQL 全量日志。
// 默认静默:2026-10 反转历史默认(旧实现 ctx 未标记 false 即 Debug 全量打印,
// 万级上报压测下 SQL 日志写入达数 MB/s,在 HDD 环境造成大量容器 stdout IO,
// 实测产生 33GB 日志文件),现仅慢 SQL(>500ms)与错误走 Warn/Error 级输出,
// 需要排查 SQL 时用 SetIsDebug(ctx, true) 显式开启。
func isDbDebugEnabled(ctx context.Context) bool {
	return cast.ToBool(ctx.Value(dbCtxDebugKey))
}

func SetTenantCode(ctx context.Context, tenantCode string) context.Context {
	return context.WithValue(ctx, dbCtxTenantCodeKey, tenantCode)
}

// WithNoDebug 在调用 f 时显式关闭 SQL 调试日志;新默认已静默,此函数为
// 兼容保留(语义仍为"日志关闭")。
func WithNoDebug[t any](ctx context.Context, f func(in any) t) t {
	ctx = SetIsDebug(ctx, false)
	return f(ctx)
}

// validateAndGetContext 验证输入参数并返回context，如果失败返回带错误的连接
func validateAndGetContext(in any, fallbackConn *gorm.DB) (context.Context, *gorm.DB) {
	if db, ok := in.(*gorm.DB); ok {
		return nil, db
	}

	ctx, ok := in.(context.Context)
	if !ok {
		// 如果传入的既不是*gorm.DB也不是context.Context，返回带错误的连接
		conn := fallbackConn.Session(&gorm.Session{})
		conn.Error = errors.Parameter.AddDetail("参数类型错误，需要*gorm.DB或context.Context")
		return nil, conn
	}

	return ctx, nil
}

// 获取租户连接  传入context或db连接 如果传入的是db连接则直接返回db
func GetTenantConn(in any) *gorm.DB {
	ctx, conn := validateAndGetContext(in, commonConn)
	if conn != nil {
		return conn // 返回错误连接或直接传入的DB连接
	}

	if !isDbDebugEnabled(ctx) {
		return commonConn.WithContext(ctx)
	}
	return commonConn.WithContext(ctx).Debug()
}

// 获取租户连接 pg: schema级别隔离 mysql: database

type schemata struct {
	SchemaName string `gorm:"column:schema_name"`
}

/*
SELECT schema_name
FROM information_schema.schemata
-- 排除常见系统 Schema
WHERE schema_name NOT IN (

	                      'pg_catalog',    -- PG 核心系统表Schema
	                      'information_schema', -- SQL 标准系统视图Schema
	                      'pg_toast',      -- 大对象存储Schema
	                      'pg_temp_1',     -- 临时表Schema（会话级）
	                      'pg_toast_temp_1', -- 临时大对象Schema
	                     'public'
	)

ORDER BY schema_name;
*/
func GetAllSchema(db *gorm.DB) ([]string, error) {
	var s []schemata
	err := db.Table("information_schema.schemata").Select("schema_name").Where(` schema_name NOT IN (
                          'pg_catalog',    -- PG 核心系统表Schema
                          'information_schema', -- SQL 标准系统视图Schema
                          'pg_toast',      -- 大对象存储Schema
                          'pg_temp_1',     -- 临时表Schema（会话级）
                          'pg_toast_temp_1' -- 临时大对象Schema
    )`).Find(&s).Error
	if err != nil {
		return nil, err
	}
	var schemas []string
	for _, v := range s {
		schemas = append(schemas, v.SchemaName)
	}
	return schemas, nil
}
func SchemaTableAutoMigrate(ctx context.Context, schemas []string, dst ...interface{}) error {
	if len(schemas) == 0 {
		return errors.System.AddDetail("没有传入schema")
	}

	taskPool := make(chan struct{}, 20)
	var wg sync.WaitGroup
	var startTime = time.Now()
	for _, schema := range schemas {
		v := schema
		wg.Add(1)
		taskPool <- struct{}{}
		go func(schema string) {
			defer func() {
				<-taskPool
				wg.Done()
			}()
			db := GetSchemaTenantConn(SetTenantCode(ctx, schema))
			err := AutoMigrate(db, dst...)
			if err != nil {
				logx.WithContext(ctx).Errorf("SchemaTableAutoMigrate err:%v", err)
			} else {
				logx.WithContext(ctx).Infof("SchemaTableAutoMigrate finish schema:%v", schema)
			}
		}(v)
	}
	wg.Wait()
	logx.WithContext(ctx).Infof("SchemaTableAutoMigrate all finish use time:%v", time.Since(startTime))
	return nil
}

var schemaMap sync.Map

func GetSchemaTenantConn(in any) *gorm.DB {
	ctx, conn := validateAndGetContext(in, commonConn)
	if conn != nil {
		return conn // 返回错误连接或直接传入的DB连接
	}
	conn = commonConn.WithContext(ctx)
	if val := ctx.Value(dbCtxTenantCodeKey); val != nil {
		tk := cast.ToString(val)
		c, ok := schemaMap.Load(tk)
		var cc *gorm.DB
		if !ok {
			var err error
			cfg := gorm.Config{DisableForeignKeyConstraintWhenMigrating: true, DisableAutomaticPing: true, PrepareStmt: false, Logger: conn.Logger,
				NamingStrategy: schema.NamingStrategy{SingularTable: true, TablePrefix: cast.ToString(val) + "."}, ConnPool: conn.ConnPool}
			cc, err = gorm.Open(conn.Dialector, &cfg)
			if err != nil {
				conn.Error = errors.System.AddDetail("创建数据库连接失败").AddDetail(err)
				return conn
			}
			cc.Statement = conn.Statement
			cc.ConnPool = conn.ConnPool
			schemaMap.Store(tk, cc)
		} else {
			cc = c.(*gorm.DB).WithContext(ctx)
		}
		if !isDbDebugEnabled(ctx) {
			return cc
		}
		return cc.Debug()
	} else {
		conn.Error = errors.Permissions.AddDetail("没有传入租户号")
		return conn
	}

}

// 获取公共连接 传入context或db连接 如果传入的是db连接则直接返回db
func GetCommonConn(in any) *gorm.DB {
	ctx, conn := validateAndGetContext(in, commonConn)
	if conn != nil {
		return conn // 返回错误连接或直接传入的DB连接
	}

	if !isDbDebugEnabled(ctx) {
		return commonConn.WithContext(ctx)
	}
	return commonConn.WithContext(ctx).Debug()
}

// 获取时序连接 传入context或db连接 如果传入的是db连接则直接返回db
func GetTsConn(in any) *gorm.DB {
	// 对于时序连接，需要特殊处理未初始化的情况
	if db, ok := in.(*gorm.DB); ok {
		return db
	}

	ctx, ok := in.(context.Context)
	if !ok {
		// 时序连接的特殊处理
		if tsConn == nil {
			conn := commonConn.Session(&gorm.Session{})
			conn.Error = errors.System.AddDetail("时序数据库连接未初始化")
			return conn
		}
		conn := tsConn.Session(&gorm.Session{})
		conn.Error = errors.Parameter.AddDetail("参数类型错误，需要*gorm.DB或context.Context")
		return conn
	}

	if tsConn == nil {
		conn := commonConn.WithContext(ctx)
		conn.Error = errors.System.AddDetail("时序数据库连接未初始化")
		return conn
	}
	if !isDbDebugEnabled(ctx) {
		return tsConn.WithContext(ctx)
	}
	return tsConn.WithContext(ctx).Debug()
}

// GetVectorConn 获取向量数据库连接
func GetVectorConn(in any) VectorStore {
	// 向量数据库连接可能未初始化（某些服务不需要）
	return vectorConn
}

func SetAuthIncrement(conn *gorm.DB, table schema.Tabler) error {
	if conn == nil {
		return errors.Parameter.AddDetail("数据库连接不能为空")
	}
	if table == nil {
		return errors.Parameter.AddDetail("表结构不能为空")
	}

	var count int64
	err := conn.Model(table).Count(&count).Error
	if err != nil {
		return ErrFmt(err)
	}
	if count > 0 {
		return nil
	}

	// 使用新的会话避免影响原连接的状态
	session := conn.Session(&gorm.Session{})
	if err := session.Statement.Parse(table); err != nil {
		return ErrFmt(err)
	}

	err = session.Model(table).Create(table).Error
	if err != nil {
		return ErrFmt(err)
	}

	prioritizedPrimaryField := session.Statement.Schema.PrioritizedPrimaryField
	if prioritizedPrimaryField == nil {
		return nil
	}

	err = session.Model(table).Delete(table).Where(fmt.Sprintf("%s = ?", prioritizedPrimaryField.DBName), 10).Error
	return ErrFmt(err)
}

type PrefixClause struct {
	Prefix string
}

func (p PrefixClause) ModifyStatement(statement *gorm.Statement) {
	return
}

func (p PrefixClause) Name() string {
	return ""
}

func (p PrefixClause) Build(builder clause.Builder) {
	return
}

func (p PrefixClause) MergeClause(clause *clause.Clause) {
	return
}
