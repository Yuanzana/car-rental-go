package benefit

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/apperr"
	"car-rental-go/backend/internal/platform/decimalx"
	"car-rental-go/backend/internal/platform/timex"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }
func fx2(s string) decimalx.Fixed2 { return decimalx.Fixed2{Decimal: dec(s)} }
func strp(s string) *string        { return &s }
func i64p(v int64) *int64          { return &v }

func seedLevels() []Level {
	return []Level{
		{Code: "NORMAL", Name: "普通会员", MinGrowth: 0, DiscountPercent: fx2("0.00"), PointsMultiplier: fx2("1.00"), Benefits: strp("基础权益")},
		{Code: "SILVER", Name: "白银会员", MinGrowth: 999, DiscountPercent: fx2("2.00"), PointsMultiplier: fx2("1.20"), Benefits: strp("租金 98 折、积分 1.2 倍")},
		{Code: "GOLD", Name: "黄金会员", MinGrowth: 4999, DiscountPercent: fx2("5.00"), PointsMultiplier: fx2("1.50"), Benefits: strp("租金 95 折、积分 1.5 倍")},
		{Code: "PLATINUM", Name: "铂金会员", MinGrowth: 9999, DiscountPercent: fx2("8.00"), PointsMultiplier: fx2("2.00"), Benefits: strp("租金 92 折、积分 2 倍")},
	}
}

type ledgerInsertCall struct {
	userID      int64
	kind        string
	changeValue int
	bizType     string
	bizID       string
	remark      string
}

type updateLedgerCall struct {
	userID       int64
	kind         string
	bizType      string
	bizID        string
	balanceAfter int
}

type updateMemberCall struct {
	userID    int64
	growth    int
	points    int
	levelCode string
}

type fakeRepo struct {
	ops []string

	ensureCalls  int
	ensureUserID int64
	ensureErr    error

	profile             *Profile
	profileAfterEnsure  *Profile
	profileErr          error
	profileCalls        int
	profileUserID       int64
	levels              []Level
	levelsErr           error
	levelsCalls         int
	ledger              []LedgerItem
	ledgerErr           error
	ledgerUserID        int64
	templates           []CouponTemplate
	templatesErr        error
	templatesUserID     int64
	myCoupons           []Coupon
	myCouponsErr        error
	myCouponsCalls      int
	myCouponsUserID     int64
	myCouponsStatus     string
	lockTemplate        *CouponTemplateLock
	lockTemplateErr     error
	lockTemplateID      int64
	countMine           int
	countMineErr        error
	countMineUserID     int64
	countMineTemplateID int64
	incrementErr        error
	incrementCalls      int
	incrementTemplateID int64
	insertCouponID      int64
	insertCouponErr     error
	insertCouponCalls   int
	insertCouponUserID  int64
	insertCouponTID     int64
	insertReceive       timex.LocalDateTime
	insertExpire        timex.LocalDateTime
	claimedCoupon       *ClaimResp
	claimedCouponErr    error
	claimedCouponID     int64
	memberForQuote      *QuoteMember
	memberForQuoteErr   error
	memberForQuoteUID   int64
	lockCoupon          *QuoteCoupon
	lockCouponErr       error
	lockCouponID        int64
	lockCouponUserID    int64
	consumeRows         int64
	consumeErr          error
	consumeCalls        int
	consumeUserID       int64
	consumeCouponID     int64
	consumeOrderID      int64
	releaseErr          error
	releaseCalls        int
	releaseOrderID      int64
	memberAccount       *MemberAccount
	memberAccountErr    error
	lockMemberUserID    int64
	insertLedgerRows    map[string]int64
	insertLedgerErr     error
	ledgerInserts       []ledgerInsertCall
	updateLedgerErr     error
	updateLedgerCalls   []updateLedgerCall
	resolveLevelCode    string
	resolveLevelErr     error
	resolveLevelGrowth  int
	updateMemberErr     error
	updateMemberCalls   []updateMemberCall
}

func (f *fakeRepo) record(op string) { f.ops = append(f.ops, op) }

func (f *fakeRepo) EnsureMember(_ context.Context, _ *sqlx.Tx, userID int64) error {
	f.ensureCalls++
	f.ensureUserID = userID
	f.record("ensureMember")
	return f.ensureErr
}

func (f *fakeRepo) FindProfile(_ context.Context, userID int64) (*Profile, error) {
	f.profileCalls++
	f.profileUserID = userID
	f.record("findProfile")
	if f.profileErr != nil {
		return nil, f.profileErr
	}
	if f.profile != nil {
		return f.profile, nil
	}
	if f.profileAfterEnsure != nil && f.ensureCalls > 0 {
		return f.profileAfterEnsure, nil
	}
	return nil, nil
}

func (f *fakeRepo) ListLevels(_ context.Context) ([]Level, error) {
	f.levelsCalls++
	f.record("listLevels")
	return f.levels, f.levelsErr
}

func (f *fakeRepo) ListLedger(_ context.Context, userID int64) ([]LedgerItem, error) {
	f.ledgerUserID = userID
	f.record("listLedger")
	return f.ledger, f.ledgerErr
}

func (f *fakeRepo) ListCouponTemplates(_ context.Context, userID int64) ([]CouponTemplate, error) {
	f.templatesUserID = userID
	f.record("listCouponTemplates")
	return f.templates, f.templatesErr
}

func (f *fakeRepo) ListMyCoupons(_ context.Context, userID int64, status string) ([]Coupon, error) {
	f.myCouponsCalls++
	f.myCouponsUserID = userID
	f.myCouponsStatus = status
	f.record("listMyCoupons")
	return f.myCoupons, f.myCouponsErr
}

func (f *fakeRepo) LockCouponTemplate(_ context.Context, _ *sqlx.Tx, templateID int64) (*CouponTemplateLock, error) {
	f.lockTemplateID = templateID
	f.record("lockCouponTemplate")
	return f.lockTemplate, f.lockTemplateErr
}

func (f *fakeRepo) CountUserCoupons(_ context.Context, _ *sqlx.Tx, userID, templateID int64) (int, error) {
	f.countMineUserID = userID
	f.countMineTemplateID = templateID
	f.record("countUserCoupons")
	return f.countMine, f.countMineErr
}

func (f *fakeRepo) IncrementClaimedCount(_ context.Context, _ *sqlx.Tx, templateID int64) error {
	f.incrementCalls++
	f.incrementTemplateID = templateID
	f.record("incrementClaimedCount")
	return f.incrementErr
}

func (f *fakeRepo) InsertUserCoupon(_ context.Context, _ *sqlx.Tx, userID, templateID int64,
	receiveTime, expireTime timex.LocalDateTime) (int64, error) {
	f.insertCouponCalls++
	f.insertCouponUserID = userID
	f.insertCouponTID = templateID
	f.insertReceive = receiveTime
	f.insertExpire = expireTime
	f.record("insertUserCoupon")
	return f.insertCouponID, f.insertCouponErr
}

func (f *fakeRepo) FindClaimedCoupon(_ context.Context, _ *sqlx.Tx, id int64) (*ClaimResp, error) {
	f.claimedCouponID = id
	f.record("findClaimedCoupon")
	return f.claimedCoupon, f.claimedCouponErr
}

func (f *fakeRepo) FindMemberForQuote(_ context.Context, _ *sqlx.Tx, userID int64) (*QuoteMember, error) {
	f.memberForQuoteUID = userID
	f.record("findMemberForQuote")
	return f.memberForQuote, f.memberForQuoteErr
}

func (f *fakeRepo) LockCouponForQuote(_ context.Context, _ *sqlx.Tx, couponID, userID int64) (*QuoteCoupon, error) {
	f.lockCouponID = couponID
	f.lockCouponUserID = userID
	f.record("lockCouponForQuote")
	return f.lockCoupon, f.lockCouponErr
}

func (f *fakeRepo) ConsumeCoupon(_ context.Context, _ *sqlx.Tx, userID, couponID, orderID int64) (int64, error) {
	f.consumeCalls++
	f.consumeUserID = userID
	f.consumeCouponID = couponID
	f.consumeOrderID = orderID
	f.record("consumeCoupon")
	return f.consumeRows, f.consumeErr
}

func (f *fakeRepo) ReleaseCoupon(_ context.Context, _ *sqlx.Tx, orderID int64) error {
	f.releaseCalls++
	f.releaseOrderID = orderID
	f.record("releaseCoupon")
	return f.releaseErr
}

func (f *fakeRepo) LockMemberAccount(_ context.Context, _ *sqlx.Tx, userID int64) (*MemberAccount, error) {
	f.lockMemberUserID = userID
	f.record("lockMemberAccount")
	return f.memberAccount, f.memberAccountErr
}

func (f *fakeRepo) InsertIgnoreLedger(_ context.Context, _ *sqlx.Tx, userID int64, kind string,
	changeValue int, bizType, bizID, remark string) (int64, error) {
	f.ledgerInserts = append(f.ledgerInserts, ledgerInsertCall{
		userID: userID, kind: kind, changeValue: changeValue, bizType: bizType, bizID: bizID, remark: remark,
	})
	f.record("insertLedger:" + kind)
	if f.insertLedgerErr != nil {
		return 0, f.insertLedgerErr
	}
	if f.insertLedgerRows != nil {
		if rows, ok := f.insertLedgerRows[kind]; ok {
			return rows, nil
		}
	}
	return 1, nil
}

func (f *fakeRepo) UpdateLedgerBalance(_ context.Context, _ *sqlx.Tx, userID int64,
	kind, bizType, bizID string, balanceAfter int) error {
	f.updateLedgerCalls = append(f.updateLedgerCalls, updateLedgerCall{
		userID: userID, kind: kind, bizType: bizType, bizID: bizID, balanceAfter: balanceAfter,
	})
	f.record("updateLedger:" + kind)
	return f.updateLedgerErr
}

func (f *fakeRepo) ResolveLevelCode(_ context.Context, _ *sqlx.Tx, growth int) (string, error) {
	f.resolveLevelGrowth = growth
	f.record("resolveLevelCode")
	return f.resolveLevelCode, f.resolveLevelErr
}

func (f *fakeRepo) UpdateMemberAccount(_ context.Context, _ *sqlx.Tx, userID int64,
	growth, points int, levelCode string) error {
	f.updateMemberCalls = append(f.updateMemberCalls, updateMemberCall{
		userID: userID, growth: growth, points: points, levelCode: levelCode,
	})
	f.record("updateMemberAccount")
	return f.updateMemberErr
}

func newTestService(repo *fakeRepo) *Service {
	return NewService(repo, nil)
}

func assertBizError(t *testing.T, err error, wantMsg string) {
	t.Helper()
	var biz *apperr.BizError
	if !errors.As(err, &biz) {
		t.Fatalf("err = %v (%T), want BizError %q", err, err, wantMsg)
	}
	if biz.Code != apperr.CodeBizError || biz.Msg != wantMsg {
		t.Fatalf("biz = {code:%d msg:%q}, want {code:%d msg:%q}", biz.Code, biz.Msg, apperr.CodeBizError, wantMsg)
	}
}

func TestProfile_ComputesNextLevelAndProgress(t *testing.T) {
	repo := &fakeRepo{
		profile: &Profile{
			UserID: 3, LevelCode: "NORMAL", LevelName: "普通会员",
			Growth: 320, Points: 320,
			DiscountPercent: fx2("0.00"), PointsMultiplier: fx2("1.00"),
			Benefits: strp("基础权益"), CouponCount: 2,
		},
		levels: seedLevels(),
	}
	got, err := newTestService(repo).Profile(context.Background(), 3)
	if err != nil {
		t.Fatalf("Profile error: %v", err)
	}
	if got.UserID != 3 || got.LevelCode != "NORMAL" || got.LevelName != "普通会员" ||
		got.Growth != 320 || got.Points != 320 || got.CouponCount != 2 {
		t.Fatalf("profile fields = %+v", got)
	}
	if got.NextLevel == nil || got.NextLevel.Code != "SILVER" || got.NextLevel.MinGrowth != 999 {
		t.Fatalf("nextLevel = %+v", got.NextLevel)
	}
	if got.GrowthToNext != 679 || got.LevelProgress != 32 {
		t.Fatalf("growthToNext=%d levelProgress=%d, want 679/32", got.GrowthToNext, got.LevelProgress)
	}
	if len(got.Levels) != 4 || got.Levels[0].Code != "NORMAL" || got.Levels[3].Code != "PLATINUM" {
		t.Fatalf("levels = %+v", got.Levels)
	}
	if repo.ensureCalls != 0 {
		t.Fatalf("ensureMember should not be called for existing member, calls=%d", repo.ensureCalls)
	}
	if repo.profileUserID != 3 || repo.profileCalls != 1 {
		t.Fatalf("profile query args user=%d calls=%d", repo.profileUserID, repo.profileCalls)
	}
}

func TestProfile_ProgressBoundaries(t *testing.T) {
	cases := []struct {
		name         string
		growth       int
		levelCode    string
		wantNext     string
		wantToNext   int
		wantProgress int
	}{
		{"at silver floor", 999, "SILVER", "GOLD", 4000, 0},
		{"mid silver", 2999, "SILVER", "GOLD", 2000, 50},
		{"one below gold", 4998, "SILVER", "GOLD", 1, 99},
		{"at gold floor", 4999, "GOLD", "PLATINUM", 5000, 0},
		{"one below platinum", 9998, "GOLD", "PLATINUM", 1, 99},
		{"highest", 12000, "PLATINUM", "", 0, 100},
		{"negative growth target equals floor", -1, "NORMAL", "NORMAL", 1, 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{
				profile: &Profile{
					UserID: 7, LevelCode: tc.levelCode, LevelName: "x", Growth: tc.growth,
					DiscountPercent: fx2("0.00"), PointsMultiplier: fx2("1.00"),
				},
				levels: seedLevels(),
			}
			got, err := newTestService(repo).Profile(context.Background(), 7)
			if err != nil {
				t.Fatalf("Profile error: %v", err)
			}
			if tc.wantNext == "" {
				if got.NextLevel != nil {
					t.Fatalf("nextLevel = %+v, want nil", got.NextLevel)
				}
			} else if got.NextLevel == nil || got.NextLevel.Code != tc.wantNext {
				t.Fatalf("nextLevel = %+v, want %s", got.NextLevel, tc.wantNext)
			}
			if got.GrowthToNext != tc.wantToNext || got.LevelProgress != tc.wantProgress {
				t.Fatalf("toNext=%d progress=%d, want %d/%d",
					got.GrowthToNext, got.LevelProgress, tc.wantToNext, tc.wantProgress)
			}
		})
	}
}

func TestProfile_EnsuresMemberOnlyWhenMissing(t *testing.T) {
	repo := &fakeRepo{
		profileAfterEnsure: &Profile{
			UserID: 3, LevelCode: "NORMAL", LevelName: "普通会员",
			DiscountPercent: fx2("0.00"), PointsMultiplier: fx2("1.00"),
		},
		levels: seedLevels(),
	}
	got, err := newTestService(repo).Profile(context.Background(), 3)
	if err != nil {
		t.Fatalf("Profile error: %v", err)
	}
	if got.UserID != 3 {
		t.Fatalf("profile = %+v", got)
	}
	wantOps := []string{"findProfile", "ensureMember", "findProfile", "listLevels"}
	if !reflect.DeepEqual(repo.ops, wantOps) {
		t.Fatalf("ops = %v, want %v", repo.ops, wantOps)
	}
	if repo.ensureUserID != 3 || repo.profileCalls != 2 {
		t.Fatalf("ensure uid=%d profile calls=%d", repo.ensureUserID, repo.profileCalls)
	}
}

func TestProfile_ErrorsAndEmptyLevels(t *testing.T) {
	t.Run("still missing after ensure", func(t *testing.T) {
		repo := &fakeRepo{}
		_, err := newTestService(repo).Profile(context.Background(), 3)
		if err == nil || err.Error() != "会员账户不存在" {
			t.Fatalf("err = %v", err)
		}
		if repo.ensureCalls != 1 {
			t.Fatalf("ensure calls = %d", repo.ensureCalls)
		}
	})
	t.Run("find profile error", func(t *testing.T) {
		boom := errors.New("db down")
		repo := &fakeRepo{profileErr: boom}
		_, err := newTestService(repo).Profile(context.Background(), 3)
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("levels error", func(t *testing.T) {
		boom := errors.New("db down")
		repo := &fakeRepo{profile: &Profile{UserID: 3, LevelCode: "NORMAL"}, levelsErr: boom}
		_, err := newTestService(repo).Profile(context.Background(), 3)
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("empty levels yields empty slice and highest progress", func(t *testing.T) {
		repo := &fakeRepo{profile: &Profile{UserID: 3, LevelCode: "NORMAL", Growth: 5}}
		got, err := newTestService(repo).Profile(context.Background(), 3)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if got.Levels == nil || len(got.Levels) != 0 {
			t.Fatalf("levels = %#v", got.Levels)
		}
		if got.NextLevel != nil || got.GrowthToNext != 0 || got.LevelProgress != 100 {
			t.Fatalf("derived = %+v", got)
		}
	})
}

func TestLedger_ReadOnlyAndEmpty(t *testing.T) {
	repo := &fakeRepo{}
	items, err := newTestService(repo).Ledger(context.Background(), 9)
	if err != nil {
		t.Fatalf("Ledger error: %v", err)
	}
	if items == nil || len(items) != 0 {
		t.Fatalf("items = %#v", items)
	}
	if repo.ledgerUserID != 9 {
		t.Fatalf("userID = %d", repo.ledgerUserID)
	}
	if repo.ensureCalls != 0 {
		t.Fatalf("ledger must not ensure member, calls=%d", repo.ensureCalls)
	}

	want := []LedgerItem{{ID: 1, Kind: KindGrowth, ChangeValue: 320, BalanceAfter: 320, BizType: BizTypeOrder, BizID: "9001"}}
	repo = &fakeRepo{ledger: want}
	got, err := newTestService(repo).Ledger(context.Background(), 9)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%+v err=%v", got, err)
	}

	boom := errors.New("db down")
	repo = &fakeRepo{ledgerErr: boom}
	if _, err := newTestService(repo).Ledger(context.Background(), 9); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestCouponTemplates_CanClaim(t *testing.T) {
	repo := &fakeRepo{
		templates: []CouponTemplate{
			{ID: 1, Code: "A", ClaimedByMe: 0, PerUserLimit: 1, RemainingStock: 10},
			{ID: 2, Code: "B", ClaimedByMe: 1, PerUserLimit: 1, RemainingStock: 10},
			{ID: 3, Code: "C", ClaimedByMe: 0, PerUserLimit: 2, RemainingStock: 0},
			{ID: 4, Code: "D", ClaimedByMe: 1, PerUserLimit: 2, RemainingStock: 5},
		},
	}
	got, err := newTestService(repo).CouponTemplates(context.Background(), 8)
	if err != nil {
		t.Fatalf("CouponTemplates error: %v", err)
	}
	if repo.templatesUserID != 8 {
		t.Fatalf("userID = %d", repo.templatesUserID)
	}
	wantCan := []bool{true, false, false, true}
	for i, want := range wantCan {
		if got[i].CanClaim != want {
			t.Fatalf("template %d canClaim=%v, want %v", i, got[i].CanClaim, want)
		}
	}

	repo = &fakeRepo{}
	empty, err := newTestService(repo).CouponTemplates(context.Background(), 8)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty = %#v err=%v", empty, err)
	}

	boom := errors.New("db down")
	repo = &fakeRepo{templatesErr: boom}
	if _, err := newTestService(repo).CouponTemplates(context.Background(), 8); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestMyCoupons_StatusValidationAndFilter(t *testing.T) {
	cases := []struct {
		name       string
		status     string
		wantFilter string
		wantErr    string
	}{
		{"empty", "", "", ""},
		{"spaces", "   ", "", ""},
		{"unused", "UNUSED", "UNUSED", ""},
		{"used", "USED", "USED", ""},
		{"expired", "EXPIRED", "EXPIRED", ""},
		{"invalid", "ACTIVE", "", "优惠券状态参数不正确"},
		{"invalid lowercase", "unused", "", "优惠券状态参数不正确"},
		{"invalid padded", " UNUSED", "", "优惠券状态参数不正确"},
		{"invalid trailing space", "UNUSED ", "", "优惠券状态参数不正确"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			items, err := newTestService(repo).MyCoupons(context.Background(), 4, tc.status)
			if tc.wantErr != "" {
				assertBizError(t, err, tc.wantErr)
				if repo.myCouponsCalls != 0 {
					t.Fatalf("repo called on invalid status: %d", repo.myCouponsCalls)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if items == nil {
				t.Fatalf("items should be empty slice, got nil")
			}
			if repo.myCouponsUserID != 4 || repo.myCouponsStatus != tc.wantFilter {
				t.Fatalf("args user=%d status=%q, want 4/%q",
					repo.myCouponsUserID, repo.myCouponsStatus, tc.wantFilter)
			}
		})
	}

	boom := errors.New("db down")
	repo := &fakeRepo{myCouponsErr: boom}
	if _, err := newTestService(repo).MyCoupons(context.Background(), 4, "USED"); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestClaim_Success(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	fixedNow := time.Date(2026, 12, 19, 20, 1, 0, 500_000_000, loc)
	repo := &fakeRepo{
		lockTemplate: &CouponTemplateLock{
			ID: 1, Name: "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
			ValidDays: 30, TotalStock: 100000, ClaimedCount: 0, PerUserLimit: 1, Status: 1,
		},
		countMine:      0,
		insertCouponID: 515,
		claimedCoupon: &ClaimResp{
			ID: 515, TemplateID: 1, Name: "新人立减券", Amount: fx2("20.00"), MinSpend: fx2("100.00"),
			Status:      CouponUnused,
			ReceiveTime: timex.LocalDateTime(time.Date(2026, 12, 19, 20, 1, 0, 0, loc)),
			ExpireTime:  timex.LocalDateTime(time.Date(2027, 1, 18, 20, 1, 0, 0, loc)),
		},
	}
	svc := newTestService(repo)
	svc.now = func() time.Time { return fixedNow }

	got, err := svc.Claim(context.Background(), 3, 1)
	if err != nil {
		t.Fatalf("Claim error: %v", err)
	}
	if got.ID != 515 || got.TemplateID != 1 || got.Status != CouponUnused {
		t.Fatalf("resp = %+v", got)
	}
	wantOps := []string{
		"ensureMember", "lockCouponTemplate", "countUserCoupons",
		"incrementClaimedCount", "insertUserCoupon", "findClaimedCoupon",
	}
	if !reflect.DeepEqual(repo.ops, wantOps) {
		t.Fatalf("ops = %v, want %v", repo.ops, wantOps)
	}
	if repo.ensureUserID != 3 || repo.lockTemplateID != 1 || repo.countMineUserID != 3 ||
		repo.countMineTemplateID != 1 || repo.incrementTemplateID != 1 {
		t.Fatalf("repo args = ensure:%d lock:%d count:%d/%d inc:%d",
			repo.ensureUserID, repo.lockTemplateID, repo.countMineUserID,
			repo.countMineTemplateID, repo.incrementTemplateID)
	}
	if repo.insertCouponCalls != 1 || repo.insertCouponUserID != 3 || repo.insertCouponTID != 1 {
		t.Fatalf("insert args = calls:%d user:%d tpl:%d", repo.insertCouponCalls, repo.insertCouponUserID, repo.insertCouponTID)
	}
	if repo.insertReceive.String() != "2026-12-19T20:01:00" ||
		repo.insertExpire.String() != "2027-01-18T20:01:00" {
		t.Fatalf("receive=%s expire=%s", repo.insertReceive.String(), repo.insertExpire.String())
	}
	if repo.claimedCouponID != 515 {
		t.Fatalf("find claimed id = %d", repo.claimedCouponID)
	}
}

func TestClaim_Errors(t *testing.T) {
	validTpl := &CouponTemplateLock{
		ID: 1, ValidDays: 30, TotalStock: 10, ClaimedCount: 0, PerUserLimit: 1, Status: 1,
	}
	boom := errors.New("db down")
	cases := []struct {
		name        string
		repo        *fakeRepo
		wantMsg     string
		wantErr     error
		wantInc     int
		wantCounted bool
	}{
		{"template missing", &fakeRepo{lockTemplate: nil}, "优惠券活动不存在或已下架", nil, 0, false},
		{"template offline", &fakeRepo{lockTemplate: &CouponTemplateLock{ID: 1, Status: 0}}, "优惠券活动不存在或已下架", nil, 0, false},
		{"per user limit reached", &fakeRepo{lockTemplate: validTpl, countMine: 1}, "该优惠券已达每人领取上限", nil, 0, true},
		{"limit above one", &fakeRepo{lockTemplate: &CouponTemplateLock{ID: 1, ValidDays: 30, TotalStock: 10, PerUserLimit: 2, Status: 1}, countMine: 2}, "该优惠券已达每人领取上限", nil, 0, true},
		{"stock exhausted", &fakeRepo{lockTemplate: &CouponTemplateLock{ID: 1, ValidDays: 30, TotalStock: 10, ClaimedCount: 10, PerUserLimit: 1, Status: 1}, countMine: 0}, "优惠券已领完", nil, 0, true},
		{"ensure error", &fakeRepo{ensureErr: boom}, "", boom, 0, false},
		{"lock error", &fakeRepo{lockTemplateErr: boom}, "", boom, 0, false},
		{"count error", &fakeRepo{lockTemplate: validTpl, countMineErr: boom}, "", boom, 0, true},
		{"increment error", &fakeRepo{lockTemplate: validTpl, incrementErr: boom}, "", boom, 1, true},
		{"insert error", &fakeRepo{lockTemplate: validTpl, insertCouponErr: boom}, "", boom, 1, true},
		{"find error", &fakeRepo{lockTemplate: validTpl, claimedCouponErr: boom}, "", boom, 1, true},
		{"find nil", &fakeRepo{lockTemplate: validTpl, claimedCoupon: nil}, "", nil, 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := newTestService(tc.repo)
			svc.now = func() time.Time { return time.Date(2026, 12, 19, 20, 1, 0, 0, time.Local) }
			_, err := svc.Claim(context.Background(), 3, 1)
			if tc.wantMsg != "" {
				assertBizError(t, err, tc.wantMsg)
			} else if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
			} else if err == nil {
				t.Fatalf("expected error, got nil")
			}
			if tc.repo.incrementCalls != tc.wantInc {
				t.Fatalf("increment calls = %d, want %d", tc.repo.incrementCalls, tc.wantInc)
			}
			if tc.wantCounted && tc.repo.countMineUserID != 3 {
				t.Fatalf("count not called with user 3")
			}
			if !tc.wantCounted && tc.repo.countMineUserID != 0 {
				t.Fatalf("count should not be called")
			}
		})
	}
}

func TestConsumeAndReleaseCoupon(t *testing.T) {
	t.Run("consume success", func(t *testing.T) {
		repo := &fakeRepo{consumeRows: 1}
		if err := newTestService(repo).ConsumeCoupon(context.Background(), nil, 3, 11, 22); err != nil {
			t.Fatalf("ConsumeCoupon error: %v", err)
		}
		if repo.consumeCalls != 1 || repo.consumeUserID != 3 || repo.consumeCouponID != 11 || repo.consumeOrderID != 22 {
			t.Fatalf("args = calls:%d %d/%d/%d", repo.consumeCalls, repo.consumeUserID, repo.consumeCouponID, repo.consumeOrderID)
		}
	})
	t.Run("consume rows not one", func(t *testing.T) {
		for _, rows := range []int64{0, 2} {
			repo := &fakeRepo{consumeRows: rows}
			err := newTestService(repo).ConsumeCoupon(context.Background(), nil, 3, 11, 22)
			assertBizError(t, err, "优惠券已被使用，请重新选择")
		}
	})
	t.Run("consume error", func(t *testing.T) {
		boom := errors.New("db down")
		repo := &fakeRepo{consumeErr: boom}
		if err := newTestService(repo).ConsumeCoupon(context.Background(), nil, 3, 11, 22); !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("release success and error", func(t *testing.T) {
		repo := &fakeRepo{}
		if err := newTestService(repo).ReleaseCoupon(context.Background(), nil, 77); err != nil {
			t.Fatalf("ReleaseCoupon error: %v", err)
		}
		if repo.releaseCalls != 1 || repo.releaseOrderID != 77 {
			t.Fatalf("release calls=%d order=%d", repo.releaseCalls, repo.releaseOrderID)
		}
		boom := errors.New("db down")
		repo = &fakeRepo{releaseErr: boom}
		if err := newTestService(repo).ReleaseCoupon(context.Background(), nil, 77); !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestEnsureMember(t *testing.T) {
	repo := &fakeRepo{}
	if err := newTestService(repo).EnsureMember(context.Background(), nil, 6); err != nil {
		t.Fatalf("err = %v", err)
	}
	if repo.ensureCalls != 1 || repo.ensureUserID != 6 {
		t.Fatalf("calls=%d uid=%d", repo.ensureCalls, repo.ensureUserID)
	}
	boom := errors.New("db down")
	repo = &fakeRepo{ensureErr: boom}
	if err := newTestService(repo).EnsureMember(context.Background(), nil, 6); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestAwardForOrder_FirstAward(t *testing.T) {
	repo := &fakeRepo{
		memberAccount: &MemberAccount{
			LevelCode: "NORMAL", Growth: 100, Points: 50, PointsMultiplier: dec("1.00"),
		},
		resolveLevelCode: "NORMAL",
	}
	got, err := newTestService(repo).AwardForOrder(context.Background(), nil, 3, 9001, dec("320.99"))
	if err != nil {
		t.Fatalf("AwardForOrder error: %v", err)
	}
	want := AwardResult{GrowthEarned: 320, PointsEarned: 320, Growth: 420, Points: 370, LevelCode: "NORMAL"}
	if got != want {
		t.Fatalf("result = %+v, want %+v", got, want)
	}
	wantOps := []string{
		"ensureMember", "lockMemberAccount",
		"insertLedger:GROWTH", "updateLedger:GROWTH",
		"insertLedger:POINTS", "updateLedger:POINTS",
		"resolveLevelCode", "updateMemberAccount",
	}
	if !reflect.DeepEqual(repo.ops, wantOps) {
		t.Fatalf("ops = %v, want %v", repo.ops, wantOps)
	}
	if len(repo.ledgerInserts) != 2 {
		t.Fatalf("ledger inserts = %+v", repo.ledgerInserts)
	}
	wantLedger := []ledgerInsertCall{
		{userID: 3, kind: KindGrowth, changeValue: 320, bizType: BizTypeOrder, bizID: "9001", remark: "订单完成成长值"},
		{userID: 3, kind: KindPoints, changeValue: 320, bizType: BizTypeOrder, bizID: "9001", remark: "订单完成积分"},
	}
	if !reflect.DeepEqual(repo.ledgerInserts, wantLedger) {
		t.Fatalf("ledger inserts = %+v, want %+v", repo.ledgerInserts, wantLedger)
	}
	wantUpdates := []updateLedgerCall{
		{userID: 3, kind: KindGrowth, bizType: BizTypeOrder, bizID: "9001", balanceAfter: 420},
		{userID: 3, kind: KindPoints, bizType: BizTypeOrder, bizID: "9001", balanceAfter: 370},
	}
	if !reflect.DeepEqual(repo.updateLedgerCalls, wantUpdates) {
		t.Fatalf("ledger updates = %+v, want %+v", repo.updateLedgerCalls, wantUpdates)
	}
	if repo.resolveLevelGrowth != 420 {
		t.Fatalf("resolve growth = %d", repo.resolveLevelGrowth)
	}
	wantMember := []updateMemberCall{{userID: 3, growth: 420, points: 370, levelCode: "NORMAL"}}
	if !reflect.DeepEqual(repo.updateMemberCalls, wantMember) {
		t.Fatalf("member updates = %+v, want %+v", repo.updateMemberCalls, wantMember)
	}
}

func TestAwardForOrder_DuplicateAndPartial(t *testing.T) {
	t.Run("repeat same order awards nothing", func(t *testing.T) {
		repo := &fakeRepo{
			memberAccount:    &MemberAccount{LevelCode: "NORMAL", Growth: 420, Points: 370, PointsMultiplier: dec("1.00")},
			insertLedgerRows: map[string]int64{KindGrowth: 0, KindPoints: 0},
			resolveLevelCode: "NORMAL",
		}
		got, err := newTestService(repo).AwardForOrder(context.Background(), nil, 3, 9001, dec("320.99"))
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		want := AwardResult{Growth: 420, Points: 370, LevelCode: "NORMAL"}
		if got != want {
			t.Fatalf("got = %+v, want %+v", got, want)
		}
		if len(repo.updateLedgerCalls) != 0 {
			t.Fatalf("should not update balance_after on duplicate: %+v", repo.updateLedgerCalls)
		}
		if len(repo.updateMemberCalls) != 1 || repo.updateMemberCalls[0].growth != 420 || repo.updateMemberCalls[0].points != 370 {
			t.Fatalf("member updates = %+v", repo.updateMemberCalls)
		}
	})

	t.Run("partial duplicate updates only inserted kind", func(t *testing.T) {
		repo := &fakeRepo{
			memberAccount:    &MemberAccount{LevelCode: "NORMAL", Growth: 10, Points: 20, PointsMultiplier: dec("1.00")},
			insertLedgerRows: map[string]int64{KindGrowth: 0, KindPoints: 1},
			resolveLevelCode: "NORMAL",
		}
		got, err := newTestService(repo).AwardForOrder(context.Background(), nil, 3, 9002, dec("50.00"))
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		want := AwardResult{GrowthEarned: 0, PointsEarned: 50, Growth: 10, Points: 70, LevelCode: "NORMAL"}
		if got != want {
			t.Fatalf("got = %+v, want %+v", got, want)
		}
		if len(repo.updateLedgerCalls) != 1 || repo.updateLedgerCalls[0].kind != KindPoints || repo.updateLedgerCalls[0].balanceAfter != 70 {
			t.Fatalf("ledger updates = %+v", repo.updateLedgerCalls)
		}
	})
}

func TestAwardForOrder_RoundingMultiplierAndNegative(t *testing.T) {
	t.Run("points multiplier floor", func(t *testing.T) {
		repo := &fakeRepo{
			memberAccount:    &MemberAccount{LevelCode: "SILVER", Growth: 0, Points: 0, PointsMultiplier: dec("1.50")},
			resolveLevelCode: "SILVER",
		}
		got, err := newTestService(repo).AwardForOrder(context.Background(), nil, 3, 1, dec("100.99"))
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		// 增长值 100（floor），积分 floor(100.99 * 1.5) = floor(151.485) = 151
		if got.GrowthEarned != 100 || got.PointsEarned != 151 || got.Growth != 100 || got.Points != 151 {
			t.Fatalf("got = %+v", got)
		}
	})
	t.Run("negative paid treated as zero", func(t *testing.T) {
		repo := &fakeRepo{
			memberAccount:    &MemberAccount{LevelCode: "NORMAL", Growth: 10, Points: 20, PointsMultiplier: dec("1.20")},
			resolveLevelCode: "NORMAL",
		}
		got, err := newTestService(repo).AwardForOrder(context.Background(), nil, 3, 1, dec("-10.50"))
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		want := AwardResult{GrowthEarned: 0, PointsEarned: 0, Growth: 10, Points: 20, LevelCode: "NORMAL"}
		if got != want {
			t.Fatalf("got = %+v, want %+v", got, want)
		}
		if len(repo.ledgerInserts) != 2 || repo.ledgerInserts[0].changeValue != 0 || repo.ledgerInserts[1].changeValue != 0 {
			t.Fatalf("ledger inserts = %+v", repo.ledgerInserts)
		}
	})
}

func TestAwardForOrder_Errors(t *testing.T) {
	boom := errors.New("db down")
	member := &MemberAccount{LevelCode: "NORMAL", Growth: 0, Points: 0, PointsMultiplier: dec("1.00")}
	cases := []struct {
		name string
		repo *fakeRepo
		want string // biz msg or "boom" or "nil member"
	}{
		{"ensure error", &fakeRepo{ensureErr: boom}, "boom"},
		{"lock error", &fakeRepo{memberAccountErr: boom}, "boom"},
		{"member nil", &fakeRepo{memberAccount: nil}, "nil member"},
		{"growth ledger insert error", &fakeRepo{memberAccount: member, insertLedgerErr: boom}, "boom"},
		{"update ledger error", &fakeRepo{memberAccount: member, updateLedgerErr: boom}, "boom"},
		{"resolve level error", &fakeRepo{memberAccount: member, resolveLevelErr: boom}, "boom"},
		{"update member error", &fakeRepo{memberAccount: member, resolveLevelCode: "NORMAL", updateMemberErr: boom}, "boom"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newTestService(tc.repo).AwardForOrder(context.Background(), nil, 3, 9, dec("10.00"))
			switch tc.want {
			case "boom":
				if !errors.Is(err, boom) {
					t.Fatalf("err = %v, want boom", err)
				}
			case "nil member":
				if err == nil || err.Error() != "会员账户不存在" {
					t.Fatalf("err = %v", err)
				}
			}
		})
	}
}

func TestQuote_ServiceWiring(t *testing.T) {
	t.Run("guest without coupon never touches repo", func(t *testing.T) {
		repo := &fakeRepo{}
		got, err := newTestService(repo).Quote(context.Background(), nil, QuoteInput{
			Rent: dec("500.00"),
		})
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if got.LevelCode != "NORMAL" || got.LevelName != "普通会员" || !got.TotalAmount.Equal(dec("500.00")) {
			t.Fatalf("got = %+v", got)
		}
		if len(repo.ops) != 0 {
			t.Fatalf("repo should not be called, ops=%v", repo.ops)
		}
	})

	t.Run("missing member treated as normal without ensure", func(t *testing.T) {
		repo := &fakeRepo{}
		got, err := newTestService(repo).Quote(context.Background(), nil, QuoteInput{
			UserID: i64p(3), Rent: dec("500.00"),
		})
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if got.LevelCode != "NORMAL" || !got.MemberDiscount.Equal(dec("0")) {
			t.Fatalf("got = %+v", got)
		}
		if repo.memberForQuoteUID != 3 || repo.ensureCalls != 0 {
			t.Fatalf("memberUID=%d ensureCalls=%d", repo.memberForQuoteUID, repo.ensureCalls)
		}
	})

	t.Run("guest with coupon rejected before lock query", func(t *testing.T) {
		repo := &fakeRepo{}
		_, err := newTestService(repo).Quote(context.Background(), nil, QuoteInput{
			CouponID: i64p(11), Rent: dec("500.00"),
		})
		assertBizError(t, err, "请先登录后使用优惠券")
		if len(repo.ops) != 0 {
			t.Fatalf("ops = %v", repo.ops)
		}
	})

	t.Run("member and coupon loaded and locked", func(t *testing.T) {
		repo := &fakeRepo{
			memberForQuote: &QuoteMember{
				LevelCode: "SILVER", LevelName: "白银会员",
				DiscountPercent: dec("2.00"), PointsMultiplier: dec("1.20"),
			},
			lockCoupon: &QuoteCoupon{
				ID: 11, Status: CouponUnused,
				ExpireTime: timex.LocalDateTime(time.Now().Add(time.Hour)),
				Name:       "新人立减券", Amount: dec("20.00"), MinSpend: dec("100.00"),
			},
		}
		got, err := newTestService(repo).Quote(context.Background(), nil, QuoteInput{
			UserID: i64p(3), Rent: dec("500.00"), Insurance: dec("100.00"), OneWay: dec("50.00"),
			CouponID: i64p(11),
		})
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if !got.MemberDiscount.Equal(dec("10.00")) || !got.CouponDiscount.Equal(dec("20.00")) ||
			!got.TotalDiscount.Equal(dec("30.00")) || !got.TotalAmount.Equal(dec("620.00")) ||
			got.UserCouponID == nil || *got.UserCouponID != 11 || got.CouponName == nil || *got.CouponName != "新人立减券" {
			t.Fatalf("got = %+v", got)
		}
		if repo.memberForQuoteUID != 3 || repo.lockCouponID != 11 || repo.lockCouponUserID != 3 {
			t.Fatalf("repo args member=%d coupon=%d/%d", repo.memberForQuoteUID, repo.lockCouponID, repo.lockCouponUserID)
		}
	})

	t.Run("repo errors propagate", func(t *testing.T) {
		boom := errors.New("db down")
		repo := &fakeRepo{memberForQuoteErr: boom}
		if _, err := newTestService(repo).Quote(context.Background(), nil, QuoteInput{UserID: i64p(3)}); !errors.Is(err, boom) {
			t.Fatalf("member err = %v", err)
		}
		repo = &fakeRepo{lockCouponErr: boom}
		if _, err := newTestService(repo).Quote(context.Background(), nil, QuoteInput{UserID: i64p(3), CouponID: i64p(1)}); !errors.Is(err, boom) {
			t.Fatalf("coupon err = %v", err)
		}
	})
}
