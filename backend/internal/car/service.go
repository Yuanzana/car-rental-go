package car

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/car/calendar"
	"car-rental-go/backend/internal/order/domain/daterange"
	"car-rental-go/backend/internal/platform/apperr"
	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
)

const (
	// MaxCalendarDays 是日历接口允许的最大跨度（to - from ≤ 90 天，含首尾最多 91 天）。
	MaxCalendarDays         = 90
	defaultCalendarSpanDays = 29 // 默认返回 [from, from+29] 共 30 天
)

// CarStore 是 Service 需要的车辆查询能力；*Repo 实现它。
type CarStore interface {
	Search(ctx context.Context, q *CarQuery) ([]CarItem, error)
	CountSearch(ctx context.Context, q *CarQuery) (int64, error)
	PublicDetail(ctx context.Context, id int64) (*CarDetail, error)
}

// CalendarStore 是日历读能力；*calendar.Repo 实现它。
type CalendarStore interface {
	Range(ctx context.Context, carID int64, from, to daterange.Date) ([]calendar.Row, error)
}

// Service 提供车辆搜索、公开详情（含可选浏览埋点）与价格日历。
type Service struct {
	repo     CarStore
	calendar CalendarStore
	behavior BehaviorRecorder
	today    func() daterange.Date
}

func NewService(repo CarStore, calendar CalendarStore, behavior BehaviorRecorder) *Service {
	return &Service{
		repo:     repo,
		calendar: calendar,
		behavior: behavior,
		today:    func() daterange.Date { return daterange.Today(time.Local) },
	}
}

// Search 对应 CarService.search：规范化分页/租期后先 COUNT 再分页查询。
func (s *Service) Search(ctx context.Context, q *CarQuery) (httpx.PageResult[CarItem], error) {
	NormalizeQuery(q)
	total, err := s.repo.CountSearch(ctx, q)
	if err != nil {
		return httpx.PageResult[CarItem]{}, err
	}
	records, err := s.repo.Search(ctx, q)
	if err != nil {
		return httpx.PageResult[CarItem]{}, err
	}
	if records == nil {
		records = []CarItem{}
	}
	return httpx.PageResult[CarItem]{
		Records: records,
		Total:   total,
		Page:    int64(q.Page),
		Size:    int64(q.Size),
	}, nil
}

// Detail 对应 CarService.detail / detailForUser：公开口径查详情；登录用户追加一次浏览埋点。
func (s *Service) Detail(ctx context.Context, id int64, userID *int64) (*CarDetail, error) {
	detail, err := s.repo.PublicDetail(ctx, id)
	if err != nil {
		return nil, err
	}
	if detail == nil {
		return nil, apperr.Biz("车辆不存在")
	}
	if userID != nil && s.behavior != nil {
		s.behavior.Record(ctx, *userID, id, "view", decimal.NewFromInt(1))
	}
	return detail, nil
}

// Calendar 对应 CarService.calendar：先确认车辆公开可见并取日租金，再校验区间并逐日装配。
func (s *Service) Calendar(ctx context.Context, carID int64, from, to *daterange.Date) ([]CalendarDay, error) {
	detail, err := s.repo.PublicDetail(ctx, carID)
	if err != nil {
		return nil, err
	}
	if detail == nil {
		return nil, apperr.Biz("车辆不存在")
	}
	dayPrice := detail.DayPrice.Decimal
	if from == nil {
		d := s.today()
		from = &d
	}
	if to == nil {
		d := from.AddDays(defaultCalendarSpanDays)
		to = &d
	}
	if to.Before(*from) {
		return nil, apperr.Biz("结束日期不能早于开始日期")
	}
	if from.AddDays(MaxCalendarDays).Before(*to) {
		return nil, apperr.Biz("查询区间不能超过 90 天")
	}

	rows, err := s.calendar.Range(ctx, carID, *from, *to)
	if err != nil {
		return nil, err
	}
	existing := make(map[daterange.Date]calendar.Row, len(rows))
	for _, row := range rows {
		existing[row.BizDate] = row
	}

	days := make([]CalendarDay, 0, to.DaysSince(*from)+1)
	for d := *from; !d.IsAfter(*to); d = d.AddDays(1) {
		status := int8(0)
		price := dayPrice
		if row, ok := existing[d]; ok {
			status = row.Status
			if row.Price != nil {
				price = *row.Price
			}
		}
		days = append(days, CalendarDay{
			BizDate: d.String(),
			Status:  status,
			Price:   decimalx.Fixed2{Decimal: price},
		})
	}
	return days, nil
}
