package favorite

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/apperr"
	"car-rental-go/backend/internal/platform/store"
)

// ToggleResp 是切换收藏与收藏状态的响应 data。
type ToggleResp struct {
	Favorited bool `json:"favorited"`
}

// RepoStore 是 Service 需要的收藏仓储能力；*Repo 实现它。
type RepoStore interface {
	Find(ctx context.Context, tx *sqlx.Tx, userID, carID int64) (bool, error)
	InsertIgnore(ctx context.Context, tx *sqlx.Tx, userID, carID int64) (int64, error)
	Delete(ctx context.Context, tx *sqlx.Tx, userID, carID int64) (int64, error)
	List(ctx context.Context, userID int64) ([]Item, error)
}

// CarChecker 是车辆存在性校验（对应 CarMapper.selectById 的逻辑删除过滤）；*car.Repo 实现它。
type CarChecker interface {
	ExistsByID(ctx context.Context, tx *sqlx.Tx, id int64) (bool, error)
}

// BehaviorRecorder 对应推荐模块的行为埋点；实现方必须吞掉写入异常。
type BehaviorRecorder interface {
	Record(ctx context.Context, userID, carID int64, behavior string, weight decimal.Decimal)
}

// Service 提供收藏切换、列表与状态查询。
type Service struct {
	repo     RepoStore
	cars     CarChecker
	behavior BehaviorRecorder
	runTx    func(ctx context.Context, fn func(tx *sqlx.Tx) error) error
}

func NewService(repo RepoStore, cars CarChecker, behavior BehaviorRecorder, db *sqlx.DB) *Service {
	s := &Service{repo: repo, cars: cars, behavior: behavior}
	if db != nil {
		s.runTx = func(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
			return store.Tx(ctx, db, fn)
		}
	} else {
		s.runTx = func(_ context.Context, fn func(tx *sqlx.Tx) error) error { return fn(nil) }
	}
	return s
}

// Toggle 对应 FavoriteService.toggle：整体在一个事务里完成车辆校验、收藏切换与行为埋点。
//
// 并发语义：
//   - 唯一键 uk_user_car + INSERT IGNORE 防止重复收藏；
//   - 两个并发请求都走到“未收藏”分支时，都会返回 favorited=true；
//   - 由未收藏变为已收藏时写一条 user_behavior(behavior="favorite", weight=3)；
//   - 埋点实现内部吞掉异常，不影响收藏事务。
func (s *Service) Toggle(ctx context.Context, userID, carID int64) (ToggleResp, error) {
	var favorited bool
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		exists, err := s.cars.ExistsByID(ctx, tx, carID)
		if err != nil {
			return err
		}
		if !exists {
			return apperr.Biz("车辆不存在")
		}
		found, err := s.repo.Find(ctx, tx, userID, carID)
		if err != nil {
			return err
		}
		if found {
			if _, err := s.repo.Delete(ctx, tx, userID, carID); err != nil {
				return err
			}
			favorited = false
			return nil
		}
		if _, err := s.repo.InsertIgnore(ctx, tx, userID, carID); err != nil {
			return err
		}
		favorited = true
		if s.behavior != nil {
			s.behavior.Record(ctx, userID, carID, "favorite", decimal.NewFromInt(3))
		}
		return nil
	})
	if err != nil {
		return ToggleResp{}, err
	}
	return ToggleResp{Favorited: favorited}, nil
}

// List 对应 FavoriteService.list。
func (s *Service) List(ctx context.Context, userID int64) ([]Item, error) {
	items, err := s.repo.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Item{}
	}
	return items, nil
}

// IsFavorite 对应 FavoriteService.isFavorite：只查收藏关系，不校验车辆是否存在。
func (s *Service) IsFavorite(ctx context.Context, userID, carID int64) (bool, error) {
	return s.repo.Find(ctx, nil, userID, carID)
}
