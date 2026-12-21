package recommend

import (
	"context"
	"log/slog"
	"sort"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/store"
)

const (
	defaultHomeLimit    = 6
	maxHomeLimit        = 12
	defaultSimilarLimit = 4
	maxSimilarLimit     = 8
)

// RepoStore 是 Service 需要的数据访问能力；*Repo 实现它。
type RepoStore interface {
	Record(ctx context.Context, userID, carID int64, behavior string, weight decimal.Decimal) error
	Behaviors(ctx context.Context, userID int64) ([]CarWeight, error)
	SimilarUsers(ctx context.Context, userID int64, carIDs []int64, limit int) ([]int64, error)
	BehaviorsOfUsers(ctx context.Context, userIDs []int64) ([]UserCarWeight, error)
	Popular(ctx context.Context, cityCode string, excludeIDs []int64, limit int) ([]Card, error)
	ByIDs(ctx context.Context, ids []int64) ([]Card, error)
	Similar(ctx context.Context, carID int64, limit int) ([]Card, error)
	FallbackSimilar(ctx context.Context, carID int64, limit int) ([]Card, error)
	ClearResults(ctx context.Context, tx *sqlx.Tx, userID int64) error
	SaveResult(ctx context.Context, tx *sqlx.Tx, userID, carID int64, score decimal.Decimal, reason, batchDate string) error
}

// Service 提供行为埋点、首页推荐（UserCF + 热门兜底）与相似车。
type Service struct {
	repo  RepoStore
	log   *slog.Logger
	runTx func(ctx context.Context, fn func(tx *sqlx.Tx) error) error
	now   func() time.Time
}

func NewService(repo RepoStore, db *sqlx.DB, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	s := &Service{repo: repo, log: log, now: time.Now}
	if db != nil {
		s.runTx = func(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
			return store.Tx(ctx, db, fn)
		}
	} else {
		s.runTx = func(_ context.Context, fn func(tx *sqlx.Tx) error) error { return fn(nil) }
	}
	return s
}

// Record 对应 RecommendService.record：全站行为埋点入口（03 浏览 / 04 收藏 / 05 预约 / 08 下单）。
// 属于“锦上添花”的数据：uid / carID 无效直接返回，写失败只记 warn，绝不影响调用方主流程。
func (s *Service) Record(ctx context.Context, userID, carID int64, behavior string, weight decimal.Decimal) {
	if s == nil || s.repo == nil || userID <= 0 || carID <= 0 {
		return
	}
	if err := s.repo.Record(ctx, userID, carID, behavior, weight); err != nil {
		s.log.Warn("行为埋点写入失败", "user", userID, "car", carID, "behavior", behavior, "error", err)
	}
}

// Home 对应 RecommendService.home：limit 夹到 1–12；UserCF 算不出（任何一步失败或为空）退回热门。
func (s *Service) Home(ctx context.Context, userID int64, cityCode string, limit int) ([]Card, error) {
	size := clampLimit(limit, 1, maxHomeLimit)

	myRows, err := s.repo.Behaviors(ctx, userID)
	if err != nil {
		s.log.Warn("推荐读取用户行为失败，回退热门", "user", userID, "error", err)
		return s.popular(ctx, cityCode, nil, size)
	}
	myWeight := make(map[int64]float64, len(myRows))
	for _, row := range myRows {
		myWeight[row.CarID] = clampWeight(row.Weight)
	}
	myCars := make([]int64, 0, len(myWeight))
	for id := range myWeight {
		myCars = append(myCars, id)
	}
	sort.Slice(myCars, func(i, j int) bool { return myCars[i] < myCars[j] })

	if len(myCars) > 0 {
		similarUsers, err := s.repo.SimilarUsers(ctx, userID, myCars, maxSimilarUsers)
		if err != nil {
			s.log.Warn("推荐查询相似用户失败，回退热门", "user", userID, "error", err)
			return s.popular(ctx, cityCode, myCars, size)
		}
		if len(similarUsers) > 0 {
			rows, err := s.repo.BehaviorsOfUsers(ctx, similarUsers)
			if err != nil {
				s.log.Warn("推荐查询相似用户行为失败，回退热门", "user", userID, "error", err)
				return s.popular(ctx, cityCode, myCars, size)
			}
			cards, attempted, err := s.collaborative(ctx, userID, myWeight, rows, size)
			if err != nil {
				s.log.Warn("推荐回查车辆失败，回退热门", "user", userID, "error", err)
				return s.popular(ctx, cityCode, myCars, size)
			}
			if attempted && len(cards) > 0 {
				return cards, nil
			}
		}
	}
	return s.popular(ctx, cityCode, myCars, size)
}

// collaborative 计算并回查协同过滤结果；attempted 表示算出了候选分数（即使回查后可见车辆为空）。
func (s *Service) collaborative(ctx context.Context, userID int64, myWeight map[int64]float64,
	rows []UserCarWeight, size int) ([]Card, bool, error) {
	similarity := computeSimilarity(myWeight, rows)
	scores := computeScores(myWeight, similarity, rows)
	if len(scores) == 0 {
		return nil, false, nil
	}
	ids := rankScores(scores, size)
	cards, err := s.repo.ByIDs(ctx, ids)
	if err != nil {
		return nil, false, err
	}
	ordered := orderByIDs(cards, ids)
	for i := range ordered {
		ordered[i].Score = recommendScore(finalScore(scores[ordered[i].ID]))
		ordered[i].Reason = reasonCF
	}
	// 推荐结果落库只是缓存，失败不能拖垮首页接口。
	if err := s.persist(ctx, userID, ordered); err != nil {
		s.log.Warn("推荐结果落库失败", "user", userID, "error", err)
	}
	return ordered, true, nil
}

// Similar 对应 RecommendService.similar：limit 夹到 1–8；同类别优先，空则全库价格最近兜底。
func (s *Service) Similar(ctx context.Context, carID int64, limit int) ([]Card, error) {
	size := clampLimit(limit, 1, maxSimilarLimit)
	list, err := s.repo.Similar(ctx, carID, size)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		list, err = s.repo.FallbackSimilar(ctx, carID, size)
		if err != nil {
			return nil, err
		}
	}
	if list == nil {
		list = []Card{}
	}
	return list, nil
}

// popular 热门兜底：先排除我有过行为的车，排除后为空则不排除；所有卡片 reason=近期热门车型。
func (s *Service) popular(ctx context.Context, cityCode string, excludeIDs []int64, size int) ([]Card, error) {
	list, err := s.repo.Popular(ctx, cityCode, excludeIDs, size)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 && len(excludeIDs) > 0 {
		list, err = s.repo.Popular(ctx, cityCode, nil, size)
		if err != nil {
			return nil, err
		}
	}
	for i := range list {
		list[i].Reason = reasonPopular
	}
	if list == nil {
		list = []Card{}
	}
	return list, nil
}

// persist 先清空再重写在同一个事务里；调用方吞掉异常，仅记录日志。
func (s *Service) persist(ctx context.Context, userID int64, cars []Card) error {
	batchDate := s.now().Format("2006-01-02")
	return s.runTx(ctx, func(tx *sqlx.Tx) error {
		if err := s.repo.ClearResults(ctx, tx, userID); err != nil {
			return err
		}
		for i := range cars {
			car := &cars[i]
			if err := s.repo.SaveResult(ctx, tx, userID, car.ID, car.Score.decimal(), car.Reason, batchDate); err != nil {
				return err
			}
		}
		return nil
	})
}

func clampLimit(limit, min, max int) int {
	if limit < min {
		return min
	}
	if limit > max {
		return max
	}
	return limit
}
