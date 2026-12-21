package recommend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/decimalx"
)

type recordCall struct {
	userID, carID int64
	behavior      string
	weight        decimal.Decimal
}

type similarUsersCall struct {
	userID int64
	carIDs []int64
	limit  int
}

type popularCall struct {
	cityCode   string
	excludeIDs []int64
	limit      int
}

type similarCall struct {
	carID int64
	limit int
}

type saveCall struct {
	userID, carID int64
	score         decimal.Decimal
	reason        string
	batchDate     string
}

type fakeRepo struct {
	calls []string

	recordCalls []recordCall
	recordErr   error

	behaviors       []CarWeight
	behaviorsErr    error
	behaviorsUserID *int64

	similarUsers     []int64
	similarUsersErr  error
	similarUsersCall *similarUsersCall

	behaviorsOfUsers      []UserCarWeight
	behaviorsOfUsersErr   error
	behaviorsOfUsersCalls [][]int64

	popularFn    func(cityCode string, excludeIDs []int64, limit int) ([]Card, error)
	popularCalls []popularCall

	byIDs     []Card
	byIDsErr  error
	byIDsArgs [][]int64

	similar     []Card
	similarErr  error
	similarCall *similarCall
	fallback    []Card
	fallbackErr error
	fallbackArg *similarCall

	clearCalls []int64
	clearErr   error
	saveCalls  []saveCall
	saveErr    error
}

func (f *fakeRepo) Record(_ context.Context, userID, carID int64, behavior string, weight decimal.Decimal) error {
	f.calls = append(f.calls, "record")
	f.recordCalls = append(f.recordCalls, recordCall{userID: userID, carID: carID, behavior: behavior, weight: weight})
	return f.recordErr
}

func (f *fakeRepo) Behaviors(_ context.Context, userID int64) ([]CarWeight, error) {
	f.calls = append(f.calls, "behaviors")
	uid := userID
	f.behaviorsUserID = &uid
	return f.behaviors, f.behaviorsErr
}

func (f *fakeRepo) SimilarUsers(_ context.Context, userID int64, carIDs []int64, limit int) ([]int64, error) {
	f.calls = append(f.calls, "similarUsers")
	f.similarUsersCall = &similarUsersCall{userID: userID, carIDs: append([]int64{}, carIDs...), limit: limit}
	return f.similarUsers, f.similarUsersErr
}

func (f *fakeRepo) BehaviorsOfUsers(_ context.Context, userIDs []int64) ([]UserCarWeight, error) {
	f.calls = append(f.calls, "behaviorsOfUsers")
	f.behaviorsOfUsersCalls = append(f.behaviorsOfUsersCalls, append([]int64{}, userIDs...))
	return f.behaviorsOfUsers, f.behaviorsOfUsersErr
}

func (f *fakeRepo) Popular(_ context.Context, cityCode string, excludeIDs []int64, limit int) ([]Card, error) {
	f.calls = append(f.calls, "popular")
	f.popularCalls = append(f.popularCalls, popularCall{
		cityCode: cityCode, excludeIDs: append([]int64{}, excludeIDs...), limit: limit,
	})
	if f.popularFn != nil {
		return f.popularFn(cityCode, excludeIDs, limit)
	}
	return []Card{}, nil
}

func (f *fakeRepo) ByIDs(_ context.Context, ids []int64) ([]Card, error) {
	f.calls = append(f.calls, "byIds")
	f.byIDsArgs = append(f.byIDsArgs, append([]int64{}, ids...))
	return f.byIDs, f.byIDsErr
}

func (f *fakeRepo) Similar(_ context.Context, carID int64, limit int) ([]Card, error) {
	f.calls = append(f.calls, "similar")
	f.similarCall = &similarCall{carID: carID, limit: limit}
	return f.similar, f.similarErr
}

func (f *fakeRepo) FallbackSimilar(_ context.Context, carID int64, limit int) ([]Card, error) {
	f.calls = append(f.calls, "fallbackSimilar")
	f.fallbackArg = &similarCall{carID: carID, limit: limit}
	return f.fallback, f.fallbackErr
}

func (f *fakeRepo) ClearResults(_ context.Context, _ *sqlx.Tx, userID int64) error {
	f.calls = append(f.calls, "clearResults")
	f.clearCalls = append(f.clearCalls, userID)
	return f.clearErr
}

func (f *fakeRepo) SaveResult(_ context.Context, _ *sqlx.Tx, userID, carID int64,
	score decimal.Decimal, reason, batchDate string) error {
	f.calls = append(f.calls, "saveResult")
	f.saveCalls = append(f.saveCalls, saveCall{
		userID: userID, carID: carID, score: score, reason: reason, batchDate: batchDate,
	})
	return f.saveErr
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newServiceForTest(repo *fakeRepo) *Service {
	svc := NewService(repo, nil, discardLogger())
	svc.now = func() time.Time { return time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC) }
	return svc
}

func recCard(id int64) Card {
	return Card{
		ID:       id,
		Title:    "车辆" + decimal.NewFromInt(id).String(),
		DayPrice: decimalx.Fixed2{Decimal: decimal.RequireFromString("100.00")},
		Deposit:  decimalx.Fixed2{Decimal: decimal.RequireFromString("1000.00")},
		Score:    vehicleScore(decimal.RequireFromString("5.0")),
		CityCode: "310100",
	}
}

func scoreJSON(t *testing.T, s *Score) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal score: %v", err)
	}
	return string(b)
}

func TestHome_NoBehaviorFallsBackPopular(t *testing.T) {
	repo := &fakeRepo{}
	repo.behaviors = []CarWeight{}
	repo.popularFn = func(cityCode string, excludeIDs []int64, limit int) ([]Card, error) {
		return []Card{recCard(1), recCard(2)}, nil
	}
	svc := newServiceForTest(repo)
	cards, err := svc.Home(context.Background(), 7, "310100", defaultHomeLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 2 || cards[0].ID != 1 || cards[1].ID != 2 {
		t.Fatalf("cards = %+v", cards)
	}
	for _, c := range cards {
		if c.Reason != reasonPopular {
			t.Errorf("card %d reason = %q, want %q", c.ID, c.Reason, reasonPopular)
		}
		if got := scoreJSON(t, c.Score); got != "5.0" {
			t.Errorf("card %d score = %s, want vehicle score 5.0", c.ID, got)
		}
	}
	wantCalls := []string{"behaviors", "popular"}
	if !reflect.DeepEqual(repo.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", repo.calls, wantCalls)
	}
	call := repo.popularCalls[0]
	if call.cityCode != "310100" || len(call.excludeIDs) != 0 || call.limit != 6 {
		t.Fatalf("popular call = %+v", call)
	}
	if repo.similarUsersCall != nil {
		t.Fatal("similarUsers should not be called when user has no behaviors")
	}
	if len(repo.clearCalls) != 0 || len(repo.saveCalls) != 0 {
		t.Fatal("persist must not run on popular branch")
	}
}

func TestHome_LimitClamp(t *testing.T) {
	cases := []struct{ in, want int }{
		{-5, 1},
		{0, 1},
		{1, 1},
		{6, 6},
		{12, 12},
		{13, 12},
		{999, 12},
	}
	for _, tc := range cases {
		repo := &fakeRepo{}
		repo.popularFn = func(string, []int64, int) ([]Card, error) { return []Card{}, nil }
		svc := newServiceForTest(repo)
		cards, err := svc.Home(context.Background(), 7, "", tc.in)
		if err != nil {
			t.Fatal(err)
		}
		if cards == nil || len(cards) != 0 {
			t.Fatalf("limit %d: cards = %#v, want non-nil empty", tc.in, cards)
		}
		if got := repo.popularCalls[0].limit; got != tc.want {
			t.Errorf("limit %d clamped to %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestHome_PopularExcludeThenRetryWithoutExclude(t *testing.T) {
	repo := &fakeRepo{}
	repo.behaviors = []CarWeight{{CarID: 2, Weight: 2}, {CarID: 1, Weight: 60}}
	repo.similarUsers = []int64{}
	repo.popularFn = func(cityCode string, excludeIDs []int64, limit int) ([]Card, error) {
		if len(excludeIDs) > 0 {
			return []Card{}, nil
		}
		return []Card{recCard(3)}, nil
	}
	svc := newServiceForTest(repo)
	cards, err := svc.Home(context.Background(), 7, "310100", 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || cards[0].ID != 3 || cards[0].Reason != reasonPopular {
		t.Fatalf("cards = %+v", cards)
	}
	// 我的行为车按 carId 升序传给相似用户查询，权重 60 封顶不影响这里
	if repo.similarUsersCall == nil || repo.similarUsersCall.userID != 7 ||
		!reflect.DeepEqual(repo.similarUsersCall.carIDs, []int64{1, 2}) || repo.similarUsersCall.limit != 200 {
		t.Fatalf("similarUsers call = %+v", repo.similarUsersCall)
	}
	if len(repo.popularCalls) != 2 {
		t.Fatalf("popular calls = %+v", repo.popularCalls)
	}
	if !reflect.DeepEqual(repo.popularCalls[0].excludeIDs, []int64{1, 2}) || repo.popularCalls[0].limit != 4 {
		t.Fatalf("popular first call = %+v", repo.popularCalls[0])
	}
	if len(repo.popularCalls[1].excludeIDs) != 0 || repo.popularCalls[1].cityCode != "310100" ||
		repo.popularCalls[1].limit != 4 {
		t.Fatalf("popular retry call = %+v", repo.popularCalls[1])
	}
	if len(repo.behaviorsOfUsersCalls) != 0 {
		t.Fatal("behaviorsOfUsers must not be called when no similar user")
	}
}

func TestHome_CollaborativeFlow(t *testing.T) {
	repo := &fakeRepo{}
	repo.behaviors = []CarWeight{{CarID: 1, Weight: 12}, {CarID: 2, Weight: 3}}
	repo.similarUsers = []int64{102, 101}
	repo.behaviorsOfUsers = []UserCarWeight{
		{UserID: 102, CarID: 1, Weight: 4},
		{UserID: 102, CarID: 2, Weight: 5},
		{UserID: 102, CarID: 4, Weight: 10},
		{UserID: 102, CarID: 3, Weight: 7.25},
		{UserID: 101, CarID: 1, Weight: 2},
		{UserID: 101, CarID: 3, Weight: 1},
	}
	repo.byIDs = []Card{recCard(3), recCard(4)} // 乱序返回，由服务层按 ids 恢复
	svc := newServiceForTest(repo)

	cards, err := svc.Home(context.Background(), 7, "310100", 6)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 2 || cards[0].ID != 4 || cards[1].ID != 3 {
		t.Fatalf("cards = %+v", cards)
	}
	if cards[0].Reason != reasonCF || cards[1].Reason != reasonCF {
		t.Fatalf("reasons = %q, %q", cards[0].Reason, cards[1].Reason)
	}
	// car4: sim(102)=12+3=15 → 15*10=150；car3: 15*7.25 + sim(101=12)*1 = 120.75
	if got := scoreJSON(t, cards[0].Score); got != "150.0" {
		t.Errorf("car4 score = %s, want 150.0", got)
	}
	if got := scoreJSON(t, cards[1].Score); got != "120.75" {
		t.Errorf("car3 score = %s, want 120.75", got)
	}
	if !reflect.DeepEqual(repo.byIDsArgs, [][]int64{{4, 3}}) {
		t.Fatalf("byIds args = %v, want [[4 3]]", repo.byIDsArgs)
	}
	wantCalls := []string{"behaviors", "similarUsers", "behaviorsOfUsers", "byIds", "clearResults", "saveResult", "saveResult"}
	if !reflect.DeepEqual(repo.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", repo.calls, wantCalls)
	}
	if len(repo.popularCalls) != 0 {
		t.Fatal("popular must not be called on successful CF")
	}
	if !reflect.DeepEqual(repo.clearCalls, []int64{7}) {
		t.Fatalf("clearCalls = %v", repo.clearCalls)
	}
	if len(repo.saveCalls) != 2 {
		t.Fatalf("saveCalls = %+v", repo.saveCalls)
	}
	wantSaves := []struct {
		carID int64
		score string
	}{
		{4, "150"},
		{3, "120.75"},
	}
	for i, want := range wantSaves {
		s := repo.saveCalls[i]
		if s.userID != 7 || s.carID != want.carID || s.score.String() != want.score ||
			s.reason != reasonCF || s.batchDate != "2026-12-20" {
			t.Errorf("save[%d] = %+v, want car=%d score=%s", i, s, want.carID, want.score)
		}
	}
	// 行为顺序：BehaviorsOfUsers 收到相似用户列表（保持 SQL 返回顺序）
	if len(repo.behaviorsOfUsersCalls) != 1 || !reflect.DeepEqual(repo.behaviorsOfUsersCalls[0], []int64{102, 101}) {
		t.Fatalf("behaviorsOfUsers calls = %v", repo.behaviorsOfUsersCalls)
	}
}

func TestHome_CollaborativeRoundAndCap(t *testing.T) {
	repo := &fakeRepo{}
	repo.behaviors = []CarWeight{{CarID: 1, Weight: 1.23}}
	repo.similarUsers = []int64{20}
	repo.behaviorsOfUsers = []UserCarWeight{
		{UserID: 20, CarID: 1, Weight: 5},
		{UserID: 20, CarID: 2, Weight: 3.33},
		{UserID: 20, CarID: 3, Weight: 9000},
	}
	repo.byIDs = []Card{recCard(2), recCard(3)}
	svc := newServiceForTest(repo)
	cards, err := svc.Home(context.Background(), 7, "", 6)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 2 || cards[0].ID != 3 || cards[1].ID != 2 {
		t.Fatalf("cards = %+v", cards)
	}
	if got := scoreJSON(t, cards[0].Score); got != "9999.0" {
		t.Errorf("capped score = %s, want 9999.0", got)
	}
	if got := scoreJSON(t, cards[1].Score); got != "4.0959" {
		t.Errorf("rounded score = %s, want 4.0959", got)
	}
	if got := repo.saveCalls[0].score.String(); got != "9999" {
		t.Errorf("persisted capped score = %s, want 9999", got)
	}
	if got := repo.saveCalls[1].score.String(); got != "4.0959" {
		t.Errorf("persisted rounded score = %s, want 4.0959", got)
	}
}

func TestHome_CollaborativeTieBreakCarIDAsc(t *testing.T) {
	repo := &fakeRepo{}
	repo.behaviors = []CarWeight{{CarID: 1, Weight: 2}}
	repo.similarUsers = []int64{20}
	repo.behaviorsOfUsers = []UserCarWeight{
		{UserID: 20, CarID: 1, Weight: 1},
		{UserID: 20, CarID: 9, Weight: 5},
		{UserID: 20, CarID: 4, Weight: 5},
		{UserID: 20, CarID: 7, Weight: 5},
	}
	repo.byIDs = []Card{recCard(9), recCard(4), recCard(7)}
	svc := newServiceForTest(repo)
	cards, err := svc.Home(context.Background(), 7, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	// 分数并列（都是 10），按 carId 升序取前 2：4、7
	if len(cards) != 2 || cards[0].ID != 4 || cards[1].ID != 7 {
		t.Fatalf("cards = %+v, want IDs [4 7]", cards)
	}
	if !reflect.DeepEqual(repo.byIDsArgs, [][]int64{{4, 7}}) {
		t.Fatalf("byIds args = %v", repo.byIDsArgs)
	}
}

func TestHome_PersistFailureStillReturnsCards(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(repo *fakeRepo)
	}{
		{"clear error", func(repo *fakeRepo) { repo.clearErr = errors.New("clear down") }},
		{"save error", func(repo *fakeRepo) { repo.saveErr = errors.New("save down") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			repo.behaviors = []CarWeight{{CarID: 1, Weight: 2}}
			repo.similarUsers = []int64{20}
			repo.behaviorsOfUsers = []UserCarWeight{
				{UserID: 20, CarID: 1, Weight: 1},
				{UserID: 20, CarID: 2, Weight: 5},
			}
			repo.byIDs = []Card{recCard(2)}
			tc.setup(repo)
			var logBuf bytes.Buffer
			svc := NewService(repo, nil, slog.New(slog.NewTextHandler(&logBuf, nil)))
			svc.now = func() time.Time { return time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC) }
			cards, err := svc.Home(context.Background(), 7, "", 6)
			if err != nil {
				t.Fatalf("persist failure must not fail home: %v", err)
			}
			if len(cards) != 1 || cards[0].ID != 2 || cards[0].Reason != reasonCF {
				t.Fatalf("cards = %+v", cards)
			}
			if got := scoreJSON(t, cards[0].Score); got != "10.0" {
				t.Fatalf("score = %s, want 10.0", got)
			}
			if !bytes.Contains(logBuf.Bytes(), []byte("推荐结果落库失败")) {
				t.Fatalf("expected persist failure warning, log=%s", logBuf.String())
			}
			if len(repo.popularCalls) != 0 {
				t.Fatal("persist failure must not fall back to popular when CF cards exist")
			}
		})
	}
}

func TestHome_CFQueryErrorsFallbackPopular(t *testing.T) {
	basePopular := func(repo *fakeRepo) {
		repo.popularFn = func(string, []int64, int) ([]Card, error) {
			return []Card{recCard(9)}, nil
		}
	}
	cases := []struct {
		name           string
		setup          func(repo *fakeRepo)
		wantExclude    []int64
		wantPopularCnt int
	}{
		{
			name: "behaviors error -> popular without exclusion",
			setup: func(repo *fakeRepo) {
				basePopular(repo)
				repo.behaviorsErr = errors.New("behaviors down")
			},
			wantExclude:    []int64{},
			wantPopularCnt: 1,
		},
		{
			name: "similarUsers error -> popular excluding my cars",
			setup: func(repo *fakeRepo) {
				basePopular(repo)
				repo.behaviors = []CarWeight{{CarID: 1, Weight: 2}}
				repo.similarUsersErr = errors.New("similar users down")
			},
			wantExclude:    []int64{1},
			wantPopularCnt: 1,
		},
		{
			name: "behaviorsOfUsers error -> popular excluding my cars",
			setup: func(repo *fakeRepo) {
				basePopular(repo)
				repo.behaviors = []CarWeight{{CarID: 1, Weight: 2}}
				repo.similarUsers = []int64{20}
				repo.behaviorsOfUsersErr = errors.New("behaviors of users down")
			},
			wantExclude:    []int64{1},
			wantPopularCnt: 1,
		},
		{
			name: "no candidate scores -> popular excluding my cars",
			setup: func(repo *fakeRepo) {
				basePopular(repo)
				repo.behaviors = []CarWeight{{CarID: 1, Weight: 2}}
				repo.similarUsers = []int64{20}
				repo.behaviorsOfUsers = []UserCarWeight{{UserID: 20, CarID: 1, Weight: 3}}
			},
			wantExclude:    []int64{1},
			wantPopularCnt: 1,
		},
		{
			name: "byIDs error -> popular excluding my cars, no persist",
			setup: func(repo *fakeRepo) {
				basePopular(repo)
				repo.behaviors = []CarWeight{{CarID: 1, Weight: 2}}
				repo.similarUsers = []int64{20}
				repo.behaviorsOfUsers = []UserCarWeight{
					{UserID: 20, CarID: 1, Weight: 1},
					{UserID: 20, CarID: 2, Weight: 5},
				}
				repo.byIDsErr = errors.New("by ids down")
			},
			wantExclude:    []int64{1},
			wantPopularCnt: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			tc.setup(repo)
			svc := newServiceForTest(repo)
			cards, err := svc.Home(context.Background(), 7, "310100", 6)
			if err != nil {
				t.Fatalf("home should fall back on CF failure: %v", err)
			}
			if len(cards) != 1 || cards[0].ID != 9 || cards[0].Reason != reasonPopular {
				t.Fatalf("cards = %+v", cards)
			}
			if len(repo.popularCalls) != tc.wantPopularCnt {
				t.Fatalf("popular calls = %+v, want %d", repo.popularCalls, tc.wantPopularCnt)
			}
			if !reflect.DeepEqual(repo.popularCalls[0].excludeIDs, tc.wantExclude) {
				t.Fatalf("exclude = %v, want %v", repo.popularCalls[0].excludeIDs, tc.wantExclude)
			}
			if len(repo.clearCalls) != 0 || len(repo.saveCalls) != 0 {
				t.Fatal("persist must not run when CF query failed")
			}
		})
	}
}

func TestHome_CFEmptyByIDsClearsThenFallsBack(t *testing.T) {
	repo := &fakeRepo{}
	repo.behaviors = []CarWeight{{CarID: 1, Weight: 2}}
	repo.similarUsers = []int64{20}
	repo.behaviorsOfUsers = []UserCarWeight{
		{UserID: 20, CarID: 1, Weight: 1},
		{UserID: 20, CarID: 2, Weight: 5},
	}
	repo.byIDs = []Card{} // 候选车均不可见（下架/删除/审核不通过）
	repo.popularFn = func(string, []int64, int) ([]Card, error) {
		return []Card{recCard(3)}, nil
	}
	svc := newServiceForTest(repo)
	cards, err := svc.Home(context.Background(), 7, "", 6)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || cards[0].ID != 3 || cards[0].Reason != reasonPopular {
		t.Fatalf("cards = %+v", cards)
	}
	// 先尝试清空推荐缓存（无 save），再热门兜底
	wantCalls := []string{"behaviors", "similarUsers", "behaviorsOfUsers", "byIds", "clearResults", "popular"}
	if !reflect.DeepEqual(repo.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", repo.calls, wantCalls)
	}
	if len(repo.saveCalls) != 0 {
		t.Fatalf("saveCalls = %+v, want none", repo.saveCalls)
	}
	if !reflect.DeepEqual(repo.popularCalls[0].excludeIDs, []int64{1}) {
		t.Fatalf("exclude = %v, want [1]", repo.popularCalls[0].excludeIDs)
	}
}

func TestHome_PopularErrorPropagates(t *testing.T) {
	repo := &fakeRepo{}
	repo.behaviorsErr = errors.New("behaviors down")
	repo.popularFn = func(string, []int64, int) ([]Card, error) {
		return nil, errors.New("popular down")
	}
	svc := newServiceForTest(repo)
	if _, err := svc.Home(context.Background(), 7, "", 6); err == nil {
		t.Fatal("popular error should propagate when fallback itself fails")
	}
}

func TestSimilar(t *testing.T) {
	t.Run("success without fallback and limit clamp", func(t *testing.T) {
		cases := []struct{ in, want int }{
			{-1, 1},
			{0, 1},
			{4, 4},
			{8, 8},
			{9, 8},
			{100, 8},
		}
		for _, tc := range cases {
			repo := &fakeRepo{similar: []Card{recCard(2)}}
			svc := newServiceForTest(repo)
			cards, err := svc.Similar(context.Background(), 1, tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if len(cards) != 1 || cards[0].ID != 2 || cards[0].Reason != "" {
				t.Fatalf("limit %d: cards = %+v", tc.in, cards)
			}
			if got := scoreJSON(t, cards[0].Score); got != "5.0" {
				t.Fatalf("score = %s, want 5.0 (vehicle score unchanged)", got)
			}
			if repo.similarCall == nil || repo.similarCall.carID != 1 || repo.similarCall.limit != tc.want {
				t.Fatalf("similar call = %+v, want car=1 limit=%d", repo.similarCall, tc.want)
			}
			if repo.fallbackArg != nil {
				t.Fatal("fallback must not be called when similar returns candidates")
			}
		}
	})

	t.Run("falls back to global price proximity", func(t *testing.T) {
		repo := &fakeRepo{fallback: []Card{recCard(3), recCard(2)}}
		svc := newServiceForTest(repo)
		cards, err := svc.Similar(context.Background(), 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		if len(cards) != 2 || cards[0].ID != 3 || cards[1].ID != 2 {
			t.Fatalf("cards = %+v", cards)
		}
		if !reflect.DeepEqual(repo.calls, []string{"similar", "fallbackSimilar"}) {
			t.Fatalf("calls = %v", repo.calls)
		}
		if repo.similarCall.limit != 8 || repo.fallbackArg.carID != 1 || repo.fallbackArg.limit != 8 {
			t.Fatalf("calls args similar=%+v fallback=%+v", repo.similarCall, repo.fallbackArg)
		}
		for _, c := range cards {
			if c.Reason != "" {
				t.Errorf("similar card reason = %q, want empty", c.Reason)
			}
		}
	})

	t.Run("both empty returns non-nil empty", func(t *testing.T) {
		repo := &fakeRepo{}
		svc := newServiceForTest(repo)
		cards, err := svc.Similar(context.Background(), 999, 4)
		if err != nil {
			t.Fatal(err)
		}
		if cards == nil || len(cards) != 0 {
			t.Fatalf("cards = %#v, want non-nil empty", cards)
		}
		if b, _ := json.Marshal(cards); string(b) != "[]" {
			t.Fatalf("json = %s, want []", b)
		}
	})

	t.Run("repo errors propagate", func(t *testing.T) {
		repo := &fakeRepo{similarErr: errors.New("similar down")}
		svc := newServiceForTest(repo)
		if _, err := svc.Similar(context.Background(), 1, 4); err == nil {
			t.Fatal("similar error should propagate")
		}
		if repo.fallbackArg != nil {
			t.Fatal("fallback should not be called after similar error")
		}

		repo = &fakeRepo{fallbackErr: errors.New("fallback down")}
		svc = newServiceForTest(repo)
		if _, err := svc.Similar(context.Background(), 1, 4); err == nil {
			t.Fatal("fallback error should propagate")
		}
	})
}

func TestRecord(t *testing.T) {
	repo := &fakeRepo{}
	svc := newServiceForTest(repo)
	svc.Record(context.Background(), 3, 5, "view", decimal.NewFromInt(1))
	if len(repo.recordCalls) != 1 {
		t.Fatalf("record calls = %+v", repo.recordCalls)
	}
	got := repo.recordCalls[0]
	if got.userID != 3 || got.carID != 5 || got.behavior != "view" || got.weight.String() != "1" {
		t.Fatalf("record args = %+v", got)
	}

	// uid 或 carID 为空（<=0）直接返回
	svc.Record(context.Background(), 0, 5, "view", decimal.NewFromInt(1))
	svc.Record(context.Background(), 3, 0, "view", decimal.NewFromInt(1))
	svc.Record(context.Background(), -1, 5, "view", decimal.NewFromInt(1))
	svc.Record(context.Background(), 3, -5, "view", decimal.NewFromInt(1))
	if len(repo.recordCalls) != 1 {
		t.Fatalf("invalid args should be ignored, record calls = %+v", repo.recordCalls)
	}

	// nil service / nil repo 不 panic
	var nilSvc *Service
	nilSvc.Record(context.Background(), 3, 5, "view", decimal.NewFromInt(1))
	NewService(nil, nil, nil).Record(context.Background(), 3, 5, "view", decimal.NewFromInt(1))

	// repo 报错只记日志、不抛出
	var logBuf bytes.Buffer
	errRepo := &fakeRepo{recordErr: errors.New("insert down")}
	errSvc := NewService(errRepo, nil, slog.New(slog.NewTextHandler(&logBuf, nil)))
	errSvc.Record(context.Background(), 3, 5, "favorite", decimal.NewFromInt(3))
	if len(errRepo.recordCalls) != 1 {
		t.Fatalf("record should be attempted once: %+v", errRepo.recordCalls)
	}
	if !bytes.Contains(logBuf.Bytes(), []byte("行为埋点写入失败")) {
		t.Fatalf("missing warn log: %s", logBuf.String())
	}

	// 全站权重常量
	if WeightView != 1.0 || WeightAppointment != 2.0 || WeightFavorite != 3.0 || WeightOrder != 5.0 {
		t.Fatalf("weights = %v %v %v %v", WeightView, WeightAppointment, WeightFavorite, WeightOrder)
	}
}
