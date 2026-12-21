package car

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
)

// Repo 封装 car 表的只读查询与出租次数自增（CarMapper）。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

const searchColumns = `
	SELECT c.id, c.title, c.cover_img AS coverImg, c.day_price AS dayPrice, c.deposit,
	       c.seat_num AS seatNum, c.gearbox, c.energy, c.category, c.tags,
	       c.score, c.rent_count AS rentCount, c.city_code AS cityCode,
	       s.name AS storeName
	  FROM car c
	  LEFT JOIN store s ON s.id = c.store_id`

// CountSearch 执行独立的 COUNT(*)（对应 MyBatis-Plus 分页插件的 count 查询）。
func (r *Repo) CountSearch(ctx context.Context, q *CarQuery) (int64, error) {
	where, args := BuildWhere(q)
	var total int64
	err := r.db.GetContext(ctx, &total, "SELECT COUNT(*) FROM car c WHERE "+where, args...)
	return total, err
}

// Search 执行分页查询；调用前 q 必须已由 NormalizeQuery 规范化。
func (r *Repo) Search(ctx context.Context, q *CarQuery) ([]CarItem, error) {
	where, args := BuildWhere(q)
	offset := (int64(q.Page) - 1) * int64(q.Size)
	query := searchColumns + `
	 WHERE ` + where + `
	 ` + SortClause(q.Sort) + `
	 LIMIT ? OFFSET ?`
	args = append(args, q.Size, offset)

	items := make([]CarItem, 0)
	if err := r.db.SelectContext(ctx, &items, query, args...); err != nil {
		return nil, err
	}
	if items == nil {
		items = []CarItem{}
	}
	return items, nil
}

// CarRecord 是跨模块校验所需的车辆关键字段（对应 CarMapper.selectById 的逻辑删除过滤）。
type CarRecord struct {
	ID          int64  `db:"id"`
	StoreID     *int64 `db:"storeId"`
	MerchantID  *int64 `db:"merchantId"`
	Status      *int8  `db:"status"`
	AuditStatus *int8  `db:"auditStatus"`
}

// GetByID 对应 MyBatis-Plus selectById：过滤 deleted=1/非 0；查不到返回 (nil, nil)。
// tx 为 nil 时使用 Repo 自身连接；在事务内调用时传入 tx。
func (r *Repo) GetByID(ctx context.Context, tx *sqlx.Tx, id int64) (*CarRecord, error) {
	var rec CarRecord
	var err error
	const query = `SELECT id, store_id AS storeId, merchant_id AS merchantId, status, audit_status AS auditStatus
		FROM car WHERE id = ? AND deleted = 0`
	if tx != nil {
		err = tx.GetContext(ctx, &rec, query, id)
	} else {
		err = r.db.GetContext(ctx, &rec, query, id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// ExistsByID 对应 CarMapper.selectById 的存在性判断（MyBatis-Plus 逻辑删除过滤）：
// 车辆不存在或 deleted != 0 返回 (false, nil)。tx 为 nil 时使用 Repo 自身连接。
func (r *Repo) ExistsByID(ctx context.Context, tx *sqlx.Tx, id int64) (bool, error) {
	var one int
	var err error
	if tx != nil {
		err = tx.GetContext(ctx, &one, `SELECT 1 FROM car WHERE id = ? AND deleted = 0 LIMIT 1`, id)
	} else {
		err = r.db.GetContext(ctx, &one, `SELECT 1 FROM car WHERE id = ? AND deleted = 0 LIMIT 1`, id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// PublicDetail 公开口径详情：仅上架且审核通过，不返回车牌等敏感字段。
// 查不到时返回 (nil, nil)，由 Service 转成业务拒绝“车辆不存在”。
func (r *Repo) PublicDetail(ctx context.Context, id int64) (*CarDetail, error) {
	var detail CarDetail
	err := r.db.GetContext(ctx, &detail, `
		SELECT c.id, c.title, c.cover_img AS coverImg, c.day_price AS dayPrice, c.deposit,
		       c.seat_num AS seatNum, c.gearbox, c.energy, c.category, c.tags,
		       c.displacement, c.mileage, c.description, c.score, c.rent_count AS rentCount,
		       c.merchant_id AS merchantId, c.store_id AS storeId, c.city_code AS cityCode,
		       c.brand_id AS brandId, c.series_id AS seriesId,
		       c.register_date AS registerDate, c.insurance_expire AS insuranceExpire,
		       c.inspect_expire AS inspectExpire,
		       s.name AS storeName, s.address AS storeAddress
		  FROM car c LEFT JOIN store s ON s.id = c.store_id
		 WHERE c.id = ? AND c.deleted = 0
		   AND c.status = 1 AND c.audit_status = 1`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &detail, nil
}

// AvailableForAI 供 AI 找车工具使用：筛选条件与搜索基本一致但没有 brandId，最多取 51 条。
func (r *Repo) AvailableForAI(ctx context.Context, q *CarQuery) ([]AvailableCar, error) {
	where, args := buildWhere(q, false)
	query := `
		SELECT c.id, c.title, c.day_price AS dayPrice, c.seat_num AS seatNum,
		       c.category, c.gearbox, c.energy, c.tags, c.cover_img AS coverImg
		  FROM car c
		 WHERE ` + where + `
		 ORDER BY c.rent_count DESC, c.id DESC
		 LIMIT 51`
	cars := make([]AvailableCar, 0)
	if err := r.db.SelectContext(ctx, &cars, query, args...); err != nil {
		return nil, err
	}
	if cars == nil {
		cars = []AvailableCar{}
	}
	return cars, nil
}

// CountAvailableForAI 独立 COUNT，不能用 LIMIT 51 后的行数代替。
func (r *Repo) CountAvailableForAI(ctx context.Context, q *CarQuery) (int64, error) {
	where, args := buildWhere(q, false)
	var total int64
	err := r.db.GetContext(ctx, &total, "SELECT COUNT(*) FROM car c WHERE "+where, args...)
	return total, err
}

// Execer 是 *sqlx.DB 与 *sqlx.Tx 共有的写执行能力；订单模块可在事务内传入 tx。
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// IncreaseRentCount 还车完成时出租次数加 1（CarMapper.increaseRentCount）。
// exec 为 nil 时使用 Repo 自身连接。
func (r *Repo) IncreaseRentCount(ctx context.Context, exec Execer, carID int64) (int64, error) {
	if exec == nil {
		exec = r.db
	}
	res, err := exec.ExecContext(ctx, `UPDATE car SET rent_count = rent_count + 1 WHERE id = ?`, carID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
