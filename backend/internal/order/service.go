package order

import (
	"context"
	"math/rand"
	"strconv"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/car/calendar"
	"car-rental-go/backend/internal/order/domain/daterange"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
)

// BehaviorRecorder 对应推荐模块的行为埋点；实现方必须吞掉写入异常。
type BehaviorRecorder interface {
	Record(ctx context.Context, userID, carID int64, behavior string, weight decimal.Decimal)
}

// Service 提供订单模块的全部业务编排（Preview/Create/Pay/Cancel/ChangeTime/Renew/RenewPreview/ListMine/Detail/CloseTimeout）。
type Service struct {
	repo     *Repo
	cal      *calendar.Repo
	behavior BehaviorRecorder
	db       *sqlx.DB
	now      func() time.Time
}

func NewService(repo *Repo, cal *calendar.Repo, behavior BehaviorRecorder, db *sqlx.DB) *Service {
	return &Service{repo: repo, cal: cal, behavior: behavior, db: db, now: time.Now}
}

func (s *Service) currentTime() time.Time {
	return s.now().In(shanghaiLoc)
}

func (s *Service) nowSec() time.Time {
	return s.currentTime().Truncate(time.Second)
}

func (s *Service) runTx(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	if s.db == nil {
		return fn(nil)
	}
	return store.Tx(ctx, s.db, fn)
}

func normalizeCreateCmdTimes(cmd CreateCmd) CreateCmd {
	if cmd.StartTime != nil {
		v := wallShanghai(*cmd.StartTime)
		cmd.StartTime = &v
	}
	if cmd.EndTime != nil {
		v := wallShanghai(*cmd.EndTime)
		cmd.EndTime = &v
	}
	return cmd
}

// Preview 试算：只算钱，不写库、不占位、不校验档期可订性。
func (s *Service) Preview(ctx context.Context, userID *int64, cmd CreateCmd) (*PreviewResp, error) {
	if cmd.StartTime == nil || cmd.EndTime == nil {
		return nil, httpx.Param("租期不能为空")
	}
	start := wallShanghai(*cmd.StartTime)
	end := wallShanghai(*cmd.EndTime)
	if err := ValidateRentalWindow(start, end, s.currentTime()); err != nil {
		return nil, err
	}
	car, err := s.requireCar(ctx, nil, cmd.CarID)
	if err != nil {
		return nil, err
	}
	days, err := OccupiedDays(start, end)
	if err != nil {
		return nil, httpx.Param(err.Error())
	}
	priced, err := s.price(ctx, nil, car, days, cmd.InsuranceID, cmd.ReturnStoreID, userID, cmd.CouponID)
	if err != nil {
		return nil, err
	}
	resp := &PreviewResp{
		CarID:           car.ID,
		CarTitle:        car.Title,
		Days:            len(days),
		DayPrice:        fixed2(car.DayPrice),
		RentAmount:      fixed2(priced.Quote.RentAmount),
		InsuranceAmount: fixed2(priced.Quote.InsuranceAmount),
		OneWayFee:       fixed2(priced.Quote.OneWayFee),
		DiscountAmount:  fixed2(priced.Quote.DiscountAmount),
		DepositAmount:   fixed2(car.Deposit),
		TotalAmount:     fixed2(priced.Quote.TotalAmount),
		MemberLevel:     "NORMAL",
		MemberLevelName: "普通会员",
		MemberDiscount:  fixed2(decimal.Zero),
		CouponDiscount:  fixed2(decimal.Zero),
	}
	if priced.Benefit != nil {
		resp.MemberLevel = priced.Benefit.LevelCode
		resp.MemberLevelName = priced.Benefit.LevelName
		resp.MemberDiscount = fixed2(priced.Benefit.MemberDiscount)
		resp.CouponDiscount = fixed2(priced.Benefit.CouponDiscount)
		resp.UserCouponID = priced.Benefit.UserCouponID
		resp.CouponName = priced.Benefit.CouponName
	}
	return resp, nil
}

// Create 下单：单事务完成锁用户、幂等、未支付上限、计价、加锁优惠券、占位、时间线与幂等记录。
func (s *Service) Create(ctx context.Context, userID int64, cmd CreateCmd, key string) (*OrderDetail, error) {
	if err := ValidateIdempotencyKey(key); err != nil {
		return nil, err
	}
	cmd = normalizeCreateCmdTimes(cmd)
	var result *OrderDetail
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		if err := s.repo.LockUser(ctx, tx, userID); err != nil {
			return err
		}
		requestHash := CreateHash(cmd)
		existing, err := s.repo.FindCreateIdempotency(ctx, tx, userID, key)
		if err != nil {
			return err
		}
		if existing != nil {
			if existing.RequestHash != requestHash {
				return httpx.Conflict("Idempotency-Key 已用于不同的下单请求，请更换 Idempotency-Key 后重试")
			}
			replay, err := s.detailTx(ctx, tx, userID, existing.OrderNo)
			if err != nil {
				return err
			}
			replay.IdempotentReplay = boolPtr(true)
			result = replay
			return nil
		}
		unpaid, err := s.repo.CountUnpaidByUser(ctx, tx, userID)
		if err != nil {
			return err
		}
		if unpaid >= MaxUnpaidOrders {
			return httpx.Biz("未支付订单不能超过 " + strconv.Itoa(MaxUnpaidOrders) + " 个，请先支付或取消后再下单")
		}
		if cmd.StartTime == nil || cmd.EndTime == nil {
			return httpx.Param("租期不能为空")
		}
		startRaw := wallShanghai(*cmd.StartTime)
		endRaw := wallShanghai(*cmd.EndTime)
		if err := ValidateRentalWindow(startRaw, endRaw, s.currentTime()); err != nil {
			return err
		}
		start := startRaw.Truncate(time.Second)
		end := endRaw.Truncate(time.Second)
		car, err := s.requireCar(ctx, tx, cmd.CarID)
		if err != nil {
			return err
		}
		days, err := OccupiedDays(start, end)
		if err != nil {
			return httpx.Param(err.Error())
		}
		if err := s.repo.EnsureMember(ctx, tx, userID); err != nil {
			return err
		}
		uid := userID
		priced, err := s.price(ctx, tx, car, days, cmd.InsuranceID, cmd.ReturnStoreID, &uid, cmd.CouponID)
		if err != nil {
			return err
		}
		quote := priced.Quote
		benefit := priced.Benefit

		returnStoreID := &car.StoreID
		if cmd.ReturnStoreID != nil {
			v := *cmd.ReturnStoreID
			returnStoreID = &v
		}
		carTitle := car.Title
		o := &Order{
			UserID:          userID,
			MerchantID:      car.MerchantID,
			CarID:           car.ID,
			CarTitle:        &carTitle,
			StoreID:         car.StoreID,
			ReturnStoreID:   returnStoreID,
			StartTime:       start,
			EndTime:         end,
			RentDays:        len(days),
			DayPrice:        car.DayPrice,
			RentAmount:      quote.RentAmount,
			InsuranceAmount: decimal.NullDecimal{Decimal: quote.InsuranceAmount, Valid: true},
			OneWayFee:       decimal.NullDecimal{Decimal: quote.OneWayFee, Valid: true},
			DiscountAmount:  decimal.NullDecimal{Decimal: quote.DiscountAmount, Valid: true},
			UserCouponID:    benefit.UserCouponID,
			MemberLevel:     stringPtr(benefit.LevelCode),
			MemberDiscount:  decimal.NullDecimal{Decimal: benefit.MemberDiscount, Valid: true},
			CouponDiscount:  decimal.NullDecimal{Decimal: benefit.CouponDiscount, Valid: true},
			CouponName:      benefit.CouponName,
			DepositAmount:   decimal.NullDecimal{Decimal: car.Deposit, Valid: true},
			TotalAmount:     quote.TotalAmount,
			Status:          int(StatusPendingPay),
			CreateTime:      s.nowSec(),
		}
		if err := s.insertWithUniqueNo(ctx, tx, o); err != nil {
			return err
		}
		occupied, err := s.cal.Occupy(ctx, tx, car.ID, o.ID, days)
		if err != nil {
			return err
		}
		if occupied != int64(len(days)) {
			return httpx.Biz("所选日期已被预订，请换个时间或车型")
		}
		if benefit.UserCouponID != nil && benefit.CouponDiscount.Sign() > 0 {
			rows, err := s.repo.ConsumeCoupon(ctx, tx, *benefit.UserCouponID, userID, o.ID)
			if err != nil {
				return err
			}
			if rows != 1 {
				return httpx.Biz("优惠券已被使用，请重新选择")
			}
		}
		if err := s.repo.InsertLog(ctx, tx, o.ID, nil, int(StatusPendingPay), &userID, "USER", "创建订单"); err != nil {
			return err
		}
		if err := s.repo.InsertCreateIdempotency(ctx, tx, userID, key, requestHash, o.ID, o.OrderNo); err != nil {
			return err
		}
		detail, err := s.detailTx(ctx, tx, userID, o.OrderNo)
		if err != nil {
			return err
		}
		result = detail
		return nil
	})
	return result, err
}

func (s *Service) insertWithUniqueNo(ctx context.Context, tx *sqlx.Tx, o *Order) error {
	for attempt := 1; attempt <= 3; attempt++ {
		o.OrderNo = s.generateNo()
		err := s.repo.InsertOrder(ctx, tx, o)
		if err == nil {
			return nil
		}
		if !store.IsDuplicateKey(err) {
			return err
		}
		if attempt == 3 {
			return httpx.Biz("订单号生成冲突，请稍后重试")
		}
	}
	return httpx.Biz("订单号生成冲突，请稍后重试")
}

func (s *Service) generateNo() string {
	return "RO" + s.currentTime().Format("20060102150405") + strconv.Itoa(100000+rand.Intn(900000))
}

// Pay 支付：单事务完成状态机 10→20、资金占位、扣租金、冻结押金、档期转已租、时间线与幂等记录。
func (s *Service) Pay(ctx context.Context, userID int64, orderNo string, payType int, key string) (*OrderDetail, error) {
	if err := ValidateIdempotencyKey(key); err != nil {
		return nil, err
	}
	var result *OrderDetail
	recordBehavior := false
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		o, err := s.requireOwnForUpdate(ctx, tx, userID, orderNo)
		if err != nil {
			return err
		}
		requestHash := PayHash(payType)
		found, replay, err := s.lookupIdempotency(ctx, tx, o, OpPayOrder, key, requestHash, "支付请求")
		if err != nil {
			return err
		}
		if found {
			result = replay
			return nil
		}
		if err := AssertTransit(o.Status, int(StatusPendingPickup)); err != nil {
			return err
		}
		if _, err := s.requireCar(ctx, tx, &o.CarID); err != nil {
			return err
		}
		merchant, err := s.repo.MerchantByID(ctx, tx, o.MerchantID)
		if err != nil {
			return err
		}
		if merchant == nil || merchant.AuditStatus == nil || *merchant.AuditStatus != 1 ||
			merchant.Status == nil || *merchant.Status != 1 {
			return httpx.Biz("车商资质当前不可用，无法支付")
		}
		payTime := s.nowSec()
		rows, err := s.repo.MarkPaid(ctx, tx, o.ID, payType, payTime)
		if err != nil {
			return err
		}
		if rows != 1 {
			return httpx.Biz("订单状态已变更，请刷新后重试")
		}
		if err := s.claimMoneyOp(ctx, tx, o.ID, MoneyOpPay, o.TotalAmount); err != nil {
			return err
		}
		if err := s.repo.WalletInit(ctx, tx, userID); err != nil {
			return err
		}
		rows, err = s.repo.WalletDeduct(ctx, tx, userID, o.TotalAmount)
		if err != nil {
			return err
		}
		if rows == 0 {
			return httpx.Biz("余额不足，请先到钱包充值")
		}
		if err := s.repo.WalletAddFlow(ctx, tx, userID, 2, o.TotalAmount.Neg(), o.ID, "支付订单 "+orderNo); err != nil {
			return err
		}
		deposit := nzNull(o.DepositAmount)
		if deposit.Sign() > 0 {
			rows, err = s.repo.WalletFreeze(ctx, tx, userID, deposit)
			if err != nil {
				return err
			}
			if rows == 0 {
				return httpx.Biz("押金冻结失败，余额不足")
			}
			if err := s.claimMoneyOp(ctx, tx, o.ID, MoneyOpDepositFreeze, deposit); err != nil {
				return err
			}
			if err := s.repo.WalletAddFlow(ctx, tx, userID, 4, deposit.Neg(), o.ID, "冻结押金 "+orderNo); err != nil {
				return err
			}
		}
		recordBehavior = true
		if _, err := s.cal.ConfirmRented(ctx, tx, o.ID); err != nil {
			return err
		}
		from := int(StatusPendingPay)
		if err := s.repo.InsertLog(ctx, tx, o.ID, &from, int(StatusPendingPickup), &userID, "USER", "支付成功"); err != nil {
			return err
		}
		if err := s.repo.InsertOrderIdempotency(ctx, tx, o.ID, OpPayOrder, key, requestHash); err != nil {
			return err
		}
		detail, err := s.detailTx(ctx, tx, userID, orderNo)
		if err != nil {
			return err
		}
		result = detail
		return nil
	})
	if err == nil && recordBehavior && s.behavior != nil {
		s.behavior.Record(ctx, userID, result.CarID, "order", decimal.RequireFromString("5.00"))
	}
	return result, err
}

// Cancel 取消：待支付直接关闭；待取车按阶梯收手续费后退租金、解冻押金。
func (s *Service) Cancel(ctx context.Context, userID int64, orderNo, reason, key string) (*OrderDetail, error) {
	if err := ValidateIdempotencyKey(key); err != nil {
		return nil, err
	}
	var result *OrderDetail
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		o, err := s.requireOwnForUpdate(ctx, tx, userID, orderNo)
		if err != nil {
			return err
		}
		cancelReason := normalizeCancelReason(reason)
		requestHash := CancelHash(cancelReason)
		found, replay, err := s.lookupIdempotency(ctx, tx, o, OpCancel, key, requestHash, "取消请求")
		if err != nil {
			return err
		}
		if found {
			result = replay
			return nil
		}
		from := o.Status
		switch from {
		case int(StatusPendingPay):
			if err := AssertTransit(from, int(StatusCanceled)); err != nil {
				return err
			}
			rows, err := s.repo.CancelUnpaid(ctx, tx, o.ID, cancelReason)
			if err != nil {
				return err
			}
			if rows != 1 {
				return httpx.Biz("订单状态已变更，请刷新后重试")
			}
			if _, err := s.cal.Release(ctx, tx, o.ID); err != nil {
				return err
			}
			if err := s.repo.ReleaseCoupon(ctx, tx, o.ID); err != nil {
				return err
			}
			if err := s.repo.VoidContracts(ctx, tx, o.ID, "订单取消，合同失效", s.nowSec()); err != nil {
				return err
			}
			fromCopy := from
			if err := s.repo.InsertLog(ctx, tx, o.ID, &fromCopy, int(StatusCanceled), &userID, "USER", cancelReason); err != nil {
				return err
			}
			if err := s.repo.InsertOrderIdempotency(ctx, tx, o.ID, OpCancel, key, requestHash); err != nil {
				return err
			}
			detail, err := s.detailTx(ctx, tx, userID, orderNo)
			if err != nil {
				return err
			}
			result = detail
			return nil

		case int(StatusPendingPickup):
			if err := AssertTransit(from, int(StatusRefunding)); err != nil {
				return err
			}
			paid := PaidOf(o)
			feeRes, err := s.cancelFee(ctx, tx, "CANCEL", o.RentAmount, o.StartTime, s.currentTime())
			if err != nil {
				return err
			}
			fee := decimal.Min(feeRes.Fee, paid)
			if fee.Sign() < 0 {
				fee = decimal.Zero
			}
			rentRefund := paid.Sub(fee)
			rows, err := s.repo.MarkRefunding(ctx, tx, o.ID, from, cancelReason)
			if err != nil {
				return err
			}
			if rows != 1 {
				return httpx.Biz("订单状态已变更，请刷新后重试")
			}
			if err := s.claimMoneyOp(ctx, tx, o.ID, MoneyOpCancelRefund, rentRefund); err != nil {
				return err
			}
			if err := s.repo.WalletInit(ctx, tx, userID); err != nil {
				return err
			}
			if rentRefund.Sign() > 0 {
				if err := s.repo.WalletAdd(ctx, tx, userID, rentRefund); err != nil {
					return err
				}
				if err := s.repo.WalletAddFlow(ctx, tx, userID, 3, rentRefund, o.ID,
					"取消订单退款（已扣除手续费 ¥"+fee.StringFixed(2)+"）"+orderNo); err != nil {
					return err
				}
			}
			deposit := nzNull(o.DepositAmount)
			if deposit.Sign() > 0 {
				rows, err = s.repo.WalletUnfreeze(ctx, tx, userID, deposit)
				if err != nil {
					return err
				}
				if rows == 0 {
					return httpx.Biz("押金解冻失败，请联系平台处理")
				}
				if err := s.claimMoneyOp(ctx, tx, o.ID, MoneyOpCancelUnfreeze, deposit); err != nil {
					return err
				}
				if err := s.repo.WalletAddFlow(ctx, tx, userID, 5, deposit, o.ID, "解冻押金 "+orderNo); err != nil {
					return err
				}
			}
			now := s.nowSec()
			note := "用户取车前取消，手续费 ¥" + fee.StringFixed(2) + "，租金退款 ¥" + rentRefund.StringFixed(2)
			if err := s.repo.UpdateCancelPaid(ctx, tx, o.ID, int(StatusRefunding), cancelReason,
				fee, rentRefund, fee, now, note); err != nil {
				return err
			}
			fromCopy := from
			if err := s.repo.InsertLog(ctx, tx, o.ID, &fromCopy, int(StatusRefunding), &userID, "USER",
				cancelReason+"；取消费 ¥"+fee.StringFixed(2)); err != nil {
				return err
			}
			rows, err = s.repo.MarkRefunded(ctx, tx, o.ID)
			if err != nil {
				return err
			}
			if rows != 1 {
				return httpx.Biz("订单状态已变更，请刷新后重试")
			}
			refunding := int(StatusRefunding)
			if err := s.repo.InsertLog(ctx, tx, o.ID, &refunding, int(StatusRefunded), &userID, "SYSTEM", "退款完成"); err != nil {
				return err
			}
			if _, err := s.cal.Release(ctx, tx, o.ID); err != nil {
				return err
			}
			if err := s.repo.ReleaseCoupon(ctx, tx, o.ID); err != nil {
				return err
			}
			if err := s.repo.VoidContracts(ctx, tx, o.ID, "订单取消，合同失效", now); err != nil {
				return err
			}
			if err := s.repo.InsertOrderIdempotency(ctx, tx, o.ID, OpCancel, key, requestHash); err != nil {
				return err
			}
			detail, err := s.detailTx(ctx, tx, userID, orderNo)
			if err != nil {
				return err
			}
			result = detail
			return nil

		default:
			return httpx.Biz("当前状态（" + Label(from) + "）不可取消")
		}
	})
	return result, err
}

// ChangeTime 改期：释放旧档期、占新档期，按当前价格/权益重算，已支付订单补退差额，原合同作废。
func (s *Service) ChangeTime(ctx context.Context, userID int64, orderNo string, newStart, newEnd *time.Time, key string) (*OrderDetail, error) {
	if err := ValidateIdempotencyKey(key); err != nil {
		return nil, err
	}
	if newStart == nil || newEnd == nil {
		return nil, httpx.Biz("请选择改期后的取车和还车时间")
	}
	var result *OrderDetail
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		o, err := s.requireOwnForUpdate(ctx, tx, userID, orderNo)
		if err != nil {
			return err
		}
		start := wallShanghai(*newStart).Truncate(time.Second)
		end := wallShanghai(*newEnd).Truncate(time.Second)
		requestHash := ChangeTimeHash(start, end)
		found, replay, err := s.lookupIdempotency(ctx, tx, o, OpChangeTime, key, requestHash, "改期请求")
		if err != nil {
			return err
		}
		if found {
			result = replay
			return nil
		}
		from := o.Status
		if from != int(StatusPendingPay) && from != int(StatusPendingPickup) {
			return httpx.Biz("仅待支付或待取车订单可改期")
		}
		if err := ValidateRentalWindow(start, end, s.currentTime()); err != nil {
			return err
		}
		if sameLocalDateTime(start, o.StartTime) && sameLocalDateTime(end, o.EndTime) {
			if err := s.repo.InsertOrderIdempotency(ctx, tx, o.ID, OpChangeTime, key, requestHash); err != nil {
				return err
			}
			detail, err := s.detailTx(ctx, tx, userID, orderNo)
			if err != nil {
				return err
			}
			detail.IdempotentReplay = boolPtr(false)
			detail.Unchanged = boolPtr(true)
			result = detail
			return nil
		}
		car, err := s.requireCar(ctx, tx, &o.CarID)
		if err != nil {
			return err
		}
		days, err := OccupiedDays(start, end)
		if err != nil {
			return httpx.Param(err.Error())
		}
		insurancePerDay := PerDay(nzNull(o.InsuranceAmount), o.RentDays)
		rent, err := s.rentForDays(ctx, tx, car.ID, car.DayPrice, days)
		if err != nil {
			return err
		}
		insurance := insurancePerDay.Mul(decimal.NewFromInt(int64(len(days))))
		oneWay := o.ReturnStoreID != nil && *o.ReturnStoreID != o.StoreID
		oneWayFee := decimal.Zero
		if oneWay {
			oneWayFee, err = s.oneWayFee(ctx, tx)
			if err != nil {
				return err
			}
		}
		if err := s.repo.EnsureMember(ctx, tx, userID); err != nil {
			return err
		}
		benefit, err := s.quoteBenefit(ctx, tx, userID, rent, insurance, oneWayFee, o.UserCouponID, &o.ID)
		if err != nil {
			return err
		}
		feeRes, err := s.cancelFee(ctx, tx, "CHANGE", rent, start, s.currentTime())
		if err != nil {
			return err
		}
		newFee := feeRes.Fee
		totalFee := nzNull(o.ChangeFee).Add(newFee)
		newTotal := benefit.TotalAmount.Add(totalFee)
		if newTotal.Sign() < 0 {
			newTotal = decimal.Zero
		}
		newTotal = newTotal.Round(2)

		if _, err := s.cal.Release(ctx, tx, o.ID); err != nil {
			return err
		}
		occupied, err := s.cal.Occupy(ctx, tx, car.ID, o.ID, days)
		if err != nil {
			return err
		}
		if occupied != int64(len(days)) {
			return httpx.Biz("新档期已被预订，请换个时间")
		}

		var newPaid *decimal.Decimal
		if from == int(StatusPendingPickup) {
			paid := PaidOf(o)
			delta := newTotal.Sub(paid)
			if err := s.repo.WalletInit(ctx, tx, userID); err != nil {
				return err
			}
			if delta.Sign() > 0 {
				rows, err := s.repo.WalletDeduct(ctx, tx, userID, delta)
				if err != nil {
					return err
				}
				if rows == 0 {
					return httpx.Biz("余额不足，请先充值补足改期差额 ¥" + delta.StringFixed(2))
				}
				if err := s.repo.WalletAddFlow(ctx, tx, userID, 2, delta.Neg(), o.ID, "订单改期补差 "+orderNo); err != nil {
					return err
				}
			} else if delta.Sign() < 0 {
				refund := delta.Abs()
				if err := s.repo.WalletAdd(ctx, tx, userID, refund); err != nil {
					return err
				}
				if err := s.repo.WalletAddFlow(ctx, tx, userID, 3, refund, o.ID, "订单改期退还差额 "+orderNo); err != nil {
					return err
				}
			}
			np := newTotal
			newPaid = &np
			reason := "改期"
			if delta.Sign() > 0 {
				reason += "补差 ¥" + delta.StringFixed(2)
			} else if delta.Sign() < 0 {
				reason += "退差 ¥" + delta.Abs().StringFixed(2)
			}
			reason += "；改期服务费 ¥" + newFee.StringFixed(2)
			fromCopy := from
			if err := s.repo.InsertLog(ctx, tx, o.ID, &fromCopy, from, &userID, "USER", reason); err != nil {
				return err
			}
		} else {
			fromCopy := from
			if err := s.repo.InsertLog(ctx, tx, o.ID, &fromCopy, from, &userID, "USER",
				"改期；改期服务费 ¥"+newFee.StringFixed(2)+"（待支付）"); err != nil {
				return err
			}
		}

		update := ChangeTimeUpdate{
			StartTime:       start,
			EndTime:         end,
			RentDays:        len(days),
			DayPrice:        car.DayPrice,
			RentAmount:      rent,
			InsuranceAmount: insurance,
			OneWayFee:       oneWayFee,
			DiscountAmount:  benefit.TotalDiscount,
			MemberLevel:     benefit.LevelCode,
			MemberDiscount:  benefit.MemberDiscount,
			CouponDiscount:  benefit.CouponDiscount,
			CouponName:      benefit.CouponName,
			UserCouponID:    benefit.UserCouponID,
			ChangeFee:       totalFee,
			TotalAmount:     newTotal,
			PaidAmount:      newPaid,
		}
		if err := s.repo.UpdateOrderAfterChangeTime(ctx, tx, o.ID, update); err != nil {
			return err
		}
		if err := s.repo.InsertOrderIdempotency(ctx, tx, o.ID, OpChangeTime, key, requestHash); err != nil {
			return err
		}
		if err := s.repo.VoidContracts(ctx, tx, o.ID, "订单改期，租期或金额变更，原合同失效", s.nowSec()); err != nil {
			return err
		}
		detail, err := s.detailTx(ctx, tx, userID, orderNo)
		if err != nil {
			return err
		}
		detail.IdempotentReplay = boolPtr(false)
		result = detail
		return nil
	})
	return result, err
}

// RenewPreview 续租试算：只读，不占位、不扣款，额外给出新增日期当前是否可订。
func (s *Service) RenewPreview(ctx context.Context, userID int64, orderNo string, newEnd *time.Time) (*RenewPreviewResp, error) {
	o, err := s.requireOwn(ctx, nil, userID, orderNo)
	if err != nil {
		return nil, err
	}
	var normalized *time.Time
	if newEnd != nil {
		v := wallShanghai(*newEnd)
		normalized = &v
	}
	quote, car, err := s.computeRenewal(ctx, nil, o, normalized)
	if err != nil {
		return nil, err
	}
	extraDays, err := ExtraOccupiedDays(o.StartTime, o.EndTime, *normalized)
	if err != nil {
		return nil, err
	}
	available := true
	if len(extraDays) > 0 {
		rows, err := s.cal.Range(ctx, car.ID, extraDays[0], extraDays[len(extraDays)-1])
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.Status != calendar.StatusFree {
				available = false
				break
			}
		}
	}
	resp := &RenewPreviewResp{
		OrderNo:         o.OrderNo,
		CurrentEndTime:  localDT(o.EndTime),
		NewEndTime:      localDT(*normalized),
		DayPrice:        fixed2(car.DayPrice),
		ExtraDays:       quote.ExtraDays,
		RentAmount:      fixed2(quote.RentAmount),
		InsuranceAmount: fixed2(quote.InsuranceAmount),
		PayableAmount:   fixed2(quote.PayableAmount),
		Available:       available,
	}
	if !available {
		resp.Reason = "续租档期已被预订，请换个还车时间"
	}
	return resp, nil
}

// Renew 续租：待取车/租用中可续；新增档期必须可租，费用从钱包扣。
func (s *Service) Renew(ctx context.Context, userID int64, orderNo string, newEnd *time.Time, key string) (*OrderDetail, error) {
	if err := ValidateIdempotencyKey(key); err != nil {
		return nil, err
	}
	if newEnd == nil {
		return nil, httpx.Biz("请选择续租后的还车时间")
	}
	var result *OrderDetail
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		o, err := s.requireOwnForUpdate(ctx, tx, userID, orderNo)
		if err != nil {
			return err
		}
		normalized := wallShanghai(*newEnd).Truncate(time.Second)
		requestHash := RenewHash(normalized)
		found, replay, err := s.lookupIdempotency(ctx, tx, o, OpRenew, key, requestHash, "续租请求")
		if err != nil {
			return err
		}
		if found {
			result = replay
			return nil
		}
		quote, car, err := s.computeRenewal(ctx, tx, o, &normalized)
		if err != nil {
			return err
		}
		extraDays, err := ExtraOccupiedDays(o.StartTime, o.EndTime, normalized)
		if err != nil {
			return err
		}
		if len(extraDays) > 0 {
			occupied, err := s.cal.Occupy(ctx, tx, car.ID, o.ID, extraDays)
			if err != nil {
				return err
			}
			if occupied != int64(len(extraDays)) {
				return httpx.Biz("续租档期已被预订，请换个还车时间")
			}
		}
		if err := s.repo.WalletInit(ctx, tx, userID); err != nil {
			return err
		}
		payable := quote.PayableAmount
		if payable.Sign() > 0 {
			rows, err := s.repo.WalletDeduct(ctx, tx, userID, payable)
			if err != nil {
				return err
			}
			if rows == 0 {
				return httpx.Biz("余额不足，请先充值后续租")
			}
			if err := s.repo.WalletAddFlow(ctx, tx, userID, 2, payable.Neg(), o.ID,
				"续租 "+strconv.Itoa(len(extraDays))+" 天 "+orderNo); err != nil {
				return err
			}
		}
		newRentDays := o.RentDays + len(extraDays)
		newRentAmount := o.RentAmount.Add(quote.RentAmount)
		newInsurance := nzNull(o.InsuranceAmount).Add(quote.InsuranceAmount)
		newTotal := o.TotalAmount.Add(payable)
		newPaid := PaidOf(o).Add(payable)
		if err := s.repo.UpdateOrderAfterRenew(ctx, tx, o.ID, normalized, newRentDays,
			newRentAmount, newInsurance, newTotal, newPaid); err != nil {
			return err
		}
		if err := s.repo.VoidContracts(ctx, tx, o.ID, "订单续租，租期或金额变更，原合同失效", s.nowSec()); err != nil {
			return err
		}
		if o.Status == int(StatusRenting) {
			if _, err := s.cal.ConfirmRented(ctx, tx, o.ID); err != nil {
				return err
			}
		}
		fromCopy := o.Status
		if err := s.repo.InsertLog(ctx, tx, o.ID, &fromCopy, o.Status, &userID, "USER",
			"续租 "+strconv.Itoa(len(extraDays))+" 天"); err != nil {
			return err
		}
		if err := s.repo.InsertOrderIdempotency(ctx, tx, o.ID, OpRenew, key, requestHash); err != nil {
			return err
		}
		detail, err := s.detailTx(ctx, tx, userID, orderNo)
		if err != nil {
			return err
		}
		result = detail
		return nil
	})
	return result, err
}

// computeRenewal 续租校验 + 计价（renew / renewPreview 共用）。
func (s *Service) computeRenewal(ctx context.Context, tx *sqlx.Tx, o *Order, newEnd *time.Time) (*RenewQuote, *CarRow, error) {
	if o.Status != int(StatusPendingPickup) && o.Status != int(StatusRenting) {
		return nil, nil, httpx.Biz("当前状态不可续租")
	}
	if newEnd == nil || !newEnd.After(o.EndTime) {
		return nil, nil, httpx.Biz("续租后的还车时间必须晚于原还车时间")
	}
	if newEnd.Before(s.currentTime()) {
		return nil, nil, httpx.Biz("续租后的还车时间不能早于当前时间")
	}
	car, err := s.requireCar(ctx, tx, &o.CarID)
	if err != nil {
		return nil, nil, err
	}
	extraDays, err := ExtraOccupiedDays(o.StartTime, o.EndTime, *newEnd)
	if err != nil {
		return nil, nil, err
	}
	if len(extraDays) > MaxRentalDays {
		return nil, nil, httpx.Biz("单次续租最长 " + strconv.Itoa(MaxRentalDays) + " 天")
	}
	rent, err := s.rentForDays(ctx, tx, car.ID, car.DayPrice, extraDays)
	if err != nil {
		return nil, nil, err
	}
	insurance := PerDay(nzNull(o.InsuranceAmount), o.RentDays).Mul(decimal.NewFromInt(int64(len(extraDays))))
	payable := rent.Add(insurance).Round(2)
	return &RenewQuote{
		OrderNo:         o.OrderNo,
		CurrentEndTime:  o.EndTime,
		NewEndTime:      *newEnd,
		DayPrice:        car.DayPrice,
		ExtraDays:       len(extraDays),
		RentAmount:      rent,
		InsuranceAmount: insurance,
		PayableAmount:   payable,
	}, car, nil
}

// ListMine 当前用户最近的 limit 条订单（status 为空看全部）；limit 夹到 1–50。
func (s *Service) ListMine(ctx context.Context, userID int64, status *int, limit int) ([]OrderListItem, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > 50 {
		limit = 50
	}
	rows, err := s.repo.ListByUser(ctx, userID, status, limit)
	if err != nil {
		return nil, err
	}
	items := make([]OrderListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, toOrderListItem(row))
	}
	return items, nil
}

// CountMine 当前用户的订单总数（可按状态过滤）。
func (s *Service) CountMine(ctx context.Context, userID int64, status *int) (int64, error) {
	return s.repo.CountByUser(ctx, userID, status)
}

// Detail 订单详情（仅本人可见，不存在与他人的订单统一提示“订单不存在”）。
func (s *Service) Detail(ctx context.Context, userID int64, orderNo string) (*OrderDetail, error) {
	return s.detailTx(ctx, nil, userID, orderNo)
}

// TimeoutUnpaidIDs 扫描创建时间早于 before 的待支付订单 id。
func (s *Service) TimeoutUnpaidIDs(ctx context.Context, before time.Time, limit int) ([]int64, error) {
	return s.repo.FindTimeoutUnpaidIDs(ctx, before, limit)
}

// CloseTimeout 超时关单（每单一个事务）；返回是否真的关闭了订单。
func (s *Service) CloseTimeout(ctx context.Context, orderID int64) (bool, error) {
	closed := false
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		o, err := s.repo.FindByIDForUpdate(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if o == nil || o.Status != int(StatusPendingPay) {
			return nil
		}
		rows, err := s.repo.CancelUnpaid(ctx, tx, o.ID, "超时未支付，自动关闭")
		if err != nil {
			return err
		}
		if rows != 1 {
			return nil
		}
		if _, err := s.cal.Release(ctx, tx, o.ID); err != nil {
			return err
		}
		if err := s.repo.ReleaseCoupon(ctx, tx, o.ID); err != nil {
			return err
		}
		if err := s.repo.VoidContracts(ctx, tx, o.ID, "订单超时关闭，合同失效", s.nowSec()); err != nil {
			return err
		}
		from := int(StatusPendingPay)
		if err := s.repo.InsertLog(ctx, tx, o.ID, &from, int(StatusCanceled), nil, "SYSTEM", "超时未支付，自动关闭"); err != nil {
			return err
		}
		closed = true
		return nil
	})
	return closed, err
}

// ---------- 内部辅助 ----------

func (s *Service) requireOwn(ctx context.Context, tx *sqlx.Tx, userID int64, orderNo string) (*Order, error) {
	o, err := s.repo.FindByNo(ctx, tx, orderNo)
	if err != nil {
		return nil, err
	}
	if o == nil || o.UserID != userID {
		return nil, httpx.Biz("订单不存在")
	}
	return o, nil
}

func (s *Service) requireOwnForUpdate(ctx context.Context, tx *sqlx.Tx, userID int64, orderNo string) (*Order, error) {
	o, err := s.repo.FindByNoForUpdate(ctx, tx, orderNo)
	if err != nil {
		return nil, err
	}
	if o == nil || o.UserID != userID {
		return nil, httpx.Biz("订单不存在")
	}
	return o, nil
}

func (s *Service) lookupIdempotency(ctx context.Context, tx *sqlx.Tx, o *Order, op, key, hash, label string) (bool, *OrderDetail, error) {
	rec, err := s.repo.FindOrderIdempotency(ctx, tx, o.ID, op, key)
	if err != nil {
		return false, nil, err
	}
	if rec == nil {
		return false, nil, nil
	}
	if rec.RequestHash != hash {
		return true, nil, httpx.Conflict("Idempotency-Key 已用于不同的" + label + "，请更换 Idempotency-Key 后重试")
	}
	replay, err := s.detailTx(ctx, tx, o.UserID, o.OrderNo)
	if err != nil {
		return true, nil, err
	}
	replay.IdempotentReplay = boolPtr(true)
	return true, replay, nil
}

func (s *Service) requireCar(ctx context.Context, tx *sqlx.Tx, carID *int64) (*CarRow, error) {
	if carID == nil {
		return nil, httpx.Biz("车辆不能为空")
	}
	car, err := s.repo.CarByID(ctx, tx, *carID)
	if err != nil {
		return nil, err
	}
	if car == nil || car.Deleted == 1 {
		return nil, httpx.Biz("车辆不存在")
	}
	if car.Status != 1 {
		return nil, httpx.Biz("车辆当前不可租")
	}
	if car.AuditStatus != 1 {
		return nil, httpx.Biz("车辆尚未通过审核")
	}
	return car, nil
}

func (s *Service) claimMoneyOp(ctx context.Context, tx *sqlx.Tx, orderID int64, op string, amount decimal.Decimal) error {
	rows, err := s.repo.ClaimMoneyOp(ctx, tx, orderID, op, amount)
	if err != nil {
		return err
	}
	if rows != 1 {
		return httpx.Biz("该订单资金操作已完成，请勿重复提交")
	}
	return nil
}

func (s *Service) price(ctx context.Context, tx *sqlx.Tx, car *CarRow, days []daterange.Date,
	insuranceID, returnStoreID *int64, userID *int64, couponID *int64) (*PriceBreakdown, error) {
	insurancePerDay := decimal.Zero
	if insuranceID != nil {
		price, err := s.repo.InsurancePrice(ctx, tx, *insuranceID)
		if err != nil {
			return nil, err
		}
		if price == nil {
			return nil, httpx.Biz("保险套餐不存在")
		}
		insurancePerDay = *price
	}
	oneWay := returnStoreID != nil && *returnStoreID != car.StoreID
	oneWayFee := decimal.Zero
	if oneWay {
		fee, err := s.oneWayFee(ctx, tx)
		if err != nil {
			return nil, err
		}
		oneWayFee = fee
	}
	rent, err := s.rentForDays(ctx, tx, car.ID, car.DayPrice, days)
	if err != nil {
		return nil, err
	}
	base, err := CalcRent(rent, insurancePerDay, len(days), oneWay, oneWayFee, decimal.Zero)
	if err != nil {
		return nil, httpx.Param(err.Error())
	}
	if userID == nil {
		return &PriceBreakdown{Quote: base}, nil
	}
	benefit, err := s.quoteBenefit(ctx, tx, *userID, base.RentAmount, base.InsuranceAmount, base.OneWayFee, couponID, nil)
	if err != nil {
		return nil, err
	}
	quote := base
	quote.DiscountAmount = benefit.TotalDiscount
	quote.TotalAmount = benefit.TotalAmount
	return &PriceBreakdown{Quote: quote, Benefit: benefit}, nil
}

func (s *Service) oneWayFee(ctx context.Context, tx *sqlx.Tx) (decimal.Decimal, error) {
	rules, err := s.repo.ListFeeRules(ctx, tx)
	if err != nil {
		return decimal.Zero, err
	}
	fee, err := RuleValue(rules, "ONE_WAY", "ONE_WAY_FEE")
	if err != nil {
		return decimal.Zero, httpx.Biz("异地还车费规则未配置，请联系平台")
	}
	return fee.Round(2), nil
}

func (s *Service) rentForDays(ctx context.Context, tx *sqlx.Tx, carID int64, dayPrice decimal.Decimal,
	days []daterange.Date) (decimal.Decimal, error) {
	if len(days) == 0 {
		return decimal.Zero, nil
	}
	var rows []calendar.Row
	var err error
	if tx != nil {
		rows, err = s.cal.RangeTx(ctx, tx, carID, days[0], days[len(days)-1])
	} else {
		rows, err = s.cal.Range(ctx, carID, days[0], days[len(days)-1])
	}
	if err != nil {
		return decimal.Zero, err
	}
	priced := make(map[string]decimal.Decimal, len(rows))
	for _, row := range rows {
		if row.Price != nil {
			priced[row.BizDate.String()] = *row.Price
		}
	}
	total := decimal.Zero
	for _, day := range days {
		if p, ok := priced[day.String()]; ok {
			total = total.Add(p)
		} else {
			total = total.Add(dayPrice)
		}
	}
	return total, nil
}

func (s *Service) quoteBenefit(ctx context.Context, tx *sqlx.Tx, userID int64, rent, insurance, oneWay decimal.Decimal,
	couponID *int64, existingOrderID *int64) (*BenefitQuote, error) {
	gross := rent.Add(insurance).Add(oneWay)
	levelCode := "NORMAL"
	levelName := "普通会员"
	discountPercent := decimal.Zero
	pointsMultiplier := decimal.NewFromInt(1)
	member, err := s.repo.MemberBenefit(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if member != nil {
		levelCode = member.LevelCode
		levelName = member.LevelName
		discountPercent = nzNull(member.DiscountPercent)
		if member.PointsMultiplier.Valid {
			pointsMultiplier = member.PointsMultiplier.Decimal
		}
	}
	memberDiscount := rent.Mul(discountPercent).DivRound(decimal.NewFromInt(100), 2)
	couponDiscount := decimal.Zero
	var couponName *string
	var appliedCouponID *int64
	if couponID != nil {
		coupon, err := s.repo.LockCoupon(ctx, tx, *couponID, userID)
		if err != nil {
			return nil, err
		}
		if coupon == nil {
			return nil, httpx.Biz("优惠券不存在或不属于当前用户")
		}
		status := coupon.Status
		boundToThis := existingOrderID != nil && coupon.OrderID != nil &&
			*coupon.OrderID == *existingOrderID && status == "USED"
		available := status == "UNUSED" && coupon.ExpireTime.After(s.currentTime())
		if !available && !boundToThis {
			if status == "EXPIRED" {
				return nil, httpx.Biz("优惠券已过期")
			}
			return nil, httpx.Biz("优惠券已使用或不可用")
		}
		minSpend := nzNull(coupon.MinSpend)
		if boundToThis || gross.Cmp(minSpend) >= 0 {
			maxDiscount := gross.Sub(memberDiscount)
			if maxDiscount.Sign() < 0 {
				maxDiscount = decimal.Zero
			}
			couponDiscount = decimal.Min(nzNull(coupon.Amount), maxDiscount).Round(2)
			name := coupon.Name
			couponName = &name
		}
	}
	totalDiscount := memberDiscount.Add(couponDiscount)
	total := gross.Sub(totalDiscount)
	if total.Sign() < 0 {
		total = decimal.Zero
	}
	total = total.Round(2)
	if couponID != nil && couponDiscount.Sign() > 0 {
		v := *couponID
		appliedCouponID = &v
	}
	return &BenefitQuote{
		LevelCode:        levelCode,
		LevelName:        levelName,
		DiscountPercent:  discountPercent,
		MemberDiscount:   memberDiscount,
		CouponDiscount:   couponDiscount,
		TotalDiscount:    totalDiscount,
		TotalAmount:      total,
		UserCouponID:     appliedCouponID,
		CouponName:       couponName,
		PointsMultiplier: pointsMultiplier,
		GrossAmount:      gross,
	}, nil
}

func (s *Service) cancelFee(ctx context.Context, tx *sqlx.Tx, ruleType string, base decimal.Decimal,
	start, now time.Time) (CancelFeeResult, error) {
	rules, err := s.repo.ListFeeRules(ctx, tx)
	if err != nil {
		return CancelFeeResult{}, err
	}
	hours := HoursUntil(start, now)
	percent, err := BracketPercent(rules, ruleType, hours)
	if err != nil {
		return CancelFeeResult{}, err
	}
	fee := PercentOf(base, percent)
	return CancelFeeResult{HoursUntilStart: hours, Percent: percent, Fee: fee}, nil
}

func (s *Service) detailTx(ctx context.Context, tx *sqlx.Tx, userID int64, orderNo string) (*OrderDetail, error) {
	o, err := s.requireOwn(ctx, tx, userID, orderNo)
	if err != nil {
		return nil, err
	}
	return s.buildDetail(ctx, tx, o)
}

func (s *Service) buildDetail(ctx context.Context, tx *sqlx.Tx, o *Order) (*OrderDetail, error) {
	rows, err := s.repo.Timeline(ctx, tx, o.ID)
	if err != nil {
		return nil, err
	}
	timeline := make([]TimelineItem, 0, len(rows))
	for _, row := range rows {
		item := TimelineItem{
			FromStatus:   row.FromStatus,
			ToStatus:     row.ToStatus,
			OperatorType: row.OperatorType,
			Reason:       row.Reason,
		}
		if row.CreateTime != nil {
			v := localDT(*row.CreateTime)
			item.CreateTime = &v
		}
		timeline = append(timeline, item)
	}
	d := &OrderDetail{
		OrderNo:         o.OrderNo,
		CarID:           o.CarID,
		CarTitle:        o.CarTitle,
		StoreID:         o.StoreID,
		ReturnStoreID:   o.ReturnStoreID,
		StartTime:       localDT(o.StartTime),
		EndTime:         localDT(o.EndTime),
		RentDays:        o.RentDays,
		DayPrice:        fixed2(o.DayPrice),
		RentAmount:      fixed2(o.RentAmount),
		InsuranceAmount: fixed2FromNull(o.InsuranceAmount),
		OneWayFee:       fixed2FromNull(o.OneWayFee),
		DiscountAmount:  fixed2FromNull(o.DiscountAmount),
		DepositAmount:   fixed2FromNull(o.DepositAmount),
		TotalAmount:     fixed2(o.TotalAmount),
		PaidAmount:      fixed2FromNull(o.PaidAmount),
		ChangeFee:       fixed2(nzNull(o.ChangeFee)),
		CancelFee:       fixed2(nzNull(o.CancelFee)),
		LateFee:         fixed2(nzNull(o.LateFee)),
		CleaningFee:     fixed2(nzNull(o.CleaningFee)),
		EnergyFee:       fixed2(nzNull(o.EnergyFee)),
		EarlyRefund:     fixed2(nzNull(o.EarlyRefund)),
		ExtraFee:        fixed2(nzNull(o.ExtraFee)),
		DepositDeducted: fixed2(nzNull(o.DepositDeducted)),
		SettledAmount:   fixed2FromNull(o.SettledAmount),
		RefundAmount:    fixed2FromNull(o.RefundAmount),
		SettledTime:     localDTPtr(o.SettledTime),
		SettlementNote:  o.SettlementNote,
		MemberLevel:     o.MemberLevel,
		MemberDiscount:  fixed2(nzNull(o.MemberDiscount)),
		CouponDiscount:  fixed2(nzNull(o.CouponDiscount)),
		CouponName:      o.CouponName,
		UserCouponID:    o.UserCouponID,
		GrowthEarned:    intPtr(o.GrowthEarned),
		PointsEarned:    intPtr(o.PointsEarned),
		Status:          o.Status,
		StatusLabel:     Label(o.Status),
		PayTime:         localDTPtr(o.PayTime),
		PayType:         o.PayType,
		PickupTime:      localDTPtr(o.PickupTime),
		PickupMileage:   o.PickupMileage,
		PickupEnergy:    intPtr(o.PickupEnergy),
		ReturnTime:      localDTPtr(o.ReturnTime),
		ReturnMileage:   o.ReturnMileage,
		Remark:          o.Remark,
		CancelReason:    o.CancelReason,
		Timeline:        timeline,
	}
	if !o.CreateTime.IsZero() {
		v := localDT(o.CreateTime)
		d.CreateTime = &v
	}
	return d, nil
}

func toOrderListItem(row OrderListRow) OrderListItem {
	o := row.Order
	item := OrderListItem{
		ID:              o.ID,
		OrderNo:         o.OrderNo,
		UserID:          o.UserID,
		MerchantID:      o.MerchantID,
		CarID:           o.CarID,
		CarTitle:        o.CarTitle,
		StoreID:         o.StoreID,
		ReturnStoreID:   o.ReturnStoreID,
		StartTime:       localDT(o.StartTime),
		EndTime:         localDT(o.EndTime),
		RentDays:        o.RentDays,
		DayPrice:        fixed2(o.DayPrice),
		RentAmount:      fixed2(o.RentAmount),
		InsuranceAmount: fixed2FromNull(o.InsuranceAmount),
		OneWayFee:       fixed2FromNull(o.OneWayFee),
		DiscountAmount:  fixed2FromNull(o.DiscountAmount),
		DepositAmount:   fixed2FromNull(o.DepositAmount),
		TotalAmount:     fixed2(o.TotalAmount),
		Status:          o.Status,
		PayTime:         localDTPtr(o.PayTime),
		PayType:         o.PayType,
		PayNo:           o.PayNo,
		PickupTime:      localDTPtr(o.PickupTime),
		PickupMileage:   o.PickupMileage,
		PickupEnergy:    intPtr(o.PickupEnergy),
		ReturnTime:      localDTPtr(o.ReturnTime),
		ReturnMileage:   o.ReturnMileage,
		CancelReason:    o.CancelReason,
		Remark:          o.Remark,
		PaidAmount:      fixed2FromNull(o.PaidAmount),
		ChangeFee:       fixed2FromNull(o.ChangeFee),
		CancelFee:       fixed2FromNull(o.CancelFee),
		LateFee:         fixed2FromNull(o.LateFee),
		EarlyRefund:     fixed2FromNull(o.EarlyRefund),
		CleaningFee:     fixed2FromNull(o.CleaningFee),
		EnergyFee:       fixed2FromNull(o.EnergyFee),
		ExtraFee:        fixed2FromNull(o.ExtraFee),
		DepositDeducted: fixed2FromNull(o.DepositDeducted),
		SettledAmount:   fixed2FromNull(o.SettledAmount),
		RefundAmount:    fixed2FromNull(o.RefundAmount),
		SettledTime:     localDTPtr(o.SettledTime),
		SettlementNote:  o.SettlementNote,
		GrowthEarned:    intPtr(o.GrowthEarned),
		PointsEarned:    intPtr(o.PointsEarned),
		MemberLevel:     o.MemberLevel,
		MemberDiscount:  fixed2FromNull(o.MemberDiscount),
		CouponDiscount:  fixed2FromNull(o.CouponDiscount),
		CouponName:      o.CouponName,
		UserCouponID:    o.UserCouponID,
		CarCover:        row.CarCover,
		CarCategory:     row.CarCategory,
	}
	if !o.CreateTime.IsZero() {
		v := localDT(o.CreateTime)
		item.CreateTime = &v
	}
	return item
}

func sameLocalDateTime(a, b time.Time) bool {
	return JavaLocalDateTimeText(a) == JavaLocalDateTimeText(b) &&
		a.In(shanghaiLoc).Truncate(time.Second).Equal(b.In(shanghaiLoc).Truncate(time.Second))
}
