package def

type NotifyCode = string

const (
	NotifyCodeSysUserLoginCaptcha     NotifyCode = "sysUserLoginCaptcha"
	NotifyCodeSysUserRegisterCaptcha  NotifyCode = "sysUserRegisterCaptcha"
	NotifyCodeSysUserChangePwdCaptcha NotifyCode = "sysUserChangePwdCaptcha"

	// 注：things 业务的通知 code（ruleScene/ruleDeviceAlarm/deviceAbnormal）不在此定义，
	// 由归属业务服务各自维护（udsvr 的 scene/alarm 域、dmsvr 的 devicenotify 包）
)

const (
	NotifyGroupCaptcha  = "captcha"  //验证码通知
	NotifyGroupDevice   = "device"   //设备通知
	NotifyGroupSystem   = "system"   //系统通知
	NotifyGroupAccount  = "account"  //用户账户通知
	NotifyGroupBusiness = "business" //业务流程通知
)

// 通知优先级
const (
	PriorityP0 int64 = 1 //紧急
	PriorityP1 int64 = 2 //重要
	PriorityP2 int64 = 3 //普通（默认）
)

// 手动通知状态
const (
	NotificationStatusDraft     int64 = 1 //草稿
	NotificationStatusScheduled int64 = 2 //已规划
	NotificationStatusRunning   int64 = 3 //运行中
	NotificationStatusSent      int64 = 4 //已发送
	NotificationStatusRevoked   int64 = 5 //已撤回
)

// 受众类型
const (
	AudienceTypeUsers  int64 = 1 //指定用户
	AudienceTypeGlobal int64 = 2 //全局广播
)

type NotifyType = string

const (
	NotifyTypeSms               NotifyType = "sms"               //短信
	NotifyTypeEmail             NotifyType = "email"             //邮箱
	NotifyTypeDingTalk          NotifyType = "dingTalk"          //钉钉机器人
	NotifyTypeWxMini            NotifyType = "wxMini"            //微信小程序推送
	NotifyTypeMessage           NotifyType = "message"           //站内信通知
	NotifyTypePhoneCall         NotifyType = "phoneCall"         //电话通知
	NotifyTypeWxApp             NotifyType = "wxCorApp"          //企业微信app消息
	NotifyTypeBanner            NotifyType = "banner"            //页面顶部横幅通知
	NotifyTypeNews              NotifyType = "news"              //资讯类通知
	NotifyTypeWxOfficialAccount NotifyType = "wxOfficialAccount" //微信公众号模板消息
	NotifyTypeDingWebhook       NotifyType = "dingWebhook"       //钉钉webhook
	NotifyTypeWxEWebhook        NotifyType = "wxEWebHook"        //企业微信webhook
)
