package feerule

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/httpx"
)

// ErrRuleNotFound / ErrNegativeValue / ErrOneWayFeeMissing 是对应的业务错误。
var (
	ErrRuleNotFound     = httpx.Biz("费用规则不存在")
	ErrNegativeValue    = httpx.Biz("规则值不能为负数")
	ErrOneWayFeeMissing = httpx.Biz("异地还车费规则未配置，请联系平台")
)

// RepoStore 是 Service 需要的数据访问能力；*Repo 实现它。
type RepoStore interface {
	Rules(ctx context.Context) ([]FeeRule, error)
	List(ctx context.Context) ([]FeeRule, error)
	Update(ctx context.Context, id int64, value decimal.Decimal, enabled bool, description *string) (int64, error)
	FindUpdated(ctx context.Context, id int64) (*FeeRule, error)
}

// Service 提供费用规则读取、管理端维护，以及给订单 / 结算模块使用的规则计算辅助。
type Service struct {
	repo RepoStore
}

// NewService 构造费用规则服务。规则读写都是单条 SQL，不需要事务；额外参数仅为兼容统一构造习惯而忽略。
func NewService(repo RepoStore, _ ...*sqlx.DB) *Service {
	return &Service{repo: repo}
}

// Rules 读全部规则（含停用），供纯函数计算使用；每次调用都读库最新值。
func (s *Service) Rules(ctx context.Context) ([]FeeRule, error) {
	rules, err := s.repo.Rules(ctx)
	if err != nil {
		return nil, err
	}
	if rules == nil {
		rules = []FeeRule{}
	}
	return rules, nil
}

// List 规则列表（含停用），按 rule_type, sort, id 排序。
func (s *Service) List(ctx context.Context) ([]FeeRule, error) {
	rules, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	if rules == nil {
		rules = []FeeRule{}
	}
	return rules, nil
}

// Update 修改规则的值 / 启停 / 说明。
// value < 0 → 规则值不能为负数；受影响行数 ≠ 1 → 费用规则不存在；description 空白置 NULL。
func (s *Service) Update(ctx context.Context, id int64, value decimal.Decimal, enabled bool, description *string) (*FeeRule, error) {
	if value.Sign() < 0 {
		return nil, ErrNegativeValue
	}
	if description != nil && utf16Len(*description) > 255 {
		return nil, &httpx.FieldError{Field: "description", Message: "规则说明不能超过 255 字"}
	}
	normalized := normalizeDescription(description)
	affected, err := s.repo.Update(ctx, id, value, enabled, normalized)
	if err != nil {
		return nil, err
	}
	if affected != 1 {
		return nil, ErrRuleNotFound
	}
	updated, err := s.repo.FindUpdated(ctx, id)
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, ErrRuleNotFound
	}
	return updated, nil
}

// HoursUntil 距取车小时数 = (start − now) 秒数 ÷ 3600，保留 6 位小数 HALF_UP；
// 负数由阶梯函数当作 0（已开始/逾期）。
func HoursUntil(start, now time.Time) decimal.Decimal {
	seconds := wholeSeconds(start.Sub(now))
	return decimal.NewFromInt(seconds).DivRound(decimal.NewFromInt(3600), 6)
}

// wholeSeconds 对应 Java Duration.getSeconds()：整秒部分对负数向下取整（-0.5s → -1）。
func wholeSeconds(d time.Duration) int64 {
	seconds := int64(d / time.Second)
	if d < 0 && d%time.Second != 0 {
		seconds--
	}
	return seconds
}

// HoursUntil 是 Service 上的同名便捷方法（对应 FeeRuleService.hoursUntil）。
func (s *Service) HoursUntil(start, now time.Time) decimal.Decimal {
	return HoursUntil(start, now)
}

// CancelFee 是取消/改期手续费计算结果。
type CancelFee struct {
	HoursUntilStart decimal.Decimal `json:"hoursUntilStart"`
	Percent         decimal.Decimal `json:"percent"`
	Fee             decimal.Decimal `json:"fee"`
}

// CancelFee 取消/改期手续费：基数 × 命中的阶梯百分比。
func (s *Service) CancelFee(ctx context.Context, ruleType string, base decimal.Decimal, start, now time.Time) (CancelFee, error) {
	hours := HoursUntil(start, now)
	rules, err := s.Rules(ctx)
	if err != nil {
		return CancelFee{}, err
	}
	percent, err := BracketPercent(rules, ruleType, hours)
	if err != nil {
		return CancelFee{}, err
	}
	if hours.Sign() < 0 {
		hours = decimal.Zero
	}
	return CancelFee{
		HoursUntilStart: hours,
		Percent:         percent,
		Fee:             PercentOf(base, percent),
	}, nil
}

// OneWayFee 异地还车费：读取 ONE_WAY / ONE_WAY_FEE 的当前值并保留两位小数（HALF_UP）；
// 规则缺失或停用返回业务错误“异地还车费规则未配置，请联系平台”。
func (s *Service) OneWayFee(ctx context.Context) (decimal.Decimal, error) {
	rules, err := s.Rules(ctx)
	if err != nil {
		return decimal.Zero, err
	}
	fee, err := RuleValue(rules, TypeOneWay, CodeOneWayFee)
	if err != nil {
		return decimal.Zero, ErrOneWayFeeMissing
	}
	return fee.Round(2), nil
}

// normalizeDescription 复刻 FeeRuleService.update：
// null 或 Java isBlank() → NULL；否则按 Java String.trim() 去首尾空白。
func normalizeDescription(description *string) *string {
	if description == nil || isJavaBlank(*description) {
		return nil
	}
	v := javaTrim(*description)
	return &v
}

func isJavaBlank(s string) bool {
	return strings.TrimFunc(s, unicode.IsSpace) == ""
}

func javaTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
}

// utf16Len 对应 Java String.length()：UTF-16 码元数。
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}
