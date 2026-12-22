package migrate

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/testsupport"
	"car-rental-go/backend/migrations"
)

func TestSanitizeSQL(t *testing.T) {
	raw := "CREATE DATABASE IF NOT EXISTS car_rental\n  DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci;\n" +
		"USE car_rental;\nSET NAMES utf8mb4;\nCREATE TABLE t (id INT);\n"
	out := SanitizeSQL(raw)
	if strings.Contains(out, "CREATE DATABASE") {
		t.Fatalf("CREATE DATABASE not removed: %q", out)
	}
	if strings.Contains(out, "USE car_rental") {
		t.Fatalf("USE not removed: %q", out)
	}
	if !strings.Contains(out, "SET NAMES utf8mb4;") || !strings.Contains(out, "CREATE TABLE t (id INT);") {
		t.Fatalf("valid statements removed: %q", out)
	}
}

func TestBaselineSanitizeKeepsSchemaAndSeed(t *testing.T) {
	items, err := migrations.Load()
	if err != nil {
		t.Fatal(err)
	}
	out := SanitizeSQL(items[0].SQL)
	for _, want := range []string{"CREATE TABLE sys_user", "CREATE TABLE rental_order", "INSERT INTO sys_user"} {
		if !strings.Contains(out, want) {
			t.Fatalf("sanitized baseline missing %q", want)
		}
	}
	if strings.Contains(out, "CREATE DATABASE") || strings.Contains(out, "USE car_rental;") {
		t.Fatal("sanitized baseline still contains database switching statements")
	}
}

// TestApplyAdoptsExistingDatabase 验证旧库（已有完整表结构但没有 schema_migrations）
// 只登记基线版本、不重新执行基线（否则 DROP TABLE 会清空数据），且重复执行幂等。
func TestApplyAdoptsExistingDatabase(t *testing.T) {
	testsupport.OpenMySQL(t, "../../../../sql/schema.sql")

	rawDSN := strings.TrimSpace(os.Getenv("CR_TEST_MYSQL_DSN"))
	cfg, err := mysql.ParseDSN(rawDSN)
	if err != nil {
		t.Fatalf("parse test dsn: %v", err)
	}
	cfg.MultiStatements = true
	cfg.ParseTime = true
	cfg.ClientFoundRows = true
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		cfg.Loc = loc
	}
	db, err := sqlx.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatalf("open multiStatements db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	t.Cleanup(func() { _, _ = db.Exec("DROP TABLE IF EXISTS schema_migrations") })
	if _, err := db.Exec("DROP TABLE IF EXISTS schema_migrations"); err != nil {
		t.Fatalf("clean schema_migrations: %v", err)
	}

	var usersBefore int
	if err := db.Get(&usersBefore, "SELECT COUNT(*) FROM sys_user"); err != nil {
		t.Fatalf("count sys_user: %v", err)
	}
	if usersBefore == 0 {
		t.Fatal("expected seeded sys_user rows in test db")
	}

	items, err := migrations.Load()
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	if err := Apply(ctx, db, cfg.DBName, items, logger); err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	if err := Apply(ctx, db, cfg.DBName, items, logger); err != nil {
		t.Fatalf("second Apply should be idempotent: %v", err)
	}

	var versions []int64
	if err := db.Select(&versions, "SELECT version FROM schema_migrations ORDER BY version"); err != nil {
		t.Fatalf("read schema_migrations: %v", err)
	}
	if len(versions) != 1 || versions[0] != 1 {
		t.Fatalf("schema_migrations versions = %v, want [1]", versions)
	}
	var usersAfter int
	if err := db.Get(&usersAfter, "SELECT COUNT(*) FROM sys_user"); err != nil {
		t.Fatalf("count sys_user after: %v", err)
	}
	if usersAfter != usersBefore {
		t.Fatalf("existing tables were rebuilt: users before=%d after=%d", usersBefore, usersAfter)
	}
}
