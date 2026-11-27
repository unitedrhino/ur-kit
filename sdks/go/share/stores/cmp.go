package stores

import (
	"fmt"
	"strings"

	"github.com/unitedrhino/ur-kit/sdks/go/share/conf"
	"github.com/unitedrhino/ur-kit/sdks/go/share/utils"
	"gorm.io/gorm"
)

var Expr = gorm.Expr

type CmpType = string

const (
	CmpTypeEq    CmpType = "="      //相等
	CmpTypeNot   CmpType = "!="     //不相等
	CmpTypeGt    CmpType = ">"      //大于
	CmpTypeGte   CmpType = ">="     //大于等于
	CmpTypeLt    CmpType = "<"      //小于
	CmpTypeLte   CmpType = "<="     //小于等于
	CmpTypeIn    CmpType = "in"     //在xx值之中,可以有n个参数
	CmpTypeNotIn CmpType = "not in" //在xx值之中,可以有n个参数
	CmpTypeLike  CmpType = "like"   //模糊查询
)

type toSqlFunc func(db *DB, column string) string

type Cmp struct {
	Value     any
	toSqlFunc toSqlFunc
}

func defaultToSql(c CmpType) toSqlFunc {
	return func(db *DB, column string) string {
		return fmt.Sprintf("%s %s ?", column, string(c))
	}
}

func GetCmp(cmpType CmpType, value any) *Cmp {
	switch cmpType {
	case CmpTypeEq:
		return CmpEq(value)
	case CmpTypeNot:
		return CmpNot(value)
	case CmpTypeGt:
		return CmpGt(value)
	case CmpTypeGte:
		return CmpGte(value)
	case CmpTypeLt:
		return CmpLt(value)
	case CmpTypeLte:
		return CmpLte(value)
	case CmpTypeLike:
		return CmpLike(utils.ToString(value))
	}
	return nil
}

func CmpEq(value any) *Cmp {
	return &Cmp{toSqlFunc: defaultToSql(CmpTypeEq), Value: value}
}
func CmpNot(value any) *Cmp {
	return &Cmp{toSqlFunc: defaultToSql(CmpTypeNot), Value: value}
}
func CmpGt(value any) *Cmp {
	return &Cmp{toSqlFunc: defaultToSql(CmpTypeGt), Value: value}
}
func CmpGte(value any) *Cmp {
	return &Cmp{toSqlFunc: defaultToSql(CmpTypeGte), Value: value}
}
func CmpLt(value any) *Cmp {
	return &Cmp{toSqlFunc: defaultToSql(CmpTypeLt), Value: value}
}

// 是否是null
func CmpIsNull(isNull bool) *Cmp {
	return &Cmp{toSqlFunc: func(db *DB, column string) string {
		var isNullStr = "null"
		if isNull == false {
			isNullStr = "not null"
		}
		return fmt.Sprintf("%s is %s", column, isNullStr)
	}}
}

func CmpEqColumn(c CmpType, columnLeft string) *Cmp {
	return &Cmp{toSqlFunc: func(db *DB, column string) string {
		return fmt.Sprintf("%s %s %s", columnLeft, c, column)
	}}
}

func CmpLike(value string) *Cmp {
	return &Cmp{toSqlFunc: func(db *DB, column string) string {
		return fmt.Sprintf("%s like ?", column)
	}, Value: "%" + value + "%"}
}

// CmpILike 返回跨数据库大小写不敏感模糊查询比较器。
// PostgreSQL 使用 ILIKE；其他数据库使用 LOWER(column) LIKE LOWER(?) 实现。
func CmpILike(value string) *Cmp {
	return &Cmp{toSqlFunc: func(db *DB, column string) string {
		if db != nil && db.Dialector != nil && db.Dialector.Name() == "postgres" {
			return fmt.Sprintf("%s ILIKE ?", column)
		}
		return fmt.Sprintf("LOWER(%s) LIKE LOWER(?)", column)
	}, Value: "%" + value + "%"}
}

func CmpLte(value any) *Cmp {
	return &Cmp{toSqlFunc: defaultToSql(CmpTypeLte), Value: value}
}

func CmpIn[t any](values ...t) *Cmp {
	if len(values) == 0 {
		return nil
	}
	return &Cmp{toSqlFunc: defaultToSql(CmpTypeIn), Value: values}
}

func CmpNotIn[t any](values ...t) *Cmp {
	if len(values) == 0 {
		return nil
	}
	return &Cmp{toSqlFunc: defaultToSql(CmpTypeNotIn), Value: values}
}

// json对象中 obj.key = v
func CmpJsonObjEq(k string, v any) *Cmp {
	switch GetDBType() {
	case conf.Pgsql:
		return &Cmp{toSqlFunc: func(db *DB, column string) string {
			return fmt.Sprintf(` %s::jsonb @> '{"%v": "%v"}'::jsonb  `, column, k, v)
		}}
	case conf.Sqlite:
		// sqlite 用 json_extract 取出 key 后等值比较（JSON1 扩展，glebarez/modernc 内置）
		return &Cmp{toSqlFunc: func(db *DB, column string) string {
			return fmt.Sprintf(`json_extract(%s, '$."%s"') = ?`, column, k)
		}, Value: v}
	default:
		return &Cmp{toSqlFunc: func(db *DB, column string) string {
			return fmt.Sprintf("JSON_CONTAINS(%s, JSON_OBJECT(?,?))", column)
		}, Value: []any{k, v}}
	}
}

// json对象中 obj.key like '%v%'
func CmpJsonObjLike(k string, v any) *Cmp {
	switch GetDBType() {
	case conf.Sqlite:
		// sqlite 用 json_extract 取出 key 后模糊匹配
		return &Cmp{toSqlFunc: func(db *DB, column string) string {
			return fmt.Sprintf(`json_extract(%s, '$."%s"') LIKE ?`, column, k)
		}, Value: "%" + utils.ToString(v) + "%"}
	default:
		return &Cmp{toSqlFunc: func(db *DB, column string) string {
			switch GetDBType() {
			case conf.Pgsql:
				// 列多为 type:json，先转 jsonb；键与模式都走参数，SQL 里不能出现 jsonpath 的 ?（会被 GORM 当作占位符）
				return fmt.Sprintf("(%s::jsonb ->> ?) ILIKE ?", column)
			default:
				return fmt.Sprintf("JSON_SEARCH(%s, 'all', ?, NULL, '$.\"%s\"') IS NOT NULL", column, k)
			}
		}, Value: func() []any {
			if GetDBType() == conf.Pgsql {
				return []any{k, "%" + utils.ToString(v) + "%"}
			}
			return []any{"%" + utils.ToString(v) + "%"}
		}()}
	}
}

// CmpJsonArrayHas json 数组中包含单个值 v（数字或字符串均按 JSON 字面量比较）。
// 三方言实现：PG 用 `::jsonb @>` 包含判断；MySQL 用 JSON_CONTAINS；
// sqlite 用 json_each 展开后等值匹配（EXISTS 子查询）。
func CmpJsonArrayHas[t any](v t) *Cmp {
	switch GetDBType() {
	case conf.Pgsql:
		return &Cmp{toSqlFunc: func(db *DB, column string) string {
			return fmt.Sprintf("%s::jsonb @> ?::jsonb", column)
		}, Value: fmt.Sprintf("[%v]", v)}
	case conf.Sqlite:
		return &Cmp{toSqlFunc: func(db *DB, column string) string {
			return fmt.Sprintf("EXISTS (SELECT 1 FROM json_each(%s) WHERE json_each.value = ?)", column)
		}, Value: v}
	default:
		return &Cmp{toSqlFunc: func(db *DB, column string) string {
			return fmt.Sprintf("JSON_CONTAINS(%s, ?)", column)
		}, Value: fmt.Sprintf("[%v]", v)}
	}
}

// CmpJsonTextLike 将 JSON 列整体转为文本后做包含匹配（用于判断 JSON 字符串数组是否含某元素）。
// 三方言实现：PG 需要显式 `::text` cast；MySQL/sqlite 的 JSON 列本身就是文本存储，直接 LIKE。
// 值会被包装为 %"v"%（带引号），避免误匹配子串（如 "text2" 命中 "text"）。
func CmpJsonTextLike(v string) *Cmp {
	return &Cmp{toSqlFunc: func(db *DB, column string) string {
		if GetDBType() == conf.Pgsql {
			return fmt.Sprintf("%s::text LIKE ?", column)
		}
		return fmt.Sprintf("%s LIKE ?", column)
	}, Value: `%"` + v + `"%`}
}

// json 数组中包含 v的值 或方式
func CmpJsonArrayOrHas[t any](v ...t) *Cmp {
	switch GetDBType() {
	case conf.Pgsql:
		// PostgreSQL 实现：列多为 type:json，先转 jsonb 再用 @> 判断数组含该字符串元素；
		// 值走参数（不拼进 SQL），也不能用 jsonpath（其中的 ? 会被 GORM 当作占位符）
		values := make([]any, 0, len(v))
		for _, val := range v {
			values = append(values, utils.ToString(val))
		}
		return &Cmp{toSqlFunc: func(db *DB, column string) string {
			var conditions []string
			for range v {
				conditions = append(conditions, fmt.Sprintf("%s::jsonb @> jsonb_build_array(?::text)", column))
			}
			return strings.Join(conditions, " OR ")
		}, Value: values}
	case conf.Sqlite:
		// sqlite 实现：json_each 展开后等值匹配，多值 OR
		return &Cmp{toSqlFunc: func(db *DB, column string) string {
			var conditions []string
			for range v {
				conditions = append(conditions,
					fmt.Sprintf("EXISTS (SELECT 1 FROM json_each(%s) WHERE json_each.value = ?)", column))
			}
			return strings.Join(conditions, " OR ")
		}, Value: utils.ToAnySlice(v)}

	default:
		return &Cmp{toSqlFunc: func(db *DB, column string) string {

			// MySQL 实现：使用 JSON_SEARCH 函数
			var conditions []string
			for range v {
				conditions = append(conditions,
					fmt.Sprintf("JSON_SEARCH(%s, 'all', ?) IS NOT NULL", column))
			}
			return strings.Join(conditions, " OR ")
		}, Value: utils.ToAnySlice(v)}
	}
}

// 过滤二进制比特位
func CmpBinEq(bit int64, isHigh int64) *Cmp {
	return &Cmp{toSqlFunc: func(db *DB, column string) string {
		return fmt.Sprintf("(%s >> %d) & 1 = ?", column, bit)
	}, Value: isHigh}
}

func CmpAnd(cs ...*Cmp) *Cmp {
	var values []any
	for _, v := range cs {
		values = append(values, v.ToValues()...)
	}
	return &Cmp{Value: values, toSqlFunc: func(db *DB, column string) string {
		var sqls []string
		for _, v := range cs {
			sqls = append(sqls, v.ToSql(db, column))
		}
		return strings.Join(sqls, " and ")
	}}
}

func CmpOr(cs ...*Cmp) *Cmp {
	var values []any
	for _, v := range cs {
		values = append(values, v.ToValues()...)
	}
	return &Cmp{Value: values, toSqlFunc: func(db *DB, column string) string {
		var sqls []string
		for _, v := range cs {
			sqls = append(sqls, v.ToSql(db, column))
		}
		return strings.Join(sqls, " or ")
	}}
}

// 大于=? 小于等于? 在xx之间
func CmpBtw(max any, min any) *Cmp {
	return &Cmp{
		Value: []any{max, min},
		toSqlFunc: func(db *DB, column string) string {
			return fmt.Sprintf("%s <= ? && %s >= ?", column, column)
		},
	}
}

func (g *Cmp) ToValues() []any {
	if g == nil {
		return nil
	}
	switch g.Value.(type) {
	case []any:
		return g.Value.([]any)
	case nil:
		return nil
	default:
		return []any{g.Value}
	}
}

func (g *Cmp) ToSql(db *DB, column string) string {
	if g == nil {
		return ""
	}
	return g.toSqlFunc(db, column)
}

func (g *Cmp) Where(db *DB, column string) *gorm.DB {
	if g != nil {
		db = db.Where(g.ToSql(db, column), g.ToValues()...)
	}
	return db
}
