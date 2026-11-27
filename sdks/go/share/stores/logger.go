// 本文件将 GORM 日志转交 logx；普通 SQL 只在 Info 实际启用后生成正文和调用栈。
package stores

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/unitedrhino/ur-kit/sdks/go/share/utils"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm/logger"
)

var (
	SlowThreshold             time.Duration = 500 * time.Millisecond
	ParameterizedQueries      bool          = false
	IgnoreRecordNotFoundError bool          = true
)

type Log struct {
	LogLevel logger.LogLevel
}

func NewLog(LogLevel logger.LogLevel) *Log {
	return &Log{LogLevel: LogLevel}
}

func (l *Log) LogMode(level logger.LogLevel) logger.Interface {
	newlogger := *l
	newlogger.LogLevel = level
	return &newlogger
}

func (l *Log) Info(ctx context.Context, s string, i ...interface{}) {
	if l.LogLevel >= logger.Info {
		logx.WithContext(ctx).WithCallerSkip(1).Infow(utils.FileWithLineNum(), logx.Field("body", fmt.Sprintf(s, i...)))
	}
}

func (l *Log) Warn(ctx context.Context, s string, i ...interface{}) {
	if l.LogLevel >= logger.Warn {
		logx.WithContext(ctx).WithCallerSkip(1).Errorw(utils.FileWithLineNum(), logx.Field("body", fmt.Sprintf(s, i...)))
	}
}

func (l *Log) Error(ctx context.Context, s string, i ...interface{}) {
	if l.LogLevel >= logger.Error {
		logx.WithContext(ctx).WithCallerSkip(1).Errorw(utils.FileWithLineNum(), logx.Field("body", fmt.Sprintf(s, i...)))
	}
}

func (l *Log) ParamsFilter(ctx context.Context, sql string, params ...interface{}) (string, []interface{}) {
	if ParameterizedQueries {
		return sql, nil
	}
	return sql, params
}

// traceLogContext 只在单次同步 Trace 内持有延迟字段，不修改调用方上下文或其字段切片。
type traceLogContext struct {
	context.Context
	fields context.Context
}

// Value 让原上下文字段仍排在 SQL 字段之后，保持与原 Infow 相同的同名字段覆盖顺序。
func (c *traceLogContext) Value(key any) any {
	if c.fields != nil {
		if fields, ok := c.fields.Value(key).([]logx.LogField); ok {
			if inherited, ok := c.Context.Value(key).([]logx.LogField); ok {
				merged := make([]logx.LogField, 0, len(fields)+len(inherited))
				merged = append(merged, fields...)
				return append(merged, inherited...)
			}
			return fields
		}
	}
	return c.Context.Value(key)
}

// Trace 保留错误、慢 SQL 和未命中分支的优先级；Info 被过滤时不调用 SQL 正文回调。
func (l *Log) Trace(ctx context.Context, begin time.Time, fc func() (sql string, rowsAffected int64), err error) {
	if l.LogLevel <= logger.Silent {
		return
	}
	elapsed := time.Since(begin)
	switch {
	case err != nil && l.LogLevel >= logger.Error && (!errors.Is(err, logger.ErrRecordNotFound) || !IgnoreRecordNotFoundError):
		sql, rows := fc()
		useTime := fmt.Sprintf("%v ms", float64(elapsed.Nanoseconds())/1e6)
		logx.WithContext(ctx).Errorw("errorSql", logx.Field("call", utils.FileWithLineNum()), logx.Field("sql", sql),
			logx.Field("useTime", useTime), logx.Field("rows", rows), logx.Field("err", err))
	case elapsed > SlowThreshold && SlowThreshold != 0 && l.LogLevel >= logger.Warn:
		sql, rows := fc()
		useTime := fmt.Sprintf("%v ms", float64(elapsed.Nanoseconds())/1e6)
		slowLog := fmt.Sprintf("slowSql >= %v", SlowThreshold)
		logx.WithContext(ctx).Sloww(slowLog, logx.Field("call", utils.FileWithLineNum()), logx.Field("sql", sql),
			logx.Field("useTime", useTime), logx.Field("rows", rows))
	case l.LogLevel == logger.Info:
		// Infofn 由 logx 按当前级别同步调用，字段容器只属于本次 Trace，不能复用或异步修改。
		if ctx == nil {
			ctx = context.Background()
		}
		traceCtx := &traceLogContext{Context: ctx}
		logx.WithContext(traceCtx).Infofn(func() any {
			sql, rows := fc()
			traceCtx.fields = logx.ContextWithFields(context.Background(),
				logx.Field("call", utils.FileWithLineNum()), logx.Field("sql", sql),
				logx.Field("useTime", fmt.Sprintf("%v ms", float64(elapsed.Nanoseconds())/1e6)), logx.Field("rows", rows))
			return "traceSql"
		})
	}
}
