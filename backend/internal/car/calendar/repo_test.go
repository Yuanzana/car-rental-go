package calendar

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/order/domain/daterange"
	"car-rental-go/backend/internal/platform/store"
	"car-rental-go/backend/internal/testsupport"
)

func makeDays(t *testing.T, start string, n int) []daterange.Date {
	t.Helper()
	d, err := daterange.Parse(start)
	if err != nil {
		t.Fatal(err)
	}
	days := make([]daterange.Date, 0, n)
	for i := 0; i < n; i++ {
		days = append(days, d.AddDays(i))
	}
	return days
}

func cleanupCalendar(t *testing.T, db *sqlx.DB, carID int64) {
	t.Helper()
	if _, err := db.Exec("DELETE FROM car_calendar WHERE car_id = ?", carID); err != nil {
		t.Fatalf("cleanup car_calendar: %v", err)
	}
	t.Cleanup(func() { _, _ = db.Exec("DELETE FROM car_calendar WHERE car_id = ?", carID) })
}

func TestCalendarRepo_Lifecycle(t *testing.T) {
	db := testsupport.OpenMySQL(t, "../../../../sql/schema.sql")
	repo := NewRepo(db)
	ctx := context.Background()
	const carID = int64(990001)
	cleanupCalendar(t, db, carID)
	days := makeDays(t, "2031-01-10", 3)

	// 缺行补齐
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		affected, err := repo.InsertMissing(ctx, tx, carID, days)
		if err != nil {
			return err
		}
		if affected != 3 {
			t.Errorf("InsertMissing affected = %d, want 3", affected)
		}
		affected, err = repo.InsertMissing(ctx, tx, carID, days)
		if err != nil {
			return err
		}
		if affected != 0 {
			t.Errorf("second InsertMissing affected = %d, want 0", affected)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.Range(ctx, carID, days[0], days[2])
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	for i, row := range rows {
		if row.Status != StatusFree || row.OrderID != nil || row.Price != nil || !row.BizDate.Equal(days[i]) {
			t.Errorf("row[%d] = %+v", i, row)
		}
	}

	// 组合占位：先把 3 天锁定并写入订单号
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		affected, err := repo.Occupy(ctx, tx, carID, 7001, days)
		if err != nil {
			return err
		}
		if affected != 3 {
			t.Errorf("Occupy affected = %d, want 3", affected)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rows, _ = repo.Range(ctx, carID, days[0], days[2])
	for i, row := range rows {
		if row.Status != StatusLocked || row.OrderID == nil || *row.OrderID != 7001 {
			t.Errorf("locked row[%d] = %+v", i, row)
		}
	}

	// 同一段日期再次占位：影响行数为 0，不覆盖已有订单
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		affected, err := repo.Occupy(ctx, tx, carID, 7002, days)
		if err != nil {
			return err
		}
		if affected != 0 {
			t.Errorf("second Occupy affected = %d, want 0", affected)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rows, _ = repo.Range(ctx, carID, days[0], days[2])
	for i, row := range rows {
		if row.OrderID == nil || *row.OrderID != 7001 || row.Status != StatusLocked {
			t.Errorf("after second occupy row[%d] = %+v", i, row)
		}
	}

	// 支付成功：锁定 → 已租
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		affected, err := repo.ConfirmRented(ctx, tx, 7001)
		if err != nil {
			return err
		}
		if affected != 3 {
			t.Errorf("ConfirmRented affected = %d, want 3", affected)
		}
		affected, err = repo.ConfirmRented(ctx, tx, 7001)
		if err != nil {
			return err
		}
		if affected != 0 {
			t.Errorf("second ConfirmRented affected = %d, want 0", affected)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rows, _ = repo.Range(ctx, carID, days[0], days[2])
	for i, row := range rows {
		if row.Status != StatusRented || row.OrderID == nil || *row.OrderID != 7001 {
			t.Errorf("rented row[%d] = %+v", i, row)
		}
	}

	// 释放：该订单占用的全部日期回到可租（不区分锁定/已租）
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		affected, err := repo.Release(ctx, tx, 7001)
		if err != nil {
			return err
		}
		if affected != 3 {
			t.Errorf("Release affected = %d, want 3", affected)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rows, _ = repo.Range(ctx, carID, days[0], days[2])
	for i, row := range rows {
		if row.Status != StatusFree || row.OrderID != nil {
			t.Errorf("released row[%d] = %+v", i, row)
		}
	}
}

func TestRelease_FutureOnly(t *testing.T) {
	db := testsupport.OpenMySQL(t, "../../../../sql/schema.sql")
	repo := NewRepo(db)
	ctx := context.Background()
	const carID = int64(990002)
	cleanupCalendar(t, db, carID)

	var todayStr string
	if err := db.GetContext(ctx, &todayStr, "SELECT DATE_FORMAT(CURDATE(), '%Y-%m-%d')"); err != nil {
		t.Fatalf("read CURDATE(): %v", err)
	}
	today, err := daterange.Parse(todayStr)
	if err != nil {
		t.Fatal(err)
	}
	days := []daterange.Date{today.AddDays(-1), today, today.AddDays(1), today.AddDays(2)}
	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		if affected, err := repo.Occupy(ctx, tx, carID, 7003, days); err != nil || affected != 4 {
			t.Fatalf("Occupy affected=%d err=%v", affected, err)
		}
		if affected, err := repo.ConfirmRented(ctx, tx, 7003); err != nil || affected != 4 {
			t.Fatalf("ConfirmRented affected=%d err=%v", affected, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := store.Tx(ctx, db, func(tx *sqlx.Tx) error {
		affected, err := repo.ReleaseFuture(ctx, tx, 7003)
		if err != nil {
			return err
		}
		if affected != 3 {
			t.Errorf("ReleaseFuture affected = %d, want 3 (today and future only)", affected)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	rows, err := repo.Range(ctx, carID, days[0], days[3])
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4", len(rows))
	}
	// 昨天保持已租并仍归属订单
	if rows[0].Status != StatusRented || rows[0].OrderID == nil || *rows[0].OrderID != 7003 {
		t.Errorf("yesterday row = %+v, want rented by 7003", rows[0])
	}
	for i := 1; i < 4; i++ {
		if rows[i].Status != StatusFree || rows[i].OrderID != nil {
			t.Errorf("today/future row[%d] = %+v, want free", i, rows[i])
		}
	}
}

func TestCalendarRepo_RangeTxAndPrice(t *testing.T) {
	db := testsupport.OpenMySQL(t, "../../../../sql/schema.sql")
	repo := NewRepo(db)
	ctx := context.Background()
	const carID = int64(990003)
	cleanupCalendar(t, db, carID)
	days := makeDays(t, "2031-02-01", 3)

	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := repo.InsertMissing(ctx, tx, carID, days); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE car_calendar SET status = 2, price = 99.50 WHERE car_id = ? AND biz_date = ?`, carID, days[1].String()); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.RangeTx(ctx, tx, carID, days[0], days[1])
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || !rows[0].BizDate.Equal(days[0]) || !rows[1].BizDate.Equal(days[1]) {
		t.Fatalf("range tx rows = %+v", rows)
	}
	if rows[0].Status != StatusFree || rows[0].Price != nil {
		t.Errorf("row[0] = %+v", rows[0])
	}
	if rows[1].Status != StatusLocked || rows[1].Price == nil || rows[1].Price.StringFixed(2) != "99.50" {
		t.Errorf("row[1] = %+v", rows[1])
	}
}

func TestOccupy_Concurrent(t *testing.T) {
	db := testsupport.OpenMySQL(t, "../../../../sql/schema.sql")
	repo := NewRepo(db)
	ctx := context.Background()
	const carID = int64(990004)
	cleanupCalendar(t, db, carID)
	days := makeDays(t, "2031-03-01", 5)

	const workers = 6
	var success atomic.Int64
	var affectedMismatch atomic.Int64
	var errCount atomic.Int64
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		orderID := int64(8001 + i)
		go func() {
			defer wg.Done()
			<-start
			tx, err := db.BeginTxx(ctx, nil)
			if err != nil {
				errCount.Add(1)
				return
			}
			affected, err := repo.Occupy(ctx, tx, carID, orderID, days)
			if err != nil {
				_ = tx.Rollback()
				errCount.Add(1)
				return
			}
			if affected != int64(len(days)) {
				affectedMismatch.Add(1)
				_ = tx.Rollback()
				return
			}
			if err := tx.Commit(); err != nil {
				errCount.Add(1)
				return
			}
			success.Add(1)
		}()
	}
	close(start)
	wg.Wait()

	if got := success.Load(); got != 1 {
		t.Fatalf("successful occupies = %d, want exactly 1 (mismatch=%d err=%d)", got, affectedMismatch.Load(), errCount.Load())
	}
	rows, err := repo.Range(ctx, carID, days[0], days[len(days)-1])
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(days) {
		t.Fatalf("rows = %d, want %d", len(rows), len(days))
	}
	var winner *int64
	for _, row := range rows {
		if row.Status != StatusLocked || row.OrderID == nil {
			t.Fatalf("row not locked by a single order: %+v", row)
		}
		if winner == nil {
			winner = row.OrderID
		} else if *winner != *row.OrderID {
			t.Fatalf("rows locked by different orders: %d vs %d", *winner, *row.OrderID)
		}
		if *row.OrderID < 8001 || *row.OrderID > 8006 {
			t.Fatalf("unexpected order id %d", *row.OrderID)
		}
	}
}
