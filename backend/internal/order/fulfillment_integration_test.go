package order

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

func detailAsParsed(t *testing.T, d *OrderDetail) createdDetail {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal detail: %v", err)
	}
	return parseDetail(t, b)
}

func createAndPayForFulfillment(t *testing.T, r *gin.Engine, db interface{}, tok, keyPrefix string, start, end time.Time) createdDetail {
	t.Helper()
	_, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok,
		createBody(9101, start, end, ptr64(9101), nil, nil), "", keyPrefix+"-create-01")
	if env.Code != 0 {
		t.Fatalf("create %s: %s", keyPrefix, raw)
	}
	d := parseDetail(t, env.Data)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+d.OrderNo+"/pay", tok, `{"payType":1}`, "", keyPrefix+"-pay-01")
	if env.Code != 0 {
		t.Fatalf("pay %s: %s", keyPrefix, raw)
	}
	return parseDetail(t, env.Data)
}

func TestOrderFulfillment_PickupAndCompleteReturn(t *testing.T) {
	db, r, svc, jwt := setupOrderIntegration(t)
	tok := orderToken(t, jwt, 9101)
	start := futureAt(40, 10)
	end := start.AddDate(0, 0, 3)
	if _, err := db.Exec(`INSERT INTO wallet(user_id, balance, frozen) VALUES (9101, 10000.00, 0.00)`); err != nil {
		t.Fatal(err)
	}
	d := createAndPayForFulfillment(t, r, db, tok, "ful1", start, end)
	orderID := queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, d.OrderNo)

	// 取车校验
	badMileage := -1
	okMileage := 21088
	energy := 80
	if _, err := svc.Pickup(context.Background(), 9101, d.OrderNo, nil, &energy); err == nil || err.Error() != "请登记取车里程（km）" {
		t.Fatalf("pickup nil mileage err=%v", err)
	}
	if _, err := svc.Pickup(context.Background(), 9101, d.OrderNo, &badMileage, &energy); err == nil || err.Error() != "取车里程不能为负数" {
		t.Fatalf("pickup negative mileage err=%v", err)
	}
	if _, err := svc.Pickup(context.Background(), 9101, d.OrderNo, &okMileage, nil); err == nil || err.Error() != "请登记取车油/电量" {
		t.Fatalf("pickup nil energy err=%v", err)
	}
	// 未入驻车商 / 未审核车商
	if _, err := svc.Pickup(context.Background(), 9105, d.OrderNo, &okMileage, &energy); err == nil || err.Error() != "当前账号尚未入驻车商" {
		t.Fatalf("pickup no merchant err=%v", err)
	}
	_, _ = db.Exec(`UPDATE merchant SET audit_status = 0 WHERE id = 9101`)
	if _, err := svc.Pickup(context.Background(), 9101, d.OrderNo, &okMileage, &energy); err == nil || err.Error() != "车商资质尚未通过审核" {
		t.Fatalf("pickup unapproved merchant err=%v", err)
	}
	_, _ = db.Exec(`UPDATE merchant SET audit_status = 1 WHERE id = 9101`)
	_, _ = db.Exec(`UPDATE merchant SET user_id = 9102 WHERE id = 9101`)
	if _, err := svc.Pickup(context.Background(), 9101, d.OrderNo, &okMileage, &energy); err == nil || err.Error() != "当前账号尚未入驻车商" {
		t.Fatalf("pickup after reassign err=%v", err)
	}
	_, _ = db.Exec(`UPDATE merchant SET user_id = 9101 WHERE id = 9101`)

	// 正常取车
	detail, err := svc.Pickup(context.Background(), 9101, d.OrderNo, &okMileage, &energy)
	if err != nil {
		t.Fatalf("pickup: %v", err)
	}
	if detail.Status != 30 || detail.StatusLabel != "租用中" || detail.PickupMileage == nil || *detail.PickupMileage != 21088 ||
		detail.PickupEnergy == nil || *detail.PickupEnergy != 80 || detail.PickupTime == nil {
		t.Fatalf("pickup detail = %+v", detail)
	}
	if detail.Remark == nil || *detail.Remark != "取车里程：21088 km，油/电量：80%" {
		t.Fatalf("pickup remark = %v", detail.Remark)
	}
	if s := queryString(t, db, `SELECT CONCAT(status, '|', pickup_mileage, '|', pickup_energy) FROM rental_order WHERE id = ?`, orderID); s != "30|21088|80" {
		t.Fatalf("pickup db = %s", s)
	}
	// 重复取车状态机拒绝
	if _, err := svc.Pickup(context.Background(), 9101, d.OrderNo, &okMileage, &energy); err == nil || err.Error() != "订单状态不允许从 租用中 流转到 租用中" {
		t.Fatalf("pickup again err=%v", err)
	}

	// 构造可控的还车时间线：取车 2 天前，原定 1 天后还车（提前还车 1 整天），wallet 模拟已支付后的状态
	pickupAt := time.Now().In(shanghaiLoc).Add(-48 * time.Hour).Truncate(time.Second)
	orderStart := pickupAt
	orderEnd := pickupAt.AddDate(0, 0, 3)
	returnAt := pickupAt.Add(48 * time.Hour)
	_, _ = db.Exec(`UPDATE rental_order SET start_time=?, end_time=?, pickup_time=?, pickup_mileage=10000, pickup_energy=80,
		rent_days=3, rent_amount=1197.00, insurance_amount=150.00, one_way_fee=0, deposit_amount=3000.00, total_amount=1347.00,
		paid_amount=1347.00, status=30 WHERE id=?`, dtDB(orderStart), dtDB(orderEnd), dtDB(pickupAt), orderID)
	_, _ = db.Exec(`UPDATE wallet SET balance = 0.00, frozen = 3000.00 WHERE user_id = 9101`)
	_, _ = db.Exec(`DELETE FROM wallet_flow WHERE user_id = 9101`)
	_, _ = db.Exec(`DELETE FROM member_ledger WHERE user_id = 9101`)
	_, _ = db.Exec(`DELETE FROM user_member WHERE user_id = 9101`)

	retMileage := 21500
	retEnergy := 50
	clean := "CLEAN"
	opID := int64(9101)
	settledRaw, err := svc.CompleteReturn(context.Background(), d.OrderNo, &retMileage, &retEnergy, clean, false, &returnAt, &opID, "USER", nil, nil)
	if err != nil {
		t.Fatalf("complete return: %v", err)
	}
	settled := detailAsParsed(t, settledRaw)
	if settled.Status != 50 {
		t.Fatalf("settled status=%d", settled.Status)
	}
	m := settled.Map
	assertJSONNumber(t, m, "lateFee", "0.00")
	assertJSONNumber(t, m, "cleaningFee", "0.00")
	assertJSONNumber(t, m, "energyFee", "150.00")
	assertJSONNumber(t, m, "earlyRefund", "359.20")
	assertJSONNumber(t, m, "extraFee", "0.00")
	assertJSONNumber(t, m, "depositDeducted", "150.00")
	assertJSONNumber(t, m, "settledAmount", "1137.80")
	assertJSONNumber(t, m, "refundAmount", "3209.20")
	assertJSONNumber(t, m, "growthEarned", "1137")
	assertJSONNumber(t, m, "pointsEarned", "1137")
	if settled.MemberLevel != "NORMAL" {
		t.Fatalf("order member snapshot changed: %v", settled.MemberLevel)
	}
	if v, _ := m["settlementNote"].(string); !strings.Contains(v, "还车结算：超时费 ¥0.00、整备费 ¥0.00、油电差额 ¥150.00、车损费 ¥0.00；押金抵扣 ¥150.00，解冻 ¥2850.00，提前还车退 ¥359.20；还车油/电量 50%") {
		t.Fatalf("settlementNote = %q", v)
	}
	if s := queryString(t, db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9101`); s != "3209.20|0.00" {
		t.Fatalf("wallet after settlement = %s", s)
	}
	flows := make([]struct {
		Type   int     `db:"type"`
		Amount string  `db:"amount"`
		Remark *string `db:"remark"`
	}, 0)
	if err := db.Select(&flows, `SELECT type, amount, remark FROM wallet_flow WHERE user_id = 9101 ORDER BY id`); err != nil {
		t.Fatal(err)
	}
	if len(flows) != 3 {
		t.Fatalf("flows = %+v", flows)
	}
	if flows[0].Type != 6 || flows[0].Amount != "-150.00" || flows[0].Remark == nil || *flows[0].Remark != "押金抵扣超时/整备/能源费用 "+d.OrderNo {
		t.Fatalf("flow0 = %+v", flows[0])
	}
	if flows[1].Type != 5 || flows[1].Amount != "2850.00" || flows[1].Remark == nil || *flows[1].Remark != "还车结算解冻押金 "+d.OrderNo {
		t.Fatalf("flow1 = %+v", flows[1])
	}
	if flows[2].Type != 3 || flows[2].Amount != "359.20" || flows[2].Remark == nil || *flows[2].Remark != "提前还车退还未使用整日（1 天）租金及保险 "+d.OrderNo {
		t.Fatalf("flow2 = %+v", flows[2])
	}
	if s := queryString(t, db, `SELECT CONCAT(growth, '|', points, '|', level_code) FROM user_member WHERE user_id = 9101`); s != "1137|1137|SILVER" {
		t.Fatalf("member after award = %s", s)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM member_ledger WHERE user_id = 9101`); n != 2 {
		t.Fatalf("ledger rows = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car WHERE id = 9101 AND rent_count >= 1`); n != 1 {
		t.Fatalf("car rent_count not increased")
	}
	tl := settled.Map["timeline"].([]any)
	if len(tl) < 2 {
		t.Fatalf("timeline = %#v", tl)
	}
	last := tl[len(tl)-1].(map[string]any)
	prev := tl[len(tl)-2].(map[string]any)
	if prev["fromStatus"] != json.Number("30") || prev["toStatus"] != json.Number("40") || prev["reason"] != "还车验车" ||
		prev["operatorType"] != "USER" {
		t.Fatalf("return log = %#v", prev)
	}
	if last["fromStatus"] != json.Number("40") || last["toStatus"] != json.Number("50") || last["reason"] != "订单完成并结算" ||
		last["operatorType"] != "USER" {
		t.Fatalf("settle log = %#v", last)
	}
}

func TestOrderFulfillment_HoldReopenAndReviewSettlement(t *testing.T) {
	db, r, svc, jwt := setupOrderIntegration(t)
	tok := orderToken(t, jwt, 9101)
	start := futureAt(42, 10)
	end := start.AddDate(0, 0, 3)
	_, _ = db.Exec(`INSERT INTO wallet(user_id, balance, frozen) VALUES (9101, 10000.00, 0.00)`)
	d := createAndPayForFulfillment(t, r, db, tok, "ful2", start, end)
	orderID := queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, d.OrderNo)
	// 设置为租用中 + 可控时间
	pickupAt := time.Now().In(shanghaiLoc).Add(-48 * time.Hour).Truncate(time.Second)
	orderStart := pickupAt
	orderEnd := pickupAt.AddDate(0, 0, 3)
	_, _ = db.Exec(`UPDATE rental_order SET start_time=?, end_time=?, pickup_time=?, pickup_mileage=10000, pickup_energy=80,
		rent_days=3, rent_amount=1197.00, insurance_amount=150.00, one_way_fee=0, deposit_amount=3000.00, total_amount=1347.00,
		paid_amount=1347.00, status=30 WHERE id=?`, dtDB(orderStart), dtDB(orderEnd), dtDB(pickupAt), orderID)
	_, _ = db.Exec(`UPDATE wallet SET balance = 0.00, frozen = 3000.00 WHERE user_id = 9101`)
	_, _ = db.Exec(`DELETE FROM wallet_flow WHERE user_id = 9101`)

	retMileage := 12000
	remark := "右前保险杠划痕"
	heldRaw, err := svc.HoldReturnForReview(context.Background(), 9101, d.OrderNo, 777, &retMileage, &remark)
	if err != nil {
		t.Fatalf("hold return: %v", err)
	}
	held := detailAsParsed(t, heldRaw)
	if held.Status != 90 || held.Map["statusLabel"] != "异常" || held.Map["returnMileage"] != json.Number("12000") {
		t.Fatalf("held detail = %+v", held.Map)
	}
	if held.Map["remark"] != "还车检查单#777存在异常，待审核：右前保险杠划痕" {
		t.Fatalf("held remark = %v", held.Map["remark"])
	}
	tl := held.Map["timeline"].([]any)
	last := tl[len(tl)-1].(map[string]any)
	prev := tl[len(tl)-2].(map[string]any)
	if prev["fromStatus"] != json.Number("30") || prev["toStatus"] != json.Number("40") || prev["reason"] != "提交异常还车检查单" {
		t.Fatalf("hold log1 = %#v", prev)
	}
	if last["fromStatus"] != json.Number("40") || last["toStatus"] != json.Number("90") || last["reason"] != "还车检查异常待审核" {
		t.Fatalf("hold log2 = %#v", last)
	}
	// 非租用中再次挂起
	_, err = svc.HoldReturnForReview(context.Background(), 9101, d.OrderNo, 778, &retMileage, nil)
	if err == nil || err.Error() != "当前订单不在租用中，无法提交还车检查" {
		t.Fatalf("hold again err=%v", err)
	}

	// 驳回 → 回到租用中，清空 return_time/return_mileage
	opID := int64(9101)
	ok, err := svc.ReopenReturnForRecheck(context.Background(), orderID, &opID, "MERCHANT", "照片不清晰")
	if err != nil || !ok {
		t.Fatalf("reopen ok=%v err=%v", ok, err)
	}
	if s := queryString(t, db, `SELECT CONCAT(status, '|', IFNULL(return_time, 'NULL'), '|', IFNULL(return_mileage, 'NULL'), '|', remark) FROM rental_order WHERE id = ?`, orderID); s != "30|NULL|NULL|还车检查被驳回：照片不清晰" {
		t.Fatalf("reopened order = %s", s)
	}
	// 再次挂起后审核通过结算（有车损 + 脏污）
	held2Raw, err := svc.HoldReturnForReview(context.Background(), 9101, d.OrderNo, 779, &retMileage, nil)
	if err != nil {
		t.Fatalf("hold2 err=%v", err)
	}
	if held2 := detailAsParsed(t, held2Raw); held2.Status != 90 {
		t.Fatalf("hold2 status=%d", held2.Status)
	}
	// 将 return_time 设为可控值，便于精确断言提前还车退款
	returnAt := pickupAt.Add(48 * time.Hour)
	_, _ = db.Exec(`UPDATE rental_order SET return_time = ? WHERE id = ?`, dtDB(returnAt), orderID)
	retEnergy := 60
	clean := "DIRTY"
	damage := decimal.RequireFromString("300.00")
	settledRaw2, err := svc.CompleteReturn(context.Background(), d.OrderNo, &retMileage, &retEnergy, clean, true, nil, &opID, "MERCHANT", nil, &damage)
	if err != nil {
		t.Fatalf("settle abnormal: %v", err)
	}
	settled := detailAsParsed(t, settledRaw2)
	if settled.Status != 50 {
		t.Fatalf("settled status = %d", settled.Status)
	}
	m := settled.Map
	assertJSONNumber(t, m, "lateFee", "0.00")
	assertJSONNumber(t, m, "cleaningFee", "50.00")
	assertJSONNumber(t, m, "energyFee", "100.00")
	assertJSONNumber(t, m, "earlyRefund", "359.20")
	assertJSONNumber(t, m, "extraFee", "300.00")
	assertJSONNumber(t, m, "depositDeducted", "450.00")
	assertJSONNumber(t, m, "settledAmount", "1437.80")
	assertJSONNumber(t, m, "refundAmount", "2909.20")
	if v, _ := m["settlementNote"].(string); !strings.Contains(v, "；异常检查单车商审核通过") {
		t.Fatalf("note = %q", v)
	}
	tl = settled.Map["timeline"].([]any)
	last = tl[len(tl)-1].(map[string]any)
	if last["fromStatus"] != json.Number("90") || last["toStatus"] != json.Number("50") || last["operatorType"] != "MERCHANT" ||
		last["reason"] != "订单完成并结算" {
		t.Fatalf("abnormal settle log = %#v", last)
	}
	if ok, err := svc.ReopenReturnForRecheck(context.Background(), orderID, &opID, "MERCHANT", "x"); err != nil || ok {
		t.Fatalf("reopen completed order ok=%v err=%v", ok, err)
	}
	// 车损金额校验
	start2 := futureAt(46, 10)
	end2 := start2.AddDate(0, 0, 2)
	_, _ = db.Exec(`UPDATE wallet SET balance = 10000.00, frozen = 0.00 WHERE user_id = 9101`)
	d2 := createAndPayForFulfillment(t, r, db, tok, "ful2b", start2, end2)
	_, _ = db.Exec(`UPDATE rental_order SET status = 30 WHERE order_no = ?`, d2.OrderNo)
	orderID2 := queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, d2.OrderNo)
	_, _ = db.Exec(`INSERT INTO user_behavior(user_id, car_id, behavior, weight) VALUES (9999, 9999, 'x', 1)`)
	neg := decimal.RequireFromString("-1")
	tooMuch := decimal.RequireFromString("100000.01")
	tooPrecise := decimal.RequireFromString("10.123")
	for _, tc := range []struct {
		amount *decimal.Decimal
		want   string
	}{
		{&neg, "车损金额需在 0–100000 元之间"},
		{&tooMuch, "车损金额需在 0–100000 元之间"},
		{&tooPrecise, "车损金额最多保留两位小数"},
	} {
		_, err := svc.CompleteReturn(context.Background(), d2.OrderNo, &retMileage, &retEnergy, "CLEAN", true, nil, &opID, "MERCHANT", nil, tc.amount)
		if err == nil || err.Error() != tc.want {
			t.Fatalf("damage %s err=%v", tc.amount, err)
		}
	}
	if s := queryString(t, db, `SELECT status FROM rental_order WHERE id = ?`, orderID2); s != "30" {
		t.Fatalf("failed settlement changed status: %s", s)
	}
}

func TestOrderFulfillment_AdminRefund(t *testing.T) {
	db, r, svc, jwt := setupOrderIntegration(t)
	tok := orderToken(t, jwt, 9101)
	start := futureAt(50, 10)
	end := start.AddDate(0, 0, 3)
	_, _ = db.Exec(`INSERT INTO wallet(user_id, balance, frozen) VALUES (9101, 10000.00, 0.00)`)
	d := createAndPayForFulfillment(t, r, db, tok, "ful3", start, end)
	orderID := queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, d.OrderNo)
	_, _ = db.Exec(`INSERT INTO contract(contract_no, order_id, user_id, status, content) VALUES (?, ?, 9101, 1, '合同')`, "CT"+d.OrderNo, orderID)

	// 原因空白 → 平台退款
	detailRaw, err := svc.AdminRefund(context.Background(), d.OrderNo, "   ")
	if err != nil {
		t.Fatalf("admin refund: %v", err)
	}
	detail := detailAsParsed(t, detailRaw)
	if detail.Status != 80 || detail.Map["statusLabel"] != "已退款" || detail.CancelFee != "0.00" ||
		detail.RefundAmount != "1347.00" || detail.PaidAmount != "1347.00" {
		t.Fatalf("admin refund detail = %+v", detail)
	}
	m := detail.Map
	assertJSONString(t, m, "cancelReason", "平台退款")
	assertJSONNumber(t, m, "settledAmount", "0.00")
	assertJSONString(t, m, "settlementNote", "平台全额退款，租金全额退回并解冻押金")
	if s := queryString(t, db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9101`); s != "10000.00|0.00" {
		t.Fatalf("wallet after admin refund = %s", s)
	}
	flows := make([]struct {
		Type   int    `db:"type"`
		Amount string `db:"amount"`
		Remark string `db:"remark"`
	}, 0)
	if err := db.Select(&flows, `SELECT type, amount, remark FROM wallet_flow WHERE user_id = 9101 ORDER BY id DESC LIMIT 2`); err != nil {
		t.Fatal(err)
	}
	if len(flows) != 2 || flows[0].Type != 5 || flows[0].Amount != "3000.00" || flows[0].Remark != "退款解冻押金 "+d.OrderNo ||
		flows[1].Type != 3 || flows[1].Amount != "1347.00" || flows[1].Remark != "平台退款 "+d.OrderNo {
		t.Fatalf("admin refund flows = %+v", flows)
	}
	tl := detail.Map["timeline"].([]any)
	if len(tl) != 4 {
		t.Fatalf("admin refund timeline = %#v", tl)
	}
	if tl[2].(map[string]any)["operatorType"] != "ADMIN" || tl[2].(map[string]any)["reason"] != "平台退款" ||
		tl[3].(map[string]any)["operatorType"] != "SYSTEM" || tl[3].(map[string]any)["reason"] != "退款完成" {
		t.Fatalf("admin refund logs = %#v / %#v", tl[2], tl[3])
	}
	if s := queryString(t, db, `SELECT CONCAT(status, '|', void_reason) FROM contract WHERE order_id = ?`, orderID); !strings.HasPrefix(s, "2|平台取消订单，合同作废") {
		t.Fatalf("contract after admin refund = %s", s)
	}
	// 非待取车状态走状态机拒绝
	_, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok,
		createBody(9101, futureAt(55, 10), futureAt(56, 10), nil, nil, nil), "", "ful3-unpaid-01")
	if env.Code != 0 {
		t.Fatalf("create unpaid: %s", raw)
	}
	unpaid := parseDetail(t, env.Data)
	if _, err := svc.AdminRefund(context.Background(), unpaid.OrderNo, "x"); err == nil || err.Error() != "订单状态不允许从 待支付 流转到 退款中" {
		t.Fatalf("admin refund unpaid err=%v", err)
	}
	if _, err := svc.AdminRefund(context.Background(), "RO_NOPE", "x"); err == nil || err.Error() != "订单不存在" {
		t.Fatalf("admin refund missing err=%v", err)
	}
}
