package order

import (
	"strconv"

	"car-rental-go/backend/internal/platform/httpx"
)

// Status 对应 OrderStateMachine 的订单状态常量。
type Status int

const (
	StatusPendingPay    Status = 10 // 待支付
	StatusPendingPickup Status = 20 // 待取车
	StatusRenting       Status = 30 // 租用中
	StatusPendingReturn Status = 40 // 待还车
	StatusFinished      Status = 50 // 已完成
	StatusCanceled      Status = 60 // 已取消
	StatusRefunding     Status = 70 // 退款中
	StatusRefunded      Status = 80 // 已退款
	StatusAbnormal      Status = 90 // 异常
)

// allowed 与 OrderStateMachine.java:24-32 一一对应。
var allowed = map[Status][]Status{
	StatusPendingPay:    {StatusPendingPickup, StatusCanceled},
	StatusPendingPickup: {StatusRenting, StatusRefunding, StatusAbnormal},
	StatusRenting:       {StatusPendingReturn, StatusAbnormal},
	StatusPendingReturn: {StatusFinished, StatusAbnormal},
	StatusRefunding:     {StatusRefunded},
	// 还车异常审核驳回后允许补拍重提（90→30）；审核通过则 90→50
	StatusAbnormal: {StatusFinished, StatusRenting},
}

// CanTransit 判断状态流转是否在允许表内。
func CanTransit(from, to Status) bool {
	for _, next := range allowed[from] {
		if next == to {
			return true
		}
	}
	return false
}

// AssertTransit 不允许流转时返回业务错误：订单状态不允许从 <fromLabel> 流转到 <toLabel>。
func AssertTransit(from, to int) error {
	if !CanTransit(Status(from), Status(to)) {
		return httpx.Biz("订单状态不允许从 " + Label(from) + " 流转到 " + Label(to))
	}
	return nil
}

// Label 返回状态中文标签，未知状态输出 未知(<status>)。
func Label(status int) string {
	switch Status(status) {
	case StatusPendingPay:
		return "待支付"
	case StatusPendingPickup:
		return "待取车"
	case StatusRenting:
		return "租用中"
	case StatusPendingReturn:
		return "待还车"
	case StatusFinished:
		return "已完成"
	case StatusCanceled:
		return "已取消"
	case StatusRefunding:
		return "退款中"
	case StatusRefunded:
		return "已退款"
	case StatusAbnormal:
		return "异常"
	default:
		return "未知(" + strconv.Itoa(status) + ")"
	}
}
