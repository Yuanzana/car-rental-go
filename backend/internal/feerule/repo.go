package feerule

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

// Repo 封装 fee_rule 表的 4 条 SQL。规则表很小，每次直接查库，不做缓存。
type Repo struct {
	db *sqlx.DB
}

func NewRepo(db *sqlx.DB) *Repo {
	return &Repo{db: db}
}

// ruleRow 是 fee_rule 行的数据库扫描结构；可空 DECIMAL 用 decimal.NullDecimal 承接。
type ruleRow struct {
	ID          int64               `db:"id"`
	RuleType    string              `db:"rule_type"`
	RuleCode    string              `db:"rule_code"`
	Name        string              `db:"name"`
	MinValue    decimal.NullDecimal `db:"min_value"`
	MaxValue    decimal.NullDecimal `db:"max_value"`
	Value       decimal.Decimal     `db:"value"`
	Unit        string              `db:"unit"`
	Sort        int                 `db:"sort"`
	Enabled     int                 `db:"enabled"`
	Description *string             `db:"description"`
}

// Rules 供业务计算加载规则集（含停用的，由纯函数跳过），按 rule_type, sort, id 排序。
func (r *Repo) Rules(ctx context.Context) ([]FeeRule, error) {
	rows := make([]ruleRow, 0)
	err := r.db.SelectContext(ctx, &rows,
		"SELECT rule_type, rule_code, min_value, max_value, `value`, unit, enabled "+
			"FROM fee_rule ORDER BY rule_type, `sort`, id")
	if err != nil {
		return nil, err
	}
	rules := make([]FeeRule, 0, len(rows))
	for _, row := range rows {
		rules = append(rules, toFeeRule(row))
	}
	return rules, nil
}

// List 规则列表：返回全部规则（含停用），按 rule_type, sort, id 排序。
func (r *Repo) List(ctx context.Context) ([]FeeRule, error) {
	rows := make([]ruleRow, 0)
	err := r.db.SelectContext(ctx, &rows,
		"SELECT id, rule_type, rule_code, name, min_value, max_value, `value`, unit, `sort`, enabled, description "+
			"FROM fee_rule ORDER BY rule_type, `sort`, id")
	if err != nil {
		return nil, err
	}
	rules := make([]FeeRule, 0, len(rows))
	for _, row := range rows {
		rules = append(rules, toFeeRule(row))
	}
	return rules, nil
}

// Update 修改一条规则的值 / 启停 / 说明；返回匹配行数。
func (r *Repo) Update(ctx context.Context, id int64, value decimal.Decimal, enabled bool, description *string) (int64, error) {
	enabledInt := 0
	if enabled {
		enabledInt = 1
	}
	res, err := r.db.ExecContext(ctx,
		"UPDATE fee_rule SET `value` = ?, enabled = ?, description = ? WHERE id = ?",
		value, enabledInt, nullableString(description), id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// FindUpdated 修改后回读（只取更新接口返回的字段）。
func (r *Repo) FindUpdated(ctx context.Context, id int64) (*FeeRule, error) {
	var row ruleRow
	err := r.db.GetContext(ctx, &row,
		"SELECT id, rule_type, rule_code, name, `value`, unit, enabled, description FROM fee_rule WHERE id = ?", id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rule := toFeeRule(row)
	return &rule, nil
}

func toFeeRule(row ruleRow) FeeRule {
	rule := FeeRule{
		ID:          row.ID,
		RuleType:    row.RuleType,
		RuleCode:    row.RuleCode,
		Name:        row.Name,
		Value:       row.Value,
		Unit:        row.Unit,
		Sort:        row.Sort,
		Enabled:     row.Enabled == 1,
		EnabledInt:  row.Enabled,
		Description: row.Description,
	}
	if row.MinValue.Valid {
		v := row.MinValue.Decimal
		rule.MinValue = &v
	}
	if row.MaxValue.Valid {
		v := row.MaxValue.Decimal
		rule.MaxValue = &v
	}
	return rule
}

func nullableString(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}
