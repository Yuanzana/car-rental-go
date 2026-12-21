package wallet

import (
	"context"
	"regexp"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
)

// 流水类型（wallet_flow.type）。FlowWithdraw=6 与历史“违约金扣款”共用同一值。
const (
	FlowRecharge = 1
	FlowPay      = 2
	FlowRefund   = 3
	FlowFreeze   = 4
	FlowUnfreeze = 5
	FlowWithdraw = 6
)

const (
	defaultFlowLimit = 20
	minFlowLimit     = 1
	maxFlowLimit     = 50
	maxAmountMessage = "100000"
)

var (
	amountLimit           = decimal.RequireFromString(maxAmountMessage)
	idempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	amountScaleErr        = httpx.Biz("金额最多保留两位小数")
	walletInitFailedErr   = httpx.Biz("钱包初始化失败，请稍后重试")
	// ErrInsufficientBalance / ErrInsufficientFrozen 供订单模块在事务内调用时识别失败原因。
	ErrInsufficientBalance = httpx.Biz("可用余额不足")
	ErrInsufficientFrozen  = httpx.Biz("冻结金额不足")
)

// Balance 是钱包余额与冻结金额（金额固定两位小数输出）。
type Balance struct {
	Balance decimalx.Fixed2 `json:"balance"`
	Frozen  decimalx.Fixed2 `json:"frozen"`
}

// RechargeReq 对应 WalletController.RechargeReq（BigDecimal amount）。
type RechargeReq struct {
	Amount decimal.Decimal `json:"amount"`
}

// RepoStore 是 Service 需要的数据访问能力；*Repo 实现它。
type RepoStore interface {
	Find(ctx context.Context, tx *sqlx.Tx, userID int64) (*WalletRow, error)
	InitIfAbsent(ctx context.Context, tx *sqlx.Tx, userID int64) error
	LockWallet(ctx context.Context, tx *sqlx.Tx, userID int64) (*WalletRow, error)
	Deduct(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error)
	Add(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error)
	Freeze(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error)
	Unfreeze(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error)
	ConsumeFrozen(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error)
	AddFlow(ctx context.Context, tx *sqlx.Tx, f Flow) error
	AddFlowIdempotent(ctx context.Context, tx *sqlx.Tx, f Flow, idempotencyKey string) error
	FindFlowByIdempotencyKey(ctx context.Context, tx *sqlx.Tx, userID int64, idempotencyKey string) (*FlowRecord, error)
	Flows(ctx context.Context, userID int64, limit int) ([]Flow, error)
}

// TxOps 是订单模块在订单事务内操作钱包的接口（tx 由调用方传入，自己不开事务、不提交）。
type TxOps interface {
	Deduct(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) error
	Add(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) error
	Freeze(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) error
	Unfreeze(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) error
	ConsumeFrozen(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) error
	AddFlow(ctx context.Context, tx *sqlx.Tx, f Flow) error
}

var _ TxOps = (*Service)(nil)

// Service 提供钱包余额、流水、幂等充值/提现，以及给订单模块用的事务内操作。
type Service struct {
	repo  RepoStore
	runTx func(ctx context.Context, fn func(tx *sqlx.Tx) error) error
}

func NewService(repo RepoStore, db *sqlx.DB) *Service {
	s := &Service{repo: repo}
	if db != nil {
		s.runTx = func(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
			return store.Tx(ctx, db, fn)
		}
	} else {
		s.runTx = func(_ context.Context, fn func(tx *sqlx.Tx) error) error { return fn(nil) }
	}
	return s
}

// Balance 对应 WalletService.balance：首次读余额时自动创建钱包行（0 / 0）。
func (s *Service) Balance(ctx context.Context, userID int64) (Balance, error) {
	if err := s.repo.InitIfAbsent(ctx, nil, userID); err != nil {
		return Balance{}, err
	}
	row, err := s.repo.Find(ctx, nil, userID)
	if err != nil {
		return Balance{}, err
	}
	return toBalance(row), nil
}

// Flows 对应 WalletService.flows：limit 夹到 1–50，按流水 id 倒序。
func (s *Service) Flows(ctx context.Context, userID int64, limit int) ([]Flow, error) {
	if limit < minFlowLimit {
		limit = minFlowLimit
	}
	if limit > maxFlowLimit {
		limit = maxFlowLimit
	}
	items, err := s.repo.Flows(ctx, userID, limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Flow{}
	}
	return items, nil
}

// Recharge 对应 WalletService.recharge：模拟充值，同用户同 key 只入账一次。
func (s *Service) Recharge(ctx context.Context, userID int64, amount decimal.Decimal, requestID string) (Balance, error) {
	if err := validateAmount(amount, "充值金额必须大于 0", "单笔充值不能超过 100000 元"); err != nil {
		return Balance{}, err
	}
	if err := validateRequestID(requestID); err != nil {
		return Balance{}, err
	}
	return s.applyIdempotent(ctx, userID, amount, FlowRecharge, "RECHARGE", "模拟充值", requestID)
}

// Withdraw 对应 WalletService.withdraw：只能提可用余额，冻结押金不可提。
func (s *Service) Withdraw(ctx context.Context, userID int64, amount decimal.Decimal, requestID string) (Balance, error) {
	if err := validateAmount(amount, "提现金额必须大于 0", "单笔提现不能超过 100000 元"); err != nil {
		return Balance{}, err
	}
	if err := validateRequestID(requestID); err != nil {
		return Balance{}, err
	}
	return s.applyIdempotent(ctx, userID, amount, FlowWithdraw, "WITHDRAW", "模拟提现", requestID)
}

// applyIdempotent 幂等充值/提现的公共实现：
// 确保钱包行存在 → SELECT ... FOR UPDATE 锁钱包 → 查幂等流水 → 执行变动并写带 key 的流水。
func (s *Service) applyIdempotent(ctx context.Context, userID int64, amount decimal.Decimal,
	flowType int, bizType, remark, requestID string) (Balance, error) {
	expectedAmount := amount
	if flowType == FlowWithdraw {
		expectedAmount = amount.Neg()
	}
	var out Balance
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		if err := s.repo.InitIfAbsent(ctx, tx, userID); err != nil {
			return err
		}
		walletRow, err := s.repo.LockWallet(ctx, tx, userID)
		if err != nil {
			return err
		}
		if walletRow == nil {
			return walletInitFailedErr
		}
		// 锁定钱包行之后的普通查询读到锁定后最新已提交数据，能看到并发事务刚写入的流水
		existing, err := s.repo.FindFlowByIdempotencyKey(ctx, tx, userID, requestID)
		if err != nil {
			return err
		}
		if existing != nil {
			if existing.Type != flowType || existing.Amount.Cmp(expectedAmount) != 0 {
				return httpx.Conflict("Idempotency-Key 已用于不同的充值/提现请求，请更换 Idempotency-Key 后重试")
			}
			// 重复请求：不再加减余额、不再写流水，返回锁定到的当前钱包状态
			out = toBalance(walletRow)
			return nil
		}
		if flowType == FlowRecharge {
			affected, err := s.repo.Add(ctx, tx, userID, amount)
			if err != nil {
				return err
			}
			if affected == 0 {
				return walletInitFailedErr
			}
			flow := Flow{
				UserID:  userID,
				Type:    FlowRecharge,
				Amount:  decimalx.Fixed2{Decimal: amount},
				BizType: &bizType,
				Remark:  &remark,
			}
			if err := s.repo.AddFlowIdempotent(ctx, tx, flow, requestID); err != nil {
				return err
			}
		} else {
			affected, err := s.repo.Deduct(ctx, tx, userID, amount)
			if err != nil {
				return err
			}
			if affected == 0 {
				// 抛错回滚事务（含上方任何变更），不写入幂等流水
				return ErrInsufficientBalance
			}
			flow := Flow{
				UserID:  userID,
				Type:    FlowWithdraw,
				Amount:  decimalx.Fixed2{Decimal: amount.Neg()},
				BizType: &bizType,
				Remark:  &remark,
			}
			if err := s.repo.AddFlowIdempotent(ctx, tx, flow, requestID); err != nil {
				return err
			}
		}
		row, err := s.repo.Find(ctx, tx, userID)
		if err != nil {
			return err
		}
		out = toBalance(row)
		return nil
	})
	if err != nil {
		return Balance{}, err
	}
	return out, nil
}

func validateAmount(amount decimal.Decimal, nonPositiveMessage, overLimitMessage string) error {
	if amount.Sign() <= 0 {
		return httpx.Biz(nonPositiveMessage)
	}
	// 单笔上限 10 万：防止把 DECIMAL(12,2) 的余额列撑爆、以及把“模拟充值”当成刷钱入口。
	if amount.Cmp(amountLimit) > 0 {
		return httpx.Biz(overLimitMessage)
	}
	// Exponent 对应 Java BigDecimal.scale() 的相反数：scale = -Exponent。
	if amount.Exponent() < -2 {
		return amountScaleErr
	}
	return nil
}

func validateRequestID(requestID string) error {
	if !idempotencyKeyPattern.MatchString(requestID) {
		return httpx.Param("请求头 Idempotency-Key 必须为 8-64 位字母、数字、下划线或连字符")
	}
	return nil
}

func toBalance(row *WalletRow) Balance {
	if row == nil {
		return Balance{}
	}
	return Balance{
		Balance: decimalx.Fixed2{Decimal: row.Balance},
		Frozen:  decimalx.Fixed2{Decimal: row.Frozen},
	}
}

// InitIfAbsent 供订单模块在订单事务内确保钱包行存在（对应 WalletMapper.initIfAbsent）。
func (s *Service) InitIfAbsent(ctx context.Context, tx *sqlx.Tx, userID int64) error {
	return s.repo.InitIfAbsent(ctx, tx, userID)
}

// Deduct 在调用方事务内扣款；影响 0 行返回 ErrInsufficientBalance。
func (s *Service) Deduct(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) error {
	if err := s.repo.InitIfAbsent(ctx, tx, userID); err != nil {
		return err
	}
	affected, err := s.repo.Deduct(ctx, tx, userID, amount)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrInsufficientBalance
	}
	return nil
}

// Add 在调用方事务内入账；钱包行缺失时自动补建。
func (s *Service) Add(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) error {
	if err := s.repo.InitIfAbsent(ctx, tx, userID); err != nil {
		return err
	}
	affected, err := s.repo.Add(ctx, tx, userID, amount)
	if err != nil {
		return err
	}
	if affected == 0 {
		return walletInitFailedErr
	}
	return nil
}

// Freeze 在调用方事务内冻结押金；可用余额不足返回 ErrInsufficientBalance。
func (s *Service) Freeze(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) error {
	if err := s.repo.InitIfAbsent(ctx, tx, userID); err != nil {
		return err
	}
	affected, err := s.repo.Freeze(ctx, tx, userID, amount)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrInsufficientBalance
	}
	return nil
}

// Unfreeze 在调用方事务内解冻押金；冻结金额不足返回 ErrInsufficientFrozen。
func (s *Service) Unfreeze(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) error {
	if err := s.repo.InitIfAbsent(ctx, tx, userID); err != nil {
		return err
	}
	affected, err := s.repo.Unfreeze(ctx, tx, userID, amount)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrInsufficientFrozen
	}
	return nil
}

// ConsumeFrozen 在调用方事务内从冻结金额抵扣；冻结金额不足返回 ErrInsufficientFrozen。
func (s *Service) ConsumeFrozen(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) error {
	if err := s.repo.InitIfAbsent(ctx, tx, userID); err != nil {
		return err
	}
	affected, err := s.repo.ConsumeFrozen(ctx, tx, userID, amount)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrInsufficientFrozen
	}
	return nil
}

// AddFlow 在调用方事务内写流水（f.UserID 必填）；balance_after 由 SQL 取写入时余额。
func (s *Service) AddFlow(ctx context.Context, tx *sqlx.Tx, f Flow) error {
	return s.repo.AddFlow(ctx, tx, f)
}
