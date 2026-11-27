package def

const (
	AppCore = "core"
	AppAll  = "all" //绑定所有模块
)
const (
	AppIDConsole        = 77  // 大厅应用ID，系统内置应用
	AppIDPlatformManage = 100 // 平台管理应用ID，系统内置应用
	AppIDSystemManage   = 300 // 系统管理应用ID，系统内置应用
)

// IsBuiltInAppID 判断应用ID是否为系统内置应用，系统内置应用不允许在管理后台删除
func IsBuiltInAppID(id int64) bool {
	return id == AppIDConsole || id == AppIDPlatformManage || id == AppIDSystemManage
}

const (
	TenantCodeDefault   = "default"  //默认租户 废弃,换成下面的平台
	TenantCodePlateform = "platform" //平台: 只负责管理平台级别的功能
	TenantCodeCommon    = "common"   //特殊租户:所有租户都能获取该租户的信息,也都可以登录该租户,但是默认不可见,是默认租户
)

func GetTenantCode[inT ~string](in inT) string {
	if in == TenantCodeCommon {
		return TenantCodeCommon
	}
	return string(in)
}

const (
	ModuleSystemManage = "systemManage" //租户内的系统管理
	ModuleTenantManage = "tenantManage" //租户系统管理
	ModuleThings       = "things"       //物联网模块
	ModuleView         = "view"         //大屏模块
	ModuleVideo        = "video"        //音视频
)

type AppType = string

const (
	AppTypeWeb    = "web"
	AppTypeNative = "native" //原生
	AppTypeMini   = "mini"
)

type AppSubType = string

const (
	//mini类型
	AppSubTypeWx   AppSubType = "wx"   //微信
	AppSubTypeWxE  AppSubType = "wxE"  //企业微信
	AppSubTypeDing AppSubType = "ding" //钉钉应用

	//原生客户端类型
	AppSubTypeAndroid AppSubType = "android"
	AppSubTypeIos     AppSubType = "ios"
	AppSubTypeHuawei             = "huawei"
	AppSubTypeHarmony AppSubType = "harmony" //鸿蒙
	AppSubTypeWin     AppSubType = "win"     //Windows
)

type UserBy = string

const (
	UseByClient UserBy = "client" //登录直接授权该应用
	UseByAdmin  UserBy = "admin"  //管理员使用,需要邀请
)

type ThirdType = string

const (
	ThirdTypeWx      = "wx"      //微信
	ThirdTypeWxMiniP = "wxMiniP" //微信小程序
	ThirdTypeWxOpen  = "wxOpen"  //微信开放平台登录
	ThirdTypeDingApp = "ding"    //钉钉应用(包含小程序,h5等方式)
	ThirdTypeHuawei  = "huawei"  //华为账号
	ThirdTypeGoogle  = "google"  //google
	ThirdTypeGithub  = "github"  //github
	ThirdTypeApple   = "apple"   //apple
)

// SupportLanguages 统一多语言支持清单（与前端 SUPPORT_LANGUAGES 同步维护）。
// 个人语言偏好与平台默认语言仅接受清单内标签；空串表示清除偏好（跟随浏览器）。
var SupportLanguages = map[string]struct{}{
	"zh-CN": {}, "zh-TW": {}, "en-US": {}, "es-ES": {}, "ar": {},
	"fr-FR": {}, "bn-BD": {}, "pt-BR": {}, "ru-RU": {}, "id-ID": {},
	"th-TH": {}, "ur-PK": {}, "de-DE": {}, "ja-JP": {},
}

// IsSupportLanguage 判断标签是否在统一多语言清单内。
func IsSupportLanguage(lang string) bool {
	_, ok := SupportLanguages[lang]
	return ok
}
