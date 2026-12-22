// Package store 提供 MySQL/Redis 连接、事务助手与存储错误分类。
package store

import (
	"net"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/platform/config"
)

// BuildDSN 生成 go-sql-driver/mysql 的 DSN。
//
// 两个必须保留的参数：
//   - parseTime=true、loc=Asia/Shanghai：DATETIME 按本地时间解析；
//   - clientFoundRows=true：让 RowsAffected 返回匹配行数而不是实际改变行数，
//     与 JDBC 默认口径一致，否则"条件更新必须影响 1 行"的判断会在值未变化时误判。
func BuildDSN(cfg config.DBConfig) string {
	mc := mysql.NewConfig()
	mc.User = cfg.Username
	mc.Passwd = cfg.Password
	mc.Net = "tcp"
	mc.Addr = net.JoinHostPort(cfg.Host, cfg.Port)
	mc.DBName = cfg.Name
	mc.ParseTime = true
	mc.ClientFoundRows = true
	mc.Collation = "utf8mb4_general_ci"
	mc.Loc = shanghai()
	mc.Timeout = 5 * time.Second
	return mc.FormatDSN()
}

// BuildMigrationDSN 在 BuildDSN 基础上开启 multiStatements，供数据库迁移整段执行多条 SQL
// （仅 cmd/migrate 使用；应用运行期连接不开启该选项，保持单语句执行语义）。
func BuildMigrationDSN(cfg config.DBConfig) (string, error) {
	mc, err := mysql.ParseDSN(BuildDSN(cfg))
	if err != nil {
		return "", err
	}
	mc.MultiStatements = true
	return mc.FormatDSN(), nil
}

func shanghai() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("Asia/Shanghai", 8*3600)
	}
	return loc
}

// OpenDB 打开连接池但不主动 Ping，由调用方决定何时探活。
func OpenDB(cfg config.DBConfig) (*sqlx.DB, error) {
	db, err := sqlx.Open("mysql", BuildDSN(cfg))
	if err != nil {
		return nil, err
	}
	// 起点值：连接池上限与 MySQL max_connections 同量级，后续按压测结果调整。
	db.SetMaxOpenConns(50)
	db.SetMaxIdleConns(50)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)
	return db, nil
}
