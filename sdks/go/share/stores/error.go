package stores

import (
	"github.com/unitedrhino/ur-kit/sdks/go/share/errors"
	"gorm.io/gorm"
	"strings"
)

func ErrFmt(err error) error {
	if err == nil {
		return nil
	}
	if err.Error() == "redis: nil" {
		return errors.NotFind
	}
	if _, ok := err.(*errors.CodeError); ok {
		return err
	}
	if err == gorm.ErrRecordNotFound {
		return errors.NotFind.WithStack(1)
	}
	// sqlite 唯一约束冲突错误串（glebarez/go-sqlite 报 "UNIQUE constraint failed: 表.列"），
	// 与 PG 23505 / MySQL "Duplicate entry"、"duplicate key" 一并识别为业务重复
	if strings.Contains(err.Error(), "23505") || strings.Contains(err.Error(), "Duplicate entry") || strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "UNIQUE constraint failed") {
		// PK 序列冲突是基础设施问题，非业务重复
		if strings.Contains(err.Error(), "_pkey") || strings.Contains(err.Error(), "PRIMARY'") {
			return errors.Database.AddDetail(err)
		}
		return errors.Duplicate.AddDetail(err)
	}
	return errors.Database.AddDetail(err)
}
