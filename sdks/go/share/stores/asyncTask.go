package stores

import (
	"context"

	"github.com/unitedrhino/ur-kit/sdks/go/share/utils"
	"github.com/zeromicro/go-zero/core/logx"
)

type AsyncTask struct {
	ch chan func()
}

func NewAsyncTask(workers, queueSize int) *AsyncTask {
	if workers <= 0 {
		workers = 8
	}
	if queueSize <= 0 {
		queueSize = 4096
	}
	a := &AsyncTask{
		ch: make(chan func(), queueSize),
	}
	for i := 0; i < workers; i++ {
		utils.Go(context.Background(), a.run)
	}
	return a
}

func (a *AsyncTask) Submit(task func()) bool {
	if a == nil || task == nil {
		return false
	}
	select {
	case a.ch <- task:
		return true
	default:
		return false
	}
}

func (a *AsyncTask) run() {
	for task := range a.ch {
		func() {
			defer utils.Recover(context.Background())
			task()
		}()
	}
}

func LogAsyncTaskDrop(ctx context.Context, name string) {
	logx.WithContext(ctx).Errorf("async task queue full: %s", name)
}
