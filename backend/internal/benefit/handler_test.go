package benefit

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/timex"
)

func newBenefitHandlerEngine(svc *Service, loggedIn bool, uid int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	if loggedIn {
		u := uid
		r.Use(func(c *gin.Context) {
			httpx.SetUser(c, httpx.LoginUser{ID: u, Username: "user", Role: "CUSTOMER"})
			c.Next()
		})
	}
	NewHandler(svc).RegisterRoutes(r)
	return r
}

func doHandlerReq(t *testing.T, r *gin.Engine, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRoutesRequireLogin(t *testing.T) {
	repo := &fakeRepo{}
	svc := NewService(repo, nil)
	anon := newBenefitHandlerEngine(svc, false, 0)
	routes := []struct{ method, target string }{
		{http.MethodGet, "/api/benefits/profile"},
		{http.MethodGet, "/api/benefits/ledger"},
		{http.MethodGet, "/api/benefits/coupon-templates"},
		{http.MethodGet, "/api/benefits/coupons"},
		{http.MethodPost, "/api/benefits/coupons/1/claim"},
	}
	for _, rt := range routes {
		w := doHandlerReq(t, anon, rt.method, rt.target, "")
		if w.Code != 401 || w.Body.String() != `{"code":401,"msg":"未登录或登录已过期","data":null}` {
			t.Fatalf("%s %s: status=%d body=%s", rt.method, rt.target, w.Code, w.Body.String())
		}
	}
	if len(repo.ops) != 0 {
		t.Fatalf("repo should not be called when anonymous, ops=%v", repo.ops)
	}
}

func TestHandlersUseCurrentUserAndPathParam(t *testing.T) {
	fixedNow := time.Date(2026, 12, 19, 20, 1, 0, 0, time.Local)
	repo := &fakeRepo{
		profile: &Profile{
			UserID: 7, LevelCode: "NORMAL", LevelName: "普通会员",
			DiscountPercent: fx2("0.00"), PointsMultiplier: fx2("1.00"),
		},
		levels: seedLevels(),
		lockTemplate: &CouponTemplateLock{
			ID: 42, ValidDays: 30, TotalStock: 10, PerUserLimit: 1, Status: 1,
		},
		insertCouponID: 101,
		claimedCoupon: &ClaimResp{
			ID: 101, TemplateID: 42, Name: "券", Amount: fx2("1.00"), MinSpend: fx2("0.00"),
			Status:      CouponUnused,
			ReceiveTime: timex.LocalDateTime(fixedNow),
			ExpireTime:  timex.LocalDateTime(fixedNow.AddDate(0, 0, 30)),
		},
	}
	svc := NewService(repo, nil)
	svc.now = func() time.Time { return fixedNow }
	r := newBenefitHandlerEngine(svc, true, 7)

	for _, target := range []string{
		"/api/benefits/profile",
		"/api/benefits/ledger",
		"/api/benefits/coupon-templates",
		"/api/benefits/coupons?status=USED",
	} {
		w := doHandlerReq(t, r, http.MethodGet, target, "")
		if w.Code != 200 {
			t.Fatalf("GET %s: status=%d body=%s", target, w.Code, w.Body.String())
		}
	}
	if repo.profileUserID != 7 || repo.ledgerUserID != 7 || repo.templatesUserID != 7 || repo.myCouponsUserID != 7 {
		t.Fatalf("user ids = profile:%d ledger:%d templates:%d coupons:%d",
			repo.profileUserID, repo.ledgerUserID, repo.templatesUserID, repo.myCouponsUserID)
	}
	if repo.myCouponsStatus != "USED" {
		t.Fatalf("status filter = %q, want USED", repo.myCouponsStatus)
	}

	w := doHandlerReq(t, r, http.MethodPost, "/api/benefits/coupons/42/claim", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"code":0`) {
		t.Fatalf("claim: status=%d body=%s", w.Code, w.Body.String())
	}
	if repo.ensureUserID != 7 || repo.lockTemplateID != 42 {
		t.Fatalf("claim args assert uid=%d tpl=%d", repo.ensureUserID, repo.lockTemplateID)
	}
}

func TestProfile_HandlerJSON(t *testing.T) {
	repo := &fakeRepo{
		profile: &Profile{
			UserID: 3, LevelCode: "NORMAL", LevelName: "普通会员",
			Growth: 320, Points: 320,
			DiscountPercent: fx2("0.00"), PointsMultiplier: fx2("1.00"),
			Benefits: strp("基础权益"), CouponCount: 2,
		},
		levels: seedLevels(),
	}
	svc := NewService(repo, nil)
	r := newBenefitHandlerEngine(svc, true, 3)
	w := doHandlerReq(t, r, http.MethodGet, "/api/benefits/profile", "")
	want := `{"code":0,"msg":"ok","data":{` +
		`"userId":3,"levelCode":"NORMAL","levelName":"普通会员","growth":320,"points":320,` +
		`"discountPercent":0.00,"pointsMultiplier":1.00,"benefits":"基础权益","couponCount":2,` +
		`"nextLevel":{"code":"SILVER","name":"白银会员","minGrowth":999,"discountPercent":2.00,"pointsMultiplier":1.20,"benefits":"租金 98 折、积分 1.2 倍"},` +
		`"levels":[` +
		`{"code":"NORMAL","name":"普通会员","minGrowth":0,"discountPercent":0.00,"pointsMultiplier":1.00,"benefits":"基础权益"},` +
		`{"code":"SILVER","name":"白银会员","minGrowth":999,"discountPercent":2.00,"pointsMultiplier":1.20,"benefits":"租金 98 折、积分 1.2 倍"},` +
		`{"code":"GOLD","name":"黄金会员","minGrowth":4999,"discountPercent":5.00,"pointsMultiplier":1.50,"benefits":"租金 95 折、积分 1.5 倍"},` +
		`{"code":"PLATINUM","name":"铂金会员","minGrowth":9999,"discountPercent":8.00,"pointsMultiplier":2.00,"benefits":"租金 92 折、积分 2 倍"}` +
		`],"growthToNext":679,"levelProgress":32}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}

	// 最高等级：nextLevel 整个键不输出；benefits 为 NULL 时也不输出。
	repo = &fakeRepo{
		profile: &Profile{
			UserID: 3, LevelCode: "PLATINUM", LevelName: "铂金会员",
			Growth: 12000, Points: 12000,
			DiscountPercent: fx2("8.00"), PointsMultiplier: fx2("2.00"),
			Benefits: nil, CouponCount: 0,
		},
		levels: seedLevels(),
	}
	svc = NewService(repo, nil)
	r = newBenefitHandlerEngine(svc, true, 3)
	w = doHandlerReq(t, r, http.MethodGet, "/api/benefits/profile", "")
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, `"nextLevel"`) {
		t.Fatalf("nextLevel should be omitted at highest level: %s", body)
	}
	if strings.Contains(body, `"benefits":null`) {
		t.Fatalf("null benefits should be omitted: %s", body)
	}
	if !strings.Contains(body, `"growthToNext":0,"levelProgress":100`) {
		t.Fatalf("highest progress fields missing: %s", body)
	}

	repo = &fakeRepo{profile: &Profile{UserID: 3, LevelCode: "NORMAL"}, levelsErr: errors.New("db down")}
	svc = NewService(repo, nil)
	r = newBenefitHandlerEngine(svc, true, 3)
	w = doHandlerReq(t, r, http.MethodGet, "/api/benefits/profile", "")
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("db error: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestLedger_HandlerJSON(t *testing.T) {
	tm := time.Date(2026, 12, 18, 18, 0, 0, 0, time.Local)
	repo := &fakeRepo{}
	svc := NewService(repo, nil)
	r := newBenefitHandlerEngine(svc, true, 3)
	w := doHandlerReq(t, r, http.MethodGet, "/api/benefits/ledger", "")
	if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
		t.Fatalf("empty ledger: status=%d body=%s", w.Code, w.Body.String())
	}

	repo = &fakeRepo{ledger: []LedgerItem{
		{
			ID: 8802, Kind: KindPoints, ChangeValue: 320, BalanceAfter: 320,
			BizType: BizTypeOrder, BizID: "9001", Remark: nil,
			CreateTime: timex.LocalDateTime(tm),
		},
		{
			ID: 8801, Kind: KindGrowth, ChangeValue: 320, BalanceAfter: 320,
			BizType: BizTypeOrder, BizID: "9001", Remark: strp("订单完成成长值"),
			CreateTime: timex.LocalDateTime(tm),
		},
	}}
	svc = NewService(repo, nil)
	r = newBenefitHandlerEngine(svc, true, 3)
	w = doHandlerReq(t, r, http.MethodGet, "/api/benefits/ledger", "")
	want := `{"code":0,"msg":"ok","data":[` +
		`{"id":8802,"kind":"POINTS","changeValue":320,"balanceAfter":320,"bizType":"ORDER","bizId":"9001","createTime":"2026-12-18T18:00:00"},` +
		`{"id":8801,"kind":"GROWTH","changeValue":320,"balanceAfter":320,"bizType":"ORDER","bizId":"9001","remark":"订单完成成长值","createTime":"2026-12-18T18:00:00"}` +
		`]}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}

	repo = &fakeRepo{ledgerErr: errors.New("db down")}
	svc = NewService(repo, nil)
	r = newBenefitHandlerEngine(svc, true, 3)
	w = doHandlerReq(t, r, http.MethodGet, "/api/benefits/ledger", "")
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("db error: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestCouponTemplates_HandlerJSON(t *testing.T) {
	repo := &fakeRepo{templates: []CouponTemplate{
		{
			ID: 1, Code: "NEW20", Name: "新人立减券",
			Amount: fx2("20.00"), MinSpend: fx2("100.00"), ValidDays: 30,
			TotalStock: 100000, ClaimedCount: 37, RemainingStock: 99963, PerUserLimit: 1,
			Description: strp("租赁总价满 100 元可用，领取后 30 天有效"), ClaimedByMe: 1,
		},
		{
			ID: 5, Code: "NO_DESC", Name: "无描述券",
			Amount: fx2("5.00"), MinSpend: fx2("0.00"), ValidDays: 7,
			TotalStock: 10, ClaimedCount: 9, RemainingStock: 1, PerUserLimit: 2,
			Description: nil, ClaimedByMe: 0,
		},
	}}
	svc := NewService(repo, nil)
	r := newBenefitHandlerEngine(svc, true, 3)
	w := doHandlerReq(t, r, http.MethodGet, "/api/benefits/coupon-templates", "")
	want := `{"code":0,"msg":"ok","data":[` +
		`{"id":1,"code":"NEW20","name":"新人立减券","amount":20.00,"minSpend":100.00,"validDays":30,` +
		`"totalStock":100000,"claimedCount":37,"remainingStock":99963,"perUserLimit":1,` +
		`"description":"租赁总价满 100 元可用，领取后 30 天有效","claimedByMe":1,"canClaim":false},` +
		`{"id":5,"code":"NO_DESC","name":"无描述券","amount":5.00,"minSpend":0.00,"validDays":7,` +
		`"totalStock":10,"claimedCount":9,"remainingStock":1,"perUserLimit":2,"claimedByMe":0,"canClaim":true}` +
		`]}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}

	repo = &fakeRepo{templatesErr: errors.New("db down")}
	svc = NewService(repo, nil)
	r = newBenefitHandlerEngine(svc, true, 3)
	w = doHandlerReq(t, r, http.MethodGet, "/api/benefits/coupon-templates", "")
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("db error: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestMyCoupons_HandlerJSONAndStatusFilter(t *testing.T) {
	receive := time.Date(2026, 12, 19, 20, 1, 0, 0, time.Local)
	expire := time.Date(2027, 1, 18, 20, 1, 0, 0, time.Local)
	useTime := time.Date(2026, 12, 20, 9, 30, 0, 0, time.Local)
	useTimeVal := timex.LocalDateTime(useTime)
	repo := &fakeRepo{myCoupons: []Coupon{
		{
			ID: 515, TemplateID: 1, Code: "NEW20", Name: "新人立减券",
			Amount: fx2("20.00"), MinSpend: fx2("100.00"), Status: CouponUnused,
			ReceiveTime: timex.LocalDateTime(receive), ExpireTime: timex.LocalDateTime(expire),
			Description: strp("租赁总价满 100 元可用，领取后 30 天有效"),
		},
		{
			ID: 514, TemplateID: 2, Code: "RENT50", Name: "长租立减券",
			Amount: fx2("50.00"), MinSpend: fx2("500.00"), Status: CouponUsed,
			ReceiveTime: timex.LocalDateTime(receive), ExpireTime: timex.LocalDateTime(expire),
			UseTime: &useTimeVal, OrderID: i64p(123),
		},
	}}
	svc := NewService(repo, nil)
	r := newBenefitHandlerEngine(svc, true, 3)
	w := doHandlerReq(t, r, http.MethodGet, "/api/benefits/coupons?status=UNUSED", "")
	want := `{"code":0,"msg":"ok","data":[` +
		`{"id":515,"templateId":1,"code":"NEW20","name":"新人立减券","amount":20.00,"minSpend":100.00,` +
		`"status":"UNUSED","receiveTime":"2026-12-19T20:01:00","expireTime":"2027-01-18T20:01:00",` +
		`"description":"租赁总价满 100 元可用，领取后 30 天有效"},` +
		`{"id":514,"templateId":2,"code":"RENT50","name":"长租立减券","amount":50.00,"minSpend":500.00,` +
		`"status":"USED","receiveTime":"2026-12-19T20:01:00","expireTime":"2027-01-18T20:01:00",` +
		`"useTime":"2026-12-20T09:30:00","orderId":123}` +
		`]}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
	}
	if repo.myCouponsStatus != "UNUSED" {
		t.Fatalf("status filter = %q", repo.myCouponsStatus)
	}

	// 空白状态按全部处理；不合法状态返回 5001 且不调用 repo。
	for _, tc := range []struct {
		target     string
		wantStatus string
	}{
		{"/api/benefits/coupons", ""},
		{"/api/benefits/coupons?status=", ""},
		{"/api/benefits/coupons?status=%20%20", ""},
		{"/api/benefits/coupons?status=EXPIRED", "EXPIRED"},
	} {
		repo = &fakeRepo{}
		svc = NewService(repo, nil)
		r = newBenefitHandlerEngine(svc, true, 3)
		w = doHandlerReq(t, r, http.MethodGet, tc.target, "")
		if w.Code != 200 || w.Body.String() != `{"code":0,"msg":"ok","data":[]}` {
			t.Fatalf("%s: status=%d body=%s", tc.target, w.Code, w.Body.String())
		}
		if repo.myCouponsStatus != tc.wantStatus {
			t.Fatalf("%s: filter=%q, want %q", tc.target, repo.myCouponsStatus, tc.wantStatus)
		}
	}

	for _, target := range []string{
		"/api/benefits/coupons?status=bad",
		"/api/benefits/coupons?status=unused",
		"/api/benefits/coupons?status=%20UNUSED",
	} {
		repo = &fakeRepo{}
		svc = NewService(repo, nil)
		r = newBenefitHandlerEngine(svc, true, 3)
		w = doHandlerReq(t, r, http.MethodGet, target, "")
		if w.Code != 200 || w.Body.String() != `{"code":5001,"msg":"优惠券状态参数不正确"}` {
			t.Fatalf("%s: status=%d body=%s", target, w.Code, w.Body.String())
		}
		if len(repo.ops) != 0 {
			t.Fatalf("%s: repo should not be called", target)
		}
	}

	repo = &fakeRepo{myCouponsErr: errors.New("db down")}
	svc = NewService(repo, nil)
	r = newBenefitHandlerEngine(svc, true, 3)
	w = doHandlerReq(t, r, http.MethodGet, "/api/benefits/coupons", "")
	if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
		t.Fatalf("db error: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestClaim_Handler(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	fixedNow := time.Date(2026, 12, 19, 20, 1, 0, 0, loc)
	successRepo := func() *fakeRepo {
		return &fakeRepo{
			lockTemplate: &CouponTemplateLock{
				ID: 1, Name: "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
				ValidDays: 30, TotalStock: 100000, PerUserLimit: 1, Status: 1,
			},
			insertCouponID: 515,
			claimedCoupon: &ClaimResp{
				ID: 515, TemplateID: 1, Name: "新人立减券", Amount: fx2("20.00"), MinSpend: fx2("100.00"),
				Status:      CouponUnused,
				ReceiveTime: timex.LocalDateTime(fixedNow),
				ExpireTime:  timex.LocalDateTime(fixedNow.AddDate(0, 0, 30)),
			},
		}
	}

	t.Run("success", func(t *testing.T) {
		repo := successRepo()
		svc := NewService(repo, nil)
		svc.now = func() time.Time { return fixedNow }
		r := newBenefitHandlerEngine(svc, true, 3)
		w := doHandlerReq(t, r, http.MethodPost, "/api/benefits/coupons/1/claim", "")
		want := `{"code":0,"msg":"ok","data":{"id":515,"templateId":1,"name":"新人立减券",` +
			`"amount":20.00,"minSpend":100.00,"status":"UNUSED",` +
			`"receiveTime":"2026-12-19T20:01:00","expireTime":"2027-01-18T20:01:00"}}`
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("status=%d body=%s\nwant=%s", w.Code, w.Body.String(), want)
		}
	})

	t.Run("invalid path param", func(t *testing.T) {
		for _, target := range []string{
			"/api/benefits/coupons/abc/claim",
			"/api/benefits/coupons/99999999999999999999/claim",
			"/api/benefits/coupons/%20abc%20/claim",
		} {
			repo := &fakeRepo{}
			svc := NewService(repo, nil)
			r := newBenefitHandlerEngine(svc, true, 3)
			w := doHandlerReq(t, r, http.MethodPost, target, "")
			if w.Code != 400 || w.Body.String() != `{"code":4001,"msg":"参数 templateId 格式不正确"}` {
				t.Fatalf("%s: status=%d body=%s", target, w.Code, w.Body.String())
			}
			if len(repo.ops) != 0 {
				t.Fatalf("%s: repo should not be called", target)
			}
		}
	})

	t.Run("business errors", func(t *testing.T) {
		cases := []struct {
			name string
			repo *fakeRepo
			body string
		}{
			{"missing template", &fakeRepo{lockTemplate: nil}, `{"code":5001,"msg":"优惠券活动不存在或已下架"}`},
			{"offline template", &fakeRepo{lockTemplate: &CouponTemplateLock{ID: 1, Status: 0}}, `{"code":5001,"msg":"优惠券活动不存在或已下架"}`},
			{"per user limit", &fakeRepo{
				lockTemplate: &CouponTemplateLock{ID: 1, ValidDays: 30, TotalStock: 10, PerUserLimit: 1, Status: 1},
				countMine:    1,
			}, `{"code":5001,"msg":"该优惠券已达每人领取上限"}`},
			{"stock exhausted", &fakeRepo{
				lockTemplate: &CouponTemplateLock{ID: 1, ValidDays: 30, TotalStock: 10, ClaimedCount: 10, PerUserLimit: 1, Status: 1},
			}, `{"code":5001,"msg":"优惠券已领完"}`},
		}
		for _, tc := range cases {
			svc := NewService(tc.repo, nil)
			r := newBenefitHandlerEngine(svc, true, 3)
			w := doHandlerReq(t, r, http.MethodPost, "/api/benefits/coupons/1/claim", "")
			if w.Code != 200 || w.Body.String() != tc.body {
				t.Fatalf("%s: status=%d body=%s, want %s", tc.name, w.Code, w.Body.String(), tc.body)
			}
		}
	})

	t.Run("unexpected repo error", func(t *testing.T) {
		repo := &fakeRepo{lockTemplateErr: errors.New("db down")}
		svc := NewService(repo, nil)
		r := newBenefitHandlerEngine(svc, true, 3)
		w := doHandlerReq(t, r, http.MethodPost, "/api/benefits/coupons/1/claim", "")
		if w.Code != 500 || w.Body.String() != `{"code":5001,"msg":"服务器开小差了，请稍后重试"}` {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	})
}
