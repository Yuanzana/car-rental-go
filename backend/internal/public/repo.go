package public

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// Repo 是公开字典表的显式 SQL 访问层（对应 LookupMapper）。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo { return &Repo{db: db} }

// PublicConfigs 对应 LookupMapper.publicConfigs：
// SELECT config_key AS k, config_value AS v FROM sys_config WHERE encrypted = 0
// 值为 NULL 时输出空串；encrypted = 1 的行不返回。
func (r *Repo) PublicConfigs(ctx context.Context) (map[string]string, error) {
	var rows []struct {
		K string  `db:"k"`
		V *string `db:"v"`
	}
	if err := sqlx.SelectContext(ctx, r.db, &rows,
		"SELECT config_key AS k, config_value AS v FROM sys_config WHERE encrypted = 0"); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		if row.V == nil {
			out[row.K] = ""
		} else {
			out[row.K] = *row.V
		}
	}
	return out, nil
}

// ConfigValue 对应 LookupMapper.configValue：单个配置值，不存在或为 NULL 返回 nil。
func (r *Repo) ConfigValue(ctx context.Context, key string) (*string, error) {
	var v sql.NullString
	err := r.db.QueryRowContext(ctx, "SELECT config_value FROM sys_config WHERE config_key = ? LIMIT 1", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !v.Valid {
		return nil, nil
	}
	s := v.String
	return &s, nil
}

// Brands 对应 LookupMapper.brands：SELECT id, name, logo, initial FROM car_brand ORDER BY sort ASC, id ASC
func (r *Repo) Brands(ctx context.Context) ([]Brand, error) {
	list := make([]Brand, 0)
	if err := sqlx.SelectContext(ctx, r.db, &list,
		"SELECT id, name, logo, initial FROM car_brand ORDER BY sort ASC, id ASC"); err != nil {
		return nil, err
	}
	return list, nil
}

// Stores 对应 LookupMapper.stores：只取 status = 1；cityCode 非空时追加等值条件；ORDER BY id ASC。
func (r *Repo) Stores(ctx context.Context, cityCode string) ([]Store, error) {
	query := "SELECT id, name, city_code AS cityCode, address, lng, lat, phone, support_return AS supportReturn " +
		"FROM store WHERE status = 1"
	args := make([]any, 0, 1)
	if cityCode != "" {
		query += " AND city_code = ?"
		args = append(args, cityCode)
	}
	query += " ORDER BY id ASC"
	list := make([]Store, 0)
	if err := sqlx.SelectContext(ctx, r.db, &list, query, args...); err != nil {
		return nil, err
	}
	return list, nil
}

// Insurance 对应 LookupMapper.insurances：只取 status = 1，ORDER BY sort ASC, id ASC。
func (r *Repo) Insurance(ctx context.Context) ([]InsurancePackage, error) {
	list := make([]InsurancePackage, 0)
	if err := sqlx.SelectContext(ctx, r.db, &list,
		"SELECT id, name, price, coverage FROM insurance_package WHERE status = 1 ORDER BY sort ASC, id ASC"); err != nil {
		return nil, err
	}
	return list, nil
}

// InsurancePrice 对应 LookupMapper.insurancePrice：下单计价用；不存在或下架返回 nil。
func (r *Repo) InsurancePrice(ctx context.Context, id int64) (*decimal.Decimal, error) {
	var price decimal.Decimal
	err := r.db.QueryRowContext(ctx,
		"SELECT price FROM insurance_package WHERE id = ? AND status = 1", id).Scan(&price)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &price, nil
}
