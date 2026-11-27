package stores

import (
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/unitedrhino/ur-kit/sdks/go/share/conf"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

var columnCache sync.Map

func SetColumns(db *DB, value any, index string) (ret []clause.Column) {
	s, err := schema.Parse(value, &columnCache, db.NamingStrategy)
	if err != nil {
		panic(err) //生产阶段不应该报错
	}
	for _, field := range s.Fields {
		t := field.TagSettings["UNIQUEINDEX"]
		if t == "" || t != index {
			continue
		}
		ret = append(ret, clause.Column{
			Name: field.DBName,
		})
	}
	return
}

func SetColumnsWithPg(db *DB, value any, index string) (ret []clause.Column) {
	if rlDBType != conf.Pgsql {
		return []clause.Column{}
	}
	return SetColumns(db, value, index)
}

func SetWithPg[v any](value v, def v) v {
	if rlDBType != conf.Pgsql {
		return def
	}
	return value
}

func GetField(val reflect.Value, bindNames ...string) (ret reflect.Value) {
	var field interface{}
	for _, bindName := range bindNames {
		ele := val
		if !(val.Kind() == reflect.Struct) {
			ele = val.Elem()
			if !ele.IsValid() {
				return ele
			}
		}

		ret = ele.FieldByName(bindName)
		if !ret.IsValid() {
			return
		}
		field = ret.Interface()
		val = reflect.ValueOf(field)
	}
	return
}

func SetValue[valT any](stmt *gorm.Statement, fieldName string, v valT) {
	f := stmt.Schema.FieldsByName[fieldName]
	if f == nil {
		return
	}
	destV := reflect.ValueOf(stmt.Dest)
	if destV.Kind() == reflect.Array || destV.Kind() == reflect.Slice {
		for i := 0; i < destV.Len(); i++ {
			dest := destV.Index(i)
			field := GetField(dest, f.BindNames...)
			if !field.IsZero() { //只有root权限的租户可以设置为其他租户
				continue
			}
			field.Set(reflect.ValueOf(v))
		}
		return
	}
	field := GetField(destV, f.BindNames...)
	if !field.IsZero() { //只有root权限的租户可以设置为其他租户
		return
	}
	field.Set(reflect.ValueOf(v))
}

// isPKViolation 判断是否为主键序列冲突（非业务唯一约束冲突）
func isPKViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	isDup := strings.Contains(msg, "23505") || strings.Contains(msg, "duplicate key") || strings.Contains(msg, "Duplicate entry")
	// PostgreSQL PK 约束名: {table}_pkey   MySQL PK 标识: 'PRIMARY'
	isPK := strings.Contains(msg, "_pkey") || strings.Contains(msg, "PRIMARY'")
	return isDup && isPK
}

// syncPKSequence 重置主键序列为 MAX(id)+1，修复序列失步
func syncPKSequence(db *DB, value any) {
	s, err := schema.Parse(value, &columnCache, db.NamingStrategy)
	if err != nil || s.PrioritizedPrimaryField == nil {
		return
	}
	db.Exec(fmt.Sprintf(
		`SELECT setval('%s_%s_seq', (SELECT COALESCE(MAX(%s), 0) + 1 FROM %s))`,
		s.Table, s.PrioritizedPrimaryField.DBName,
		s.PrioritizedPrimaryField.DBName, s.Table,
	))
}

// InsertWithPgAutoFix 在 PostgreSQL 下检测 PK 序列冲突时自动修复序列并重试一次。
// db 为当前事务连接，非 PK 冲突（业务唯一约束）直接返回原始错误，由上层 ErrFmt 处理。
func InsertWithPgAutoFix(db *DB, value any) error {
	if rlDBType != conf.Pgsql {
		return db.Create(value).Error
	}
	// 设置 savepoint，确保失败后可回滚到此状态重试
	db.Exec("SAVEPOINT sp_seq_fix")
	result := db.Create(value)
	if result.Error == nil {
		db.Exec("RELEASE SAVEPOINT sp_seq_fix")
		return nil
	}
	if !isPKViolation(result.Error) {
		db.Exec("RELEASE SAVEPOINT sp_seq_fix")
		return result.Error // 业务唯一约束冲突，不处理
	}
	// PK 序列冲突：回滚到 savepoint，修复序列，重试
	db.Exec("ROLLBACK TO SAVEPOINT sp_seq_fix")
	syncPKSequence(db, value)
	return db.Create(value).Error
}

// 待完善,pg批量导入之后序列未更新
func CreateInBatches(db *DB, value any, batchSize int) error {
	db = db.Session(&gorm.Session{}) //如果不加,pg会报错,模型不更新
	if rlDBType == conf.Pgsql {
		// 老库升级时序列可能落后于现存数据，批量 upsert 会先撞主键约束。
		syncPKSequence(db, value)
	}
	db = db.CreateInBatches(value, batchSize)
	if db.Error != nil {
		return db.Error
	}
	if rlDBType == conf.Pgsql {
		s, err := schema.Parse(value, &columnCache, db.NamingStrategy)
		if err != nil {
			return err
		}
		if s.PrioritizedPrimaryField != nil {
			db.Model(value).Exec(fmt.Sprintf(`SELECT setval( '%s_%s_seq',(SELECT COALESCE(MAX(%s), 0) + 1 FROM %s));`,
				s.Table, s.PrioritizedPrimaryField.DBName, s.PrioritizedPrimaryField.DBName, s.Table))
		}

	}
	return nil
}

// InsertWithPKBackfill 插入单条记录并保证整型主键回填到模型。
// PG/MySQL 驱动插入后原生回填，直接 Create；sqlite 下 BIGINT 主列不回填
// （仅 INTEGER PRIMARY KEY 才是 rowid 别名），通过 last_insert_rowid 取回 rowid
// 同步主键列并回填模型字段。
// 适用：插入后立刻需要使用主键的场景（如拼接对象存储目录、访问 URL）。
// 与 testkit.Insert 的 sqlite 回填逻辑同源；放 stores 层是为了遵守
// 「方言差异收敛到 share/stores」的约束，repo/业务层不得自行写方言分支。
func InsertWithPKBackfill(db *DB, value any) error {
	if err := db.Create(value).Error; err != nil {
		return err
	}
	if rlDBType != conf.Sqlite {
		return nil
	}
	s, err := schema.Parse(value, &columnCache, db.NamingStrategy)
	if err != nil || len(s.PrimaryFields) == 0 {
		return err
	}
	pk := s.PrimaryFields[0]
	v := reflect.ValueOf(value)
	if v.Kind() != reflect.Ptr {
		return nil
	}
	f := v.Elem().FieldByName(pk.Name)
	// 仅处理可回填的整型主键；显式赋值（非零）时 sqlite 按给定值写入，无需回填
	if !f.IsValid() || !f.CanSet() || f.Kind() < reflect.Int || f.Kind() > reflect.Int64 || f.Int() != 0 {
		return nil
	}
	var rowID int64
	if err := db.Raw("SELECT last_insert_rowid()").Scan(&rowID).Error; err != nil {
		return err
	}
	if err := db.Exec(fmt.Sprintf("UPDATE %s SET %s = ? WHERE rowid = ?", s.Table, pk.DBName), rowID, rowID).Error; err != nil {
		return err
	}
	f.SetInt(rowID)
	return nil
}
