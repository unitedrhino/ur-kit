// 本文件提供跨实例单例执行锁 SingletonRun:基于 Redis SetnxEx 抢占「随机 token 锁」,
// 续期用 compare-and-expire Lua、释放用 compare-and-delete Lua,均先校验持有者 token。
// 保证同一 singletonKey 全集群同一时刻只有一个实例执行 f,且 f 结束(含 panic 恢复)后
// 锁必然可被其他实例接管,不会出现「孤儿续期」永久占用锁,也不会出现续期/释放覆盖他人锁。
package utils

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/kv"
)

// singletonLockKeyPrefix 单例锁在 Redis 中的 key 前缀,完整 key 形如 singleton:<singletonKey>
const singletonLockKeyPrefix = "singleton:"

// singletonLockTTLSeconds 锁 TTL(秒):持有实例崩溃停止续期后,其他实例最迟等待该时长即可接管。
// 必须显著大于续期周期,否则一次续期抖动就会导致锁过期易主。
const singletonLockTTLSeconds = 15

// 以下周期做成变量仅为并发测试注入短周期加速用例(见 singleton_test.go),生产代码不要修改默认值。
var (
	// singletonRenewInterval 续期间隔:每次以 compare-and-expire 校验 token 后刷新 TTL
	singletonRenewInterval = 6 * time.Second
	// singletonRetryInterval 抢锁失败(或 Redis 出错)后的重试间隔
	singletonRetryInterval = 6 * time.Second
	// singletonRenewRetry 每个续期 tick 内对 Redis 瞬时抖动的最大尝试次数:
	// 全部失败时下个 tick 仍会重试,但锁可能在 TTL 后过期被其他实例接管
	singletonRenewRetry = 3
)

// singletonRenewScript compare-and-expire 续期脚本:仅当锁仍归属当前 token 时刷新 TTL。
// 返回 1 表示续期成功;返回 0 表示锁不存在或已易主(绝不覆盖新持有者的锁,这正是修复
// 旧版 Setex 直接覆盖导致双主的关键)。
const singletonRenewScript = `
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("EXPIRE", KEYS[1], ARGV[2])
end
return 0
`

// singletonReleaseScript compare-and-delete 释放脚本:仅当锁仍归属当前 token 时删除。
// 返回 1 表示释放成功;返回 0 表示锁已易主或已过期(不得删除新持有者的锁)。
const singletonReleaseScript = `
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("DEL", KEYS[1])
end
return 0
`

// SingletonRun 以 Redis 分布式锁保证 singletonKey 对应任务全集群单实例执行,阻塞直到 f 返回。
//
// 流程:以随机 UUID token SetnxEx 抢锁(TTL singletonLockTTLSeconds),失败每
// singletonRetryInterval 重试,ctx 取消时放弃并直接返回(不调用 f);抢到锁后启动续期
// goroutine 每 singletonRenewInterval 用 compare-and-expire 校验 token 续期,f 返回(含
// panic 恢复)后停止续期并按 token 校验释放锁,锁已易主时只记日志、不覆盖新持有者的锁。
//
// 续期失败的取舍:仅记日志告警、不中止 f。原因:该锁承载调度核心等长周期任务,Redis 抖动
// 直接杀掉正在执行的任务造成的停摆,比短暂双主危害更大。剩余风险:Redis 持续不可用或续期
// 连续失败超过锁 TTL 后,锁会过期、其他实例可接管,形成最长约「TTL + 一个续期周期」的
// 双主窗口,期间两个实例可能同时执行 f,需依赖任务自身幂等兜底。
func SingletonRun(ctx context.Context, store kv.Store, singletonKey string, f func(ctx2 context.Context)) {
	key := singletonLockKeyPrefix + singletonKey
	// 随机 token 是锁持有者的唯一凭证:续期与释放都必须先比对 token,
	// 防止 Redis 抖动导致锁易主后,前任实例覆盖或误删新持有者的锁
	token := uuid.NewString()
	for { // 抢锁循环:定时任务为单例执行模式,没抢到的实例每隔 singletonRetryInterval 重试
		ok, err := store.SetnxExCtx(ctx, key, token, singletonLockTTLSeconds)
		if err != nil {
			logx.WithContext(ctx).Errorf("%s.Store.SetnxExCtx singletonKey:%v err:%v", FuncName(), key, err)
		}
		if ok { // 抢到锁了
			break
		}
		// 没抢到锁或 Redis 出错,等待后重试;ctx 取消则放弃执行,避免调用方无法退出
		if !sleepFor(ctx, singletonRetryInterval) {
			logx.WithContext(ctx).Infof("SingletonRun ctx canceled before acquiring singletonKey:%v", key)
			return
		}
	}
	logx.WithContext(ctx).Infof("SingletonRun start running singletonKey:%v", key)

	// 关闭 renewDone 后续期 goroutine 退出,f 结束(含 panic 恢复)后必须执行,防止孤儿续期。
	// SingletonRun 返回前等待续期 goroutine 退出,保证「先停续期、后释放锁」严格串行,
	// 也保证调用方在 SingletonRun 返回后可安全退出进程,不存在遗留后台任务。
	renewDone := make(chan struct{})
	var renewWG sync.WaitGroup
	renewWG.Add(1)
	Go(ctx, func() {
		defer renewWG.Done()
		ticker := time.NewTicker(singletonRenewInterval)
		defer ticker.Stop()
		for {
			select {
			case <-renewDone:
				return
			case <-ctx.Done(): // 服务退出时无需再维系锁,锁靠 TTL 自然过期
				return
			case <-ticker.C:
				for i := 0; i < singletonRenewRetry; i++ {
					// 续期必须 compare-and-expire:锁已易主时返回 0,绝不 Setex 覆盖新持有者的锁
					res, err := store.EvalCtx(ctx, singletonRenewScript, key, token, singletonLockTTLSeconds)
					if err == nil {
						if res == int64(1) {
							break // 续期成功
						}
						// 锁已易主/过期:本实例已不是持有者,仅告警,是否中止 f 的取舍见函数注释
						logx.WithContext(ctx).Errorf("%s renew lost lock ownership singletonKey:%v", FuncName(), key)
						break
					}
					// Redis 瞬时抖动:小重试兜底;连续失败超过 TTL 后锁会过期,风险见函数注释
					logx.WithContext(ctx).Errorf("%s.Store.EvalCtx renew singletonKey:%v err:%v", FuncName(), key, err)
				}
			}
		}
	})
	defer func() {
		close(renewDone)
		renewWG.Wait()
		// 按 token 校验释放:锁已易主/过期时返回 0,仅记日志,绝不删除新持有者的锁
		res, err := store.EvalCtx(ctx, singletonReleaseScript, key, token)
		if err != nil {
			logx.WithContext(ctx).Errorf("%s.Store.EvalCtx release singletonKey:%v err:%v", FuncName(), key, err)
			return
		}
		if res != int64(1) {
			logx.WithContext(ctx).Infof("SingletonRun release skipped, lock taken over singletonKey:%v", key)
		}
	}()
	f(ctx)
}

// sleepFor 等待 d 或直到 ctx 取消;返回 false 表示 ctx 已取消,调用方应放弃等待。
func sleepFor(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
