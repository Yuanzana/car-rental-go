package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/timex"
)

type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo { return &Repo{db: db} }

func (r *Repo) overview(ctx context.Context) (*Overview, error) {
	var row struct {
		UserCount        int64           `db:"userCount"`
		CarCount         int64           `db:"carCount"`
		OrderCount       int64           `db:"orderCount"`
		GMV              decimal.Decimal `db:"gmv"`
		PendingMerchants int64           `db:"pendingMerchants"`
		PendingCars      int64           `db:"pendingCars"`
		TodayOrders      int64           `db:"todayOrders"`
	}
	err := r.db.GetContext(ctx, &row, `
		SELECT
		  (SELECT COUNT(*) FROM sys_user WHERE deleted = 0) AS userCount,
		  (SELECT COUNT(*) FROM car WHERE deleted = 0) AS carCount,
		  (SELECT COUNT(*) FROM rental_order) AS orderCount,
		  (SELECT COALESCE(SUM(total_amount), 0) FROM rental_order WHERE status IN (20,30,40,50)) AS gmv,
		  (SELECT COUNT(*) FROM merchant WHERE deleted = 0 AND audit_status = 0) AS pendingMerchants,
		  (SELECT COUNT(*) FROM car WHERE deleted = 0 AND audit_status = 0) AS pendingCars,
		  (SELECT COUNT(*) FROM rental_order WHERE DATE(create_time) = CURDATE()) AS todayOrders`)
	if err != nil {
		return nil, err
	}
	return &Overview{
		UserCount:        row.UserCount,
		CarCount:         row.CarCount,
		OrderCount:       row.OrderCount,
		GMV:              decimalx.Fixed2{Decimal: row.GMV},
		PendingMerchants: row.PendingMerchants,
		PendingCars:      row.PendingCars,
		TodayOrders:      row.TodayOrders,
	}, nil
}

func (r *Repo) trend(ctx context.Context, days int) ([]TrendPoint, error) {
	var rows []struct {
		BizDate string          `db:"bizDate"`
		Orders  int64           `db:"orders"`
		Revenue decimal.Decimal `db:"revenue"`
	}
	err := r.db.SelectContext(ctx, &rows, `
		SELECT DATE_FORMAT(create_time, '%Y-%m-%d') AS bizDate, COUNT(*) AS orders,
		       COALESCE(SUM(CASE WHEN status IN (20,30,40,50) THEN total_amount ELSE 0 END), 0) AS revenue
		  FROM rental_order
		 WHERE create_time >= DATE_SUB(CURDATE(), INTERVAL ? DAY)
		 GROUP BY DATE_FORMAT(create_time, '%Y-%m-%d')
		 ORDER BY bizDate ASC`, days)
	if err != nil {
		return nil, err
	}
	items := make([]TrendPoint, 0, len(rows))
	for _, row := range rows {
		items = append(items, TrendPoint{
			BizDate: row.BizDate,
			Orders:  row.Orders,
			Revenue: decimalx.Fixed2{Decimal: row.Revenue},
		})
	}
	return items, nil
}

func (r *Repo) category(ctx context.Context) ([]CategoryPoint, error) {
	var rows []struct {
		Category *int  `db:"category"`
		Total    int64 `db:"total"`
	}
	if err := r.db.SelectContext(ctx, &rows, `
		SELECT category, COUNT(*) AS total FROM car WHERE deleted = 0 GROUP BY category ORDER BY category`); err != nil {
		return nil, err
	}
	items := make([]CategoryPoint, 0, len(rows))
	for _, row := range rows {
		items = append(items, CategoryPoint{Category: row.Category, Total: row.Total})
	}
	return items, nil
}

func (r *Repo) city(ctx context.Context) ([]CityPoint, error) {
	var rows []CityPoint
	if err := r.db.SelectContext(ctx, &rows, `
		SELECT city_code AS cityCode, COUNT(*) AS total FROM car WHERE deleted = 0
		 GROUP BY city_code ORDER BY total DESC`); err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []CityPoint{}
	}
	return rows, nil
}

func (r *Repo) aiSummary(ctx context.Context) (AiSummary, error) {
	var row AiSummary
	err := r.db.GetContext(ctx, &row, `
		SELECT COUNT(*) AS calls,
		       COALESCE(SUM(success = 1), 0) AS successCalls,
		       COALESCE(SUM(success = 0), 0) AS failedCalls
		  FROM ai_tool_call_log`)
	return row, err
}

func (r *Repo) aiToolStats(ctx context.Context) ([]AiToolStat, error) {
	var rows []AiToolStat
	err := r.db.SelectContext(ctx, &rows, `
		SELECT tool_name AS toolName, COUNT(*) AS calls,
		       SUM(CASE WHEN success = 1 THEN 1 ELSE 0 END) AS successCount,
		       COALESCE(ROUND(AVG(cost_ms)), 0) AS avgCost
		  FROM ai_tool_call_log
		 WHERE create_time >= DATE_SUB(NOW(), INTERVAL 7 DAY)
		 GROUP BY tool_name ORDER BY calls DESC`)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []AiToolStat{}
	}
	return rows, nil
}

// ---------------- 车商 ----------------

func (r *Repo) merchants(ctx context.Context, page, size int, auditStatus *int) ([]MerchantItem, int64, error) {
	where := " WHERE m.deleted = 0"
	args := make([]any, 0, 4)
	if auditStatus != nil {
		where += " AND m.audit_status = ?"
		args = append(args, *auditStatus)
	}
	var total int64
	if err := r.db.GetContext(ctx, &total, "SELECT COUNT(*) FROM merchant m"+where, args...); err != nil {
		return nil, 0, err
	}
	items := make([]MerchantItem, 0)
	queryArgs := append(append([]any{}, args...), size, (page-1)*size)
	err := r.db.SelectContext(ctx, &items, `
		SELECT m.id, m.user_id AS userId, m.name, m.license_no AS licenseNo, m.license_img AS licenseImg,
		       m.legal_person AS legalPerson, m.contact_phone AS contactPhone, m.city_code AS cityCode,
		       m.address, m.intro, m.audit_status AS auditStatus, m.audit_remark AS auditRemark,
		       m.status, m.create_time AS createTime, u.username, u.nickname, u.phone
		  FROM merchant m JOIN sys_user u ON u.id = m.user_id`+where+`
		 ORDER BY m.id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []MerchantItem{}
	}
	return items, total, nil
}

func (r *Repo) merchantUserID(ctx context.Context, tx *sqlx.Tx, id int64) (*int64, error) {
	var uid int64
	err := tx.GetContext(ctx, &uid, `SELECT user_id FROM merchant WHERE id = ? AND deleted = 0`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &uid, nil
}

func (r *Repo) updateMerchantAudit(ctx context.Context, tx *sqlx.Tx, id int64, status int, remark *string) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE merchant SET audit_status = ?, audit_remark = ? WHERE id = ? AND deleted = 0`,
		status, nullableStringValue(remark), id)
	return err
}

func nullableStringValue(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func (r *Repo) promoteToMerchant(ctx context.Context, tx *sqlx.Tx, userID int64) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE sys_user SET role = 'MERCHANT', token_version = token_version + 1
		  WHERE id = ? AND role <> 'MERCHANT'`, userID)
	return err
}

func (r *Repo) demoteToCustomer(ctx context.Context, tx *sqlx.Tx, userID int64) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE sys_user SET role = 'CUSTOMER', token_version = token_version + 1
		  WHERE id = ? AND role = 'MERCHANT'`, userID)
	return err
}

func (r *Repo) countActiveOrders(ctx context.Context, tx *sqlx.Tx, merchantID int64) (int64, error) {
	var n int64
	err := tx.GetContext(ctx, &n,
		`SELECT COUNT(*) FROM rental_order WHERE merchant_id = ? AND status IN (10, 20, 30, 40)`, merchantID)
	return n, err
}

func (r *Repo) offlineCarsOfMerchant(ctx context.Context, tx *sqlx.Tx, merchantID int64) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE car SET status = 0, audit_status = 2, audit_remark = '车商资质已驳回'
		 WHERE merchant_id = ? AND deleted = 0`, merchantID)
	return err
}

// ---------------- 车辆 ----------------

func (r *Repo) cars(ctx context.Context, page, size int, auditStatus *int, keyword string) ([]CarItem, int64, error) {
	where := " WHERE c.deleted = 0"
	args := make([]any, 0, 4)
	if auditStatus != nil {
		where += " AND c.audit_status = ?"
		args = append(args, *auditStatus)
	}
	if keyword != "" {
		where += " AND (c.title LIKE CONCAT('%', ?, '%') OR m.name LIKE CONCAT('%', ?, '%'))"
		args = append(args, keyword, keyword)
	}
	var total int64
	if err := r.db.GetContext(ctx, &total,
		"SELECT COUNT(*) FROM car c LEFT JOIN merchant m ON m.id = c.merchant_id"+where, args...); err != nil {
		return nil, 0, err
	}
	items := make([]CarItem, 0)
	queryArgs := append(append([]any{}, args...), size, (page-1)*size)
	err := r.db.SelectContext(ctx, &items, `
		SELECT c.id, c.title, c.merchant_id AS merchantId, m.name AS merchantName,
		       c.city_code AS cityCode, c.category, c.day_price AS dayPrice,
		       COALESCE(c.deposit, 0) AS deposit, c.status,
		       c.audit_status AS auditStatus, c.audit_remark AS auditRemark,
		       c.create_time AS createTime
		  FROM car c LEFT JOIN merchant m ON m.id = c.merchant_id`+where+`
		 ORDER BY c.id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []CarItem{}
	}
	return items, total, nil
}

func (r *Repo) auditCar(ctx context.Context, id int64, status int, remark *string, carStatus int) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE car SET audit_status = ?, audit_remark = ?, status = ?
		 WHERE id = ? AND deleted = 0`, status, nullableStringValue(remark), carStatus, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---------------- 订单 ----------------

func (r *Repo) orders(ctx context.Context, page, size int, status *int, keyword string) ([]OrderItem, int64, error) {
	where := " WHERE 1 = 1"
	args := make([]any, 0, 4)
	if status != nil {
		where += " AND o.status = ?"
		args = append(args, *status)
	}
	if keyword != "" {
		where += " AND (o.order_no LIKE CONCAT('%', ?, '%') OR o.car_title LIKE CONCAT('%', ?, '%')" +
			" OR u.nickname LIKE CONCAT('%', ?, '%'))"
		args = append(args, keyword, keyword, keyword)
	}
	from := " FROM rental_order o JOIN sys_user u ON u.id = o.user_id LEFT JOIN merchant m ON m.id = o.merchant_id"
	var total int64
	if err := r.db.GetContext(ctx, &total, "SELECT COUNT(*)"+from+where, args...); err != nil {
		return nil, 0, err
	}
	items := make([]OrderItem, 0)
	queryArgs := append(append([]any{}, args...), size, (page-1)*size)
	err := r.db.SelectContext(ctx, &items, `
		SELECT o.order_no AS orderNo, o.car_title AS carTitle, o.start_time AS startTime,
		       o.end_time AS endTime, o.total_amount AS totalAmount,
		       COALESCE(o.deposit_amount, 0) AS depositAmount, o.status, o.create_time AS createTime,
		       o.cancel_reason AS cancelReason, u.nickname AS userName, u.phone AS userPhone,
		       m.name AS merchantName`+from+where+`
		 ORDER BY o.id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []OrderItem{}
	}
	return items, total, nil
}

// ---------------- 用户 ----------------

func (r *Repo) users(ctx context.Context, page, size int, role, keyword string) ([]UserItem, int64, error) {
	where := " WHERE deleted = 0"
	args := make([]any, 0, 4)
	if role != "" {
		where += " AND role = ?"
		args = append(args, role)
	}
	if keyword != "" {
		where += " AND (username LIKE CONCAT('%', ?, '%') OR nickname LIKE CONCAT('%', ?, '%'))"
		args = append(args, keyword, keyword)
	}
	var total int64
	if err := r.db.GetContext(ctx, &total, "SELECT COUNT(*) FROM sys_user"+where, args...); err != nil {
		return nil, 0, err
	}
	items := make([]UserItem, 0)
	queryArgs := append(append([]any{}, args...), size, (page-1)*size)
	err := r.db.SelectContext(ctx, &items, `
		SELECT id, username, nickname, phone, role, status, auth_status AS authStatus,
		       create_time AS createTime
		  FROM sys_user`+where+`
		 ORDER BY id ASC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []UserItem{}
	}
	return items, total, nil
}

func (r *Repo) updateUserStatus(ctx context.Context, id int64, status int) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE sys_user SET status = ?, token_version = token_version + 1
		 WHERE id = ? AND role <> 'ADMIN'`, status, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *Repo) resetPassword(ctx context.Context, id int64, hash string) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE sys_user SET password = ?, token_version = token_version + 1,
		                    demo_managed_hash = '!USER_OWNED!'
		 WHERE id = ? AND role <> 'ADMIN'`, hash, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---------------- 配置 ----------------

func (r *Repo) configs(ctx context.Context) ([]ConfigItem, error) {
	items := make([]ConfigItem, 0)
	err := r.db.SelectContext(ctx, &items, `
		SELECT config_key AS configKey,
		       CASE WHEN encrypted = 1 THEN '' ELSE config_value END AS configValue,
		       encrypted, remark
		  FROM sys_config ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []ConfigItem{}
	}
	return items, nil
}

func (r *Repo) configEncrypted(ctx context.Context, tx *sqlx.Tx, key string) (*int, error) {
	var enc int
	err := tx.GetContext(ctx, &enc, `SELECT encrypted FROM sys_config WHERE config_key = ? FOR UPDATE`, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &enc, nil
}

func (r *Repo) updateConfig(ctx context.Context, tx *sqlx.Tx, key string, value *string) (int64, error) {
	res, err := tx.ExecContext(ctx, `UPDATE sys_config SET config_value = ? WHERE config_key = ?`,
		nullableStringValue(value), key)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---------------- 网点 ----------------

func (r *Repo) stores(ctx context.Context, page, size int) ([]StoreItem, int64, error) {
	var total int64
	if err := r.db.GetContext(ctx, &total, `SELECT COUNT(*) FROM store`); err != nil {
		return nil, 0, err
	}
	items := make([]StoreItem, 0)
	err := r.db.SelectContext(ctx, &items, `
		SELECT s.id, s.merchant_id AS merchantId, s.name, s.city_code AS cityCode, s.address,
		       s.lng, s.lat, s.phone, s.open_time AS openTime, s.close_time AS closeTime,
		       s.support_return AS supportReturn, s.status, m.name AS merchantName
		  FROM store s LEFT JOIN merchant m ON m.id = s.merchant_id
		 ORDER BY s.id DESC LIMIT ? OFFSET ?`, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []StoreItem{}
	}
	return items, total, nil
}

func (r *Repo) merchantExists(ctx context.Context, tx *sqlx.Tx, id int64) (bool, error) {
	var n int
	q := `SELECT COUNT(*) FROM merchant WHERE id = ? AND deleted = 0`
	var err error
	if tx != nil {
		err = tx.GetContext(ctx, &n, q, id)
	} else {
		err = r.db.GetContext(ctx, &n, q, id)
	}
	return n > 0, err
}

func (r *Repo) insertStore(ctx context.Context, tx *sqlx.Tx, req *StoreReq, openTime, closeTime string,
	supportReturn, status int) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO store(merchant_id, name, city_code, address, lng, lat, phone,
		                  open_time, close_time, support_return, status)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		*req.MerchantID, *req.Name, *req.CityCode, nullableStringValue(req.Address),
		decimalPtrValue(req.Lng), decimalPtrValue(req.Lat), nullableStringValue(req.Phone),
		openTime, closeTime, supportReturn, status)
	return err
}

func (r *Repo) updateStore(ctx context.Context, tx *sqlx.Tx, id int64, req *StoreReq,
	supportReturn, status int) (int64, error) {
	res, err := tx.ExecContext(ctx, `
		UPDATE store SET merchant_id = ?, name = ?, city_code = ?, address = ?,
		       lng = ?, lat = ?, phone = ?, open_time = ?,
		       close_time = ?, support_return = ?, status = ?
		 WHERE id = ?`,
		*req.MerchantID, *req.Name, *req.CityCode, nullableStringValue(req.Address),
		decimalPtrValue(req.Lng), decimalPtrValue(req.Lat), nullableStringValue(req.Phone),
		nullableStringValue(req.OpenTime), nullableStringValue(req.CloseTime),
		supportReturn, status, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func decimalPtrValue(v *decimal.Decimal) any {
	if v == nil {
		return nil
	}
	return *v
}

// ---------------- 知识库 ----------------

func (r *Repo) kbDocs(ctx context.Context, page, size int, stage string) ([]KBDocItem, int64, error) {
	where := ""
	args := make([]any, 0, 4)
	if stage != "" {
		where = " WHERE stage = ?"
		args = append(args, stage)
	}
	var total int64
	if err := r.db.GetContext(ctx, &total, "SELECT COUNT(*) FROM ai_kb_doc"+where, args...); err != nil {
		return nil, 0, err
	}
	items := make([]KBDocItem, 0)
	queryArgs := append(append([]any{}, args...), size, (page-1)*size)
	err := r.db.SelectContext(ctx, &items, `
		SELECT id, title, category, chunk_count AS chunkCount, COALESCE(version, 'v1') AS version,
		       status, embed_error AS embedError, create_time AS createTime, update_time AS updateTime,
		       stage, progress, file_type AS fileType, file_name AS fileName,
		       DATE_FORMAT(effective_from, '%Y-%m-%d') AS effectiveFrom,
		       DATE_FORMAT(effective_to, '%Y-%m-%d') AS effectiveTo,
		       content_hash AS contentHash, embedding_model AS embeddingModel,
		       last_job_id AS lastJobId
		  FROM ai_kb_doc`+where+`
		 ORDER BY id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []KBDocItem{}
	}
	return items, total, nil
}

type kbDocRow struct {
	ID            int64      `db:"id"`
	Title         string     `db:"title"`
	Category      *string    `db:"category"`
	Content       *string    `db:"content"`
	Version       *string    `db:"version"`
	Revision      int64      `db:"revision"`
	Stage         string     `db:"stage"`
	Status        int        `db:"status"`
	FileType      *string    `db:"file_type"`
	FileURL       *string    `db:"file_url"`
	FileName      *string    `db:"file_name"`
	Format        *string    `db:"format"`
	EffectiveFrom *time.Time `db:"effective_from"`
	EffectiveTo   *time.Time `db:"effective_to"`
}

func (r *Repo) findKBDoc(ctx context.Context, tx *sqlx.Tx, id int64, forUpdate bool) (*kbDocRow, error) {
	q := `SELECT id, title, category, content, version, revision, stage, status,
	             file_type, file_url, file_name, format, effective_from, effective_to
	        FROM ai_kb_doc WHERE id = ?`
	if forUpdate {
		q += " FOR UPDATE"
	}
	var row kbDocRow
	var err error
	if tx != nil {
		err = tx.GetContext(ctx, &row, q, id)
	} else {
		err = r.db.GetContext(ctx, &row, q, id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repo) insertKBDoc(ctx context.Context, tx *sqlx.Tx, title string, category *string, content *string,
	version, format, fileType string, effectiveFrom, effectiveTo *string, uploaderID int64) (int64, error) {
	res, err := tx.ExecContext(ctx, `
		INSERT INTO ai_kb_doc(title, category, content, version, format, file_type, stage, progress,
		                      status, chunk_count, revision, effective_from, effective_to, uploader_id)
		VALUES(?, ?, ?, ?, ?, ?, 'UPLOADED', 0, 0, 0, 0, ?, ?, ?)`,
		title, nullableStringValue(category), nullableStringValue(content), version, format,
		nullableString(fileType), nullableStringValue(effectiveFrom), nullableStringValue(effectiveTo), uploaderID)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (r *Repo) updateKBDocFile(ctx context.Context, tx *sqlx.Tx, docID int64, fileURL, fileName, fileType string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE ai_kb_doc SET file_url = ?, file_name = ?, file_type = ?, update_time = NOW() WHERE id = ?`,
		fileURL, fileName, fileType, docID)
	return err
}

func (r *Repo) enqueueJob(ctx context.Context, tx *sqlx.Tx, jobType string, docID *int64, revision *int64,
	adminID int64) (int64, error) {
	var docArg, revArg any
	if docID != nil {
		docArg = *docID
	}
	if revision != nil {
		revArg = *revision
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO ai_kb_index_job(job_type, doc_id, status, attempts, max_attempts,
		                            next_run_time, revision, created_by, create_time)
		VALUES(?, ?, 'PENDING', 0, 3, NOW(), ?, ?, NOW())`, jobType, docArg, revArg, adminID)
	if err != nil {
		return 0, err
	}
	jobID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if docID != nil {
		if _, err := tx.ExecContext(ctx,
			`UPDATE ai_kb_doc SET last_job_id = ?, update_time = NOW() WHERE id = ?`, jobID, *docID); err != nil {
			return 0, err
		}
	}
	return jobID, nil
}

func (r *Repo) updateKBDocContentReset(ctx context.Context, tx *sqlx.Tx, docID int64, content string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE ai_kb_doc SET content = ?, revision = revision + 1, stage = 'UPLOADED', progress = 0,
		       status = 0, embed_error = NULL, content_hash = NULL, update_time = NOW()
		 WHERE id = ?`, content, docID)
	return err
}

func (r *Repo) updateKBDocResetPending(ctx context.Context, tx *sqlx.Tx, docID int64) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE ai_kb_doc SET stage = 'UPLOADED', progress = 0, status = 0, embed_error = NULL,
		       update_time = NOW()
		 WHERE id = ?`, docID)
	return err
}

func (r *Repo) updateKBDocMeta(ctx context.Context, tx *sqlx.Tx, docID int64, title string, category *string,
	version string, effectiveFrom, effectiveTo *string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE ai_kb_doc SET title = ?, category = ?, version = ?,
		       effective_from = ?, effective_to = ?, update_time = NOW()
		 WHERE id = ?`,
		title, nullableStringValue(category), version,
		nullableStringValue(effectiveFrom), nullableStringValue(effectiveTo), docID)
	return err
}

func (r *Repo) kbJobs(ctx context.Context, page, size int, status string, docID *int64) ([]KBJobItem, int64, error) {
	where := " WHERE 1 = 1"
	args := make([]any, 0, 6)
	if status != "" {
		where += " AND j.status = ?"
		args = append(args, status)
	}
	if docID != nil {
		where += " AND j.doc_id = ?"
		args = append(args, *docID)
	}
	from := " FROM ai_kb_index_job j LEFT JOIN ai_kb_doc d ON d.id = j.doc_id"
	var total int64
	if err := r.db.GetContext(ctx, &total, "SELECT COUNT(*)"+from+where, args...); err != nil {
		return nil, 0, err
	}
	items := make([]KBJobItem, 0)
	queryArgs := append(append([]any{}, args...), size, (page-1)*size)
	err := r.db.SelectContext(ctx, &items, `
		SELECT j.id, j.job_type AS jobType, j.doc_id AS docId, d.title AS docTitle,
		       j.status, j.attempts, j.max_attempts AS maxAttempts, j.error,
		       j.created_by AS createdBy, j.create_time AS createTime,
		       j.start_time AS startTime, j.finish_time AS finishTime`+from+where+`
		 ORDER BY j.id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []KBJobItem{}
	}
	return items, total, nil
}

func (r *Repo) retrievalLogs(ctx context.Context, page, size int, webFallback *int, sessionID string) ([]RetrievalLogItem, int64, error) {
	where := " WHERE 1 = 1"
	args := make([]any, 0, 4)
	if webFallback != nil {
		where += " AND web_fallback = ?"
		args = append(args, *webFallback)
	}
	if sessionID != "" {
		where += " AND session_id = ?"
		args = append(args, sessionID)
	}
	var total int64
	if err := r.db.GetContext(ctx, &total, "SELECT COUNT(*) FROM ai_retrieval_log"+where, args...); err != nil {
		return nil, 0, err
	}
	var rows []struct {
		ID           int64               `db:"id"`
		SessionID    *string             `db:"sessionId"`
		RequestID    *string             `db:"requestId"`
		UserID       int64               `db:"userId"`
		Question     string              `db:"question"`
		Rewrites     int                 `db:"rewrites"`
		Hits         *string             `db:"hits"`
		KeptChunkIDs *string             `db:"keptChunkIds"`
		WebFallback  int                 `db:"webFallback"`
		WebSources   *string             `db:"webSources"`
		Grounded     *int                `db:"grounded"`
		LatencyMs    int                 `db:"latencyMs"`
		CreateTime   timex.LocalDateTime `db:"createTime"`
	}
	queryArgs := append(append([]any{}, args...), size, (page-1)*size)
	err := r.db.SelectContext(ctx, &rows, `
		SELECT id, session_id AS sessionId, request_id AS requestId, user_id AS userId,
		       question, rewrites, hits, kept_chunk_ids AS keptChunkIds, web_fallback AS webFallback,
		       web_sources AS webSources, grounded, latency_ms AS latencyMs, create_time AS createTime
		  FROM ai_retrieval_log`+where+`
		 ORDER BY id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	items := make([]RetrievalLogItem, 0, len(rows))
	for _, row := range rows {
		item := RetrievalLogItem{
			ID:           row.ID,
			SessionID:    row.SessionID,
			RequestID:    row.RequestID,
			UserID:       row.UserID,
			Question:     row.Question,
			Rewrites:     row.Rewrites,
			Hits:         rawJSONOf(row.Hits),
			KeptChunkIDs: rawJSONOf(row.KeptChunkIDs),
			WebFallback:  row.WebFallback,
			WebSources:   rawJSONOf(row.WebSources),
			Grounded:     row.Grounded,
			LatencyMs:    row.LatencyMs,
			CreateTime:   row.CreateTime,
		}
		items = append(items, item)
	}
	return items, total, nil
}

func rawJSONOf(s *string) json.RawMessage {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	if !json.Valid([]byte(t)) {
		return nil
	}
	return json.RawMessage(t)
}

func (r *Repo) deleteKBDocData(ctx context.Context, tx *sqlx.Tx, docID int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM ai_kb_chunk WHERE doc_id = ?`, docID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM ai_kb_doc WHERE id = ?`, docID)
	return err
}
