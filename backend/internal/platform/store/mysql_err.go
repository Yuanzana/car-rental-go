package store

import (
	"errors"
	"strings"

	"github.com/go-sql-driver/mysql"
)

func mysqlError(err error) (number uint16, sqlState string, ok bool) {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number, string(me.SQLState[:]), true
	}
	return 0, "", false
}

// IsDuplicateKey 唯一键冲突（MySQL 1062）→ 400 数据已存在，请勿重复提交。
func IsDuplicateKey(err error) bool {
	n, _, ok := mysqlError(err)
	return ok && n == 1062
}

// IsDataTooLong 字段超长（MySQL 1406 Data too long）→ 400 提交的内容超出长度限制，请缩短后重试。
func IsDataTooLong(err error) bool {
	n, _, ok := mysqlError(err)
	return ok && n == 1406
}

// IsIntegrityViolation 其他完整性约束失败（非空、外键、CHECK 等）→ 400 提交的数据不符合约束…
func IsIntegrityViolation(err error) bool {
	n, state, ok := mysqlError(err)
	if !ok {
		return false
	}
	if n == 1062 || n == 1406 {
		return false // 上面两类单独映射
	}
	switch n {
	case 1048, 1451, 1452, 3819:
		return true
	}
	return strings.HasPrefix(state, "23")
}
