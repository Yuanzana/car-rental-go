package merchant

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/httpx"
)

func TestLocalDescription(t *testing.T) {
	cases := []struct {
		name    string
		payload map[string]any
		want    string
	}{
		{
			name: "full electric manual with tags",
			payload: map[string]any{
				"title":    "测试新能源车",
				"seatNum":  5,
				"energy":   2,
				"gearbox":  2,
				"dayPrice": decimalx.Fixed2{Decimal: decimal.RequireFromString("329")},
				"tags":     "舒适,家用",
			},
			want: "测试新能源车，5 座 纯电 手动，日租金 ¥329.00 起。舒适,家用。适合城市通勤、短途自驾与商务出行，支持在线预订、送车上门与异地还车。",
		},
		{
			name: "hybrid auto default tags",
			payload: map[string]any{
				"title":    "混动车",
				"seatNum":  7,
				"energy":   3,
				"gearbox":  1,
				"dayPrice": decimalx.Fixed2{Decimal: decimal.RequireFromString("499.5")},
			},
			want: "混动车，7 座 混动 自动，日租金 ¥499.50 起。车况良好，保险齐全。适合城市通勤、短途自驾与商务出行，支持在线预订、送车上门与异地还车。",
		},
		{
			name: "fuel auto blank tags",
			payload: map[string]any{
				"title":    "燃油车",
				"seatNum":  5,
				"energy":   1,
				"gearbox":  1,
				"dayPrice": decimalx.Fixed2{Decimal: decimal.RequireFromString("199")},
				"tags":     "  ",
			},
			want: "燃油车，5 座 燃油 自动，日租金 ¥199.00 起。车况良好，保险齐全。适合城市通勤、短途自驾与商务出行，支持在线预订、送车上门与异地还车。",
		},
		{
			name:    "empty payload mirrors Java String.format null",
			payload: map[string]any{},
			want:    "null，null 座 燃油 自动，日租金 ¥null 起。车况良好，保险齐全。适合城市通勤、短途自驾与商务出行，支持在线预订、送车上门与异地还车。",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := localDescription(tc.payload); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestCopywritingPayloadWhitelistAndBounds(t *testing.T) {
	title := "  " + strings.Repeat("标", 130) + "  "
	displacement := " " + strings.Repeat("d", 25) + " "
	tags := " 舒适,家用 "
	description := strings.Repeat("描", 700)
	cat := 9 // out of 1..6
	seat := 5
	gearbox := 3 // out of 1..2
	energy := 2
	detail := &CarDetail{
		Title:        title,
		Category:     &cat,
		SeatNum:      &seat,
		Gearbox:      &gearbox,
		Energy:       &energy,
		Displacement: &displacement,
		DayPrice:     decimalx.Fixed2{Decimal: decimal.RequireFromString("329.55")},
		Tags:         &tags,
		Description:  &description,
	}
	payload, err := copywritingPayload(detail)
	if err != nil {
		t.Fatal(err)
	}
	wantKeys := map[string]bool{
		"title": true, "seatNum": true, "energy": true, "displacement": true,
		"dayPrice": true, "tags": true, "description": true,
	}
	if len(payload) != len(wantKeys) {
		t.Fatalf("payload keys = %v", payload)
	}
	for k := range wantKeys {
		if _, ok := payload[k]; !ok {
			t.Fatalf("missing key %s in %v", k, payload)
		}
	}
	if payload["title"] != strings.Repeat("标", 120) {
		t.Fatalf("title truncation len=%d", utf16Len(payload["title"].(string)))
	}
	if payload["seatNum"] != 5 || payload["energy"] != 2 {
		t.Fatalf("seat/energy = %v/%v", payload["seatNum"], payload["energy"])
	}
	if _, ok := payload["category"]; ok {
		t.Fatalf("out-of-range category should be dropped: %v", payload["category"])
	}
	if _, ok := payload["gearbox"]; ok {
		t.Fatalf("out-of-range gearbox should be dropped: %v", payload["gearbox"])
	}
	if payload["displacement"] != strings.Repeat("d", 20) {
		t.Fatalf("displacement = %q", payload["displacement"])
	}
	if payload["tags"] != "舒适,家用" || payload["description"] != strings.Repeat("描", 600) {
		t.Fatalf("tags/description = %q len=%d", payload["tags"], utf16Len(payload["description"].(string)))
	}
	fixed, ok := payload["dayPrice"].(decimalx.Fixed2)
	if !ok || fixed.StringFixed(2) != "329.55" {
		t.Fatalf("dayPrice = %#v", payload["dayPrice"])
	}

	// 越界/负数金额、空白字段被丢弃
	neg := decimal.RequireFromString("-1")
	huge := decimal.RequireFromString("100000000")
	empty := "   "
	catOK := 1
	zeroSeat := 0
	for _, tc := range []struct {
		name   string
		detail *CarDetail
		want   map[string]bool
	}{
		{"negative price", &CarDetail{Title: "t", DayPrice: decimalx.Fixed2{Decimal: neg}}, map[string]bool{"title": true}},
		{"huge price", &CarDetail{Title: "t", DayPrice: decimalx.Fixed2{Decimal: huge}}, map[string]bool{"title": true}},
		{"empty optional text", &CarDetail{Title: "t", Displacement: &empty, Tags: &empty, Description: &empty, Category: &catOK, SeatNum: &zeroSeat}, map[string]bool{"title": true, "category": true, "dayPrice": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := copywritingPayload(tc.detail)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("payload = %v want keys %v", got, tc.want)
			}
			for k := range tc.want {
				if _, ok := got[k]; !ok {
					t.Fatalf("payload missing %s: %v", k, got)
				}
			}
		})
	}
}

func TestHTTPCopywritingClient(t *testing.T) {
	internal, err := platformauth.NewInternalJWT(merchantTestInternalSecret, "ai", 300)
	if err != nil {
		t.Fatal(err)
	}
	var gotPath, gotMethod, gotAuth, gotCT string
	var gotBody map[string]any
	response := `{"text":"生成结果","degraded":true}`
	statusCode := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		gotAuth = r.Header.Get("Authorization")
		gotCT = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.WriteHeader(statusCode)
		_, _ = io.WriteString(w, response)
	}))
	defer srv.Close()

	client := NewHTTPCopywritingClient(srv.URL, internal)
	payload := map[string]any{"title": "车辆", "dayPrice": decimalx.Fixed2{Decimal: decimal.RequireFromString("329")}}
	text, err := client.CopywritingCar(context.Background(), 77, payload)
	if err != nil || text != "生成结果" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/copywriting/car" || gotCT != "application/json" {
		t.Fatalf("request meta method=%s path=%s ct=%s", gotMethod, gotPath, gotCT)
	}
	if !strings.HasPrefix(gotAuth, "Bearer ") {
		t.Fatalf("auth = %q", gotAuth)
	}
	claims, err := internal.Verify(strings.TrimPrefix(gotAuth, "Bearer "))
	if err != nil {
		t.Fatalf("verify internal jwt: %v", err)
	}
	if claims.Scope != "copywriting" || claims.Sub != "77" || !strings.HasPrefix(claims.Jti, "kb_") || len(claims.Jti) != 11 {
		t.Fatalf("claims = %+v", claims)
	}
	if gotBody["title"] != "车辆" || num(gotBody["dayPrice"]) != 329 {
		t.Fatalf("body = %v", gotBody)
	}

	// text 缺失 / null / JSON null → 空串
	for _, resp := range []string{`{}`, `{"text":null}`, `null`, ``} {
		response = resp
		text, err = client.CopywritingCar(context.Background(), 77, payload)
		if err != nil || text != "" {
			t.Fatalf("resp=%q text=%q err=%v", resp, text, err)
		}
	}
	// 非 2xx / 非法 JSON → error
	statusCode = 500
	response = `{"detail":"boom"}`
	if _, err := client.CopywritingCar(context.Background(), 77, payload); err == nil {
		t.Fatal("expected error on 500")
	}
	statusCode = 200
	response = `not-json`
	if _, err := client.CopywritingCar(context.Background(), 77, payload); err == nil {
		t.Fatal("expected error on invalid json")
	}
	// 未配置签名器 → error
	if _, err := NewHTTPCopywritingClient(srv.URL, nil).CopywritingCar(context.Background(), 77, nil); err == nil {
		t.Fatal("expected error without internal jwt")
	}
}

func TestRedisRateLimiterMinuteAndDay(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 30, 0, 0, shanghaiLoc)
	limiter := NewRedisRateLimiter(nil, discardMerchantLogger())
	limiter.now = func() time.Time { return now }

	for i := 1; i <= MerchantCopyPerMinute; i++ {
		if err := limiter.CheckMerchantCopy(context.Background(), 123); err != nil {
			t.Fatalf("call %d should pass: %v", i, err)
		}
	}
	err := limiter.CheckMerchantCopy(context.Background(), 123)
	if err == nil {
		t.Fatal("6th call in same minute should be limited")
	}
	var bizErr *httpx.BizError
	if !errors.As(err, &bizErr) || bizErr.Code != httpx.CodeTooManyRequests ||
		bizErr.Msg != "AI 文案生成请求过于频繁（每分钟最多 5 次），请稍后再试" {
		t.Fatalf("minute error = %#v", err)
	}

	// 跨分钟：新窗口可继续；累计 30 次后第 31 次按天拒绝
	dayLimiter := NewRedisRateLimiter(nil, discardMerchantLogger())
	cur := time.Date(2026, 12, 21, 9, 0, 0, 0, shanghaiLoc)
	dayLimiter.now = func() time.Time { return cur }
	success := 0
	for minute := 0; minute < 6; minute++ {
		cur = time.Date(2026, 12, 21, 9, minute, 0, 0, shanghaiLoc)
		for i := 0; i < MerchantCopyPerMinute; i++ {
			if err := dayLimiter.CheckMerchantCopy(context.Background(), 456); err != nil {
				t.Fatalf("minute %d call %d unexpected error: %v", minute, i, err)
			}
			success++
		}
	}
	if success != MerchantCopyPerDay {
		t.Fatalf("success = %d", success)
	}
	cur = time.Date(2026, 12, 21, 9, 7, 0, 0, shanghaiLoc)
	err = dayLimiter.CheckMerchantCopy(context.Background(), 456)
	if !errors.As(err, &bizErr) || bizErr.Code != httpx.CodeTooManyRequests ||
		bizErr.Msg != "今日 AI 文案生成次数已达上限（每天 30 次），请明天再试" {
		t.Fatalf("day error = %#v", err)
	}
}
