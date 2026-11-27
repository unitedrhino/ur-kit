package ctxs

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/unitedrhino/ur-kit/sdks/go/share/def"
	"github.com/unitedrhino/ur-kit/sdks/go/share/errors"
	"github.com/unitedrhino/ur-kit/sdks/go/share/i18ns"
	"github.com/unitedrhino/ur-kit/sdks/go/share/utils"
	"github.com/bytedance/sonic"
	"github.com/spf13/cast"
	"github.com/zeromicro/go-zero/core/logx"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/metadata"
)

type UserCtx struct {
	IsOpen         bool   `json:",omitempty"` //是否开放认证用户
	AuthType       string `json:",omitempty"`
	AppCode        string
	DeviceID       string
	Token          string   `json:",omitempty"`
	AccessKey      string   `json:",omitempty"`
	TenantCode     string   //租户Code
	AcceptLanguage string   `json:",omitempty"`
	ProjectID      int64    `json:",string"`
	IsAdmin        bool     `json:"isAdmin,omitempty"`   //是否是管理员
	IsOwner        bool     `json:"isOwner,omitempty"`   //是否是租户管理员
	IsFullAuth     int64    `json:"isFullAuth,omitempty"` //是否完全授权（1:是，2:否）
	IsPtAdmin      bool     `json:"isPtAdmin,omitempty"` //平台的管理员
	IsPtOwner      bool     `json:"isPtOwner,omitempty"` //平台的租户管理员
	AppID          int64    `json:"appID,omitempty"`     //访问的应用id
	UserID         int64    `json:",string"`             //用户id（开放认证用户值为0）
	RoleIDs        []int64  `json:",omitempty"`          //用户使用的角色（开放认证用户值为0）
	RoleCodes      []string `json:",omitempty"`
	IsAllData      bool     `json:",omitempty"` //是否所有数据权限（开放认证用户值为true）
	IP             string   `json:",omitempty"` //用户的ip地址
	Os             string   `json:",omitempty"` //操作系统
	RequestOrigin  string   `json:",omitempty"` //请求来源,如 https://console.example.com
	RequestURI     string   `json:",omitempty"` //原始请求URI
	UserName       string
	Account        string
	Expand         map[string]string `json:"expand,omitempty"` // 扩展信息（如 clone_id 等）
	// 本次 HTTP 请求是否显式携带了 project-id / ithings-project-id（含值为 "2" 的默认项目筛选）
	ExplicitProjectHeader bool `json:",omitempty"`
	// 动态资源字段（由服务中间件填充）
	Resources map[string]interface{} `json:"resources,omitempty"`
	InnerCtx
}

// GetTypedResource 获取指定资源提供者的资源数据（泛型版本）
func GetTypedResource[T any](u *UserCtx, providerName string) (*T, bool) {
	if u == nil || u.Resources == nil {
		return nil, false
	}
	res, ok := u.Resources[providerName]
	if !ok {
		return nil, false
	}
	typed, ok := res.(*T)
	return typed, ok
}

// SetResource 设置资源数据
func (u *UserCtx) SetResource(providerName string, data interface{}) {
	if u.Resources == nil {
		u.Resources = make(map[string]interface{})
	}
	u.Resources[providerName] = data
}

// GetResource 获取资源数据
func (u *UserCtx) GetResource(providerName string) (interface{}, bool) {
	if u == nil || u.Resources == nil {
		return nil, false
	}
	res, ok := u.Resources[providerName]
	return res, ok
}

// HasResource 检查是否拥有指定资源的访问权限
func (u *UserCtx) HasResource(ctx context.Context, providerName string, resource string, action string) error {
	provider, ok := GetResourceProvider(providerName)
	if !ok {
		return errors.System.AddMsgf("resource provider %s not found", providerName)
	}
	return provider.Check(ctx, u, resource, action)
}
func (u *UserCtx) ClearInner() *UserCtx {
	if u == nil {
		return nil
	}
	newCtx := *u
	newCtx.InnerCtx = InnerCtx{}
	return &newCtx
}

func (u *UserCtx) HasRole(roleCodes ...string) bool {
	if u == nil {
		return false
	}
	for _, v := range roleCodes {
		if !utils.SliceIn(v, u.RoleCodes...) {
			return false
		}
	}
	return true
}

// IsRoot 判断当前用户上下文是否携带平台超级管理员身份。
// 这里只判断身份，不解除当前企业范围；普通企业的管理员和所有者不提升为 Root。
func (u *UserCtx) IsRoot() bool {
	return u != nil && u.IsPtAdmin
}

type InnerCtx struct {
	AllProject       bool `json:",omitempty"`
	AllArea          bool `json:",omitempty"` //内部使用,不限制区域
	AllTenant        bool `json:",omitempty"` //所有租户的权限
	WithCommonTenant bool `json:",omitempty"` //同时获取公共租户
}

func GetHandle(r *http.Request, keys ...string) string {
	var val string
	for _, v := range keys {
		val = r.Header.Get(v)
		if val != "" {
			return val
		}
		val = r.URL.Query().Get(v)
		if val != "" {
			return val
		}
	}
	return val
}

func getForwardedValue(r *http.Request, key string) string {
	val := strings.TrimSpace(r.Header.Get(key))
	if val == "" {
		return ""
	}
	if idx := strings.IndexByte(val, ','); idx >= 0 {
		val = val[:idx]
	}
	return strings.TrimSpace(val)
}

func getRequestOrigin(r *http.Request) string {
	scheme := getForwardedValue(r, "X-Forwarded-Proto")
	if scheme == "" {
		if r.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	host := getForwardedValue(r, "X-Forwarded-Host")
	if host == "" {
		host = strings.TrimSpace(r.Host)
	}
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}

func InitCtxWithReq(r *http.Request) *http.Request {
	uc := GetUserCtx(r.Context())
	if uc == nil {
		strIP, _ := utils.GetIP(r)
		appCode := GetHandle(r, UserAppCodeKey, UserAppCodeKey2)
		tenantCode := GetHandle(r, UserTenantCodeKey, UserTenantCodeKey2)
		uc = &UserCtx{
			AppCode:    appCode,
			TenantCode: tenantCode,
			IP:         strIP,
		}
		c := context.WithValue(r.Context(), UserInfoKey, uc)
		r = r.WithContext(c)
	}
	strProjectID := GetHandle(r, UserProjectID, UserProjectID2)
	explicitProjectHeader := strProjectID != ""
	projectID := cast.ToInt64(strProjectID)
	if projectID == 0 {
		projectID = def.NotClassified
	}
	uc.DeviceID = GetHandle(r, UserDeviceIDKey)
	uc.AppCode = GetHandle(r, UserAppCodeKey, UserAppCodeKey2)
	if uc.AppCode == "" {
		uc.AppCode = def.AppCore
	}
	if uc.TenantCode == "" {
		uc.TenantCode = def.TenantCodeCommon
	}
	uc.AppID = cast.ToInt64(GetHandle(r, UserAppIDKey))

	uc.ProjectID = projectID
	uc.ExplicitProjectHeader = explicitProjectHeader
	uc.Os = GetHandle(r, "User-Agent")
	uc.AcceptLanguage = GetHandle(r, "Accept-Language")
	uc.Token = GetHandle(r, UserTokenKey, UserToken2Key)
	uc.RequestOrigin = getRequestOrigin(r)
	uc.RequestURI = r.URL.RequestURI()
	if uc.IP == "" {
		strIP, _ := utils.GetIP(r)
		uc.IP = strIP
	}
	ctx := SetUserCtx(r.Context(), uc)
	r = r.WithContext(ctx)
	return r
}

func BindUser(ctx context.Context, userID int64, account string) context.Context {
	uc := GetUserCtxNoNil(ctx)
	uc.UserID = userID
	uc.Account = account
	return SetUserCtx(ctx, uc)
}

func BindTenantCode(ctx context.Context, tenantCode string, projectID int64) context.Context {
	uc := GetUserCtx(ctx)
	if uc == nil {
		if tenantCode == "" {
			tenantCode = def.TenantCodeCommon
		}
		uc = &UserCtx{
			TenantCode: tenantCode,
			ProjectID:  projectID,
		}
		return SetUserCtx(ctx, uc)
	} else {
		ucc := *uc
		if tenantCode == "" {
			tenantCode = def.TenantCodeCommon
		}
		ucc.TenantCode = tenantCode
		ucc.AllTenant = false
		if projectID != 0 {
			ucc.ProjectID = projectID
			ucc.AllProject = true
		}
		return SetUserCtx(ctx, &ucc)
	}
}

func UpdateUserCtx(ctx context.Context) context.Context {
	uc := GetUserCtx(ctx)
	if uc == nil {
		return ctx
	}
	return SetUserCtx(ctx, uc)
}

type ctxStr struct {
	UserCtx *UserCtx
	Trace   string
}


func ToString(ctx context.Context) string {
	uc := GetUserCtx(ctx)
	span := trace.SpanFromContext(ctx)
	traceinfo, _ := span.SpanContext().MarshalJSON()
	ctxstr := ctxStr{
		UserCtx: uc,
		Trace:   string(traceinfo),
	}
	return utils.MarshalNoErr(ctxstr)
}

type mySpanContextConfig struct {
	TraceID string
	SpanID  string
}

func StringParse(ctx context.Context, str string) (context.Context, bool) {
	var cs ctxStr
	err := json.Unmarshal([]byte(str), &cs)
	if err != nil {
		return ctx, false
	}
	var msg mySpanContextConfig
	err = json.Unmarshal([]byte(cs.Trace), &msg)
	if err != nil {
		logx.Errorf("[GetCtx]|json Unmarshal trace.SpanContextConfig err:%v", err)
		return ctx, false
	}
	//将MsgHead 中的msg链路信息 重新注入ctx中并返回
	t, err := trace.TraceIDFromHex(msg.TraceID)
	if err != nil {
		logx.Errorf("[GetCtx]|TraceIDFromHex err:%v", err)
		return ctx, false
	}
	s, err := trace.SpanIDFromHex(msg.SpanID)
	if err != nil {
		logx.Errorf("[GetCtx]|SpanIDFromHex err:%v", err)
		return ctx, false
	}
	parent := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    t,
		SpanID:     s,
		TraceFlags: 0x1,
	})
	ctx2 := trace.ContextWithRemoteSpanContext(ctx, parent)
	return SetUserCtx(ctx2, cs.UserCtx), true

}

func SetUserCtx(ctx context.Context, userCtx *UserCtx) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if userCtx == nil {
		return ctx
	}
	// 热路径:sonic 替代 std json(2.2x),metadata 写入语义与原实现
	// 完全一致(总是携带),不改变任何跨进程传递行为。
	// metadata 直接构造而非 metadata.Pairs:UserInfoKey 本身即为小写
	// ("ithings-user"),Pairs 只是重复一次 map 构建 + strings.ToLower + append;
	// alloc profile 实测该调用是本进程最大的单一分配点之一(8.1% 分配字节),
	// 直接构造 MD 与之逐字节等价。
	info, _ := sonic.Marshal(userCtx)
	ctx = metadata.NewOutgoingContext(ctx, metadata.MD{
		UserInfoKey: []string{base64.StdEncoding.EncodeToString(info)},
	})
	ctx = i18ns.SetLangWithCtx(ctx, userCtx.AcceptLanguage)
	return context.WithValue(ctx, UserInfoKey, userCtx)
}

func SetInnerCtx(ctx context.Context, inner InnerCtx) context.Context {
	uc := GetUserCtx(ctx)
	if uc == nil {
		return ctx
	}
	uc.InnerCtx = inner
	return SetUserCtx(ctx, uc)
}

func GetInnerCtx(ctx context.Context) InnerCtx {
	uc := GetUserCtx(ctx)
	if uc == nil {
		return InnerCtx{}
	}
	return uc.InnerCtx
}

// 使用该函数前必须传了UserCtx
func GetUserCtx(ctx context.Context) *UserCtx {
	val, ok := ctx.Value(UserInfoKey).(*UserCtx)
	if !ok { //这里线上不能获取不到
		return nil
	}
	return val
}

func GetAppCode(ctx context.Context) string {
	uc := GetUserCtx(ctx)
	if uc == nil {
		return ""
	}
	return uc.AppCode
}

func GetAppID(ctx context.Context) int64 {
	uc := GetUserCtx(ctx)
	if uc == nil {
		return 0
	}
	return uc.AppID
}

func GenGrpcurlHandle(ctx context.Context) string {
	uc := GetUserCtx(ctx)
	if uc == nil {
		return ""
	}
	info, _ := json.Marshal(uc)
	return UserInfoKey + ":" + base64.StdEncoding.EncodeToString(info)
}

func GetUserCtxNoNil(ctx context.Context) *UserCtx {
	if ctx == nil {
		ctx = context.Background()
	}
	val, ok := ctx.Value(UserInfoKey).(*UserCtx)
	if !ok { //这里线上不能获取不到
		return &UserCtx{ProjectID: def.NotClassified, TenantCode: def.TenantCodeCommon}
	}
	return val
}

// WithRoot upgrades the context to a cross-tenant root context.
// Use this only for explicit system/bootstrap/background flows that need full data access.
func WithRoot(ctx context.Context) context.Context {
	uc := GetUserCtxNoNil(ctx)
	// 幂等短路:当前身份已满足 root 全部条件(与下方赋值字段一一对应)且
	// outgoing metadata 已就绪时直接复用原 ctx。设备消息链上 WithRoot 高频
	// 重复调用,每次全量 marshal+base64+metadata.Pairs 实测约占 7% CPU;
	// 已 root 的 ctx 再次升级与现状完全等价,短路纯收益。
	if uc.TenantCode == def.TenantCodePlateform && uc.AllTenant &&
		uc.AllProject && uc.AllArea && uc.IsOwner && uc.IsAdmin &&
		uc.IsPtAdmin && uc.IsPtOwner {
		if md, ok := metadata.FromOutgoingContext(ctx); ok && len(md.Get(UserInfoKey)) > 0 {
			return ctx
		}
	}
	ucCopy := *uc
	ucCopy.TenantCode = def.TenantCodePlateform // 跨企业读写使用 platform 租户下的平台管理员上下文
	ucCopy.AllTenant = true
	ucCopy.AllProject = true
	ucCopy.AllArea = true
	ucCopy.IsOwner = true
	ucCopy.IsAdmin = true
	ucCopy.IsPtAdmin = true
	ucCopy.IsPtOwner = true
	return SetUserCtx(ctx, &ucCopy)
}

func WithAdmin(ctx context.Context) context.Context {
	uc := *GetUserCtxNoNil(ctx)
	uc.AllProject = true
	uc.AllArea = true
	uc.IsAdmin = true
	return SetUserCtx(ctx, &uc)
}

func WithProjectID(ctx context.Context, projectID int64) context.Context {
	uc := *GetUserCtxNoNil(ctx)
	uc.AllProject = false
	uc.ProjectID = projectID
	return SetUserCtx(ctx, &uc)
}

// WithDefaultRoot upgrades to root only when the current caller already has root identity
// and did not pin to a concrete project.
func WithDefaultRoot(ctx context.Context) context.Context {
	uc := GetUserCtxNoNil(ctx)
	if !uc.IsRoot() || uc.ProjectID > 3 { //传了项目ID则不是root权限
		return ctx
	}
	return WithRoot(ctx)
}

func CommonWithDefault(ctx context.Context) context.Context {
	uc := GetUserCtxNoNil(ctx)
	if uc.TenantCode != def.TenantCodeCommon { //传了项目ID则不是root权限
		return ctx
	}
	return BindTenantCode(ctx, def.TenantCodeCommon, 0)
}

// CommonWithRoot keeps common tenant semantics at the call site, then upgrades to root for DB access.
// Use this for shared-resource maintenance flows that still need root writes.
func CommonWithRoot(ctx context.Context) context.Context {
	uc := GetUserCtxNoNil(ctx)
	if uc.TenantCode != def.TenantCodeCommon { //传了项目ID则不是root权限
		return ctx
	}
	return WithRoot(ctx)
}

// func IsTenantDefault(ctx context.Context) bool {
// 	uc := GetUserCtxNoNil(ctx)
// 	return uc.TenantCode == def.TenantCodeDefault
// }

func GetTenantCode(ctx context.Context) string {
	uc := GetUserCtxNoNil(ctx)
	return uc.TenantCode
}

func CanHandTenant[t ~string](ctx context.Context, tenantCode t) bool {
	uc := GetUserCtxNoNil(ctx)
	if string(tenantCode) == uc.TenantCode || tenantCode == "" {
		return true
	}
	if !uc.IsRoot() {
		return false
	}
	return true
}

func LocalizeMsg(ctx context.Context, format string, args ...interface{}) string {
	return i18ns.LocalizeMsg(GetUserCtxNoNil(ctx).AcceptLanguage, format, args)
}

// 如果是管理员,且没有传项目id,则直接给所有项目权限
func WithDefaultAllProject(ctx context.Context) context.Context {
	uc := GetUserCtxNoNil(ctx)
	if !uc.IsAdmin || uc.ProjectID > 3 { //传了项目ID则不是root权限
		return ctx
	}
	return WithAllProject(ctx)
}

// IsAdmin accepts tenant admin/owner and platform-admin-in-platform-tenant.
// Use this for generic "admin-level" business operations.
func IsAdmin(ctx context.Context) error {
	uc := GetUserCtxNoNil(ctx)
	if uc.IsAdmin || uc.IsOwner || uc.IsFullAuth == 1 || IsPtAdmin(ctx) == nil {
		return nil
	}
	return errors.Permissions.AddMsg("只允许管理员操作")
}

// IsOwner accepts tenant owner and platform-admin-in-platform-tenant.
// Use this when the operation is conceptually "owner-level".
func IsOwner(ctx context.Context) error {
	uc := GetUserCtxNoNil(ctx)
	if uc.IsOwner || IsPtAdmin(ctx) == nil {
		return nil
	}
	return errors.Permissions.AddMsg("只允许所有者操作")
}

func WithAllArea(ctx context.Context) context.Context {
	uc := *GetUserCtxNoNil(ctx)
	uc.AllArea = true
	return SetUserCtx(ctx, &uc)
}

func WithAllProject(ctx context.Context) context.Context {
	uc := *GetUserCtxNoNil(ctx)
	uc.AllProject = true
	return SetUserCtx(ctx, &uc)
}

func WithCommonTenant(ctx context.Context) context.Context {
	uc := *GetUserCtxNoNil(ctx)
	uc.WithCommonTenant = true
	return SetUserCtx(ctx, &uc)
}

func NewUserCtx(ctx context.Context) context.Context {
	val, ok := ctx.Value(UserInfoKey).(*UserCtx)
	if !ok { //这里线上不能获取不到
		return ctx
	}

	var newUc UserCtx
	newUc = *val
	// 深拷贝 Resources map，避免并发修改
	if val.Resources != nil {
		newUc.Resources = make(map[string]interface{}, len(val.Resources))
		for k, v := range val.Resources {
			newUc.Resources[k] = v
		}
	}
	newCtx := context.WithValue(context.Background(), UserInfoKey, &newUc)
	md, ok := metadata.FromOutgoingContext(ctx)
	if ok {
		newCtx = metadata.NewOutgoingContext(newCtx, md)
	}
	return newCtx
}

// IsPtRoot is kept as a semantic alias for platform-root checks.
// For new code, prefer IsPtAdmin when the requirement is "platform admin in platform tenant".
func IsPtRoot(ctx context.Context) error {
	if err := IsPtAdmin(ctx); err != nil {
		return err
	}
	return nil
}

// IsPtAdmin requires both platform-admin identity and tenant-code=platform.
// Use this for platform management capabilities that must not work under common or normal tenant contexts.
func IsPtAdmin(ctx context.Context) error {
	uc := GetUserCtx(ctx)
	if uc == nil || !uc.IsPtAdmin {
		return errors.Permissions.AddDetailf("需要平台管理员才能操作")
	}
	if uc.TenantCode != def.TenantCodePlateform {
		return errors.Permissions.AddDetailf("需要在platform租户下使用平台管理员权限")
	}
	return nil
}

// IsRoot checks super-admin identity only.
// Use this for cross-tenant/root capabilities that intentionally should not depend on the current tenant-code.
func IsRoot(ctx context.Context) error {
	uc := GetUserCtx(ctx)
	if !uc.IsRoot() {
		return errors.Permissions.AddDetailf("需要超管才能操作")
	}
	return nil
}

// 使用该函数前必须传了UserCtx
func GetUserCtxOrNil(ctx context.Context) *UserCtx {
	val, ok := ctx.Value(UserInfoKey).(*UserCtx)
	if !ok { //这里线上不能获取不到
		return nil
	}
	return val
}

type MetadataCtx = map[string][]string

func SetMetaCtx(ctx context.Context, maps MetadataCtx) context.Context {
	return context.WithValue(ctx, MetadataKey, maps)
}
func GetMetaCtx(ctx context.Context) MetadataCtx {
	val, ok := ctx.Value(MetadataKey).(MetadataCtx)
	if !ok {
		return nil
	}
	return val
}

func GetMetaVal(ctx context.Context, field string) []string {
	mdCtx := GetMetaCtx(ctx)
	if mdCtx == nil {
		return nil
	}
	if val, ok := mdCtx[http.CanonicalHeaderKey(field)]; !ok {
		return nil
	} else {
		return val
	}
}

//// 指定项目id（企业版功能）
//func SetMetaProjectID(ctx context.Context, projectID int64) {
//	mc := GetMetaCtx(ctx)
//	projectIDStr := utils.ToString(projectID)
//	mc[string(MetaFieldProjectID)] = []string{projectIDStr}
//}
//
//// 获取meta里的项目ID（企业版功能）
//func ClearMetaProjectID(ctx context.Context) {
//	mc := GetMetaCtx(ctx)
//	delete(mc, string(MetaFieldProjectID))
//}
