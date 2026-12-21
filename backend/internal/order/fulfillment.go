package order

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/httpx"
)

func zeroMoney() decimal.Decimal { return decimal.New(0, -2) }

func truncateUTF16(s string, max int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= max {
		return s
	}
	return string(utf16.Decode(u[:max]))
}

// Pickup 车商取车核销：待取车(20) → 租用中(30)，登记取车里程与油/电量基线。
func (s *Service) Pickup(ctx context.Context, merchantUserID int64, orderNo string, pickupMileage, pickupEnergy *int) (*OrderDetail, error) {
	var result *OrderDetail
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		detail, err := s.PickupTx(ctx, tx, merchantUserID, orderNo, pickupMileage, pickupEnergy)
		if err != nil {
			return err
		}
		result = detail
		return nil
	})
	return result, err
}

// PickupTx 是 Pickup 的事务内版本，供其他模块在自身事务中复用（等价 Spring REQUIRED 传播）。
func (s *Service) PickupTx(ctx context.Context, tx *sqlx.Tx, merchantUserID int64, orderNo string, pickupMileage, pickupEnergy *int) (*OrderDetail, error) {
	merchant, err := s.repo.MerchantByUserID(ctx, tx, merchantUserID)
	if err != nil {
		return nil, err
	}
	if merchant == nil {
		return nil, httpx.Biz("当前账号尚未入驻车商")
	}
	if merchant.AuditStatus == nil || *merchant.AuditStatus != 1 {
		return nil, httpx.Biz("车商资质尚未通过审核")
	}
	o, err := s.repo.FindByNoForUpdate(ctx, tx, orderNo)
	if err != nil {
		return nil, err
	}
	if o == nil || o.MerchantID != merchant.ID {
		return nil, httpx.Biz("订单不存在")
	}
	if err := AssertTransit(o.Status, int(StatusRenting)); err != nil {
		return nil, err
	}
	if pickupMileage == nil {
		return nil, httpx.Biz("请登记取车里程（km）")
	}
	if *pickupMileage < 0 {
		return nil, httpx.Biz("取车里程不能为负数")
	}
	if pickupEnergy == nil {
		return nil, httpx.Biz("请登记取车油/电量")
	}
	energy := *pickupEnergy
	if energy < 0 || energy > 100 {
		return nil, httpx.Biz("取车油/电量应在 0–100 之间")
	}
	remark := "取车里程：" + strconv.Itoa(*pickupMileage) + " km，油/电量：" + strconv.Itoa(energy) + "%"
	pickupTime := s.nowSec()
	rows, err := s.repo.MarkPickedUp(ctx, tx, o.ID, pickupTime, *pickupMileage, energy, remark)
	if err != nil {
		return nil, err
	}
	if rows != 1 {
		return nil, httpx.Biz("订单状态已变更，请刷新后重试")
	}
	from := int(StatusPendingPickup)
	if err := s.repo.InsertLog(ctx, tx, o.ID, &from, int(StatusRenting), &merchantUserID, "MERCHANT", "取车核销"); err != nil {
		return nil, err
	}
	return s.detailTx(ctx, tx, o.UserID, o.OrderNo)
}

// ReturnCar 旧版“车商一键还车”入口已关闭，保留防御文案供旧路由引用。
func (s *Service) ReturnCar(_ context.Context, _ int64, _ string, _ *int, _ *string) (*OrderDetail, error) {
	return nil, httpx.Biz("请由租客提交还车检查单；异常单审核通过后系统自动结算并解冻押金")
}

// CompleteReturn 依据检查单结果完成还车结算（同一事务）：
// 超时/整备/油电/车损费用先从押金扣，不足再扣钱包余额；提前还车未使用整日按规则比例退回；最后发放成长值与积分。
func (s *Service) CompleteReturn(ctx context.Context, orderNo string, returnMileage, energyLevel *int,
	cleanliness string, damageFlag bool, returnTime *time.Time, operatorID *int64, operatorType string,
	remark *string, damageAmount *decimal.Decimal) (*OrderDetail, error) {
	var result *OrderDetail
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		detail, err := s.CompleteReturnTx(ctx, tx, orderNo, returnMileage, energyLevel,
			cleanliness, damageFlag, returnTime, operatorID, operatorType, remark, damageAmount)
		if err != nil {
			return err
		}
		result = detail
		return nil
	})
	return result, err
}

// CompleteReturnTx 是 CompleteReturn 的事务内版本。
func (s *Service) CompleteReturnTx(ctx context.Context, tx *sqlx.Tx, orderNo string, returnMileage, energyLevel *int,
	cleanliness string, damageFlag bool, returnTime *time.Time, operatorID *int64, operatorType string,
	remark *string, damageAmount *decimal.Decimal) (*OrderDetail, error) {
	o, err := s.repo.FindByNoForUpdate(ctx, tx, orderNo)
	if err != nil {
		return nil, err
	}
	if o == nil {
		return nil, httpx.Biz("订单不存在")
	}
	damageFee := zeroMoney()
	if damageFlag && damageAmount != nil {
		if damageAmount.Sign() < 0 || damageAmount.Cmp(decimal.NewFromInt(100000)) > 0 {
			return nil, httpx.Biz("车损金额需在 0–100000 元之间")
		}
		if damageAmount.Sub(damageAmount.Round(2)).Sign() != 0 {
			return nil, httpx.Biz("车损金额最多保留两位小数")
		}
		damageFee = damageAmount.Round(2)
	}
	from := o.Status
	var normalizedRemark *string
	if remark != nil && !isJavaBlank(*remark) {
		v := javaTrim(*remark)
		normalizedRemark = &v
	}
	actualReturn := s.nowSec()
	if returnTime != nil {
		actualReturn = wallShanghai(*returnTime).Truncate(time.Second)
	}
	if from == int(StatusRenting) {
		if err := AssertTransit(from, int(StatusPendingReturn)); err != nil {
			return nil, err
		}
		if returnMileage != nil && *returnMileage < 0 {
			return nil, httpx.Biz("还车里程不能为负数")
		}
		if o.PickupMileage != nil && returnMileage != nil && *returnMileage < *o.PickupMileage {
			return nil, httpx.Biz("还车里程不能小于取车里程 " + strconv.Itoa(*o.PickupMileage) + " km")
		}
		rows, err := s.repo.MarkPendingReturn(ctx, tx, o.ID, actualReturn, returnMileage, normalizedRemark)
		if err != nil {
			return nil, err
		}
		if rows != 1 {
			return nil, httpx.Biz("订单状态已变更，请刷新后重试")
		}
		o.Status = int(StatusPendingReturn)
		rt := actualReturn
		o.ReturnTime = &rt
		o.ReturnMileage = returnMileage
		if normalizedRemark != nil {
			o.Remark = normalizedRemark
		}
		fromLog := int(StatusRenting)
		if err := s.repo.InsertLog(ctx, tx, o.ID, &fromLog, int(StatusPendingReturn), operatorID, operatorType, "还车验车"); err != nil {
			return nil, err
		}
		from = int(StatusPendingReturn)
	}
	if from != int(StatusPendingReturn) && from != int(StatusAbnormal) {
		return nil, httpx.Biz("当前状态（" + Label(from) + "）不可还车结算")
	}
	if err := AssertTransit(from, int(StatusFinished)); err != nil {
		return nil, err
	}
	settleFrom := from
	rows, err := s.repo.MarkFinished(ctx, tx, o.ID)
	if err != nil {
		return nil, err
	}
	if rows != 1 {
		return nil, httpx.Biz("订单状态已变更，请刷新后重试")
	}

	returnEnergy := 100
	if energyLevel != nil {
		returnEnergy = *energyLevel
	}
	if returnEnergy < 0 || returnEnergy > 100 {
		return nil, httpx.Biz("还车油/电量应在 0–100 之间")
	}
	finalMileage := returnMileage
	if finalMileage == nil {
		finalMileage = o.ReturnMileage
	}
	finalClean := "CLEAN"
	if cleanliness != "" {
		finalClean = strings.ToUpper(cleanliness)
	}
	finalReturnTime := actualReturn
	if o.ReturnTime != nil {
		finalReturnTime = *o.ReturnTime
	}
	rules, err := s.repo.ListFeeRules(ctx, tx)
	if err != nil {
		return nil, err
	}
	car, err := s.repo.CarByID(ctx, tx, o.CarID)
	if err != nil {
		return nil, err
	}
	days := o.RentDays
	if days < 1 {
		days = 1
	}
	dayDiv := decimal.NewFromInt(int64(days))
	dailyRent := o.RentAmount.DivRound(dayDiv, 6)
	late := finalReturnTime.Sub(o.EndTime)
	if late < 0 {
		late = 0
	}
	lateFee, err := LateFee(rules, late, dailyRent)
	if err != nil {
		return nil, err
	}
	rentalStart := o.StartTime
	if o.PickupTime != nil {
		rentalStart = *o.PickupTime
	}
	unusedFullDays := UnusedFullDays(days, rentalStart, finalReturnTime)
	dailyRentAndInsurance := o.RentAmount.Add(nzNull(o.InsuranceAmount)).DivRound(dayDiv, 6)
	earlyRefund, err := EarlyRefund(rules, unusedFullDays, dailyRentAndInsurance)
	if err != nil {
		return nil, err
	}
	pickupLevel := o.PickupEnergy
	carEnergyType := 2
	if car != nil && car.Energy != nil && *car.Energy == 1 {
		carEnergyType = 1
	}
	energyFee, err := EnergyFee(rules, carEnergyType, pickupLevel, returnEnergy)
	if err != nil {
		return nil, err
	}
	cleaningFee := zeroMoney()
	if finalClean == "DIRTY" {
		v, err := RuleValue(rules, "PREP", "CLEANING_FEE")
		if err != nil {
			return nil, err
		}
		cleaningFee = v.Round(2)
	}
	extraFee := zeroMoney()
	if damageFlag {
		extraFee = damageFee
	}
	charges := lateFee.Add(energyFee).Add(cleaningFee).Add(extraFee).Round(2)

	paid := PaidOf(o)
	deposit := nzNull(o.DepositAmount)
	depositDeducted := decimal.Min(charges, deposit)
	if depositDeducted.Sign() < 0 {
		depositDeducted = decimal.Zero
	}
	depositLeft := deposit.Sub(depositDeducted)
	excessCharge := charges.Sub(depositDeducted)
	if excessCharge.Sign() < 0 {
		excessCharge = decimal.Zero
	}
	if err := s.repo.WalletInit(ctx, tx, o.UserID); err != nil {
		return nil, err
	}
	if deposit.Sign() > 0 {
		if err := s.claimMoneyOp(ctx, tx, o.ID, "RETURN_DEPOSIT_SETTLE", deposit); err != nil {
			return nil, err
		}
		if depositDeducted.Sign() > 0 {
			rows, err = s.repo.WalletConsumeFrozen(ctx, tx, o.UserID, depositDeducted)
			if err != nil {
				return nil, err
			}
			if rows != 1 {
				return nil, httpx.Biz("押金抵扣失败，请联系平台处理")
			}
			if err := s.repo.WalletAddFlow(ctx, tx, o.UserID, 6, depositDeducted.Neg(), o.ID,
				"押金抵扣超时/整备/能源费用 "+orderNo); err != nil {
				return nil, err
			}
		}
		if depositLeft.Sign() > 0 {
			rows, err = s.repo.WalletUnfreeze(ctx, tx, o.UserID, depositLeft)
			if err != nil {
				return nil, err
			}
			if rows != 1 {
				return nil, httpx.Biz("押金解冻失败，请联系平台处理")
			}
			if err := s.repo.WalletAddFlow(ctx, tx, o.UserID, 5, depositLeft, o.ID,
				"还车结算解冻押金 "+orderNo); err != nil {
				return nil, err
			}
		}
	}
	if earlyRefund.Sign() > 0 {
		if err := s.claimMoneyOp(ctx, tx, o.ID, "RETURN_EARLY_REFUND", earlyRefund); err != nil {
			return nil, err
		}
		if err := s.repo.WalletAdd(ctx, tx, o.UserID, earlyRefund); err != nil {
			return nil, err
		}
		if err := s.repo.WalletAddFlow(ctx, tx, o.UserID, 3, earlyRefund, o.ID,
			"提前还车退还未使用整日（"+strconv.Itoa(unusedFullDays)+" 天）租金及保险 "+orderNo); err != nil {
			return nil, err
		}
	}
	if excessCharge.Sign() > 0 {
		if err := s.claimMoneyOp(ctx, tx, o.ID, "RETURN_BALANCE_FEE", excessCharge); err != nil {
			return nil, err
		}
		rows, err = s.repo.WalletDeduct(ctx, tx, o.UserID, excessCharge)
		if err != nil {
			return nil, err
		}
		if rows != 1 {
			return nil, httpx.Biz("费用超过押金，余额不足 ¥" + excessCharge.StringFixed(2) + "，请先充值后重新提交还车")
		}
		if err := s.repo.WalletAddFlow(ctx, tx, o.UserID, 6, excessCharge.Neg(), o.ID,
			"押金不足，余额补扣还车费用 "+orderNo); err != nil {
			return nil, err
		}
	}

	settledAmount := paid.Sub(earlyRefund).Add(charges)
	if settledAmount.Sign() < 0 {
		settledAmount = decimal.Zero
	}
	settledAmount = settledAmount.Round(2)
	refundAmount := depositLeft.Add(earlyRefund).Round(2)
	growthEarned, pointsEarned, err := s.awardForOrder(ctx, tx, o.UserID, o.ID, settledAmount)
	if err != nil {
		return nil, err
	}
	note := "还车结算：超时费 ¥" + lateFee.StringFixed(2) + "、整备费 ¥" + cleaningFee.StringFixed(2) +
		"、油电差额 ¥" + energyFee.StringFixed(2) + "、车损费 ¥" + extraFee.StringFixed(2) +
		"；押金抵扣 ¥" + depositDeducted.StringFixed(2) + "，解冻 ¥" + depositLeft.StringFixed(2) +
		"，提前还车退 ¥" + earlyRefund.StringFixed(2) + "；还车油/电量 " + strconv.Itoa(returnEnergy) + "%"
	if damageFlag {
		note += "；异常检查单车商审核通过"
	}
	note = truncateUTF16(note, 500)
	settledTime := s.nowSec()
	if err := s.repo.UpdateReturnSettlement(ctx, tx, o.ID, finalMileage,
		lateFee, cleaningFee, energyFee, earlyRefund, extraFee, depositDeducted,
		settledAmount, refundAmount, settledTime, growthEarned, pointsEarned, note); err != nil {
		return nil, err
	}
	if _, err := s.cal.ReleaseFuture(ctx, tx, o.ID); err != nil {
		return nil, err
	}
	if err := s.repo.IncreaseCarRentCount(ctx, tx, o.CarID); err != nil {
		return nil, err
	}
	logReason := "订单完成并结算"
	if normalizedRemark != nil {
		logReason += "：" + *normalizedRemark
	}
	fromLog := settleFrom
	if err := s.repo.InsertLog(ctx, tx, o.ID, &fromLog, int(StatusFinished), operatorID, operatorType, logReason); err != nil {
		return nil, err
	}
	return s.detailTx(ctx, tx, o.UserID, o.OrderNo)
}

// HoldReturnForReview 租客提交的还车检查单存在损伤/脏污，暂不结算、不解冻押金：
// 记录还车时间与里程后，将订单置为异常(90)，等待车商或平台审核。
func (s *Service) HoldReturnForReview(ctx context.Context, userID int64, orderNo string, inspectionID int64,
	returnMileage *int, remark *string) (*OrderDetail, error) {
	var result *OrderDetail
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		detail, err := s.HoldReturnForReviewTx(ctx, tx, userID, orderNo, inspectionID, returnMileage, remark)
		if err != nil {
			return err
		}
		result = detail
		return nil
	})
	return result, err
}

// HoldReturnForReviewTx 是 HoldReturnForReview 的事务内版本。
func (s *Service) HoldReturnForReviewTx(ctx context.Context, tx *sqlx.Tx, userID int64, orderNo string, inspectionID int64,
	returnMileage *int, remark *string) (*OrderDetail, error) {
	o, err := s.requireOwnForUpdate(ctx, tx, userID, orderNo)
	if err != nil {
		return nil, err
	}
	from := o.Status
	if from != int(StatusRenting) {
		return nil, httpx.Biz("当前订单不在租用中，无法提交还车检查")
	}
	if err := AssertTransit(from, int(StatusPendingReturn)); err != nil {
		return nil, err
	}
	note := "还车检查单#" + strconv.FormatInt(inspectionID, 10) + "存在异常，待审核"
	if remark != nil && !isJavaBlank(*remark) {
		note += "：" + javaTrim(*remark)
	}
	now := s.nowSec()
	rows, err := s.repo.MarkPendingReturn(ctx, tx, o.ID, now, returnMileage, &note)
	if err != nil {
		return nil, err
	}
	if rows != 1 {
		return nil, httpx.Biz("订单状态已变更，请刷新后重试")
	}
	fromLog := int(StatusRenting)
	if err := s.repo.InsertLog(ctx, tx, o.ID, &fromLog, int(StatusPendingReturn), &userID, "USER", "提交异常还车检查单"); err != nil {
		return nil, err
	}
	if err := AssertTransit(int(StatusPendingReturn), int(StatusAbnormal)); err != nil {
		return nil, err
	}
	rows, err = s.repo.MarkAbnormal(ctx, tx, o.ID, int(StatusPendingReturn), &note)
	if err != nil {
		return nil, err
	}
	if rows != 1 {
		return nil, httpx.Biz("订单状态已变更，请刷新后重试")
	}
	pendingReturn := int(StatusPendingReturn)
	if err := s.repo.InsertLog(ctx, tx, o.ID, &pendingReturn, int(StatusAbnormal), &userID, "USER", "还车检查异常待审核"); err != nil {
		return nil, err
	}
	return s.detailTx(ctx, tx, userID, orderNo)
}

// ReopenReturnForRecheck 异常还车单审核驳回：订单从异常(90)退回租用中(30)，押金保持冻结。
func (s *Service) ReopenReturnForRecheck(ctx context.Context, orderID int64, operatorID *int64,
	operatorType, reason string) (bool, error) {
	ok := false
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		v, err := s.ReopenReturnForRecheckTx(ctx, tx, orderID, operatorID, operatorType, reason)
		ok = v
		return err
	})
	return ok, err
}

// ReopenReturnForRecheckTx 是 ReopenReturnForRecheck 的事务内版本。
func (s *Service) ReopenReturnForRecheckTx(ctx context.Context, tx *sqlx.Tx, orderID int64, operatorID *int64,
	operatorType, reason string) (bool, error) {
	o, err := s.repo.FindByIDForUpdate(ctx, tx, orderID)
	if err != nil {
		return false, err
	}
	if o == nil || o.Status != int(StatusAbnormal) {
		return false, nil
	}
	if err := AssertTransit(int(StatusAbnormal), int(StatusRenting)); err != nil {
		return false, err
	}
	note := truncateUTF16("还车检查被驳回："+reason, 500)
	rows, err := s.repo.ReopenAfterReturnRejected(ctx, tx, o.ID, note)
	if err != nil {
		return false, err
	}
	if rows != 1 {
		return false, nil
	}
	from := int(StatusAbnormal)
	if err := s.repo.InsertLog(ctx, tx, o.ID, &from, int(StatusRenting), operatorID, operatorType, "还车检查驳回，重新检查"); err != nil {
		return false, err
	}
	return true, nil
}

// AdminRefund 管理端退款：仅待取车(20)订单，租金退回、押金解冻、档期与优惠券释放、合同作废。
func (s *Service) AdminRefund(ctx context.Context, orderNo, reason string) (*OrderDetail, error) {
	var result *OrderDetail
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		detail, err := s.AdminRefundTx(ctx, tx, orderNo, reason)
		if err != nil {
			return err
		}
		result = detail
		return nil
	})
	return result, err
}

// AdminRefundTx 是 AdminRefund 的事务内版本。
func (s *Service) AdminRefundTx(ctx context.Context, tx *sqlx.Tx, orderNo, reason string) (*OrderDetail, error) {
	o, err := s.repo.FindByNoForUpdate(ctx, tx, orderNo)
	if err != nil {
		return nil, err
	}
	if o == nil {
		return nil, httpx.Biz("订单不存在")
	}
	from := o.Status
	if err := AssertTransit(from, int(StatusRefunding)); err != nil {
		return nil, err
	}
	cancelReason := reason
	if isJavaBlank(cancelReason) {
		cancelReason = "平台退款"
	}
	rows, err := s.repo.MarkRefunding(ctx, tx, o.ID, from, cancelReason)
	if err != nil {
		return nil, err
	}
	if rows != 1 {
		return nil, httpx.Biz("订单状态已变更，请刷新后重试")
	}
	paid := PaidOf(o)
	if err := s.claimMoneyOp(ctx, tx, o.ID, "ADMIN_REFUND", paid); err != nil {
		return nil, err
	}
	if err := s.repo.WalletInit(ctx, tx, o.UserID); err != nil {
		return nil, err
	}
	if paid.Sign() > 0 {
		if err := s.repo.WalletAdd(ctx, tx, o.UserID, paid); err != nil {
			return nil, err
		}
		if err := s.repo.WalletAddFlow(ctx, tx, o.UserID, 3, paid, o.ID, "平台退款 "+orderNo); err != nil {
			return nil, err
		}
	}
	deposit := nzNull(o.DepositAmount)
	if deposit.Sign() > 0 {
		rows, err = s.repo.WalletUnfreeze(ctx, tx, o.UserID, deposit)
		if err != nil {
			return nil, err
		}
		if rows == 0 {
			return nil, httpx.Biz("押金解冻失败，请联系平台处理")
		}
		if err := s.claimMoneyOp(ctx, tx, o.ID, "ADMIN_UNFREEZE", deposit); err != nil {
			return nil, err
		}
		if err := s.repo.WalletAddFlow(ctx, tx, o.UserID, 5, deposit, o.ID, "退款解冻押金 "+orderNo); err != nil {
			return nil, err
		}
	}
	now := s.nowSec()
	if err := s.repo.UpdateCancelPaid(ctx, tx, o.ID, int(StatusRefunding), cancelReason,
		zeroMoney(), paid, zeroMoney(), now, "平台全额退款，租金全额退回并解冻押金"); err != nil {
		return nil, err
	}
	fromLog := from
	if err := s.repo.InsertLog(ctx, tx, o.ID, &fromLog, int(StatusRefunding), nil, "ADMIN", cancelReason); err != nil {
		return nil, err
	}
	rows, err = s.repo.MarkRefunded(ctx, tx, o.ID)
	if err != nil {
		return nil, err
	}
	if rows != 1 {
		return nil, httpx.Biz("订单状态已变更，请刷新后重试")
	}
	if _, err := s.cal.Release(ctx, tx, o.ID); err != nil {
		return nil, err
	}
	if err := s.repo.ReleaseCoupon(ctx, tx, o.ID); err != nil {
		return nil, err
	}
	if err := s.repo.VoidContracts(ctx, tx, o.ID, "平台取消订单，合同作废", now); err != nil {
		return nil, err
	}
	refunding := int(StatusRefunding)
	if err := s.repo.InsertLog(ctx, tx, o.ID, &refunding, int(StatusRefunded), nil, "SYSTEM", "退款完成"); err != nil {
		return nil, err
	}
	return s.detailTx(ctx, tx, o.UserID, o.OrderNo)
}

// awardForOrder 完成订单后一次性发放成长值/积分：账本唯一键 + 订单行锁防重。
func (s *Service) awardForOrder(ctx context.Context, tx *sqlx.Tx, userID, orderID int64,
	actualPaid decimal.Decimal) (int, int, error) {
	if err := s.repo.EnsureMember(ctx, tx, userID); err != nil {
		return 0, 0, err
	}
	member, err := s.repo.LockMemberForAward(ctx, tx, userID)
	if err != nil {
		return 0, 0, err
	}
	paid := actualPaid
	if paid.Sign() < 0 {
		paid = decimal.Zero
	}
	growth := int(paid.IntPart())
	points := int(paid.Mul(nzNull(member.PointsMultiplier)).IntPart())
	newGrowth := member.Growth
	newPoints := member.Points
	bizID := strconv.FormatInt(orderID, 10)
	growthRows, err := s.repo.InsertLedgerIgnore(ctx, tx, userID, "GROWTH", growth, bizID, "订单完成成长值")
	if err != nil {
		return 0, 0, err
	}
	if growthRows == 1 {
		newGrowth += growth
		if err := s.repo.UpdateLedgerBalance(ctx, tx, userID, "GROWTH", bizID, newGrowth); err != nil {
			return 0, 0, err
		}
	}
	pointRows, err := s.repo.InsertLedgerIgnore(ctx, tx, userID, "POINTS", points, bizID, "订单完成积分")
	if err != nil {
		return 0, 0, err
	}
	if pointRows == 1 {
		newPoints += points
		if err := s.repo.UpdateLedgerBalance(ctx, tx, userID, "POINTS", bizID, newPoints); err != nil {
			return 0, 0, err
		}
	}
	levelCode, err := s.repo.ResolveLevelCode(ctx, tx, newGrowth)
	if err != nil {
		return 0, 0, err
	}
	if err := s.repo.UpdateMemberAccount(ctx, tx, userID, newGrowth, newPoints, levelCode); err != nil {
		return 0, 0, err
	}
	growthEarned, pointsEarned := 0, 0
	if growthRows == 1 {
		growthEarned = growth
	}
	if pointRows == 1 {
		pointsEarned = points
	}
	return growthEarned, pointsEarned, nil
}
