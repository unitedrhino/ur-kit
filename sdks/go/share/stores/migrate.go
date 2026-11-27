// 本文件提供关系库 AutoMigrate 的统一入口，兼容 MySQL 8 对 BLOB/TEXT/JSON 列
// 不允许字面量 DEFAULT 的限制：对 json 类型字段注入表达式形式的默认值
// （DEFAULT ('{}') / ('[]')，MySQL 8.0.13+ 合法），并保留旧 MariaDB 时代的
// "json NOT NULL 列默认空对象/空数组" 语义；PostgreSQL 与 tdengine 路径保持原样。
package stores

import (
	"reflect"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/migrator"
	"gorm.io/gorm/schema"
)

// AutoMigrate 执行关系库模型迁移。
//
// 背景：gorm 对带 default 的字段（HasDefaultValue=true）在 Create 时若为零值会省略该列，
// 由数据库默认值兜底；而 json 列在 MySQL 8 不允许字面量 DEFAULT '{}'，只允许表达式
// DEFAULT ('{}')（MariaDB 两种都支持）。历史模型曾用字面量 default:'{}' 导致
// mysql:8.4 AutoMigrate 报 Error 1101 崩溃；本函数以表达式形式恢复默认值语义。
//
// 规则（仅对 mysql / sqlite 方言生效，postgres / tdengine 直接透传，行为零变化）：
//   - 字段类型为 json（type:json;serializer:json 等）且未显式写 default 时，
//     注入 HasDefaultValue=true + DefaultValue="('{}')"（slice/array 类型注入 "('[]')"）
//     —— MySQL 8 对 json 列不允许字面量 DEFAULT '{}'（Error 1101，MariaDB 允许），
//     表达式形式 DEFAULT ('{}') 是 8.0.13+ 唯一合法写法，NOT NULL 与可 NULL 列均适用
//   - 仅注入底层类型为 map/slice/array 的字段（"空对象/空数组"语义）；结构体类型的
//     json 字段（如告警 alarm.If/alarm.Notify）不注入，避免 Create 零值省略破坏序列化
//   - 注入发生在 schema 解析后（利用 gorm 的 schema 缓存，AutoMigrate 复用同一份
//     *schema.Field），不改任何模型文件
func AutoMigrate(db *gorm.DB, dst ...interface{}) error {
	if db == nil {
		return gorm.ErrInvalidDB
	}
	name := db.Dialector.Name()
	if name == "mysql" || name == "sqlite" {
		injectJSONDefaultValues(db, dst)
	}
	if name == "mysql" {
		fixMysqlFractionalTimestampDefaults(db, dst)
		// 仅迁移会话规范化 MySQL 返回的 JSON 默认值元数据，不修改共享连接或模型缓存。
		db = db.Session(&gorm.Session{})
		db.Dialector = mysqlJSONDefaultsDialector{Dialector: db.Dialector}
	}
	return db.AutoMigrate(dst...)
}

// fixMysqlFractionalTimestampDefaults 修正 mysql 方言下带秒小数精度时间列的默认值：
// gorm 将 time.Time 映射为 datetime(3)，而 MySQL 要求 DEFAULT CURRENT_TIMESTAMP
// 与列声明保持相同的小数精度（datetime(3) 必须配 CURRENT_TIMESTAMP(3)），否则报
// Error 1067 Invalid default value。历史上模型为兼容 sqlite（不支持 CURRENT_TIMESTAMP(3)）
// 把默认值写成了不带精度的 CURRENT_TIMESTAMP（如 udsvr ud_device_timer_info.last_run_time），
// 在 mysql:8.4 下建表失败。此处按列的实际精度补齐默认值，sqlite/postgres 路径不受影响。
func fixMysqlFractionalTimestampDefaults(db *gorm.DB, dst []interface{}) {
	for _, d := range dst {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(d); err != nil {
			continue // 解析失败交由 db.AutoMigrate 报错，这里不吞掉主流程
		}
		for _, f := range stmt.Schema.Fields {
			if !f.HasDefaultValue || f.DataType != schema.Time ||
				!strings.EqualFold(f.DefaultValue, "CURRENT_TIMESTAMP") {
				continue
			}
			// 由方言生成列类型（mysql 下如 datetime(3) / datetime(3) NULL）；
			// 仅当列类型带秒小数精度时才需要给默认值补同等精度，无精度列保持原样
			colType := strings.ToLower(db.Dialector.DataTypeOf(f))
			open := strings.Index(colType, "(")
			closeIdx := strings.Index(colType, ")")
			if open > 0 && closeIdx > open+1 {
				f.DefaultValue = "CURRENT_TIMESTAMP(" + colType[open+1:closeIdx] + ")"
			}
		}
	}
}

// injectJSONDefaultValues 解析模型 schema，为 json + NOT NULL + 无显式默认值的字段
// 注入表达式默认值（保持 DefaultValueInterface 为 nil，使 gorm Create 零值省略该列、
// 依赖数据库默认值兜底，避免向 NOT NULL 列写入 NULL），并将字段补入
// FieldsWithDefaultDBValue 集合，保证**非零值正常写入**。
// 修复（fastbee 安全排查 TASK）：原实现只注入 HasDefaultValue/DefaultValue，
// 未补入 FieldsWithDefaultDBValue，导致 json slice/map 字段在 Create 时被排除出
// INSERT 列清单，非零值丢失（如 Channels:["message"] 落库变 []）。
func injectJSONDefaultValues(db *gorm.DB, dst []interface{}) {
	for _, d := range dst {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(d); err != nil {
			continue // 解析失败交由 db.AutoMigrate 报错，这里不吞掉主流程
		}
		for _, f := range stmt.Schema.Fields {
			if f.HasDefaultValue {
				continue // 已有显式默认值的字段无需处理
			}
			if f.DataType != "json" {
				continue // 仅处理 json 类型列（text/blob 无默认值不违反约束）
			}
			// 对 json 列统一注入表达式默认值（DEFAULT ('{}') / ('[]')）：
			// 1) NOT NULL 列：gorm Create 对 HasDefaultValue 字段零值省略该列，
			//    由数据库默认值兜底，避免向 NOT NULL 列写 NULL；
			// 2) 可 NULL 列：MySQL 8 同样不允许字面量 DEFAULT '{}'（Error 1101），
			//    表达式形式合法，保持"默认空对象/空数组"的历史语义；
			// 3) 仅注入 map/slice 类型的字段（空对象/空数组语义），结构体类型的
			//    json 字段（如告警的 alarm.If/alarm.Notify）不注入——它们有业务
			//    结构，注入默认值会导致 Create 零值省略后读取到空对象破坏序列化
			if f.IndirectFieldType.Kind() != reflect.Map &&
				f.IndirectFieldType.Kind() != reflect.Slice &&
				f.IndirectFieldType.Kind() != reflect.Array {
				continue
			}
			f.HasDefaultValue = true
			switch f.IndirectFieldType.Kind() {
			case reflect.Slice, reflect.Array:
				f.DefaultValue = "('[]')"
			default:
				f.DefaultValue = "('{}')"
			}
			// 关键：将字段加入 FieldsWithDefaultDBValue（"有默认值但无值接口"集合）。
			// 该集合在 schema Parse 时按「注入前」状态构建（当时 HasDefaultValue=false），
			// 此处注入后必须补入，否则 gorm create.go 的第一段列构建
			// （!HasDefaultValue || DefaultValueInterface != nil）会把字段排除出 INSERT，
			// 导致**非零值也丢失**（如 Channels:["message"] 落库变 []）。
			// 加入后：非零值走 FieldsWithDefaultDBValue 分支（serializer 包装值追加列，
			// 正常写入）；零值走方言 DefaultValueOf（数据库默认值 ('[]')/('{}') 兜底）。
			stmt.Schema.FieldsWithDefaultDBValue = append(stmt.Schema.FieldsWithDefaultDBValue, f)
		}
	}
}

// mysqlJSONDefaultsDialector 只为当前迁移会话装饰迁移器，其余方言能力原样委托。
type mysqlJSONDefaultsDialector struct{ gorm.Dialector }

// Migrator 返回规范化 JSON 空值表达式比较的迁移器。
func (d mysqlJSONDefaultsDialector) Migrator(db *gorm.DB) gorm.Migrator {
	return mysqlJSONDefaultsMigrator{Migrator: d.Dialector.Migrator(db)}
}

// mysqlJSONDefaultsMigrator 避免 MySQL 字符集引导符与表达式括号导致无效重复 ALTER。
type mysqlJSONDefaultsMigrator struct{ gorm.Migrator }

// BuildIndexOptions 保留底层 MySQL 迁移器的索引选项构造能力，供 GORM 新表建索引时调用。
// options 为索引列选项，statement 为建表语句；返回底层方言生成的索引表达式。
// JSON 元数据装饰不能隐藏此扩展接口，否则带索引模型首次迁移会发生类型断言崩溃。
func (m mysqlJSONDefaultsMigrator) BuildIndexOptions(options []schema.IndexOption, statement *gorm.Statement) []interface{} {
	return m.Migrator.(migrator.BuildIndexOptionsInterface).BuildIndexOptions(options, statement)
}

// MigrateColumn 仅消除已证明等价的空 JSON 默认值表示差异，类型、空值约束等检查仍交原迁移器执行。
func (m mysqlJSONDefaultsMigrator) MigrateColumn(value interface{}, field *schema.Field, column gorm.ColumnType) error {
	if field.DataType == "json" && strings.EqualFold(column.DatabaseTypeName(), "json") {
		actual, valid := column.DefaultValue()
		if valid && equivalentEmptyJSONDefault(actual, field.DefaultValue) {
			column = mysqlJSONDefaultColumn{jsonColumnMetadata: column, defaultValue: field.DefaultValue}
		}
	}
	return m.Migrator.MigrateColumn(value, field, column)
}

// jsonColumnMetadata 避免嵌入字段名与 ColumnType() 方法同名。
type jsonColumnMetadata interface{ gorm.ColumnType }

// mysqlJSONDefaultColumn 只替换本次比较所见的默认值，保留所有真实列元数据。
type mysqlJSONDefaultColumn struct {
	jsonColumnMetadata
	defaultValue string // 与模型等价的空 JSON 表达式。
}

// DefaultValue 返回已确认等价的模型表达式，不改变数据库实际默认值。
func (c mysqlJSONDefaultColumn) DefaultValue() (string, bool) { return c.defaultValue, true }

// equivalentEmptyJSONDefault 只匹配本模块注入的空数组/对象常量，不把函数或非空值视为等价。
func equivalentEmptyJSONDefault(actual, expected string) bool {
	var literal string
	switch expected {
	case "('{}')":
		literal = "{}"
	case "('[]')":
		literal = "[]"
	default:
		return false
	}
	actual = strings.TrimSpace(actual)
	if strings.HasPrefix(actual, "(") && strings.HasSuffix(actual, ")") {
		actual = strings.TrimSpace(actual[1 : len(actual)-1])
	}
	for _, charset := range []string{"_utf8mb4", "_utf8mb3", "_utf8", "_ascii", "_latin1"} {
		if strings.HasPrefix(strings.ToLower(actual), charset) {
			actual = strings.TrimSpace(actual[len(charset):])
			break
		}
	}
	return actual == "'"+literal+"'" || actual == "\\'"+literal+"\\'" || actual == literal
}
