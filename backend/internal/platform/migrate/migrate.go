// Package migrate 执行数据库结构迁移并维护 schema_migrations 版本表。
//
// 约定：
//   - 迁移脚本按版本号升序执行，已在 schema_migrations 中的版本跳过；
//   - 没有迁移记录但已存在核心业务表（sys_user 与 rental_order）的旧库，
//     视为已经通过基线初始化，只登记基线版本而不重新执行（避免基线里的 DROP TABLE 破坏数据）；
//   - 使用 MySQL 命名锁串行化多实例同时启动时的迁移。
package migrate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"

	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/migrations"
)

const (
	migrationsTable = `CREATE TABLE IF NOT EXISTS schema_migrations (
  version    BIGINT       NOT NULL,
  name       VARCHAR(255) NOT NULL,
  applied_at DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (version)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='数据库迁移版本记录'`
	migrationLockName = "car_rental_go_schema_migrate"
	migrationLockWait = 60
	adoptBaselineVer  = int64(1)
)

var (
	createDBPattern = regexp.MustCompile(`(?im)^[ \t]*CREATE\s+DATABASE\b[^;]*;[ \t]*\r?\n?`)
	usePattern      = regexp.MustCompile(`(?im)^[ \t]*USE\s+[^;]+;[ \t]*\r?\n?`)
)

// SanitizeSQL 去掉脚本中的 CREATE DATABASE / USE 语句：迁移连接已选定目标库，
// 脚本自带的 USE car_rental 会把连接切到错误库（例如测试库或自定义 DB_NAME）。
func SanitizeSQL(sqlText string) string {
	out := createDBPattern.ReplaceAllString(sqlText, "")
	out = usePattern.ReplaceAllString(out, "")
	return out
}

// Apply 执行所有未应用的迁移。db 必须是以目标数据库为默认库、且开启 multiStatements 的连接。
func Apply(ctx context.Context, db *sqlx.DB, dbName string, items []migrations.Migration, log *slog.Logger) error {
	if db == nil {
		return errors.New("migrate: 数据库连接为空")
	}
	if log == nil {
		log = slog.Default()
	}
	if strings.TrimSpace(dbName) == "" {
		return errors.New("migrate: 数据库名为空")
	}
	sorted := append([]migrations.Migration(nil), items...)
	if len(sorted) == 0 {
		return errors.New("migrate: 没有可执行的迁移脚本")
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Version < sorted[j].Version })
	for i, m := range sorted {
		if m.Version <= 0 {
			return fmt.Errorf("migrate: 迁移版本号无效: %d", m.Version)
		}
		if i > 0 && sorted[i-1].Version == m.Version {
			return fmt.Errorf("migrate: 迁移版本号重复: %d", m.Version)
		}
	}

	conn, err := db.Connx(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	var got int
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, ?)", migrationLockName, migrationLockWait).Scan(&got); err != nil {
		return fmt.Errorf("获取数据库迁移锁失败: %w", err)
	}
	if got != 1 {
		return errors.New("等待数据库迁移锁超时，请稍后重试")
	}
	defer func() {
		// 命名锁绑定在连接上，释放后连接归还连接池前必须清理；失败不影响迁移结果。
		_ = conn.QueryRowContext(context.Background(), "SELECT RELEASE_LOCK(?)", migrationLockName).Scan(&got)
	}()

	if _, err := conn.ExecContext(ctx, migrationsTable); err != nil {
		return fmt.Errorf("创建 schema_migrations 表失败: %w", err)
	}

	applied, err := appliedVersions(ctx, conn)
	if err != nil {
		return err
	}

	if len(applied) == 0 {
		exists, err := tableExists(ctx, conn, dbName, "sys_user")
		if err != nil {
			return err
		}
		if exists {
			orderExists, err := tableExists(ctx, conn, dbName, "rental_order")
			if err != nil {
				return err
			}
			if orderExists && sorted[0].Version == adoptBaselineVer {
				baseline := sorted[0]
				if _, err := conn.ExecContext(ctx,
					`INSERT INTO schema_migrations(version, name) VALUES(?, ?)`,
					baseline.Version, baseline.Name,
				); err != nil {
					return fmt.Errorf("登记基线迁移版本失败: %w", err)
				}
				applied[baseline.Version] = true
				log.Info("检测到已初始化数据库，跳过基线重建并登记迁移版本",
					"version", baseline.Version, "name", baseline.Name)
			}
		}
	}

	for _, m := range sorted {
		if applied[m.Version] {
			continue
		}
		sqlText := SanitizeSQL(m.SQL)
		if strings.TrimSpace(sqlText) == "" {
			return fmt.Errorf("迁移 %d (%s) 内容为空", m.Version, m.Name)
		}
		if _, err := conn.ExecContext(ctx, sqlText); err != nil {
			return fmt.Errorf("执行迁移 %d (%s) 失败: %w", m.Version, m.Name, err)
		}
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO schema_migrations(version, name) VALUES(?, ?)`, m.Version, m.Name,
		); err != nil {
			return fmt.Errorf("记录迁移 %d 失败: %w", m.Version, err)
		}
		log.Info("数据库迁移已应用", "version", m.Version, "name", m.Name)
	}
	return nil
}

func appliedVersions(ctx context.Context, conn *sqlx.Conn) (map[int64]bool, error) {
	rows, err := conn.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("读取 schema_migrations 失败: %w", err)
	}
	defer rows.Close()
	applied := make(map[int64]bool)
	for rows.Next() {
		var version int64
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("解析 schema_migrations 失败: %w", err)
		}
		applied[version] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return applied, nil
}

func tableExists(ctx context.Context, conn *sqlx.Conn, dbName, table string) (bool, error) {
	var count int
	if err := conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = ? AND table_name = ?`,
		dbName, table,
	).Scan(&count); err != nil {
		return false, fmt.Errorf("检查表 %s 是否存在失败: %w", table, err)
	}
	return count > 0, nil
}
