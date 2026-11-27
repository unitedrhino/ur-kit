package ctxs

import (
	"context"
	"sync"

	"github.com/unitedrhino/ur-kit/sdks/go/share/errors"
	"github.com/zeromicro/go-zero/core/logx"
)

// ResourceProvider 定义资源提供者接口
// 用于加载和管理用户所拥有的资源（如项目、区域、店铺等）
type ResourceProvider interface {
	// Name 返回资源提供者的唯一标识符
	Name() string

	// Load 加载用户拥有的资源数据
	Load(ctx context.Context, uc *UserCtx) (interface{}, error)

	// Check 检查用户是否拥有指定资源的访问权限
	Check(ctx context.Context, uc *UserCtx, resource string, action string) error
}

// ResourceRegistry 资源提供者注册表
type ResourceRegistry struct {
	mu        sync.RWMutex
	providers map[string]ResourceProvider
}

var globalRegistry = &ResourceRegistry{
	providers: make(map[string]ResourceProvider),
}

// RegisterResourceProvider 注册资源提供者
func RegisterResourceProvider(provider ResourceProvider) {
	globalRegistry.mu.Lock()
	defer globalRegistry.mu.Unlock()
	globalRegistry.providers[provider.Name()] = provider
}

// GetResourceProvider 获取已注册的资源提供者
func GetResourceProvider(name string) (ResourceProvider, bool) {
	globalRegistry.mu.RLock()
	defer globalRegistry.mu.RUnlock()
	provider, ok := globalRegistry.providers[name]
	return provider, ok
}

// ListProviders 列出所有已注册的资源提供者名称
func ListProviders() []string {
	globalRegistry.mu.RLock()
	defer globalRegistry.mu.RUnlock()
	names := make([]string, 0, len(globalRegistry.providers))
	for name := range globalRegistry.providers {
		names = append(names, name)
	}
	return names
}

// LoadResource 加载指定资源提供者的资源到 UserCtx
func LoadResource(ctx context.Context, uc *UserCtx, providerName string) error {
	provider, ok := GetResourceProvider(providerName)
	if !ok {
		return errors.System.AddMsgf("resource provider %s not found", providerName)
	}
	data, err := provider.Load(ctx, uc)
	if err != nil {
		return err
	}
	uc.SetResource(providerName, data)
	return nil
}

// LoadAllResources 加载所有已注册的资源提供者的资源
func LoadAllResources(ctx context.Context, uc *UserCtx) {
	for _, name := range ListProviders() {
		if err := LoadResource(ctx, uc, name); err != nil {
			logx.WithContext(ctx).Errorf("Failed to load resource %s: %v", name, err)
		}
	}
}
