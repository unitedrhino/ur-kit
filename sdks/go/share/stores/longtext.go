// 本文件提供跨方言大文本字段类型：替代模型 tag 中硬编码的 MySQL 方言类型
// longtext（PostgreSQL 不存在该类型，AutoMigrate 建表报 SQLSTATE 42704）。
// 与 JsonMap/Point 同一模式：通过 GormDataType 按方言返回建表列类型，
// 模型定义处即保证各数据库正确，无需在迁移入口做运行期改写。
package stores

import (
	"database/sql"

	"github.com/unitedrhino/ur-kit/sdks/go/share/conf"
)

// LongText 跨方言大文本字段类型（底层为 string，使用处可直接做字符串运算）。
// 用途：需要超过 MySQL TEXT 64 KiB 上限的字符串字段（如大屏完整 JSON、设备物模型值）。
// 列类型按方言返回：MySQL 用 longtext（MySQL 的 text 仅 64 KiB），
// PostgreSQL 用 text（PG 的 text 无长度上限，语义等价）；sqlite 类型名宽松可透传。
// 用法：模型字段声明为 stores.LongText，tag 不再写 type：
//
//	Content stores.LongText `gorm:"column:content"`
type LongText string

// GormDataType 按当前数据库方言返回建表列类型（与 JsonMap.GormDataType 同一模式）
func (LongText) GormDataType() string {
	if rlDBType == conf.Pgsql {
		return "text"
	}
	return "longtext"
}

// NullLongText 可空的跨方言大文本字段类型（内嵌 sql.NullString，语义与之一致，
// 可直接替换模型中原有的 sql.NullString + type:longtext 写法，零使用处改动）。
// 列类型规则与 LongText 相同。
type NullLongText struct {
	sql.NullString
}

// GormDataType 按当前数据库方言返回建表列类型（与 LongText.GormDataType 相同）
func (NullLongText) GormDataType() string {
	if rlDBType == conf.Pgsql {
		return "text"
	}
	return "longtext"
}
