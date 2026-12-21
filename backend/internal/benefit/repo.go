package benefit

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/timex"
)

// 优惠券状态。
const (
	CouponUnused  = "UNUSED"
	CouponUsed    = "USED"
	CouponExpired = "EXPIRED"
)

// 权益账本口径。
const (
	KindGrowth   = "GROWTH"
	KindPoints   = "POINTS"
	BizTypeOrder = "ORDER"
)

// Profile 对应 GET /api/benefits/profile 的响应 data。
// 可空字段用指针 + omitempty：对应 Java Map + Jackson non_null（值为 null 时整个键不输出）。
type Profile struct {
	UserID           int64           `db:"userId" json:"userId"`
	LevelCode        string          `db:"levelCode" json:"levelCode"`
	LevelName        string          `db:"levelName" json:"levelName"`
	Growth           int             `db:"growth" json:"growth"`
	Points           int             `db:"points" json:"points"`
	DiscountPercent  decimalx.Fixed2 `db:"discountPercent" json:"discountPercent"`
	PointsMultiplier decimalx.Fixed2 `db:"pointsMultiplier" json:"pointsMultiplier"`
	Benefits         *string         `db:"benefits" json:"benefits,omitempty"`
	CouponCount      int             `db:"couponCount" json:"couponCount"`
	NextLevel        *Level          `db:"-" json:"nextLevel,omitempty"`
	Levels           []Level         `db:"-" json:"levels"`
	GrowthToNext     int             `db:"-" json:"growthToNext"`
	LevelProgress    int             `db:"-" json:"levelProgress"`
}

// Level 是会员等级（member_level 行）。
type Level struct {
	Code             string          `db:"code" json:"code"`
	Name             string          `db:"name" json:"name"`
	MinGrowth        int             `db:"minGrowth" json:"minGrowth"`
	DiscountPercent  decimalx.Fixed2 `db:"discountPercent" json:"discountPercent"`
	PointsMultiplier decimalx.Fixed2 `db:"pointsMultiplier" json:"pointsMultiplier"`
	Benefits         *string         `db:"benefits" json:"benefits,omitempty"`
}

// LedgerItem 是成长值/积分流水列表项（最近 200 条，按 id 倒序）。
type LedgerItem struct {
	ID           int64               `db:"id" json:"id"`
	Kind         string              `db:"kind" json:"kind"`
	ChangeValue  int                 `db:"changeValue" json:"changeValue"`
	BalanceAfter int                 `db:"balanceAfter" json:"balanceAfter"`
	BizType      string              `db:"bizType" json:"bizType"`
	BizID        string              `db:"bizId" json:"bizId"`
	Remark       *string             `db:"remark" json:"remark,omitempty"`
	CreateTime   timex.LocalDateTime `db:"createTime" json:"createTime"`
}

// CouponTemplate 是可领取的优惠券活动（coupon-templates 列表项）。
type CouponTemplate struct {
	ID             int64           `db:"id" json:"id"`
	Code           string          `db:"code" json:"code"`
	Name           string          `db:"name" json:"name"`
	Amount         decimalx.Fixed2 `db:"amount" json:"amount"`
	MinSpend       decimalx.Fixed2 `db:"minSpend" json:"minSpend"`
	ValidDays      int             `db:"validDays" json:"validDays"`
	TotalStock     int             `db:"totalStock" json:"totalStock"`
	ClaimedCount   int             `db:"claimedCount" json:"claimedCount"`
	RemainingStock int             `db:"remainingStock" json:"remainingStock"`
	PerUserLimit   int             `db:"perUserLimit" json:"perUserLimit"`
	Description    *string         `db:"description" json:"description,omitempty"`
	ClaimedByMe    int             `db:"claimedByMe" json:"claimedByMe"`
	CanClaim       bool            `db:"-" json:"canClaim"`
}

// Coupon 是“我的优惠券”列表项；status 为查询时计算的有效状态。
type Coupon struct {
	ID          int64                `db:"id" json:"id"`
	TemplateID  int64                `db:"templateId" json:"templateId"`
	Code        string               `db:"code" json:"code"`
	Name        string               `db:"name" json:"name"`
	Amount      decimalx.Fixed2      `db:"amount" json:"amount"`
	MinSpend    decimalx.Fixed2      `db:"minSpend" json:"minSpend"`
	Status      string               `db:"status" json:"status"`
	ReceiveTime timex.LocalDateTime  `db:"receiveTime" json:"receiveTime"`
	ExpireTime  timex.LocalDateTime  `db:"expireTime" json:"expireTime"`
	UseTime     *timex.LocalDateTime `db:"useTime" json:"useTime,omitempty"`
	OrderID     *int64               `db:"orderId" json:"orderId,omitempty"`
	Description *string              `db:"description" json:"description,omitempty"`
}

// ClaimResp 是领取优惠券的响应 data。
type ClaimResp struct {
	ID          int64               `db:"id" json:"id"`
	TemplateID  int64               `db:"templateId" json:"templateId"`
	Name        string              `db:"name" json:"name"`
	Amount      decimalx.Fixed2     `db:"amount" json:"amount"`
	MinSpend    decimalx.Fixed2     `db:"minSpend" json:"minSpend"`
	Status      string              `db:"status" json:"status"`
	ReceiveTime timex.LocalDateTime `db:"receiveTime" json:"receiveTime"`
	ExpireTime  timex.LocalDateTime `db:"expireTime" json:"expireTime"`
}

// CouponTemplateLock 是领取流程中加行锁读出的券模板行。
type CouponTemplateLock struct {
	ID           int64           `db:"id"`
	Name         string          `db:"name"`
	Amount       decimal.Decimal `db:"amount"`
	MinSpend     decimal.Decimal `db:"minSpend"`
	ValidDays    int             `db:"validDays"`
	TotalStock   int             `db:"totalStock"`
	ClaimedCount int             `db:"claimedCount"`
	PerUserLimit int             `db:"perUserLimit"`
	Status       int             `db:"status"`
}

// MemberAccount 是发放权益时锁定的会员账户行（user_member JOIN member_level）。
type MemberAccount struct {
	LevelCode        string          `db:"levelCode"`
	Growth           int             `db:"growth"`
	Points           int             `db:"points"`
	PointsMultiplier decimal.Decimal `db:"pointsMultiplier"`
}

type dbRunner interface {
	GetContext(ctx context.Context, dest any, query string, args ...any) error
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Repo 封装 member_level / user_member / member_ledger / coupon_template / user_coupon 的显式 SQL。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

func (r *Repo) runner(tx *sqlx.Tx) dbRunner {
	if tx != nil {
		return tx
	}
	return r.db
}

// EnsureMember 补建会员行（已存在时忽略）。
func (r *Repo) EnsureMember(ctx context.Context, tx *sqlx.Tx, userID int64) error {
	_, err := r.runner(tx).ExecContext(ctx,
		`INSERT IGNORE INTO user_member(user_id, level_code, growth, points) VALUES(?, 'NORMAL', 0, 0)`,
		userID)
	return err
}

// FindProfile 读会员资料（不含等级列表与派生进度）；会员行/等级缺失时返回 nil。
func (r *Repo) FindProfile(ctx context.Context, userID int64) (*Profile, error) {
	var p Profile
	const query = `SELECT m.user_id AS userId, m.level_code AS levelCode, m.growth, m.points,
	       l.name AS levelName, l.discount_percent AS discountPercent,
	       l.points_multiplier AS pointsMultiplier, l.benefits,
	       (SELECT COUNT(*) FROM user_coupon c
	         WHERE c.user_id = m.user_id AND c.status = 'UNUSED' AND c.expire_time > NOW()) AS couponCount
	  FROM user_member m JOIN member_level l ON l.code = m.level_code
	 WHERE m.user_id = ?`
	err := r.runner(nil).GetContext(ctx, &p, query, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// ListLevels 全部会员等级，按成长值门槛升序。
func (r *Repo) ListLevels(ctx context.Context) ([]Level, error) {
	levels := make([]Level, 0)
	err := r.runner(nil).SelectContext(ctx, &levels,
		`SELECT code, name, min_growth AS minGrowth, discount_percent AS discountPercent,
		        points_multiplier AS pointsMultiplier, benefits
		   FROM member_level ORDER BY min_growth`)
	if err != nil {
		return nil, err
	}
	return levels, nil
}

// ListLedger 最近 200 条成长值/积分流水，按 id 倒序。
func (r *Repo) ListLedger(ctx context.Context, userID int64) ([]LedgerItem, error) {
	items := make([]LedgerItem, 0)
	err := r.runner(nil).SelectContext(ctx, &items,
		`SELECT id, kind, change_value AS changeValue, balance_after AS balanceAfter,
		        biz_type AS bizType, biz_id AS bizId, remark, create_time AS createTime
		   FROM member_ledger WHERE user_id = ? ORDER BY id DESC LIMIT 200`, userID)
	if err != nil {
		return nil, err
	}
	return items, nil
}

// ListCouponTemplates 上架活动列表（按面额、id 升序），附带某用户已领数量。
func (r *Repo) ListCouponTemplates(ctx context.Context, userID int64) ([]CouponTemplate, error) {
	items := make([]CouponTemplate, 0)
	err := r.runner(nil).SelectContext(ctx, &items,
		`SELECT t.id, t.code, t.name, t.amount, t.min_spend AS minSpend, t.valid_days AS validDays,
		        t.total_stock AS totalStock, t.claimed_count AS claimedCount,
		        GREATEST(t.total_stock - t.claimed_count, 0) AS remainingStock,
		        t.per_user_limit AS perUserLimit, t.description,
		        (SELECT COUNT(*) FROM user_coupon c WHERE c.template_id = t.id AND c.user_id = ?) AS claimedByMe
		   FROM coupon_template t WHERE t.status = 1 ORDER BY t.amount, t.id`, userID)
	if err != nil {
		return nil, err
	}
	return items, nil
}

const effectiveCouponStatus = `CASE WHEN c.status = 'UNUSED' AND c.expire_time <= NOW() THEN 'EXPIRED' ELSE c.status END`

// ListMyCoupons 我的优惠券；status 为空返回全部，否则按“有效状态”过滤。
// 过期在查询时计算，不写回数据库。
func (r *Repo) ListMyCoupons(ctx context.Context, userID int64, status string) ([]Coupon, error) {
	query := `SELECT c.id, c.template_id AS templateId, t.code, t.name, t.amount, t.min_spend AS minSpend,
	       ` + effectiveCouponStatus + ` AS status, c.receive_time AS receiveTime, c.expire_time AS expireTime,
	       c.use_time AS useTime, c.order_id AS orderId, t.description
	  FROM user_coupon c JOIN coupon_template t ON t.id = c.template_id
	 WHERE c.user_id = ?`
	args := []any{userID}
	if status != "" {
		query += ` AND ` + effectiveCouponStatus + ` = ?`
		args = append(args, status)
	}
	query += ` ORDER BY c.expire_time, c.id DESC`
	items := make([]Coupon, 0)
	if err := r.runner(nil).SelectContext(ctx, &items, query, args...); err != nil {
		return nil, err
	}
	return items, nil
}

// LockCouponTemplate 领取前锁定券模板行（SELECT ... FOR UPDATE）。
func (r *Repo) LockCouponTemplate(ctx context.Context, tx *sqlx.Tx, templateID int64) (*CouponTemplateLock, error) {
	var t CouponTemplateLock
	const query = `SELECT id, name, amount, min_spend AS minSpend, valid_days AS validDays,
	       total_stock AS totalStock, claimed_count AS claimedCount, per_user_limit AS perUserLimit, status
	  FROM coupon_template WHERE id = ? FOR UPDATE`
	err := r.runner(tx).GetContext(ctx, &t, query, templateID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// CountUserCoupons 某用户已领取的某模板券数量（含已用、已过期）。
func (r *Repo) CountUserCoupons(ctx context.Context, tx *sqlx.Tx, userID, templateID int64) (int, error) {
	var count int
	err := r.runner(tx).GetContext(ctx, &count,
		`SELECT COUNT(*) FROM user_coupon WHERE user_id = ? AND template_id = ?`, userID, templateID)
	return count, err
}

// IncrementClaimedCount 领取计数 +1。
func (r *Repo) IncrementClaimedCount(ctx context.Context, tx *sqlx.Tx, templateID int64) error {
	_, err := r.runner(tx).ExecContext(ctx,
		`UPDATE coupon_template SET claimed_count = claimed_count + 1 WHERE id = ?`, templateID)
	return err
}

// InsertUserCoupon 发一张券（status 固定 UNUSED），返回自增主键。
func (r *Repo) InsertUserCoupon(ctx context.Context, tx *sqlx.Tx, userID, templateID int64,
	receiveTime, expireTime timex.LocalDateTime) (int64, error) {
	res, err := r.runner(tx).ExecContext(ctx,
		`INSERT INTO user_coupon(user_id, template_id, status, receive_time, expire_time)
		 VALUES(?, ?, 'UNUSED', ?, ?)`,
		userID, templateID, receiveTime, expireTime)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// FindClaimedCoupon 读回新领取的券（含模板名称、面额与门槛）。
func (r *Repo) FindClaimedCoupon(ctx context.Context, tx *sqlx.Tx, id int64) (*ClaimResp, error) {
	var c ClaimResp
	const query = `SELECT c.id, c.template_id AS templateId, t.name, t.amount, t.min_spend AS minSpend,
	       c.status, c.receive_time AS receiveTime, c.expire_time AS expireTime
	  FROM user_coupon c JOIN coupon_template t ON t.id = c.template_id WHERE c.id = ?`
	err := r.runner(tx).GetContext(ctx, &c, query, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// FindMemberForQuote 报价时读取会员等级（不创建会员行、不加锁）。
func (r *Repo) FindMemberForQuote(ctx context.Context, tx *sqlx.Tx, userID int64) (*QuoteMember, error) {
	var m QuoteMember
	const query = `SELECT m.level_code AS levelCode, l.name AS levelName,
	       l.discount_percent AS discountPercent, l.points_multiplier AS pointsMultiplier
	  FROM user_member m JOIN member_level l ON l.code = m.level_code WHERE m.user_id = ?`
	err := r.runner(tx).GetContext(ctx, &m, query, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// LockCouponForQuote 报价时锁定用户券行（JOIN coupon_template 整体 FOR UPDATE，同时锁模板行）。
func (r *Repo) LockCouponForQuote(ctx context.Context, tx *sqlx.Tx, couponID, userID int64) (*QuoteCoupon, error) {
	var c QuoteCoupon
	const query = `SELECT c.id, c.status, c.order_id AS orderId, c.expire_time AS expireTime,
	       t.name, t.amount, t.min_spend AS minSpend
	  FROM user_coupon c JOIN coupon_template t ON t.id = c.template_id
	 WHERE c.id = ? AND c.user_id = ? FOR UPDATE`
	err := r.runner(tx).GetContext(ctx, &c, query, couponID, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ConsumeCoupon 条件占用券：仅本人 UNUSED 券可改为 USED 并绑定订单，返回影响行数。
func (r *Repo) ConsumeCoupon(ctx context.Context, tx *sqlx.Tx, userID, couponID, orderID int64) (int64, error) {
	res, err := r.runner(tx).ExecContext(ctx,
		`UPDATE user_coupon SET status = 'USED', use_time = NOW(), order_id = ?
		  WHERE id = ? AND user_id = ? AND status = 'UNUSED'`,
		orderID, couponID, userID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ReleaseCoupon 释放本订单占用的券：未过期的恢复 UNUSED，已过期的置 EXPIRED。
func (r *Repo) ReleaseCoupon(ctx context.Context, tx *sqlx.Tx, orderID int64) error {
	_, err := r.runner(tx).ExecContext(ctx,
		`UPDATE user_coupon
		    SET status = IF(expire_time > NOW(), 'UNUSED', 'EXPIRED'), use_time = NULL, order_id = NULL
		  WHERE order_id = ? AND status = 'USED'`, orderID)
	return err
}

// LockMemberAccount 发放权益前锁定会员账户行。
func (r *Repo) LockMemberAccount(ctx context.Context, tx *sqlx.Tx, userID int64) (*MemberAccount, error) {
	var m MemberAccount
	const query = `SELECT m.level_code AS levelCode, m.growth, m.points, l.points_multiplier AS pointsMultiplier
	  FROM user_member m JOIN member_level l ON l.code = m.level_code
	 WHERE m.user_id = ? FOR UPDATE`
	err := r.runner(tx).GetContext(ctx, &m, query, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// InsertIgnoreLedger 写一条权益账本；唯一键 (user_id, kind, biz_type, biz_id) 防止同一订单重复发放。
// 返回 1 表示首次插入，0 表示已存在被忽略。
func (r *Repo) InsertIgnoreLedger(ctx context.Context, tx *sqlx.Tx, userID int64, kind string,
	changeValue int, bizType, bizID, remark string) (int64, error) {
	res, err := r.runner(tx).ExecContext(ctx,
		`INSERT IGNORE INTO member_ledger(user_id, kind, change_value, balance_after, biz_type, biz_id, remark)
		 VALUES(?, ?, ?, 0, ?, ?, ?)`,
		userID, kind, changeValue, bizType, bizID, remark)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// UpdateLedgerBalance 回填首次发放账本的变动后余额。
func (r *Repo) UpdateLedgerBalance(ctx context.Context, tx *sqlx.Tx, userID int64,
	kind, bizType, bizID string, balanceAfter int) error {
	_, err := r.runner(tx).ExecContext(ctx,
		`UPDATE member_ledger SET balance_after = ?
		  WHERE user_id = ? AND kind = ? AND biz_type = ? AND biz_id = ?`,
		balanceAfter, userID, kind, bizType, bizID)
	return err
}

// ResolveLevelCode 按成长值定位等级（取门槛不高于成长值的最高等级）。
func (r *Repo) ResolveLevelCode(ctx context.Context, tx *sqlx.Tx, growth int) (string, error) {
	var code string
	err := r.runner(tx).GetContext(ctx, &code,
		`SELECT code FROM member_level WHERE min_growth <= ? ORDER BY min_growth DESC LIMIT 1`, growth)
	return code, err
}

// UpdateMemberAccount 更新会员账户的成长值、积分与等级。
func (r *Repo) UpdateMemberAccount(ctx context.Context, tx *sqlx.Tx, userID int64,
	growth, points int, levelCode string) error {
	_, err := r.runner(tx).ExecContext(ctx,
		`UPDATE user_member SET growth = ?, points = ?, level_code = ? WHERE user_id = ?`,
		growth, points, levelCode, userID)
	return err
}
