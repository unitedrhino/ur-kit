package stores

import (
	"context"
	"errors"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/unitedrhino/ur-kit/sdks/go/share/ctxs"
	"github.com/unitedrhino/ur-kit/sdks/go/share/utils"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm/clause"
)

type AsyncInsert[t any] struct {
	db         *DB
	once       sync.Once
	insertChan chan *t
	pending    atomic.Int64 // 已入队未落库的数据量（Flush 等待依据）
	dropped    atomic.Int64 // 队列满被丢弃的数据量（诊断类数据丢弃优先于阻塞业务）
	config
}
type config struct {
	tableName string
	dbOpts    []func(db *DB) *DB
}

const (
	asyncExecMax = 200 //异步执行sql最大数量
	asyncRunMax  = 40
)

type Option func(in *config)

func NewAsyncInsert[t any](db *DB, tableName string, options ...Option) (a *AsyncInsert[t]) {
	a = &AsyncInsert[t]{
		insertChan: make(chan *t, asyncExecMax*10),
		db:         db,
		config: config{
			tableName: tableName,
		},
	}
	for _, option := range options {
		option(&a.config)
	}

	for i := 0; i < asyncRunMax; i++ {
		utils.Go(context.Background(), func() {
			a.asyncInsertRuntime()
		})
	}
	return a
}

func WithDBHandle(hs func(db *DB) *DB) Option {
	return func(in *config) {
		in.dbOpts = append(in.dbOpts, hs)
	}
}

func (a *AsyncInsert[t]) AsyncInsert(stu *t) {
	if a == nil || stu == nil {
		return
	}
	// 队列满时丢弃而不是阻塞：异步插入承载的是日志类诊断数据（hub log/status log 等），
	// 压测中曾因 chan 打满且发送方位于属性写库事务内，阻塞了近 9000 个 goroutine 并
	// 拖死数据库连接池（事务无法提交），导致业务全局雪崩。诊断数据可丢，业务不可堵。
	select {
	case a.insertChan <- stu:
		a.pending.Add(1)
	default:
		a.dropped.Add(1)
	}
}

// ErrQueueFull 异步插入队列在等待超时后仍无空间。供上层（属性/事件等不可
// 静默丢弃的业务数据）把「丢弃」转为「明确失败」：调用链回传错误 → 设备侧
// reply 非 200 → 重发兜底，业务数据不落进「静默丢」的黑洞。
var ErrQueueFull = errors.New("async insert queue full")

// asyncInsertBlockWait 队列满时 AsyncInsertE 的最长等待时长。必须有上限：
// 历史教训是无界阻塞会把一次瞬时拥塞放大为全局雪崩（9000 goroutine 挂死）。
// 也不能过大：等待占用调用方并发额度，系统上限 ≈ 并发数 / 等待时长
// （实测属性链路 300ms 时被锁到约 1700 msg/s，3500 msg/s 直接拥塞崩塌），
// 故取 50ms 只用于吸收瞬时积压，持续拥塞时快速失败交给重发兜底。
var asyncInsertBlockWait = 50 * time.Millisecond

func init() {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("ASYNC_INSERT_WAIT_MS"))); err == nil && v >= 0 {
		asyncInsertBlockWait = time.Duration(v) * time.Millisecond
	}
}

// AsyncInsertE 与 AsyncInsert 的语义差异：队列满时短暂等待（消化瞬时积压），
// 超时返回 ErrQueueFull 而不是静默丢弃。用于「不可静默丢弃」的业务数据
// （物模型事件等）；诊断类数据继续使用 AsyncInsert（丢弃优先，不阻塞业务）。
func (a *AsyncInsert[t]) AsyncInsertE(stu *t) error {
	if a == nil || stu == nil {
		return nil
	}
	// 先非阻塞试一次：绝大多数情况下队列有空位，避免为每条数据创建 timer。
	select {
	case a.insertChan <- stu:
		a.pending.Add(1)
		return nil
	default:
	}
	timer := time.NewTimer(asyncInsertBlockWait)
	defer timer.Stop()
	select {
	case a.insertChan <- stu:
		a.pending.Add(1)
		return nil
	case <-timer.C:
		a.dropped.Add(1)
		return ErrQueueFull
	}
}

// Flush 阻塞等待当前已入队的数据全部落库（测试收尾与优雅关闭场景使用）。
// 实现：轮询 pending 计数归零（AsyncInsert 入队 +1、exec 刷盘后 -N），
// 不修改既有异步行为；生产代码不调用此方法，不影响运行时性能。
func (a *AsyncInsert[t]) Flush() {
	if a == nil {
		return
	}
	deadline := time.Now().Add(10 * time.Second)
	for a.pending.Load() > 0 {
		if time.Now().After(deadline) {
			logx.Errorf("AsyncInsert.Flush 等待超时，pending=%d", a.pending.Load())
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (a *AsyncInsert[t]) asyncInsertRuntime() {
	r := rand.Intn(1000)
	tick := time.Tick(time.Second/2 + time.Millisecond*time.Duration(r))
	execCache := make([]*t, 0, asyncExecMax*2)
	exec := func() {
		// 单批写入 panic 只丢弃当前批次并让 worker 存活：worker 一旦死亡，
		// chan 将永久堆积并阻塞所有业务方的写库主链路（历史缺陷复盘）。
		defer func() {
			if rr := recover(); rr != nil {
				logx.Errorf("AsyncInsert[%s] exec panic, discard batch: %v", a.tableName, rr)
			}
			execCache = execCache[0:0]
		}()
		if len(execCache) == 0 {
			return
		}
		// 过滤 nil 元素：nil 曾触发 gorm create 回调空指针 panic 导致 worker 崩溃
		batch := execCache[:0]
		for _, e := range execCache {
			if e != nil {
				batch = append(batch, e)
			}
		}
		if len(batch) == 0 {
			return
		}
		db := a.db.WithContext(ctxs.WithRoot(context.Background()))
		if a.tableName != "" {
			db = db.Table(a.tableName)
		}
		if len(a.dbOpts) == 0 {
			db = db.Clauses(clause.OnConflict{DoNothing: true})
		} else {
			for _, opt := range a.dbOpts {
				db = opt(db)
			}
		}
		n := len(batch)
		err := db.CreateInBatches(batch, 100).Error
		if err != nil {
			logx.Error(err)
		}
		a.pending.Add(-int64(n)) // 刷盘完成，减少未落库计数
		if dropped := a.dropped.Swap(0); dropped > 0 {
			logx.Errorf("AsyncInsert[%s] queue full discarded %d diagnostics rows", a.tableName, dropped)
		}
	}
	for {
		select {
		case _ = <-tick:
			exec()
		case e := <-a.insertChan:
			execCache = append(execCache, e)
			if len(execCache) > asyncExecMax {
				exec()
			}
		}
	}
}
