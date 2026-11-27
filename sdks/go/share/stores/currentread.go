// currentread.go
// 关系库「当前读」查询子句的方言抽象（TASK-115 ISSUE-C20-01 R1 残留形态修复）。
// 职责：为事务内必须读取「执行时刻最新已提交数据」的查询提供跨方言统一入口，
// 让 repo/业务层不必判断数据库类型，也不必拼接方言 SQL。
package stores

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CurrentRead 返回附加「当前读」语义的查询句柄：本语句读取执行时刻最新已提交的数据，
// 绕过事务一致性快照。
//
// 为什么需要方言抽象（三类数据库的可见性语义不同，不能照搬一种写法）：
//   - MySQL/InnoDB 默认 REPEATABLE READ：事务内第一条普通 SELECT（或带锁读）建立一致性读视图，
//     后续普通读一直复用它。即使并发写入已被行锁串行化，锁后的普通 SELECT（含 MAX 聚合）仍读不到
//     前序事务刚提交的行——行锁只串行化写入，不刷新快照。锁读（FOR UPDATE）属于当前读，不走该
//     快照，是 InnoDB 事务内读取最新已提交版本的手段。
//   - PostgreSQL 默认 READ COMMITTED：每条语句重新取快照，普通 SELECT 天然是当前读；且 PG
//     不允许聚合查询携带 FOR UPDATE（会直接报错），因此不能照搬锁读。
//   - SQLite：存在 WAL 模式下的事务快照语义，CurrentRead 无法对其提供与 MySQL/PG 等价的
//     「当前读」保证；该方言仅用于本地测试（生产不部署），方法对其返回普通 SELECT，
//     属已知边界而非等价实现。
//
// 参数 db：租户连接或调用方事务句柄。语句须运行在事务内才有意义（自动提交下每条语句本就是
// 当前读）；返回值可直接继续链式 Model/Where/Select。
func CurrentRead(db *gorm.DB) *gorm.DB {
	if db == nil {
		return nil
	}
	// 用连接方言名判断而非全局配置，避免测试/多连接场景下全局状态与实际连接不一致
	if db.Dialector != nil && db.Dialector.Name() == "mysql" {
		return db.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	return db
}
