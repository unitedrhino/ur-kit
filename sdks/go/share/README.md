# Go 共享基础库

本目录是 SaaS 平台 `share` 基础包的公开导出，供独立应用（结构监测、电子合同等）在不依赖 SaaS 私有源码的前提下复用配置加载、数据库访问、上下文、错误处理等基础设施。

## 包含内容

| 包 | 用途 |
|---|---|
| `conf` | 配置结构定义与加载 |
| `conf/...` | 配置子项 |
| `ctxs` | 请求上下文（租户、项目、用户身份） |
| `def` | 平台公共枚举与常量 |
| `errors` | 统一错误码与错误包装 |
| `i18ns` | 多语言资源 |
| `interceptors` | gRPC 一元拦截器（上下文、错误） |
| `result` | HTTP 结果封装 |
| `services` | 服务注册辅助 |
| `stores` | 数据库、缓存、时序库访问封装 |
| `utils` | 通用工具 |
| `utils/internal/copier` | 结构体拷贝 |
| `utils/notify` | 通知辅助 |

## 导入方式

```go
import (
    "github.com/unitedrhino/ur-kit/sdks/go/share/conf"
    "github.com/unitedrhino/ur-kit/sdks/go/share/stores"
)
```

不要导入 SaaS 仓的 `gitee.com/unitedrhino/share/...`，那需要私有仓权限。

## 来源与同步

内容自 SaaS 仓 `backend/share/` 导出，导出时把包内 import 由 `gitee.com/unitedrhino/share/...` 改写为 `github.com/unitedrhino/ur-kit/sdks/go/share/...`。

- 导出范围是按独立应用实际依赖闭包裁剪的子集，不是 `backend/share` 全量；`opuscodec`、`h264`、`h265`、`oss` 等依赖本地三方库或 CGO 的包未纳入。
- 上游变更需要重新导出并在本仓提交，遵循既有版本标签策略；消费方按标签锁定版本。
- 改动本目录前先确认上游是否同步，避免与 SaaS 仓产生分叉。
