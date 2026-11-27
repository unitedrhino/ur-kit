package errors

// ParkError 停车场模块错误码基段位
// 段位范围：5000000-5999999
const ParkError = 5000000

var (
	// CouponActivityNotExist 优惠券活动不存在
	CouponActivityNotExist = NewCodeError(ParkError+1, "error.park.couponActivityNotExist")
	// CouponActivityNotMatchUser 优惠券活动与用户不匹配
	CouponActivityNotMatchUser = NewCodeError(ParkError+2, "error.park.couponActivityNotMatchUser")
	// CouponActivityNotMatchCouponType 优惠券类型与活动不匹配
	CouponActivityNotMatchCouponType = NewCodeError(ParkError+3, "error.park.couponActivityNotMatchCouponType")
	// CouponActivityBalanceInsufficient 活动优惠券余额不足
	CouponActivityBalanceInsufficient = NewCodeError(ParkError+4, "error.park.couponActivityBalanceInsufficient")
	// CouponActivityNotOpen 活动暂未开放
	CouponActivityNotOpen = NewCodeError(ParkError+5, "error.park.couponActivityNotOpen")
	// CouponActivityUserBalanceInsufficient 您的活动优惠券余额不足
	CouponActivityUserBalanceInsufficient = NewCodeError(ParkError+6, "error.park.couponActivityUserBalanceInsufficient")
	// CouponRepeatedCollection 重复领取
	CouponRepeatedCollection = NewCodeError(ParkError+7, "error.park.couponRepeatedCollection")
	// CouponMissingGiftGoal 缺少赠送目标
	CouponMissingGiftGoal = NewCodeError(ParkError+8, "error.park.couponMissingGiftGoal")
	// CouponMissingQuantity 缺少数量
	CouponMissingQuantity = NewCodeError(ParkError+9, "error.park.couponMissingQuantity")
	// CouponReachedUpperLimit 优惠券已达上限
	CouponReachedUpperLimit = NewCodeError(ParkError+10, "error.park.couponReachedUpperLimit")
)
