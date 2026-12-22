package job

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// IntegrityCheckJob 定期巡检应用层维护的核心引用关系是否存在孤儿行。
// 数据库不建外键（引用完整性由应用事务维护），本任务只做只读检查并记录告警，不修改任何数据。
type IntegrityCheckJob struct {
	db  *sqlx.DB
	log *slog.Logger
}

// IntegrityFinding 是一条引用关系的孤儿行统计。
type IntegrityFinding struct {
	Relation string
	Orphans  int64
}

type integrityCheck struct {
	relation string
	query    string
}

// orphanChecks 覆盖核心父子关系；可空外键列需要显式排除 NULL。
var orphanChecks = []integrityCheck{
	{
		"merchant.user_id -> sys_user.id",
		`SELECT COUNT(*) FROM merchant c WHERE NOT EXISTS (SELECT 1 FROM sys_user p WHERE p.id = c.user_id)`,
	},
	{
		"store.merchant_id -> merchant.id",
		`SELECT COUNT(*) FROM store c WHERE NOT EXISTS (SELECT 1 FROM merchant p WHERE p.id = c.merchant_id)`,
	},
	{
		"car.merchant_id -> merchant.id",
		`SELECT COUNT(*) FROM car c WHERE NOT EXISTS (SELECT 1 FROM merchant p WHERE p.id = c.merchant_id)`,
	},
	{
		"car.store_id -> store.id",
		`SELECT COUNT(*) FROM car c WHERE NOT EXISTS (SELECT 1 FROM store p WHERE p.id = c.store_id)`,
	},
	{
		"car.brand_id -> car_brand.id",
		`SELECT COUNT(*) FROM car c WHERE c.brand_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM car_brand p WHERE p.id = c.brand_id)`,
	},
	{
		"car.series_id -> car_series.id",
		`SELECT COUNT(*) FROM car c WHERE c.series_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM car_series p WHERE p.id = c.series_id)`,
	},
	{
		"car_calendar.car_id -> car.id",
		`SELECT COUNT(*) FROM car_calendar c WHERE NOT EXISTS (SELECT 1 FROM car p WHERE p.id = c.car_id)`,
	},
	{
		"car_calendar.order_id -> rental_order.id",
		`SELECT COUNT(*) FROM car_calendar c WHERE c.order_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM rental_order p WHERE p.id = c.order_id)`,
	},
	{
		"rental_order.user_id -> sys_user.id",
		`SELECT COUNT(*) FROM rental_order c WHERE NOT EXISTS (SELECT 1 FROM sys_user p WHERE p.id = c.user_id)`,
	},
	{
		"rental_order.merchant_id -> merchant.id",
		`SELECT COUNT(*) FROM rental_order c WHERE NOT EXISTS (SELECT 1 FROM merchant p WHERE p.id = c.merchant_id)`,
	},
	{
		"rental_order.car_id -> car.id",
		`SELECT COUNT(*) FROM rental_order c WHERE NOT EXISTS (SELECT 1 FROM car p WHERE p.id = c.car_id)`,
	},
	{
		"rental_order.store_id -> store.id",
		`SELECT COUNT(*) FROM rental_order c WHERE NOT EXISTS (SELECT 1 FROM store p WHERE p.id = c.store_id)`,
	},
	{
		"rental_order.return_store_id -> store.id",
		`SELECT COUNT(*) FROM rental_order c WHERE c.return_store_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM store p WHERE p.id = c.return_store_id)`,
	},
	{
		"order_status_log.order_id -> rental_order.id",
		`SELECT COUNT(*) FROM order_status_log c WHERE NOT EXISTS (SELECT 1 FROM rental_order p WHERE p.id = c.order_id)`,
	},
	{
		"order_idempotency.order_id -> rental_order.id",
		`SELECT COUNT(*) FROM order_idempotency c WHERE NOT EXISTS (SELECT 1 FROM rental_order p WHERE p.id = c.order_id)`,
	},
	{
		"order_create_idempotency.order_id -> rental_order.id",
		`SELECT COUNT(*) FROM order_create_idempotency c WHERE NOT EXISTS (SELECT 1 FROM rental_order p WHERE p.id = c.order_id)`,
	},
	{
		"order_money_op.order_id -> rental_order.id",
		`SELECT COUNT(*) FROM order_money_op c WHERE NOT EXISTS (SELECT 1 FROM rental_order p WHERE p.id = c.order_id)`,
	},
	{
		"contract.order_id -> rental_order.id",
		`SELECT COUNT(*) FROM contract c WHERE NOT EXISTS (SELECT 1 FROM rental_order p WHERE p.id = c.order_id)`,
	},
	{
		"wallet.user_id -> sys_user.id",
		`SELECT COUNT(*) FROM wallet c WHERE NOT EXISTS (SELECT 1 FROM sys_user p WHERE p.id = c.user_id)`,
	},
	{
		"wallet_flow.user_id -> sys_user.id",
		`SELECT COUNT(*) FROM wallet_flow c WHERE NOT EXISTS (SELECT 1 FROM sys_user p WHERE p.id = c.user_id)`,
	},
	{
		"payment.order_id -> rental_order.id",
		`SELECT COUNT(*) FROM payment c WHERE c.order_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM rental_order p WHERE p.id = c.order_id)`,
	},
	{
		"refund.order_id -> rental_order.id",
		`SELECT COUNT(*) FROM refund c WHERE c.order_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM rental_order p WHERE p.id = c.order_id)`,
	},
	{
		"appointment.user_id -> sys_user.id",
		`SELECT COUNT(*) FROM appointment c WHERE NOT EXISTS (SELECT 1 FROM sys_user p WHERE p.id = c.user_id)`,
	},
	{
		"appointment.car_id -> car.id",
		`SELECT COUNT(*) FROM appointment c WHERE NOT EXISTS (SELECT 1 FROM car p WHERE p.id = c.car_id)`,
	},
	{
		"favorite.user_id -> sys_user.id",
		`SELECT COUNT(*) FROM favorite c WHERE NOT EXISTS (SELECT 1 FROM sys_user p WHERE p.id = c.user_id)`,
	},
	{
		"favorite.car_id -> car.id",
		`SELECT COUNT(*) FROM favorite c WHERE NOT EXISTS (SELECT 1 FROM car p WHERE p.id = c.car_id)`,
	},
	{
		"car_review.order_id -> rental_order.id",
		`SELECT COUNT(*) FROM car_review c WHERE NOT EXISTS (SELECT 1 FROM rental_order p WHERE p.id = c.order_id)`,
	},
	{
		"car_review.car_id -> car.id",
		`SELECT COUNT(*) FROM car_review c WHERE NOT EXISTS (SELECT 1 FROM car p WHERE p.id = c.car_id)`,
	},
	{
		"ai_kb_chunk.doc_id -> ai_kb_doc.id",
		`SELECT COUNT(*) FROM ai_kb_chunk c WHERE NOT EXISTS (SELECT 1 FROM ai_kb_doc p WHERE p.id = c.doc_id)`,
	},
	{
		"ai_kb_index_job.doc_id -> ai_kb_doc.id",
		`SELECT COUNT(*) FROM ai_kb_index_job c WHERE c.doc_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM ai_kb_doc p WHERE p.id = c.doc_id)`,
	},
	{
		"vehicle_inspection.order_id -> rental_order.id",
		`SELECT COUNT(*) FROM vehicle_inspection c WHERE NOT EXISTS (SELECT 1 FROM rental_order p WHERE p.id = c.order_id)`,
	},
	{
		"inspection_photo.inspection_id -> vehicle_inspection.id",
		`SELECT COUNT(*) FROM inspection_photo c WHERE NOT EXISTS (SELECT 1 FROM vehicle_inspection p WHERE p.id = c.inspection_id)`,
	},
	{
		"inspection_staging.order_id -> rental_order.id",
		`SELECT COUNT(*) FROM inspection_staging c WHERE NOT EXISTS (SELECT 1 FROM rental_order p WHERE p.id = c.order_id)`,
	},
	{
		"user_coupon.user_id -> sys_user.id",
		`SELECT COUNT(*) FROM user_coupon c WHERE NOT EXISTS (SELECT 1 FROM sys_user p WHERE p.id = c.user_id)`,
	},
	{
		"user_coupon.template_id -> coupon_template.id",
		`SELECT COUNT(*) FROM user_coupon c WHERE NOT EXISTS (SELECT 1 FROM coupon_template p WHERE p.id = c.template_id)`,
	},
	{
		"member_ledger.user_id -> sys_user.id",
		`SELECT COUNT(*) FROM member_ledger c WHERE NOT EXISTS (SELECT 1 FROM sys_user p WHERE p.id = c.user_id)`,
	},
	{
		"user_member.user_id -> sys_user.id",
		`SELECT COUNT(*) FROM user_member c WHERE NOT EXISTS (SELECT 1 FROM sys_user p WHERE p.id = c.user_id)`,
	},
}

func NewIntegrityCheckJob(db *sqlx.DB, log *slog.Logger) *IntegrityCheckJob {
	return &IntegrityCheckJob{db: db, log: log}
}

func (j *IntegrityCheckJob) Name() string { return "data-integrity-check" }

func (j *IntegrityCheckJob) logger() *slog.Logger {
	if j.log != nil {
		return j.log
	}
	return slog.Default()
}

// Check 执行全部引用关系检查；单条查询失败会继续检查其余关系并汇总返回错误。
func (j *IntegrityCheckJob) Check(ctx context.Context) ([]IntegrityFinding, error) {
	if j.db == nil {
		return nil, errors.New("完整性检查缺少数据库连接")
	}
	findings := make([]IntegrityFinding, 0)
	var failures []string
	for _, check := range orphanChecks {
		qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		var count int64
		err := j.db.GetContext(qctx, &count, check.query)
		cancel()
		if err != nil {
			failures = append(failures, check.relation+": "+err.Error())
			continue
		}
		if count > 0 {
			findings = append(findings, IntegrityFinding{Relation: check.relation, Orphans: count})
		}
	}
	if len(failures) > 0 {
		return findings, errors.New("数据完整性检查部分失败: " + strings.Join(failures, "; "))
	}
	return findings, nil
}

// Run 由 worker 周期调用：发现孤儿数据只记录 Warn 日志，不自动删除或修改数据。
func (j *IntegrityCheckJob) Run(ctx context.Context) {
	findings, err := j.Check(ctx)
	if err != nil {
		j.logger().Warn("数据完整性检查部分失败", "error", err)
	}
	for _, finding := range findings {
		j.logger().Warn("数据完整性检查发现孤儿记录",
			"relation", finding.Relation, "orphans", finding.Orphans)
	}
	if err == nil && len(findings) == 0 {
		j.logger().Debug("数据完整性检查通过")
	}
}
