package order

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// Repo 封装订单模块及其事务内联动表的全部显式 SQL。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

type dbTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	GetContext(ctx context.Context, dest any, query string, args ...any) error
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
}

func (r *Repo) q(tx *sqlx.Tx) dbTX {
	if tx != nil {
		return tx
	}
	return r.db
}

func nullableString(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableDecimal(n decimal.NullDecimal) any {
	if !n.Valid {
		return nil
	}
	return n.Decimal
}

// ---------- 订单读取与行锁 ----------

func findOrderByNo(ctx context.Context, q dbTX, orderNo string, forUpdate bool) (*Order, error) {
	query := `SELECT * FROM rental_order WHERE order_no = ? LIMIT 1`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	var o Order
	err := q.GetContext(ctx, &o, query, orderNo)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &o, nil
}

func (r *Repo) FindByNo(ctx context.Context, tx *sqlx.Tx, orderNo string) (*Order, error) {
	return findOrderByNo(ctx, r.q(tx), orderNo, false)
}

func (r *Repo) FindByNoForUpdate(ctx context.Context, tx *sqlx.Tx, orderNo string) (*Order, error) {
	return findOrderByNo(ctx, r.q(tx), orderNo, true)
}

func (r *Repo) FindByIDForUpdate(ctx context.Context, tx *sqlx.Tx, id int64) (*Order, error) {
	var o Order
	err := r.q(tx).GetContext(ctx, &o, `SELECT * FROM rental_order WHERE id = ? LIMIT 1 FOR UPDATE`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &o, nil
}

// LockUser 下单前锁 sys_user 行：SELECT id FROM sys_user WHERE id = ? LIMIT 1 FOR UPDATE。
func (r *Repo) LockUser(ctx context.Context, tx *sqlx.Tx, userID int64) error {
	var id int64
	err := r.q(tx).GetContext(ctx, &id, `SELECT id FROM sys_user WHERE id = ? LIMIT 1 FOR UPDATE`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func (r *Repo) CountUnpaidByUser(ctx context.Context, tx *sqlx.Tx, userID int64) (int64, error) {
	var count int64
	err := r.q(tx).GetContext(ctx, &count,
		`SELECT COUNT(*) FROM rental_order WHERE user_id = ? AND status = 10`, userID)
	return count, err
}

func (r *Repo) InsertOrder(ctx context.Context, tx *sqlx.Tx, o *Order) error {
	const query = `INSERT INTO rental_order (order_no, user_id, merchant_id, car_id, car_title,
		store_id, return_store_id, start_time, end_time, rent_days, day_price, rent_amount,
		insurance_amount, one_way_fee, discount_amount, user_coupon_id, member_level,
		member_discount, coupon_discount, coupon_name, deposit_amount, total_amount,
		status, create_time)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 10, ?)`
	res, err := r.q(tx).ExecContext(ctx, query,
		o.OrderNo, o.UserID, o.MerchantID, o.CarID, nullableString(o.CarTitle),
		o.StoreID, nullableInt64(o.ReturnStoreID), o.StartTime, o.EndTime, o.RentDays, o.DayPrice, o.RentAmount,
		nullableDecimal(o.InsuranceAmount), nullableDecimal(o.OneWayFee), nullableDecimal(o.DiscountAmount),
		nullableInt64(o.UserCouponID), nullableString(o.MemberLevel), nullableDecimal(o.MemberDiscount),
		nullableDecimal(o.CouponDiscount), nullableString(o.CouponName), nullableDecimal(o.DepositAmount),
		o.TotalAmount, o.CreateTime)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	o.ID = id
	return nil
}

// MarkPaid 条件状态流转 10→20，同时写 pay_type / pay_time / paid_amount=total_amount。
func (r *Repo) MarkPaid(ctx context.Context, tx *sqlx.Tx, id int64, payType int, payTime time.Time) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `UPDATE rental_order
		SET status = 20, pay_type = ?, pay_time = ?, paid_amount = total_amount
		WHERE id = ? AND status = 10`, payType, payTime, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// CancelUnpaid 条件状态流转 10→60（用户取消与超时关单共用）。
func (r *Repo) CancelUnpaid(ctx context.Context, tx *sqlx.Tx, id int64, reason string) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `UPDATE rental_order
		SET status = 60, cancel_reason = ? WHERE id = ? AND status = 10`, reason, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) MarkRefunding(ctx context.Context, tx *sqlx.Tx, id int64, from int, reason string) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `UPDATE rental_order
		SET status = 70, cancel_reason = ? WHERE id = ? AND status = ?`, reason, id, from)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) MarkRefunded(ctx context.Context, tx *sqlx.Tx, id int64) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `UPDATE rental_order SET status = 80 WHERE id = ? AND status = 70`, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) UpdateCancelPaid(ctx context.Context, tx *sqlx.Tx, id int64, status int, cancelReason string,
	cancelFee, refundAmount, settledAmount decimal.Decimal, settledTime time.Time, note string) error {
	_, err := r.q(tx).ExecContext(ctx, `UPDATE rental_order
		SET status = ?, cancel_reason = ?, cancel_fee = ?, refund_amount = ?, settled_amount = ?,
		    settled_time = ?, settlement_note = ?
		WHERE id = ?`, status, cancelReason, cancelFee, refundAmount, settledAmount, settledTime, note, id)
	return err
}

// ChangeTimeUpdate 汇总改期成功后的定向更新字段。
type ChangeTimeUpdate struct {
	StartTime       time.Time
	EndTime         time.Time
	RentDays        int
	DayPrice        decimal.Decimal
	RentAmount      decimal.Decimal
	InsuranceAmount decimal.Decimal
	OneWayFee       decimal.Decimal
	DiscountAmount  decimal.Decimal
	MemberLevel     string
	MemberDiscount  decimal.Decimal
	CouponDiscount  decimal.Decimal
	CouponName      *string
	UserCouponID    *int64
	ChangeFee       decimal.Decimal
	TotalAmount     decimal.Decimal
	PaidAmount      *decimal.Decimal
}

func (r *Repo) UpdateOrderAfterChangeTime(ctx context.Context, tx *sqlx.Tx, orderID int64, u ChangeTimeUpdate) error {
	query := `UPDATE rental_order SET start_time = ?, end_time = ?, rent_days = ?, day_price = ?,
		rent_amount = ?, insurance_amount = ?, one_way_fee = ?, discount_amount = ?,
		member_level = ?, member_discount = ?, coupon_discount = ?, coupon_name = ?,
		user_coupon_id = ?, change_fee = ?, total_amount = ?`
	args := []any{u.StartTime, u.EndTime, u.RentDays, u.DayPrice,
		u.RentAmount, u.InsuranceAmount, u.OneWayFee, u.DiscountAmount,
		u.MemberLevel, u.MemberDiscount, u.CouponDiscount, nullableString(u.CouponName),
		nullableInt64(u.UserCouponID), u.ChangeFee, u.TotalAmount}
	if u.PaidAmount != nil {
		query += `, paid_amount = ?`
		args = append(args, *u.PaidAmount)
	}
	query += ` WHERE id = ?`
	args = append(args, orderID)
	_, err := r.q(tx).ExecContext(ctx, query, args...)
	return err
}

func (r *Repo) UpdateOrderAfterRenew(ctx context.Context, tx *sqlx.Tx, orderID int64, endTime time.Time,
	rentDays int, rentAmount, insuranceAmount, totalAmount, paidAmount decimal.Decimal) error {
	_, err := r.q(tx).ExecContext(ctx, `UPDATE rental_order
		SET end_time = ?, rent_days = ?, rent_amount = ?, insurance_amount = ?,
		    total_amount = ?, paid_amount = ?
		WHERE id = ?`, endTime, rentDays, rentAmount, insuranceAmount, totalAmount, paidAmount, orderID)
	return err
}

func (r *Repo) ListByUser(ctx context.Context, userID int64, status *int, limit int) ([]OrderListRow, error) {
	query := `SELECT o.*, c.cover_img AS car_cover, c.category AS car_category
		FROM rental_order o LEFT JOIN car c ON c.id = o.car_id
		WHERE o.user_id = ?`
	args := []any{userID}
	if status != nil {
		query += ` AND o.status = ?`
		args = append(args, *status)
	}
	query += ` ORDER BY o.id DESC LIMIT ?`
	args = append(args, limit)
	rows := make([]OrderListRow, 0)
	if err := r.q(nil).SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *Repo) CountByUser(ctx context.Context, userID int64, status *int) (int64, error) {
	query := `SELECT COUNT(*) FROM rental_order WHERE user_id = ?`
	args := []any{userID}
	if status != nil {
		query += ` AND status = ?`
		args = append(args, *status)
	}
	var count int64
	err := r.q(nil).GetContext(ctx, &count, query, args...)
	return count, err
}

func (r *Repo) FindTimeoutUnpaidIDs(ctx context.Context, before time.Time, limit int) ([]int64, error) {
	ids := make([]int64, 0)
	err := r.q(nil).SelectContext(ctx, &ids, `SELECT id FROM rental_order
		WHERE status = 10 AND create_time < ? ORDER BY id ASC LIMIT ?`, before, limit)
	if err != nil {
		return nil, err
	}
	return ids, nil
}

// ---------- 状态流水 ----------

func (r *Repo) InsertLog(ctx context.Context, tx *sqlx.Tx, orderID int64, from *int, to int,
	operatorID *int64, operatorType string, reason string) error {
	_, err := r.q(tx).ExecContext(ctx, `INSERT INTO order_status_log
		(order_id, from_status, to_status, operator_id, operator_type, reason)
		VALUES (?, ?, ?, ?, ?, ?)`, orderID, nullableInt(from), to, nullableInt64(operatorID), operatorType, reason)
	return err
}

func (r *Repo) Timeline(ctx context.Context, tx *sqlx.Tx, orderID int64) ([]TimelineRow, error) {
	rows := make([]TimelineRow, 0)
	err := r.q(tx).SelectContext(ctx, &rows, `SELECT from_status AS fromStatus, to_status AS toStatus,
		operator_type AS operatorType, reason, create_time AS createTime
		FROM order_status_log WHERE order_id = ? ORDER BY id ASC`, orderID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// ---------- 幂等与资金占位 ----------

func (r *Repo) FindOrderIdempotency(ctx context.Context, tx *sqlx.Tx, orderID int64, opType, requestID string) (*IdemRow, error) {
	var row IdemRow
	err := r.q(tx).GetContext(ctx, &row, `SELECT id, order_id, op_type, request_id, request_hash, create_time
		FROM order_idempotency WHERE order_id = ? AND op_type = ? AND request_id = ? LIMIT 1`,
		orderID, opType, requestID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repo) InsertOrderIdempotency(ctx context.Context, tx *sqlx.Tx, orderID int64, opType, requestID, requestHash string) error {
	_, err := r.q(tx).ExecContext(ctx, `INSERT INTO order_idempotency
		(order_id, op_type, request_id, request_hash, create_time) VALUES (?, ?, ?, ?, NOW())`,
		orderID, opType, requestID, requestHash)
	return err
}

func (r *Repo) FindCreateIdempotency(ctx context.Context, tx *sqlx.Tx, userID int64, requestID string) (*CreateIdemRow, error) {
	var row CreateIdemRow
	err := r.q(tx).GetContext(ctx, &row, `SELECT id, user_id, request_id, request_hash, order_id, order_no, create_time
		FROM order_create_idempotency WHERE user_id = ? AND request_id = ? LIMIT 1`, userID, requestID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repo) InsertCreateIdempotency(ctx context.Context, tx *sqlx.Tx, userID int64, requestID, requestHash string, orderID int64, orderNo string) error {
	_, err := r.q(tx).ExecContext(ctx, `INSERT INTO order_create_idempotency
		(user_id, request_id, request_hash, order_id, order_no, create_time) VALUES (?, ?, ?, ?, ?, NOW())`,
		userID, requestID, requestHash, orderID, orderNo)
	return err
}

func (r *Repo) ClaimMoneyOp(ctx context.Context, tx *sqlx.Tx, orderID int64, op string, amount decimal.Decimal) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `INSERT IGNORE INTO order_money_op(order_id, op, amount) VALUES (?, ?, ?)`,
		orderID, op, amount)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---------- 车辆 / 车商 / 保险 / 费用规则 ----------

func (r *Repo) CarByID(ctx context.Context, tx *sqlx.Tx, carID int64) (*CarRow, error) {
	var c CarRow
	err := r.q(tx).GetContext(ctx, &c, `SELECT id, merchant_id, store_id, title, day_price, deposit,
		status, audit_status, energy, deleted FROM car WHERE id = ? AND deleted = 0`, carID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *Repo) MerchantByID(ctx context.Context, tx *sqlx.Tx, merchantID int64) (*MerchantRow, error) {
	var m MerchantRow
	err := r.q(tx).GetContext(ctx, &m, `SELECT id, user_id, name, audit_status, status
		FROM merchant WHERE id = ? AND deleted = 0`, merchantID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *Repo) InsurancePrice(ctx context.Context, tx *sqlx.Tx, insuranceID int64) (*decimal.Decimal, error) {
	var price decimal.Decimal
	err := r.q(tx).GetContext(ctx, &price,
		`SELECT price FROM insurance_package WHERE id = ? AND status = 1`, insuranceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &price, nil
}

type feeRuleRow struct {
	RuleType string              `db:"rule_type"`
	RuleCode string              `db:"rule_code"`
	MinValue decimal.NullDecimal `db:"min_value"`
	MaxValue decimal.NullDecimal `db:"max_value"`
	Value    decimal.Decimal     `db:"value"`
	Unit     string              `db:"unit"`
	Enabled  int                 `db:"enabled"`
}

func (r *Repo) ListFeeRules(ctx context.Context, tx *sqlx.Tx) ([]FeeRule, error) {
	rows := make([]feeRuleRow, 0)
	err := r.q(tx).SelectContext(ctx, &rows, "SELECT rule_type, rule_code, min_value, max_value, "+
		"`value`, unit, enabled FROM fee_rule ORDER BY rule_type, `sort`, id")
	if err != nil {
		return nil, err
	}
	rules := make([]FeeRule, 0, len(rows))
	for _, row := range rows {
		rule := FeeRule{
			RuleType: row.RuleType,
			RuleCode: row.RuleCode,
			Value:    row.Value,
			Unit:     row.Unit,
			Enabled:  row.Enabled == 1,
		}
		if row.MinValue.Valid {
			v := row.MinValue.Decimal
			rule.MinValue = &v
		}
		if row.MaxValue.Valid {
			v := row.MaxValue.Decimal
			rule.MaxValue = &v
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

// ---------- 会员与优惠券（事务内联动） ----------

func (r *Repo) EnsureMember(ctx context.Context, tx *sqlx.Tx, userID int64) error {
	_, err := r.q(tx).ExecContext(ctx,
		`INSERT IGNORE INTO user_member(user_id, level_code, growth, points) VALUES (?, 'NORMAL', 0, 0)`, userID)
	return err
}

func (r *Repo) MemberBenefit(ctx context.Context, tx *sqlx.Tx, userID int64) (*MemberBenefitRow, error) {
	var row MemberBenefitRow
	err := r.q(tx).GetContext(ctx, &row, `SELECT m.level_code, l.name AS level_name,
		l.discount_percent, l.points_multiplier
		FROM user_member m JOIN member_level l ON l.code = m.level_code WHERE m.user_id = ?`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repo) LockCoupon(ctx context.Context, tx *sqlx.Tx, couponID, userID int64) (*CouponRow, error) {
	var row CouponRow
	err := r.q(tx).GetContext(ctx, &row, `SELECT c.id, c.status, c.order_id, c.expire_time,
		t.name, t.amount, t.min_spend
		FROM user_coupon c JOIN coupon_template t ON t.id = c.template_id
		WHERE c.id = ? AND c.user_id = ? FOR UPDATE`, couponID, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repo) ConsumeCoupon(ctx context.Context, tx *sqlx.Tx, couponID, userID, orderID int64) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `UPDATE user_coupon
		SET status = 'USED', use_time = NOW(), order_id = ?
		WHERE id = ? AND user_id = ? AND status = 'UNUSED'`, orderID, couponID, userID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) ReleaseCoupon(ctx context.Context, tx *sqlx.Tx, orderID int64) error {
	_, err := r.q(tx).ExecContext(ctx, `UPDATE user_coupon
		SET status = IF(expire_time > NOW(), 'UNUSED', 'EXPIRED'), use_time = NULL, order_id = NULL
		WHERE order_id = ? AND status = 'USED'`, orderID)
	return err
}

// ---------- 钱包（事务内联动） ----------

func (r *Repo) WalletInit(ctx context.Context, tx *sqlx.Tx, userID int64) error {
	_, err := r.q(tx).ExecContext(ctx, `INSERT IGNORE INTO wallet(user_id, balance, frozen) VALUES (?, 0, 0)`, userID)
	return err
}

func (r *Repo) WalletDeduct(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx,
		`UPDATE wallet SET balance = balance - ? WHERE user_id = ? AND balance >= ?`, amount, userID, amount)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) WalletAdd(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) error {
	_, err := r.q(tx).ExecContext(ctx, `UPDATE wallet SET balance = balance + ? WHERE user_id = ?`, amount, userID)
	return err
}

func (r *Repo) WalletFreeze(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `UPDATE wallet SET balance = balance - ?, frozen = frozen + ?
		WHERE user_id = ? AND balance >= ?`, amount, amount, userID, amount)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) WalletUnfreeze(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `UPDATE wallet SET frozen = frozen - ?, balance = balance + ?
		WHERE user_id = ? AND frozen >= ?`, amount, amount, userID, amount)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) WalletAddFlow(ctx context.Context, tx *sqlx.Tx, userID int64, typ int, amount decimal.Decimal,
	orderID int64, remark string) error {
	_, err := r.q(tx).ExecContext(ctx, `INSERT INTO wallet_flow
		(user_id, type, amount, balance_after, biz_type, biz_id, remark)
		VALUES (?, ?, ?, (SELECT balance FROM (SELECT balance FROM wallet WHERE user_id = ?) t), 'ORDER', ?, ?)`,
		userID, typ, amount, userID, orderID, remark)
	return err
}

// ---------- 合同（事务内联动） ----------

func (r *Repo) VoidContracts(ctx context.Context, tx *sqlx.Tx, orderID int64, reason string, voidTime time.Time) error {
	_, err := r.q(tx).ExecContext(ctx, `UPDATE contract SET status = 2, void_reason = ?, void_time = ?
		WHERE order_id = ? AND status IN (0, 1)`, reason, voidTime, orderID)
	return err
}

// ---------- 履约（取车/还车结算/审核/平台退款）事务内 SQL ----------

// MerchantByUserID 按法人账号查车商（MerchantMapper.findByUserId，过滤 deleted=0）。
func (r *Repo) MerchantByUserID(ctx context.Context, tx *sqlx.Tx, userID int64) (*MerchantRow, error) {
	var m MerchantRow
	err := r.q(tx).GetContext(ctx, &m, `SELECT id, user_id, name, audit_status, status
		FROM merchant WHERE user_id = ? AND deleted = 0 LIMIT 1`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *Repo) MarkPickedUp(ctx context.Context, tx *sqlx.Tx, id int64, pickupTime time.Time,
	pickupMileage, pickupEnergy int, remark string) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `UPDATE rental_order
		SET status = 30, pickup_time = ?, pickup_mileage = ?, pickup_energy = ?,
		    remark = COALESCE(?, remark)
		WHERE id = ? AND status = 20`, pickupTime, pickupMileage, pickupEnergy, remark, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) MarkPendingReturn(ctx context.Context, tx *sqlx.Tx, id int64, returnTime time.Time,
	returnMileage *int, remark *string) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `UPDATE rental_order
		SET status = 40, return_time = ?, return_mileage = ?, remark = COALESCE(?, remark)
		WHERE id = ? AND status = 30`, returnTime, nullableInt(returnMileage), nullableString(remark), id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) MarkFinished(ctx context.Context, tx *sqlx.Tx, id int64) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx,
		`UPDATE rental_order SET status = 50 WHERE id = ? AND status IN (40, 90)`, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) MarkAbnormal(ctx context.Context, tx *sqlx.Tx, id int64, from int, remark *string) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `UPDATE rental_order
		SET status = 90, remark = COALESCE(?, remark) WHERE id = ? AND status = ?`,
		nullableString(remark), id, from)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) ReopenAfterReturnRejected(ctx context.Context, tx *sqlx.Tx, id int64, remark string) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `UPDATE rental_order
		SET status = 30, return_time = NULL, return_mileage = NULL, remark = ?
		WHERE id = ? AND status = 90`, remark, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) UpdateReturnSettlement(ctx context.Context, tx *sqlx.Tx, id int64, returnMileage *int,
	lateFee, cleaningFee, energyFee, earlyRefund, extraFee, depositDeducted, settledAmount, refundAmount decimal.Decimal,
	settledTime time.Time, growthEarned, pointsEarned int, settlementNote string) error {
	_, err := r.q(tx).ExecContext(ctx, `UPDATE rental_order
		SET return_mileage = ?, late_fee = ?, cleaning_fee = ?, energy_fee = ?, early_refund = ?,
		    extra_fee = ?, deposit_deducted = ?, settled_amount = ?, refund_amount = ?,
		    settled_time = ?, growth_earned = ?, points_earned = ?, settlement_note = ?
		WHERE id = ?`, nullableInt(returnMileage), lateFee, cleaningFee, energyFee, earlyRefund,
		extraFee, depositDeducted, settledAmount, refundAmount,
		settledTime, growthEarned, pointsEarned, settlementNote, id)
	return err
}

// WalletConsumeFrozen 押金抵扣：从冻结金额中核销，不再回到可用余额。
func (r *Repo) WalletConsumeFrozen(ctx context.Context, tx *sqlx.Tx, userID int64, amount decimal.Decimal) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `UPDATE wallet SET frozen = frozen - ?
		WHERE user_id = ? AND frozen >= ?`, amount, userID, amount)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) IncreaseCarRentCount(ctx context.Context, tx *sqlx.Tx, carID int64) error {
	_, err := r.q(tx).ExecContext(ctx, `UPDATE car SET rent_count = rent_count + 1 WHERE id = ?`, carID)
	return err
}

type awardMemberRow struct {
	LevelCode        string              `db:"level_code"`
	Growth           int                 `db:"growth"`
	Points           int                 `db:"points"`
	PointsMultiplier decimal.NullDecimal `db:"points_multiplier"`
}

func (r *Repo) LockMemberForAward(ctx context.Context, tx *sqlx.Tx, userID int64) (*awardMemberRow, error) {
	var m awardMemberRow
	err := r.q(tx).GetContext(ctx, &m, `SELECT m.level_code, m.growth, m.points, l.points_multiplier
		FROM user_member m JOIN member_level l ON l.code = m.level_code
		WHERE m.user_id = ? FOR UPDATE`, userID)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *Repo) InsertLedgerIgnore(ctx context.Context, tx *sqlx.Tx, userID int64, kind string,
	changeValue int, bizID, remark string) (int64, error) {
	res, err := r.q(tx).ExecContext(ctx, `INSERT IGNORE INTO member_ledger
		(user_id, kind, change_value, balance_after, biz_type, biz_id, remark)
		VALUES (?, ?, ?, 0, 'ORDER', ?, ?)`, userID, kind, changeValue, bizID, remark)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) UpdateLedgerBalance(ctx context.Context, tx *sqlx.Tx, userID int64, kind, bizID string, balanceAfter int) error {
	_, err := r.q(tx).ExecContext(ctx, `UPDATE member_ledger SET balance_after = ?
		WHERE user_id = ? AND kind = ? AND biz_type = 'ORDER' AND biz_id = ?`,
		balanceAfter, userID, kind, bizID)
	return err
}

func (r *Repo) ResolveLevelCode(ctx context.Context, tx *sqlx.Tx, growth int) (string, error) {
	var code string
	err := r.q(tx).GetContext(ctx, &code,
		`SELECT code FROM member_level WHERE min_growth <= ? ORDER BY min_growth DESC LIMIT 1`, growth)
	return code, err
}

func (r *Repo) UpdateMemberAccount(ctx context.Context, tx *sqlx.Tx, userID int64, growth, points int, levelCode string) error {
	_, err := r.q(tx).ExecContext(ctx, `UPDATE user_member SET growth = ?, points = ?, level_code = ? WHERE user_id = ?`,
		growth, points, levelCode, userID)
	return err
}
