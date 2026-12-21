// Package testsupport 提供集成测试用的 MySQL 测试库辅助。
//
// 用法：db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
// 从环境变量 CR_TEST_MYSQL_DSN 打开测试库（未设置时 t.Skip）；首次打开时把 schema.sql 载入该库；
// 每个测试持有 MySQL 命名锁直到测试结束，使 `go test ./...` 并行运行的多个包不会同时改同一个测试库。
package testsupport

import (
	"context"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
)

const schemaLockName = "car_rental_go_test_schema"

var (
	schemaOnce sync.Once
	schemaErr  error
)

// OpenMySQL 打开测试库并保证 schema 已装载；返回的 *sqlx.DB 在测试结束时自动关闭。
func OpenMySQL(t *testing.T, schemaPath string) *sqlx.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("CR_TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("CR_TEST_MYSQL_DSN 未设置，跳过 MySQL 集成测试")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("parse CR_TEST_MYSQL_DSN: %v", err)
	}
	if cfg.DBName == "" {
		t.Fatalf("CR_TEST_MYSQL_DSN 必须包含数据库名")
	}
	cfg.ParseTime = true
	cfg.ClientFoundRows = true
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		cfg.Loc = loc
	}
	db, err := sqlx.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	ctx := context.Background()
	if err := db.Ping(); err != nil {
		_ = db.Close()
		t.Fatalf("ping test db: %v", err)
	}

	// 跨测试包的 MySQL 命名锁：同一时刻只有一个测试在操作这份测试库。
	lockConn, err := db.Connx(ctx)
	if err != nil {
		_ = db.Close()
		t.Fatalf("open lock connection: %v", err)
	}
	var got int
	if err := lockConn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 180)", schemaLockName).Scan(&got); err != nil || got != 1 {
		_ = lockConn.Close()
		_ = db.Close()
		t.Fatalf("acquire test db lock: got=%d err=%v", got, err)
	}
	// t.Cleanup 按注册逆序执行：先释放锁并关闭锁连接，再关闭连接池。
	t.Cleanup(func() { _ = db.Close() })
	t.Cleanup(func() {
		_, _ = lockConn.ExecContext(context.Background(), "SELECT RELEASE_LOCK(?)", schemaLockName)
		_ = lockConn.Close()
	})

	schemaOnce.Do(func() {
		schemaErr = loadSchema(cfg, schemaPath)
	})
	if schemaErr != nil {
		t.Fatalf("load schema into test db: %v", schemaErr)
	}
	return db
}

// loadSchema 把 sql/schema.sql 载入测试库：去掉 CREATE DATABASE，改写 USE 语句，开启 multiStatements 整段执行。
func loadSchema(cfg *mysql.Config, schemaPath string) error {
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		return err
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	createDB := regexp.MustCompile(`(?s)CREATE DATABASE IF NOT EXISTS car_rental\s+DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci;`)
	text = createDB.ReplaceAllString(text, "")
	text = strings.Replace(text, "USE car_rental;", "USE `"+cfg.DBName+"`;", 1)

	loadCfg := cfg.Clone()
	loadCfg.MultiStatements = true
	loader, err := sqlx.Open("mysql", loadCfg.FormatDSN())
	if err != nil {
		return err
	}
	defer loader.Close()
	_, err = loader.Exec(text)
	return err
}
