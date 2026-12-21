package review

import (
	"context"
	"unicode/utf16"

	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/car"
	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
)

// StatusFinished 是 rental_order.status 的“已完成”值。
const StatusFinished = 50

// SubmitReq 对应 OrderController.ReviewReq（OrderController.java:70-73）。
type SubmitReq struct {
	Score   *int    `json:"score"`
	Content *string `json:"content"`
	Images  *string `json:"images"`
}

// SubmitResp 是提交评价的响应 data；carScore 保留 1 位小数（DECIMAL(2,1)）。
type SubmitResp struct {
	OrderNo  string          `json:"orderNo"`
	Score    int             `json:"score"`
	CarScore decimalx.Fixed1 `json:"carScore"`
}

// RepoStore 是 Service 需要的数据访问能力；*Repo 实现它。
type RepoStore interface {
	LockOrderByNo(ctx context.Context, tx *sqlx.Tx, orderNo string) (*OrderRow, error)
	FindByOrder(ctx context.Context, tx *sqlx.Tx, orderID int64) (bool, error)
	Insert(ctx context.Context, tx *sqlx.Tx, orderID, carID, userID int64, score int, content, images *string) error
	LockCar(ctx context.Context, tx *sqlx.Tx, carID int64) (bool, error)
	RefreshCarScore(ctx context.Context, tx *sqlx.Tx, carID int64) error
	CurrentCarScore(ctx context.Context, tx *sqlx.Tx, carID int64) (decimalx.Fixed1, error)
	ListByCar(ctx context.Context, carID int64, limit, offset int) ([]Item, int64, error)
}

// CarStore 提供车辆公开可见性（CarMapper.publicDetail）；*car.Repo 实现它。
type CarStore interface {
	PublicDetail(ctx context.Context, id int64) (*car.CarDetail, error)
}

// Service 提供车辆评价列表与提交评价。
type Service struct {
	repo  RepoStore
	cars  CarStore
	runTx func(ctx context.Context, fn func(tx *sqlx.Tx) error) error
}

func NewService(repo RepoStore, cars CarStore, db *sqlx.DB) *Service {
	s := &Service{repo: repo, cars: cars}
	if db != nil {
		s.runTx = func(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
			return store.Tx(ctx, db, fn)
		}
	} else {
		s.runTx = func(_ context.Context, fn func(tx *sqlx.Tx) error) error { return fn(nil) }
	}
	return s
}

// ListByCar 对应 ReviewService.listByCar：page 归一为 >=1，size 夹到 1–50；
// 车辆不公开可见（不存在/下架/未审核/删除）时返回空页（页码与条数为归一化后的值）。
func (s *Service) ListByCar(ctx context.Context, carID int64, page, size int) (httpx.PageResult[Item], error) {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 1
	}
	if size > 50 {
		size = 50
	}
	empty := httpx.PageResult[Item]{Records: []Item{}, Total: 0, Page: int64(page), Size: int64(size)}

	detail, err := s.cars.PublicDetail(ctx, carID)
	if err != nil {
		return httpx.PageResult[Item]{}, err
	}
	if detail == nil {
		return empty, nil
	}
	records, total, err := s.repo.ListByCar(ctx, carID, size, (page-1)*size)
	if err != nil {
		return httpx.PageResult[Item]{}, err
	}
	if records == nil {
		records = []Item{}
	}
	return httpx.PageResult[Item]{Records: records, Total: total, Page: int64(page), Size: int64(size)}, nil
}

// Submit 对应 ReviewService.submit：
// 事务内锁顺序固定为 订单行 → 车辆行，再由数据库聚合重算 car.score。
func (s *Service) Submit(ctx context.Context, userID int64, orderNo string, req SubmitReq) (SubmitResp, error) {
	if req.Score == nil || *req.Score < 1 || *req.Score > 5 {
		return SubmitResp{}, httpx.Biz("评分必须在 1-5 之间")
	}
	score := *req.Score

	var trimmedContent *string
	if req.Content != nil {
		trimmed := javaTrim(*req.Content)
		if utf16Len(trimmed) > 1000 {
			return SubmitResp{}, httpx.Biz("评价内容不能超过 1000 字")
		}
		trimmedContent = &trimmed
	}
	if req.Images != nil && utf16Len(*req.Images) > 1000 {
		return SubmitResp{}, httpx.Biz("评价图片列表过长（最多 1000 字符）")
	}

	var resp SubmitResp
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		// ② 订单行锁：同一订单并发重复评价只允许一个成功
		order, err := s.repo.LockOrderByNo(ctx, tx, orderNo)
		if err != nil {
			return err
		}
		if order == nil || order.UserID != userID {
			return httpx.Biz("订单不存在")
		}
		if order.Status != StatusFinished {
			return httpx.Biz("订单完成后才能评价")
		}
		// ③ 车辆行锁：同一车辆不同订单并发评价串行化
		locked, err := s.repo.LockCar(ctx, tx, order.CarID)
		if err != nil {
			return err
		}
		if !locked {
			return httpx.Biz("车辆不存在")
		}
		// ④ 是否已评价
		exists, err := s.repo.FindByOrder(ctx, tx, order.ID)
		if err != nil {
			return err
		}
		if exists {
			return httpx.Biz("该订单已评价")
		}
		// ⑤ 插入评价（status=1）
		if err := s.repo.Insert(ctx, tx, order.ID, order.CarID, userID, score, trimmedContent, req.Images); err != nil {
			if store.IsDuplicateKey(err) {
				// 行锁下正常不可达；唯一键作为并发最后防线
				return httpx.Biz("该订单已评价")
			}
			return err
		}
		// ⑥ 数据库原子重算平均分；⑦ 读回最新平均分
		if err := s.repo.RefreshCarScore(ctx, tx, order.CarID); err != nil {
			return err
		}
		avg, err := s.repo.CurrentCarScore(ctx, tx, order.CarID)
		if err != nil {
			return err
		}
		resp = SubmitResp{OrderNo: orderNo, Score: score, CarScore: avg}
		return nil
	})
	if err != nil {
		return SubmitResp{}, err
	}
	return resp, nil
}

// javaTrim 复刻 Java String.trim()：仅去掉首尾 <= U+0020 的字符（不处理全角空格等 Unicode 空白）。
func javaTrim(s string) string {
	start, end := 0, len(s)
	for start < end && s[start] <= ' ' {
		start++
	}
	for end > start && s[end-1] <= ' ' {
		end--
	}
	return s[start:end]
}

// utf16Len 与 Java String.length() 对齐：按 UTF-16 代码单元计数，增补平面字符算 2。
func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}
