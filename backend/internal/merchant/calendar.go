package merchant

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/order/domain/daterange"
	"car-rental-go/backend/internal/platform/httpx"
)

// CalendarReq 对应 MerchantController.CalendarReq。
type CalendarReq struct {
	From   *daterange.Date  `json:"from"`
	To     *daterange.Date  `json:"to"`
	Price  *decimal.Decimal `json:"price"`
	Status *int             `json:"status"`
}

// CalendarResult 是批量设置日历的响应 data。
type CalendarResult struct {
	Days    int   `json:"days"`
	Updated int64 `json:"updated"`
}

// SetCalendar 对应 MerchantService.setCalendar：
// 归属校验 → 日期区间（from/to 必填且 to ≥ from，to ≤ from+90 天）→ 状态 0/1/3 → 价格 ≥ 0；
// 事务内先 INSERT IGNORE 补齐 [from, to] 的日历行（状态 0），再条件更新
// （WHERE order_id IS NULL，不覆盖已被订单占用的日期）。
func (s *Service) SetCalendar(ctx context.Context, userID, carID int64, req *CalendarReq) (*CalendarResult, error) {
	var result *CalendarResult
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		m, err := s.requireApproved(ctx, tx, userID)
		if err != nil {
			return err
		}
		if err := s.requireCarOwner(ctx, tx, m.ID, carID); err != nil {
			return err
		}
		if req == nil || req.From == nil || req.To == nil || req.To.Before(*req.From) {
			return httpx.Biz("日期区间不合法")
		}
		if req.From.AddDays(90).Before(*req.To) {
			return httpx.Biz("一次最多设置 90 天")
		}
		status := CalendarFree
		if req.Status != nil {
			status = *req.Status
		}
		if status != CalendarFree && status != CalendarBlocked && status != CalendarMaintenance {
			return httpx.Biz("日历状态只能是 0可租 / 1不可租 / 3维护")
		}
		if req.Price != nil && req.Price.Sign() < 0 {
			return httpx.Biz("价格不能为负数")
		}
		dates := make([]daterange.Date, 0, req.To.DaysSince(*req.From)+1)
		for d := *req.From; !d.IsAfter(*req.To); d = d.AddDays(1) {
			dates = append(dates, d)
		}
		if err := s.repo.InsertCalendarDays(ctx, tx, carID, dates); err != nil {
			return err
		}
		updated, err := s.repo.UpdateCalendarDays(ctx, tx, carID, *req.From, *req.To, status, req.Price)
		if err != nil {
			return err
		}
		result = &CalendarResult{Days: len(dates), Updated: updated}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
