package order

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func parseOrderTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02T15:04:05", s, shanghaiLoc)
	if err != nil {
		t.Fatalf("parse order time %q: %v", s, err)
	}
	return v
}

func TestOrderAPI_ChangeTimePaidFlow(t *testing.T) {
	db, r, _, jwt := setupOrderIntegration(t)
	tok := orderToken(t, jwt, 9101)
	start := futureAt(10, 10)
	end := start.AddDate(0, 0, 3)

	_, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok,
		createBody(9101, start, end, ptr64(9101), nil, nil), "", "ct-create-key-01")
	if env.Code != 0 {
		t.Fatalf("create: %s", raw)
	}
	d := parseDetail(t, env.Data)
	orderNo := d.OrderNo
	orderID := queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, orderNo)
	_, _ = db.Exec(`INSERT INTO wallet(user_id, balance, frozen) VALUES (9101, 10000.00, 0.00)`)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/pay", tok, `{"payType":1}`, "", "ct-pay-key-0001")
	if env.Code != 0 {
		t.Fatalf("pay: %s", raw)
	}
	if _, err := db.Exec(`INSERT INTO contract(contract_no, order_id, user_id, status, content)
		VALUES (?, ?, 9101, 1, '合同')`, "CT"+orderNo, orderID); err != nil {
		t.Fatal(err)
	}

	// 无变化：不同 key 但起止与当前一致
	code, raw, env := doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(start), dtText(end)), "", "ct-same-key-001")
	if code != 200 || env.Code != 0 {
		t.Fatalf("change unchanged: %d %s", code, raw)
	}
	unchanged := parseDetail(t, env.Data)
	if unchanged.Map["idempotentReplay"] != false || unchanged.Map["unchanged"] != true ||
		unchanged.Status != 20 || unchanged.TotalAmount != "1347.00" || unchanged.StartTime != dtText(start) {
		t.Fatalf("unchanged detail = %+v", unchanged.Map)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_status_log WHERE order_id = ?`, orderID); n != 2 {
		t.Fatalf("unchanged logged timeline: %d", n)
	}
	if s := queryString(t, db, `SELECT status FROM contract WHERE order_id = ?`, orderID); s != "1" {
		t.Fatalf("unchanged voided contract: %s", s)
	}
	// 重放该无变化操作：idempotentReplay=true 且不再有 unchanged 标记
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(start), dtText(end)), "", "ct-same-key-001")
	if env.Code != 0 {
		t.Fatalf("unchanged replay: %s", raw)
	}
	ur := parseDetail(t, env.Data)
	if ur.Map["idempotentReplay"] != true {
		t.Fatalf("unchanged replay flags = %+v", ur.Map)
	}
	assertAbsent(t, ur.Map, "unchanged")
	// 同 key 不同参数 409
	code, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(start.AddDate(0, 0, 1)), dtText(end)), "", "ct-same-key-001")
	if code != 409 || env.Code != 409 ||
		env.Msg != "Idempotency-Key 已用于不同的改期请求，请更换 Idempotency-Key 后重试" {
		t.Fatalf("change conflict: %d %s", code, raw)
	}

	// 窗口校验（状态 20 通过后校验窗口）
	now := time.Now().In(shanghaiLoc)
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(now.Add(-time.Hour)), dtText(now.Add(24*time.Hour))), "", "ct-bad-key-0001")
	if env.Code != 4001 || env.Msg != "取车时间不能早于当前时间" {
		t.Fatalf("change early: %s", raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(start), dtText(start)), "", "ct-bad-key-0002")
	if env.Code != 4001 || env.Msg != "还车时间必须晚于取车时间" {
		t.Fatalf("change same end: %s", raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(start), dtText(start.AddDate(0, 0, 91))), "", "ct-bad-key-0003")
	if env.Code != 4001 || env.Msg != "单次租期最长 90 天" {
		t.Fatalf("change too long: %s", raw)
	}

	// 已支付改期：缩期退差 449
	s1 := start.AddDate(0, 0, 1)
	e1 := s1.AddDate(0, 0, 2)
	code, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(s1), dtText(e1)), "", "ct-refund-key-01")
	if code != 200 || env.Code != 0 {
		t.Fatalf("change refund: %d %s", code, raw)
	}
	cd := parseDetail(t, env.Data)
	if cd.Status != 20 || cd.StartTime != dtText(s1) || cd.EndTime != dtText(e1) || cd.RentDays != 2 ||
		cd.RentAmount != "798.00" || cd.InsuranceAmount != "100.00" || cd.TotalAmount != "898.00" ||
		cd.PaidAmount != "898.00" || cd.ChangeFee != "0.00" || cd.Map["idempotentReplay"] != false {
		t.Fatalf("change refund detail = %+v raw=%s", cd, raw)
	}
	assertAbsent(t, cd.Map, "unchanged")
	tl := cd.Map["timeline"].([]any)
	if len(tl) != 3 {
		t.Fatalf("change refund timeline len = %d", len(tl))
	}
	last := tl[2].(map[string]any)
	if last["fromStatus"] != json.Number("20") || last["toStatus"] != json.Number("20") ||
		last["operatorType"] != "USER" || last["reason"] != "改期退差 ¥449.00；改期服务费 ¥0.00" {
		t.Fatalf("change refund timeline = %#v", last)
	}
	if s := queryString(t, db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9101`); s != "6102.00|3000.00" {
		t.Fatalf("wallet after change refund = %s", s)
	}
	if s := queryString(t, db, `SELECT CONCAT(type, '|', amount, '|', balance_after, '|', remark) FROM wallet_flow
		WHERE user_id = 9101 ORDER BY id DESC LIMIT 1`); s != "3|449.00|6102.00|订单改期退还差额 "+orderNo {
		t.Fatalf("refund flow = %s", s)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ? AND status = 2`, orderID); n != 2 {
		t.Fatalf("calendar rows after change = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE car_id = 9101 AND order_id IS NULL AND status = 0`); n < 1 {
		t.Fatalf("old calendar date not released")
	}
	if s := queryString(t, db, `SELECT CONCAT(status, '|', void_reason) FROM contract WHERE order_id = ?`, orderID); !strings.HasPrefix(s, "2|订单改期，租期或金额变更，原合同失效") {
		t.Fatalf("contract after change = %s", s)
	}
	if hash := queryString(t, db, `SELECT request_hash FROM order_idempotency WHERE order_id = ? AND op_type = 'CHANGE_TIME' AND request_id = 'ct-refund-key-01'`, orderID); hash != ChangeTimeHash(s1, e1) {
		t.Fatalf("change hash = %s", hash)
	}
	// 重放
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(s1), dtText(e1)), "", "ct-refund-key-01")
	if env.Code != 0 || parseDetail(t, env.Data).Map["idempotentReplay"] != true {
		t.Fatalf("change replay: %s", raw)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM wallet_flow WHERE user_id = 9101`); n != 3 {
		t.Fatalf("change replay added flow: %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM order_status_log WHERE order_id = ?`, orderID); n != 3 {
		t.Fatalf("change replay added log: %d", n)
	}

	// 已支付改期：扩期补差 449（两次改期累计 changeFee 从 0 起）
	s2 := start.AddDate(0, 0, 4)
	e2 := s2.AddDate(0, 0, 3)
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(s2), dtText(e2)), "", "ct-paid-key-0001")
	if env.Code != 0 {
		t.Fatalf("change back: %s", raw)
	}
	cd = parseDetail(t, env.Data)
	if cd.RentDays != 3 || cd.RentAmount != "1197.00" || cd.InsuranceAmount != "150.00" ||
		cd.TotalAmount != "1347.00" || cd.PaidAmount != "1347.00" || cd.ChangeFee != "0.00" {
		t.Fatalf("change back detail = %+v", cd)
	}
	tl = cd.Map["timeline"].([]any)
	last = tl[len(tl)-1].(map[string]any)
	if last["reason"] != "改期补差 ¥449.00；改期服务费 ¥0.00" {
		t.Fatalf("change back reason = %#v", last["reason"])
	}
	if s := queryString(t, db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9101`); s != "5653.00|3000.00" {
		t.Fatalf("wallet after change back = %s", s)
	}
	if s := queryString(t, db, `SELECT CONCAT(type, '|', amount, '|', remark) FROM wallet_flow
		WHERE user_id = 9101 ORDER BY id DESC LIMIT 1`); s != "2|-449.00|订单改期补差 "+orderNo {
		t.Fatalf("top-up flow = %s", s)
	}

	// 近 24 小时改期：10% 服务费；余额不足回滚后可同 key 重试
	nearStart := time.Now().In(shanghaiLoc).Add(12 * time.Hour).Truncate(time.Second)
	nearEnd := nearStart.AddDate(0, 0, 5)
	_, _ = db.Exec(`UPDATE wallet SET balance = 100.00, frozen = 3000.00 WHERE user_id = 9101`)
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(nearStart), dtText(nearEnd)), "", "ct-near-key-0001")
	if env.Code != 5001 || env.Msg != "余额不足，请先充值补足改期差额 ¥1097.50" {
		t.Fatalf("change insufficient: %s", raw)
	}
	if s := queryString(t, db, `SELECT CONCAT(start_time, '|', total_amount, '|', paid_amount, '|', change_fee) FROM rental_order WHERE id = ?`, orderID); s != dtDB(s2)+"|1347.00|1347.00|0.00" {
		t.Fatalf("order after failed change = %s", s)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ? AND status = 2`, orderID); n != 3 {
		t.Fatalf("calendar after failed change = %d", n)
	}
	if _, err := db.Exec(`UPDATE wallet SET balance = 5000.00 WHERE user_id = 9101`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO contract(contract_no, order_id, user_id, status, content)
		VALUES (?, ?, 9101, 0, '新合同')`, "CT2"+orderNo, orderID); err != nil {
		t.Fatal(err)
	}
	// 同 key 重试成功
	code, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(nearStart), dtText(nearEnd)), "", "ct-near-key-0001")
	if code != 200 || env.Code != 0 {
		t.Fatalf("change near success: %d %s", code, raw)
	}
	cd = parseDetail(t, env.Data)
	if cd.RentDays != 5 || cd.RentAmount != "1995.00" || cd.InsuranceAmount != "250.00" ||
		cd.TotalAmount != "2444.50" || cd.PaidAmount != "2444.50" || cd.ChangeFee != "199.50" ||
		cd.StartTime != dtText(nearStart) || cd.EndTime != dtText(nearEnd) {
		t.Fatalf("change near detail = %+v", cd)
	}
	tl = cd.Map["timeline"].([]any)
	last = tl[len(tl)-1].(map[string]any)
	if last["reason"] != "改期补差 ¥1097.50；改期服务费 ¥199.50" {
		t.Fatalf("change near reason = %#v", last["reason"])
	}
	if s := queryString(t, db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9101`); s != "3902.50|3000.00" {
		t.Fatalf("wallet after near change = %s", s)
	}
	if s := queryString(t, db, `SELECT CONCAT(status, '|', void_reason) FROM contract WHERE order_id = ? AND contract_no = ?`, orderID, "CT2"+orderNo); !strings.HasPrefix(s, "2|订单改期，租期或金额变更，原合同失效") {
		t.Fatalf("new contract after change = %s", s)
	}
	if oldContract := queryString(t, db, `SELECT CONCAT(status, '|', void_reason) FROM contract WHERE order_id = ? AND contract_no = ?`, orderID, "CT"+orderNo); !strings.HasPrefix(oldContract, "2|订单改期，租期或金额变更，原合同失效") {
		t.Fatalf("old contract changed again = %s", oldContract)
	}

	// 状态变为租用中后不可改期，但旧幂等键重放仍成功
	_, _ = db.Exec(`UPDATE rental_order SET status = 30 WHERE id = ?`, orderID)
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(s2), dtText(e2)), "", "ct-status30-key-1")
	if env.Code != 5001 || env.Msg != "仅待支付或待取车订单可改期" {
		t.Fatalf("change status30: %s", raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", tok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(s1), dtText(e1)), "", "ct-refund-key-01")
	if env.Code != 0 || parseDetail(t, env.Data).Map["idempotentReplay"] != true {
		t.Fatalf("change replay after state change: %s", raw)
	}
	// 他人订单不存在
	otherTok := orderToken(t, jwt, 9102)
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/change-time", otherTok,
		fmt.Sprintf(`{"startTime":"%s","endTime":"%s"}`, dtText(s1), dtText(e1)), "", "ct-other-key-001")
	if env.Code != 5001 || env.Msg != "订单不存在" {
		t.Fatalf("change other user: %s", raw)
	}
}

func dtDB(t time.Time) string {
	return t.In(shanghaiLoc).Format("2006-01-02 15:04:05")
}

func TestOrderAPI_RenewFlow(t *testing.T) {
	db, r, _, jwt := setupOrderIntegration(t)
	tok := orderToken(t, jwt, 9101)
	otherTok := orderToken(t, jwt, 9102)
	start := futureAt(30, 10)
	end := start.AddDate(0, 0, 3)

	_, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok,
		createBody(9101, start, end, ptr64(9101), nil, nil), "", "rn-create-key-01")
	if env.Code != 0 {
		t.Fatalf("create: %s", raw)
	}
	d := parseDetail(t, env.Data)
	orderNo := d.OrderNo
	orderID := queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, orderNo)

	// 未支付状态不能续租/试算
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/renew/preview", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(end.AddDate(0, 0, 1))), "", "")
	if env.Code != 5001 || env.Msg != "当前状态不可续租" {
		t.Fatalf("preview status10: %s", raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/renew", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(end.AddDate(0, 0, 1))), "", "rn-status10-key-1")
	if env.Code != 5001 || env.Msg != "当前状态不可续租" {
		t.Fatalf("renew status10: %s", raw)
	}

	_, _ = db.Exec(`INSERT INTO wallet(user_id, balance, frozen) VALUES (9101, 10000.00, 0.00)`)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/pay", tok, `{"payType":1}`, "", "rn-pay-key-0001")
	if env.Code != 0 {
		t.Fatalf("pay: %s", raw)
	}
	if _, err := db.Exec(`INSERT INTO contract(contract_no, order_id, user_id, status, content)
		VALUES (?, ?, 9101, 1, '合同')`, "CT"+orderNo, orderID); err != nil {
		t.Fatal(err)
	}

	newEnd1 := end.AddDate(0, 0, 1)
	// 续租试算：新增 1 天 449
	code, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/renew/preview", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(newEnd1)), "", "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("renew preview: %d %s", code, raw)
	}
	pm := decodeJSONMap(t, env.Data)
	assertJSONString(t, pm, "orderNo", orderNo)
	assertJSONString(t, pm, "currentEndTime", dtText(end))
	assertJSONString(t, pm, "newEndTime", dtText(newEnd1))
	assertJSONNumber(t, pm, "dayPrice", "399.00")
	assertJSONNumber(t, pm, "extraDays", "1")
	assertJSONNumber(t, pm, "rentAmount", "399.00")
	assertJSONNumber(t, pm, "insuranceAmount", "50.00")
	assertJSONNumber(t, pm, "payableAmount", "449.00")
	if pm["available"] != true {
		t.Fatalf("available = %#v", pm["available"])
	}
	assertAbsent(t, pm, "reason")
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ?`, orderID); n != 3 {
		t.Fatalf("preview wrote calendar: %d", n)
	}

	// 同日延后：新增 0 天，不收费
	sameDayEnd := end.Add(2 * time.Hour)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/renew/preview", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(sameDayEnd)), "", "")
	if env.Code != 0 {
		t.Fatalf("renew preview same day: %s", raw)
	}
	pm = decodeJSONMap(t, env.Data)
	assertJSONNumber(t, pm, "extraDays", "0")
	assertJSONNumber(t, pm, "rentAmount", "0.00")
	assertJSONNumber(t, pm, "insuranceAmount", "0.00")
	assertJSONNumber(t, pm, "payableAmount", "0.00")
	assertJSONString(t, pm, "newEndTime", dtText(sameDayEnd))
	if pm["available"] != true {
		t.Fatalf("same day available = %#v", pm["available"])
	}

	// 试算不可订：新增日期存在非可租日历行 → 200 available=false + reason（不是错误）
	if _, err := db.Exec(`INSERT INTO car_calendar(car_id, biz_date, status, order_id)
		VALUES (9101, ?, 1, 999999)`, end.Format("2006-01-02")); err != nil {
		t.Fatal(err)
	}
	code, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/renew/preview", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(newEnd1)), "", "")
	if code != 200 || env.Code != 0 {
		t.Fatalf("renew preview unavailable: %d %s", code, raw)
	}
	pm = decodeJSONMap(t, env.Data)
	if pm["available"] != false || pm["reason"] != "续租档期已被预订，请换个还车时间" {
		t.Fatalf("unavailable preview = %#v", pm)
	}
	if _, err := db.Exec(`DELETE FROM car_calendar WHERE car_id = 9101 AND order_id = 999999`); err != nil {
		t.Fatal(err)
	}

	// 续租试算错误
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/renew/preview", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(end)), "", "")
	if env.Code != 5001 || env.Msg != "续租后的还车时间必须晚于原还车时间" {
		t.Fatalf("preview same end: %s", raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/renew/preview", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(end.AddDate(0, 0, 91))), "", "")
	if env.Code != 5001 || env.Msg != "单次续租最长 90 天" {
		t.Fatalf("preview 91 days: %s", raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/renew/preview", otherTok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(newEnd1)), "", "")
	if env.Code != 5001 || env.Msg != "订单不存在" {
		t.Fatalf("preview other user: %s", raw)
	}

	// 续租成功
	code, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/renew", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(newEnd1)), "", "rn-renew-key-001")
	if code != 200 || env.Code != 0 {
		t.Fatalf("renew success: %d %s", code, raw)
	}
	rd := parseDetail(t, env.Data)
	if rd.Status != 20 || rd.EndTime != dtText(newEnd1) || rd.RentDays != 4 || rd.RentAmount != "1596.00" ||
		rd.InsuranceAmount != "200.00" || rd.TotalAmount != "1796.00" || rd.PaidAmount != "1796.00" ||
		rd.ChangeFee != "0.00" || rd.DiscountAmount != "0.00" {
		t.Fatalf("renewed detail = %+v", rd)
	}
	assertAbsent(t, rd.Map, "idempotentReplay")
	tl := rd.Map["timeline"].([]any)
	if len(tl) != 3 {
		t.Fatalf("renew timeline len = %d", len(tl))
	}
	last := tl[2].(map[string]any)
	if last["fromStatus"] != json.Number("20") || last["toStatus"] != json.Number("20") ||
		last["operatorType"] != "USER" || last["reason"] != "续租 1 天" {
		t.Fatalf("renew timeline = %#v", last)
	}
	if s := queryString(t, db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9101`); s != "5204.00|3000.00" {
		t.Fatalf("wallet after renew = %s", s)
	}
	if s := queryString(t, db, `SELECT CONCAT(type, '|', amount, '|', balance_after, '|', remark) FROM wallet_flow
		WHERE user_id = 9101 ORDER BY id DESC LIMIT 1`); s != fmt.Sprintf("2|-449.00|5204.00|续租 1 天 %s", orderNo) {
		t.Fatalf("renew flow = %s", s)
	}
	if s := queryString(t, db, `SELECT CONCAT(status, '|', void_reason) FROM contract WHERE order_id = ?`, orderID); !strings.HasPrefix(s, "2|订单续租，租期或金额变更，原合同失效") {
		t.Fatalf("contract after renew = %s", s)
	}
	if hash := queryString(t, db, `SELECT request_hash FROM order_idempotency WHERE order_id = ? AND op_type = 'RENEW' AND request_id = 'rn-renew-key-001'`, orderID); hash != RenewHash(newEnd1) {
		t.Fatalf("renew hash = %s", hash)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ?`, orderID); n != 4 {
		t.Fatalf("calendar rows after renew = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ? AND status = 2`, orderID); n != 1 {
		t.Fatalf("calendar newly locked rows after renew = %d", n)
	}

	// 续租重放/冲突
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/renew", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(newEnd1)), "", "rn-renew-key-001")
	if env.Code != 0 || parseDetail(t, env.Data).Map["idempotentReplay"] != true {
		t.Fatalf("renew replay: %s", raw)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM wallet_flow WHERE user_id = 9101`); n != 3 {
		t.Fatalf("renew replay added flow: %d", n)
	}
	code, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/renew", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(newEnd1.AddDate(0, 0, 1))), "", "rn-renew-key-001")
	if code != 409 || env.Code != 409 ||
		env.Msg != "Idempotency-Key 已用于不同的续租请求，请更换 Idempotency-Key 后重试" {
		t.Fatalf("renew conflict: %d %s", code, raw)
	}

	// 余额不足：回滚后可同 key 重试
	newEnd2 := newEnd1.AddDate(0, 0, 1)
	_, _ = db.Exec(`UPDATE wallet SET balance = 0.00 WHERE user_id = 9101`)
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/renew", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(newEnd2)), "", "rn-insufficient-key")
	if env.Code != 5001 || env.Msg != "余额不足，请先充值后续租" {
		t.Fatalf("renew insufficient: %s", raw)
	}
	if s := queryString(t, db, `SELECT CONCAT(end_time, '|', rent_days, '|', total_amount) FROM rental_order WHERE id = ?`, orderID); s != dtDB(newEnd1)+"|4|1796.00" {
		t.Fatalf("order after failed renew = %s", s)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ?`, orderID); n != 4 {
		t.Fatalf("calendar after failed renew = %d", n)
	}
	_, _ = db.Exec(`UPDATE wallet SET balance = 5000.00 WHERE user_id = 9101`)
	code, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/renew", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(newEnd2)), "", "rn-insufficient-key")
	if code != 200 || env.Code != 0 {
		t.Fatalf("renew after topup: %d %s", code, raw)
	}
	rd = parseDetail(t, env.Data)
	if rd.RentDays != 5 || rd.RentAmount != "1995.00" || rd.InsuranceAmount != "250.00" ||
		rd.TotalAmount != "2245.00" || rd.PaidAmount != "2245.00" || rd.EndTime != dtText(newEnd2) {
		t.Fatalf("second renew detail = %+v", rd)
	}
	if s := queryString(t, db, `SELECT CONCAT(balance, '|', frozen) FROM wallet WHERE user_id = 9101`); s != "4551.00|3000.00" {
		t.Fatalf("wallet after second renew = %s", s)
	}

	// 租用中续租：新增日期占位后，该订单全部锁定档期转已租（2→1）
	_, _ = db.Exec(`UPDATE rental_order SET status = 30 WHERE id = ?`, orderID)
	newEnd3 := newEnd2.AddDate(0, 0, 1)
	code, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/renew", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(newEnd3)), "", "rn-renting-key-01")
	if code != 200 || env.Code != 0 {
		t.Fatalf("renew renting: %d %s", code, raw)
	}
	rd = parseDetail(t, env.Data)
	if rd.Status != 30 || rd.RentDays != 6 || rd.RentAmount != "2394.00" || rd.InsuranceAmount != "300.00" ||
		rd.TotalAmount != "2694.00" || rd.PaidAmount != "2694.00" {
		t.Fatalf("renting renew detail = %+v", rd)
	}
	tl = rd.Map["timeline"].([]any)
	last = tl[len(tl)-1].(map[string]any)
	if last["fromStatus"] != json.Number("30") || last["toStatus"] != json.Number("30") || last["reason"] != "续租 1 天" {
		t.Fatalf("renting renew timeline = %#v", last)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ? AND status = 1`, orderID); n != 6 {
		t.Fatalf("renting renew calendar rented = %d", n)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM car_calendar WHERE order_id = ? AND status = 2`, orderID); n != 0 {
		t.Fatalf("renting renew calendar locked = %d", n)
	}

	// 状态 30 不可续租校验仍不通过（先改状态 40 测试当前状态不可续租）
	_, _ = db.Exec(`UPDATE rental_order SET status = 40 WHERE id = ?`, orderID)
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/renew", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(newEnd3.AddDate(0, 0, 1))), "", "rn-status40-key-01")
	if env.Code != 5001 || env.Msg != "当前状态不可续租" {
		t.Fatalf("renew status40: %s", raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+orderNo+"/renew/preview", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(newEnd3.AddDate(0, 0, 1))), "", "")
	if env.Code != 5001 || env.Msg != "当前状态不可续租" {
		t.Fatalf("renew preview status40: %s", raw)
	}
	// 旧续租幂等键在状态变化后仍可重放
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+orderNo+"/renew", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(newEnd1)), "", "rn-renew-key-001")
	if env.Code != 0 || parseDetail(t, env.Data).Map["idempotentReplay"] != true {
		t.Fatalf("renew replay after status change: %s", raw)
	}

	// 车辆不可用时的续租/试算错误
	orderID2 := queryInt(t, db, `SELECT id FROM rental_order WHERE order_no = ?`, orderNo)
	_ = orderID2
}

func TestOrderAPI_RenewCarUnavailable(t *testing.T) {
	db, r, _, jwt := setupOrderIntegration(t)
	tok := orderToken(t, jwt, 9101)
	start := futureAt(35, 10)
	end := start.AddDate(0, 0, 2)
	_, raw, env := doOrderHTTP(t, r, http.MethodPost, "/api/orders", tok,
		createBody(9101, start, end, nil, nil, nil), "", "rnc-create-key-01")
	if env.Code != 0 {
		t.Fatalf("create: %s", raw)
	}
	d := parseDetail(t, env.Data)
	_, _ = db.Exec(`UPDATE rental_order SET status = 20 WHERE order_no = ?`, d.OrderNo)
	_, _ = db.Exec(`UPDATE car SET audit_status = 0 WHERE id = 9101`)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+d.OrderNo+"/renew/preview", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(end.AddDate(0, 0, 1))), "", "")
	if env.Code != 5001 || env.Msg != "车辆尚未通过审核" {
		t.Fatalf("preview car unapproved: %s", raw)
	}
	_, raw, env = doOrderHTTP(t, r, http.MethodPut, "/api/orders/"+d.OrderNo+"/renew", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(end.AddDate(0, 0, 1))), "", "rnc-renew-key-001")
	if env.Code != 5001 || env.Msg != "车辆尚未通过审核" {
		t.Fatalf("renew car unapproved: %s", raw)
	}
	_, _ = db.Exec(`UPDATE car SET audit_status = 1, status = 0 WHERE id = 9101`)
	_, raw, env = doOrderHTTP(t, r, http.MethodPost, "/api/orders/"+d.OrderNo+"/renew/preview", tok,
		fmt.Sprintf(`{"endTime":"%s"}`, dtText(end.AddDate(0, 0, 1))), "", "")
	if env.Code != 5001 || env.Msg != "车辆当前不可租" {
		t.Fatalf("preview car unavailable: %s", raw)
	}
	_ = context.Background()
}
