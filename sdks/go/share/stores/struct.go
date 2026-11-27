package stores

import (
	"fmt"
	"gorm.io/gorm"
	"time"
)

type Tree struct {
	ID       int64  `gorm:"column:id;type:bigint;primary_key;AUTO_INCREMENT;comment:主键" json:"id"`
	ParentID int64  `gorm:"column:parent_id;type:bigint;NOT NULL"`      // 上级区域ID(雪花ID)
	IDPath   string `gorm:"column:id_path;type:varchar(1024);NOT NULL"` // 1-2-3-的格式记录顶级区域到当前区域的路径
}

type TreeWithName struct {
	ID       int64  `gorm:"column:id;type:bigint;primary_key;AUTO_INCREMENT;comment:主键" json:"id"`
	ParentID int64  `gorm:"column:parent_id;type:bigint;NOT NULL"`        // 上级区域ID(雪花ID)
	IDPath   string `gorm:"column:id_path;type:varchar(1024);NOT NULL"`   // 1-2-3-的格式记录顶级区域到当前区域的路径
	NamePath string `gorm:"column:name_path;type:varchar(1024);NOT NULL"` // 1-2-3-的格式记录顶级区域到当前区域的路径
}

type IDPath struct {
	// 注意：索引列长度不得超过 768（utf8mb4 下单索引 3072 字节上限），否则 MySQL8 建表报 Error 1071
	IDPath string `gorm:"column:id_path;type:varchar(768);index"` // 1-2-3-的格式记录顶级到当前的路径
	ID     int64  `gorm:"column:id;type:bigint;index"`            //2是未分类,未使用的,1是根节点
}
type IDPathWithUpdate struct {
	// 注意：索引列长度不得超过 768（utf8mb4 下单索引 3072 字节上限），否则 MySQL8 建表报 Error 1071
	IDPath      string    `gorm:"column:id_path;type:varchar(768);index"` // 1-2-3-的格式记录顶级到当前的路径
	ID          int64     `gorm:"column:id;type:bigint;index"`            //2是未分类,未使用的,1是根节点
	UpdatedTime time.Time `gorm:"column:updated_time;autoUpdateTime"`
}

type IDPathFilter struct {
	IDPath     string
	ID         int64
	NoParentID int64
	ParentID   int64
}

func (i *IDPathFilter) Filter(db *gorm.DB, prefix string) *gorm.DB {
	if i == nil {
		return db
	}
	if i.ID != 0 {
		col := "id"
		if prefix != "" {
			col = Col(prefix + "_id")
		}
		db = db.Where(fmt.Sprintf("%s = ?", col), i.ID)
	}
	if i.NoParentID != 0 {
		col := "id"
		if prefix != "" {
			col = Col(prefix + "_id")
		}
		db = db.Where(fmt.Sprintf("%s != ?", col), i.NoParentID)
	}
	if i.IDPath != "" {
		col := "id_path"
		if prefix != "" {
			col = Col(prefix + "_id_path")
		}
		db = db.Where(fmt.Sprintf("%s like ?", col), i.IDPath+"%")
	}
	if i.ParentID != 0 {
		col := "parent_id"
		if prefix != "" {
			col = Col(prefix + "_parent_id")
		}
		db = db.Where(fmt.Sprintf("%s = ?", col), i.ParentID)
	}
	return db
}
