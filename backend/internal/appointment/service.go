package appointment

import (
	"context"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/car"
	"car-rental-go/backend/internal/platform/apperr"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/platform/timex"
)

const (
	TypeInStore   = 1 // 到店看车
	TypeTestDrive = 2 // 上门试驾

	StatusPending   = 0 // 待确认
	StatusConfirmed = 1 // 已确认
	StatusDone      = 2 // 已完成
	StatusCanceled  = 3 // 已取消
)

// CreateReq 对应 AppointmentController.CreateReq（AppointmentController.java:32-35）。
type CreateReq struct {
	CarID       *int64               `json:"carId"`
	StoreID     *int64               `json:"storeId"`
	AppointTime *timex.LocalDateTime `json:"appointTime"`
	Type        *int                 `json:"type"`
	Remark      *string              `json:"remark"`
}

// CreateResp 是创建预约的响应 data。
type CreateResp struct {
	ID     int64 `json:"id"`
	Status int   `json:"status"`
}

// RepoStore 是 Service 需要的数据访问能力；*Repo 实现它。
type RepoStore interface {
	LockCar(ctx context.Context, tx *sqlx.Tx, carID int64) (bool, error)
	StoreUsable(ctx context.Context, tx *sqlx.Tx, storeID, merchantID int64) (int64, error)
	Conflict(ctx context.Context, tx *sqlx.Tx, carID int64, appointTime timex.LocalDateTime) (int64, error)
	Insert(ctx context.Context, tx *sqlx.Tx, userID, carID, storeID int64, appointTime timex.LocalDateTime, typ int, remark *string) (int64, error)
	ListMine(ctx context.Context, userID int64) ([]Item, error)
	Cancel(ctx context.Context, tx *sqlx.Tx, id, userID int64) (int64, error)
}

// CarChecker 是车辆校验能力（对应 CarMapper.selectById 的逻辑删除过滤）；*car.Repo 实现它。
type CarChecker interface {
	GetByID(ctx context.Context, tx *sqlx.Tx, id int64) (*car.CarRecord, error)
}

// BehaviorRecorder 对应推荐模块的行为埋点；实现方必须吞掉写入异常。
type BehaviorRecorder interface {
	Record(ctx context.Context, userID, carID int64, behavior string, weight decimal.Decimal)
}

// Service 提供预约创建、我的预约与取消。
type Service struct {
	repo     RepoStore
	cars     CarChecker
	behavior BehaviorRecorder
	runTx    func(ctx context.Context, fn func(tx *sqlx.Tx) error) error
	now      func() time.Time
}

func NewService(repo RepoStore, cars CarChecker, behavior BehaviorRecorder, db *sqlx.DB) *Service {
	s := &Service{repo: repo, cars: cars, behavior: behavior, now: time.Now}
	if db != nil {
		s.runTx = func(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
			return store.Tx(ctx, db, fn)
		}
	} else {
		s.runTx = func(_ context.Context, fn func(tx *sqlx.Tx) error) error { return fn(nil) }
	}
	return s
}

// Create 对应 AppointmentService.create：整体在一个事务里按固定校验顺序执行
// （预约时间 → 锁车辆行 → 车辆存在/删除 → 上架与审核 → 时段冲突 → 类型 → 网点 → 插入 → 行为埋点）。
//
// 防并发重复预约完全依赖车辆行锁（SELECT ... FOR UPDATE），没有唯一键兜底。
func (s *Service) Create(ctx context.Context, userID int64, req CreateReq) (CreateResp, error) {
	var resp CreateResp
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		// ① 预约时间必须晚于当前时间
		if req.AppointTime == nil || !time.Time(*req.AppointTime).After(s.now()) {
			return apperr.Biz("预约时间必须晚于当前时间")
		}
		// ② 车辆必须存在（先锁行）
		if req.CarID == nil {
			return apperr.Biz("车辆不存在")
		}
		locked, err := s.repo.LockCar(ctx, tx, *req.CarID)
		if err != nil {
			return err
		}
		if !locked {
			return apperr.Biz("车辆不存在")
		}
		// ③ 逻辑删除过滤 + 上架/审核口径
		carRec, err := s.cars.GetByID(ctx, tx, *req.CarID)
		if err != nil {
			return err
		}
		if carRec == nil {
			return apperr.Biz("车辆不存在")
		}
		if carRec.Status == nil || *carRec.Status != 1 || carRec.AuditStatus == nil || *carRec.AuditStatus != 1 {
			return apperr.Biz("车辆未上架或暂不可预约")
		}
		// ④ 同一辆车前后 1 小时内的待确认/已确认预约视为冲突（在类型校验之前）
		conflicts, err := s.repo.Conflict(ctx, tx, *req.CarID, *req.AppointTime)
		if err != nil {
			return err
		}
		if conflicts > 0 {
			return apperr.Biz("该时段已有预约，请换个时间")
		}
		// ⑤ 类型只能是 1 或 2，缺省为 1
		typ := TypeInStore
		if req.Type != nil {
			typ = *req.Type
		}
		if typ != TypeInStore && typ != TypeTestDrive {
			return apperr.Biz("预约类型不合法")
		}
		// ⑥ 网点缺省取车辆所属网点，且必须是该车商营业中的网点
		sid := carRec.StoreID
		if req.StoreID != nil {
			sid = req.StoreID
		}
		if sid == nil || carRec.MerchantID == nil {
			return apperr.Biz("预约网点不可用或不属于该车辆所属车商")
		}
		usable, err := s.repo.StoreUsable(ctx, tx, *sid, *carRec.MerchantID)
		if err != nil {
			return err
		}
		if usable == 0 {
			return apperr.Biz("预约网点不可用或不属于该车辆所属车商")
		}
		// ⑦ 插入预约（status=0），立刻取回自增主键，再写行为埋点
		id, err := s.repo.Insert(ctx, tx, userID, *req.CarID, *sid, *req.AppointTime, typ, req.Remark)
		if err != nil {
			return err
		}
		resp = CreateResp{ID: id, Status: StatusPending}
		if s.behavior != nil {
			s.behavior.Record(ctx, userID, *req.CarID, "appointment", decimal.NewFromInt(2))
		}
		return nil
	})
	if err != nil {
		return CreateResp{}, err
	}
	return resp, nil
}

// ListMine 对应 AppointmentService.listMine。
func (s *Service) ListMine(ctx context.Context, userID int64) ([]Item, error) {
	items, err := s.repo.ListMine(ctx, userID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Item{}
	}
	return items, nil
}

// Cancel 对应 AppointmentService.cancel：条件更新影响 0 行统一报“预约不存在或已处理”。
func (s *Service) Cancel(ctx context.Context, userID, id int64) error {
	return s.runTx(ctx, func(tx *sqlx.Tx) error {
		affected, err := s.repo.Cancel(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		if affected == 0 {
			return apperr.Biz("预约不存在或已处理")
		}
		return nil
	})
}
