package utils

import (
	"context"
	"sync"
	"time"
)

// 带过期时间的sync.map
type ExpMap struct {
	Map sync.Map
}

type CheckExp interface {
	IsTimeOut() bool
}

// NewExpMap 创建带过期清理的 Map，后台按 checkTime 周期清理过期条目
func NewExpMap(checkTime time.Duration) *ExpMap {
	expMap := ExpMap{}
	Go(context.Background(), func() {
		ticker := time.NewTicker(checkTime)
		defer ticker.Stop()
		for range ticker.C {
			expMap.Map.Range(func(key, value any) bool {
				v := value.(CheckExp)
				if v.IsTimeOut() {
					expMap.Map.Delete(key)
				}
				return true
			})
		}
	})
	return &expMap
}
