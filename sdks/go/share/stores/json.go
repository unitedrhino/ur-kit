package stores

import (
	"github.com/unitedrhino/ur-kit/sdks/go/share/conf"
)

// JsonMap 跨方言 JSON 对象字段类型（与 map[string]any 底层一致，可直接互相赋值）。
// 用途：替代模型 tag 中硬编码的 `type:JSONB`——MySQL 不认识 JSONB 类型，会导致迁移失败；
// 通过 GormDataType 按方言返回列类型：PG 保持 jsonb（生产行为不变），MySQL/sqlite 用 json。
// 用法：模型字段声明为 stores.JsonMap，tag 不再写 type，保留 serializer:json：
//
//	Config stores.JsonMap `gorm:"column:config;serializer:json;comment:工具配置"`
type JsonMap map[string]any

// GormDataType 按当前数据库方言返回建表列类型（与 Point.GormDataType 同一模式）
func (JsonMap) GormDataType() string {
	if rlDBType == conf.Pgsql {
		return "jsonb"
	}
	// MySQL 原生 json 类型；sqlite 对类型名宽松（type affinity），json 按 TEXT 存储
	return "json"
}
