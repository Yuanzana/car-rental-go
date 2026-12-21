package car

import (
	"context"
	"log/slog"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// BehaviorRecorder 对应 RecommendService.record（RecommendService.java:43-54）：
// 详情页浏览埋点。实现方必须吞掉写入异常，不能影响详情主流程。
// 推荐模块落地后可注入自己的实现，避免车辆模块反向依赖推荐模块。
type BehaviorRecorder interface {
	Record(ctx context.Context, userID, carID int64, behavior string, weight decimal.Decimal)
}

// DBBehaviorRecorder 是推荐模块就绪前的默认实现：单条 INSERT user_behavior，失败只记告警。
type DBBehaviorRecorder struct {
	db  *sqlx.DB
	log *slog.Logger
}

func NewDBBehaviorRecorder(db *sqlx.DB, log *slog.Logger) *DBBehaviorRecorder {
	if log == nil {
		log = slog.Default()
	}
	return &DBBehaviorRecorder{db: db, log: log}
}

func (r *DBBehaviorRecorder) Record(ctx context.Context, userID, carID int64, behavior string, weight decimal.Decimal) {
	if r == nil || r.db == nil || userID <= 0 || carID <= 0 {
		return
	}
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO user_behavior(user_id, car_id, behavior, weight) VALUES(?, ?, ?, ?)`,
		userID, carID, behavior, weight.String())
	if err != nil {
		r.log.Warn("行为埋点写入失败", "user", userID, "car", carID, "behavior", behavior, "error", err)
	}
}
