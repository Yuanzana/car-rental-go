package job

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"car-rental-go/backend/internal/testsupport"
)

func TestIntegrityCheckDetectsOrphansAndQueriesAreValid(t *testing.T) {
	db := testsupport.OpenMySQL(t, "../../../sql/schema.sql")
	ctx := context.Background()
	job := NewIntegrityCheckJob(db, slog.New(slog.NewTextHandler(io.Discard, nil)))

	// 所有引用关系 SQL 都必须可执行（返回 nil error），再注入一条孤儿收藏验证可被检出。
	findings, err := job.Check(ctx)
	if err != nil {
		t.Fatalf("integrity queries failed: %v", err)
	}
	_ = findings

	const orphanUser = int64(999999901)
	const orphanCar = int64(999999902)
	if _, err := db.Exec(
		`INSERT INTO favorite(user_id, car_id) VALUES(?, ?)`, orphanUser, orphanCar,
	); err != nil {
		t.Fatalf("insert orphan favorite: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM favorite WHERE user_id = ? AND car_id = ?`, orphanUser, orphanCar)
	})

	findings, err = job.Check(ctx)
	if err != nil {
		t.Fatalf("integrity check after insert: %v", err)
	}
	foundUser, foundCar := false, false
	for _, f := range findings {
		switch f.Relation {
		case "favorite.user_id -> sys_user.id":
			foundUser = f.Orphans >= 1
		case "favorite.car_id -> car.id":
			foundCar = f.Orphans >= 1
		}
	}
	if !foundUser || !foundCar {
		t.Fatalf("orphan favorite not detected: %+v", findings)
	}

	// Run 只记录日志，不删除孤儿数据。
	job.Run(ctx)
	var count int
	if err := db.Get(&count, `SELECT COUNT(*) FROM favorite WHERE user_id = ? AND car_id = ?`, orphanUser, orphanCar); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("integrity job must be read-only, favorite count=%d", count)
	}
}
