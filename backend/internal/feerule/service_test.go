package feerule

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/httpx"
)

type fakeRepo struct {
	rules    []FeeRule
	rulesErr error
	rulesN   int

	list    []FeeRule
	listErr error
	listN   int

	updateAffected int64
	updateErr      error
	updateN        int
	updateID       int64
	updateValue    decimal.Decimal
	updateEnabled  bool
	updateDescNil  bool
	updateDescVal  string

	findUpdated    *FeeRule
	findUpdatedErr error
	findUpdatedN   int
	findUpdatedID  int64
}

func (f *fakeRepo) Rules(context.Context) ([]FeeRule, error) {
	f.rulesN++
	return f.rules, f.rulesErr
}

func (f *fakeRepo) List(context.Context) ([]FeeRule, error) {
	f.listN++
	return f.list, f.listErr
}

func (f *fakeRepo) Update(_ context.Context, id int64, value decimal.Decimal, enabled bool, description *string) (int64, error) {
	f.updateN++
	f.updateID = id
	f.updateValue = value
	f.updateEnabled = enabled
	f.updateDescNil = description == nil
	if description != nil {
		f.updateDescVal = *description
	}
	return f.updateAffected, f.updateErr
}

func (f *fakeRepo) FindUpdated(_ context.Context, id int64) (*FeeRule, error) {
	f.findUpdatedN++
	f.findUpdatedID = id
	return f.findUpdated, f.findUpdatedErr
}

var _ RepoStore = (*fakeRepo)(nil)

func TestServiceRulesAndList(t *testing.T) {
	ctx := context.Background()

	repo := &fakeRepo{}
	svc := NewService(repo)
	rules, err := svc.Rules(ctx)
	if err != nil || rules == nil || len(rules) != 0 {
		t.Fatalf("nil rules => %#v err=%v", rules, err)
	}
	list, err := svc.List(ctx)
	if err != nil || list == nil || len(list) != 0 {
		t.Fatalf("nil list => %#v err=%v", list, err)
	}

	wantErr := errors.New("db down")
	repo = &fakeRepo{rulesErr: wantErr, listErr: wantErr}
	svc = NewService(repo)
	if _, err := svc.Rules(ctx); !errors.Is(err, wantErr) {
		t.Fatalf("rules err = %v", err)
	}
	if _, err := svc.List(ctx); !errors.Is(err, wantErr) {
		t.Fatalf("list err = %v", err)
	}

	seed := seedAllRules()
	repo = &fakeRepo{rules: seed, list: seed}
	svc = NewService(repo, (*sqlx.DB)(nil))
	gotRules, err := svc.Rules(ctx)
	if err != nil || len(gotRules) != len(seed) || repo.rulesN != 1 {
		t.Fatalf("rules len=%d n=%d err=%v", len(gotRules), repo.rulesN, err)
	}
	gotList, err := svc.List(ctx)
	if err != nil || len(gotList) != len(seed) || repo.listN != 1 {
		t.Fatalf("list len=%d n=%d err=%v", len(gotList), repo.listN, err)
	}
}

func TestServiceUpdate_Validation(t *testing.T) {
	ctx := context.Background()

	t.Run("negative value", func(t *testing.T) {
		repo := &fakeRepo{updateAffected: 1}
		svc := NewService(repo)
		_, err := svc.Update(ctx, 1, dec("-0.01"), true, nil)
		if err == nil || err.Error() != "规则值不能为负数" {
			t.Fatalf("err = %v", err)
		}
		var biz *httpx.BizError
		if !errors.As(err, &biz) || biz.Code != httpx.CodeBizError {
			t.Fatalf("err type = %#v", err)
		}
		if repo.updateN != 0 {
			t.Fatal("repo should not be called")
		}
	})

	t.Run("description over 255 ascii", func(t *testing.T) {
		repo := &fakeRepo{updateAffected: 1}
		svc := NewService(repo)
		desc := strings.Repeat("a", 256)
		_, err := svc.Update(ctx, 1, dec("1"), true, &desc)
		var fe *httpx.FieldError
		if !errors.As(err, &fe) || fe.Field != "description" || fe.Message != "规则说明不能超过 255 字" {
			t.Fatalf("err = %#v", err)
		}
		if err.Error() != "description 规则说明不能超过 255 字" {
			t.Fatalf("err text = %s", err.Error())
		}
		if repo.updateN != 0 {
			t.Fatal("repo should not be called")
		}
	})

	t.Run("description over 255 utf16", func(t *testing.T) {
		repo := &fakeRepo{updateAffected: 1}
		svc := NewService(repo)
		desc := strings.Repeat("😀", 128) // 256 UTF-16 code units
		_, err := svc.Update(ctx, 1, dec("1"), true, &desc)
		if err == nil || err.Error() != "description 规则说明不能超过 255 字" {
			t.Fatalf("err = %v", err)
		}
		if repo.updateN != 0 {
			t.Fatal("repo should not be called")
		}
	})

	t.Run("description 255 ascii allowed", func(t *testing.T) {
		desc := strings.Repeat("a", 255)
		updated := &FeeRule{ID: 1, Value: dec("1"), Enabled: true, Description: &desc}
		repo := &fakeRepo{updateAffected: 1, findUpdated: updated}
		svc := NewService(repo)
		got, err := svc.Update(ctx, 1, dec("1"), true, &desc)
		if err != nil || got != updated {
			t.Fatalf("got=%v err=%v", got, err)
		}
		if repo.updateN != 1 || repo.findUpdatedN != 1 || repo.updateDescNil || repo.updateDescVal != desc {
			t.Fatalf("repo args n=%d findN=%d nil=%v desc=%q", repo.updateN, repo.findUpdatedN, repo.updateDescNil, repo.updateDescVal)
		}
	})

	t.Run("description 254 utf16 allowed", func(t *testing.T) {
		desc := strings.Repeat("😀", 127) // 254 UTF-16 code units
		updated := &FeeRule{ID: 1, Value: dec("1"), Enabled: true, Description: &desc}
		repo := &fakeRepo{updateAffected: 1, findUpdated: updated}
		svc := NewService(repo)
		if _, err := svc.Update(ctx, 1, dec("1"), true, &desc); err != nil {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestServiceUpdate_NormalizationAndRepo(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		desc     *string
		wantNil  bool
		wantDesc string
	}{
		{"nil clears", nil, true, ""},
		{"empty clears", strp(""), true, ""},
		{"spaces clear", strp("   \t\n"), true, ""},
		{"ideographic space clears", strp("\u3000"), true, ""},
		{"trim ascii spaces", strp("  abc  "), false, "abc"},
		{"java trim keeps ideographic space", strp("\u3000abc\u3000"), false, "\u3000abc\u3000"},
		{"inner spaces kept", strp(" a b "), false, "a b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			updated := &FeeRule{ID: 11, Value: dec("120"), Enabled: true}
			repo := &fakeRepo{updateAffected: 1, findUpdated: updated}
			svc := NewService(repo)
			got, err := svc.Update(ctx, 11, dec("120.00"), true, tc.desc)
			if err != nil || got != updated {
				t.Fatalf("got=%v err=%v", got, err)
			}
			if repo.updateID != 11 || repo.updateValue.StringFixed(2) != "120.00" || !repo.updateEnabled {
				t.Fatalf("update args id=%d value=%s enabled=%v", repo.updateID, repo.updateValue.StringFixed(2), repo.updateEnabled)
			}
			if repo.findUpdatedID != 11 {
				t.Fatalf("find id = %d", repo.findUpdatedID)
			}
			if tc.wantNil {
				if !repo.updateDescNil {
					t.Fatalf("description passed %q, want nil", repo.updateDescVal)
				}
			} else if repo.updateDescNil || repo.updateDescVal != tc.wantDesc {
				t.Fatalf("description passed nil=%v %q, want %q", repo.updateDescNil, repo.updateDescVal, tc.wantDesc)
			}
		})
	}

	// enabled 显式 false 原样传给 repo。
	repo := &fakeRepo{updateAffected: 1, findUpdated: &FeeRule{ID: 2, Enabled: false}}
	svc := NewService(repo)
	if _, err := svc.Update(ctx, 2, dec("1"), false, nil); err != nil {
		t.Fatal(err)
	}
	if repo.updateEnabled {
		t.Fatal("enabled false not passed through")
	}

	// 影响行数 ≠ 1 → 费用规则不存在；不触发回读。
	for _, affected := range []int64{0, 2} {
		repo = &fakeRepo{updateAffected: affected, findUpdated: &FeeRule{ID: 3}}
		svc = NewService(repo)
		_, err := svc.Update(ctx, 3, dec("1"), true, nil)
		if err == nil || err.Error() != "费用规则不存在" {
			t.Fatalf("affected=%d err = %v", affected, err)
		}
		if repo.findUpdatedN != 0 {
			t.Fatalf("affected=%d find called", affected)
		}
		var biz *httpx.BizError
		if !errors.As(err, &biz) || biz.Code != httpx.CodeBizError {
			t.Fatalf("affected=%d err type %#v", affected, err)
		}
	}

	// 回读缺失也视为不存在。
	repo = &fakeRepo{updateAffected: 1}
	svc = NewService(repo)
	if _, err := svc.Update(ctx, 3, dec("1"), true, nil); err == nil || err.Error() != "费用规则不存在" {
		t.Fatalf("nil find err = %v", err)
	}

	// repo 错误原样返回。
	wantErr := errors.New("db down")
	repo = &fakeRepo{updateErr: wantErr}
	svc = NewService(repo)
	if _, err := svc.Update(ctx, 3, dec("1"), true, nil); !errors.Is(err, wantErr) {
		t.Fatalf("update repo err = %v", err)
	}
	repo = &fakeRepo{updateAffected: 1, findUpdatedErr: wantErr}
	svc = NewService(repo)
	if _, err := svc.Update(ctx, 3, dec("1"), true, nil); !errors.Is(err, wantErr) {
		t.Fatalf("find repo err = %v", err)
	}
}

func strp(s string) *string { return &s }

func TestHoursUntil(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local)
	cases := []struct {
		name  string
		start time.Time
		want  string
	}{
		{"90 minutes", now.Add(90 * time.Minute), "1.500000"},
		{"one second", now.Add(time.Second), "0.000278"},
		{"24 hours", now.Add(24 * time.Hour), "24.000000"},
		{"negative hour", now.Add(-time.Hour), "-1.000000"},
		{"negative half second floors", now.Add(-500 * time.Millisecond), "-0.000278"},
		{"negative 1.5s floors", now.Add(-1500 * time.Millisecond), "-0.000556"},
		{"positive half second truncates", now.Add(500 * time.Millisecond), "0.000000"},
	}
	for _, tc := range cases {
		got := HoursUntil(tc.start, now)
		if got.StringFixed(6) != tc.want {
			t.Fatalf("%s: got %s want %s", tc.name, got.StringFixed(6), tc.want)
		}
		svc := &Service{}
		if methodGot := svc.HoursUntil(tc.start, now); methodGot.StringFixed(6) != tc.want {
			t.Fatalf("%s method: got %s want %s", tc.name, methodGot.StringFixed(6), tc.want)
		}
	}
}

func TestServiceCancelFee(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local)
	base := dec("1000.00")

	cases := []struct {
		name      string
		start     time.Time
		wantHours string
		wantPct   string
		wantFee   string
	}{
		{"10 hours", now.Add(10 * time.Hour), "10.000000", "30.00", "300.00"},
		{"30 hours", now.Add(30 * time.Hour), "30.000000", "10.00", "100.00"},
		{"60 hours", now.Add(60 * time.Hour), "60.000000", "0.00", "0.00"},
		{"past clamps to zero", now.Add(-5 * time.Hour), "0.000000", "30.00", "300.00"},
		{"exactly 24 hours", now.Add(24 * time.Hour), "24.000000", "10.00", "100.00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{rules: seedCancelRules()}
			svc := NewService(repo)
			got, err := svc.CancelFee(ctx, TypeCancel, base, tc.start, now)
			if err != nil {
				t.Fatal(err)
			}
			if got.HoursUntilStart.StringFixed(6) != tc.wantHours ||
				got.Percent.StringFixed(2) != tc.wantPct ||
				got.Fee.StringFixed(2) != tc.wantFee {
				t.Fatalf("got hours=%s pct=%s fee=%s", got.HoursUntilStart.StringFixed(6), got.Percent.StringFixed(2), got.Fee.StringFixed(2))
			}
			if repo.rulesN != 1 {
				t.Fatalf("rules calls = %d", repo.rulesN)
			}
		})
	}

	repo := &fakeRepo{rules: seedCancelRules()}
	svc := NewService(repo)
	if _, err := svc.CancelFee(ctx, TypeChange, base, now.Add(time.Hour), now); err == nil || err.Error() != "缺少可用的费用规则：CHANGE" {
		t.Fatalf("missing bracket err = %v", err)
	}

	wantErr := errors.New("db down")
	svc = NewService(&fakeRepo{rulesErr: wantErr})
	if _, err := svc.CancelFee(ctx, TypeCancel, base, now.Add(time.Hour), now); !errors.Is(err, wantErr) {
		t.Fatalf("repo err = %v", err)
	}
}

func TestServiceOneWayFee(t *testing.T) {
	ctx := context.Background()

	repo := &fakeRepo{rules: seedAllRules()}
	svc := NewService(repo)
	got, err := svc.OneWayFee(ctx)
	if err != nil || got.StringFixed(2) != "100.00" {
		t.Fatalf("one way fee = %s err=%v", got.StringFixed(2), err)
	}

	// 四舍五入到两位（HALF_UP）。
	repo = &fakeRepo{rules: []FeeRule{{RuleType: TypeOneWay, RuleCode: CodeOneWayFee, Value: dec("100.555"), Unit: UnitAmount, Enabled: true}}}
	svc = NewService(repo)
	got, err = svc.OneWayFee(ctx)
	if err != nil || got.StringFixed(2) != "100.56" {
		t.Fatalf("rounded fee = %s err=%v", got.StringFixed(2), err)
	}

	// 停用 / 缺失 → 业务错误。
	for _, rules := range [][]FeeRule{
		nil,
		{{RuleType: TypeOneWay, RuleCode: CodeOneWayFee, Value: dec("100"), Unit: UnitAmount, Enabled: false}},
	} {
		repo = &fakeRepo{rules: rules}
		svc = NewService(repo)
		_, err = svc.OneWayFee(ctx)
		if err == nil || err.Error() != "异地还车费规则未配置，请联系平台" {
			t.Fatalf("missing fee err = %v", err)
		}
		var biz *httpx.BizError
		if !errors.As(err, &biz) || biz.Code != httpx.CodeBizError {
			t.Fatalf("err type = %#v", err)
		}
	}

	wantErr := errors.New("db down")
	svc = NewService(&fakeRepo{rulesErr: wantErr})
	if _, err := svc.OneWayFee(ctx); !errors.Is(err, wantErr) {
		t.Fatalf("repo err = %v", err)
	}
}

func TestNormalizeDescriptionAndUTF16(t *testing.T) {
	if utf16Len("中a😀") != 4 {
		t.Fatalf("utf16Len = %d", utf16Len("中a😀"))
	}
	if !isJavaBlank(" \t\n\u3000") {
		t.Fatal("expected blank")
	}
	if isJavaBlank("a") {
		t.Fatal("expected not blank")
	}
	if javaTrim("  a  ") != "a" {
		t.Fatalf("javaTrim = %q", javaTrim("  a  "))
	}
	if javaTrim("\u3000a\u3000") != "\u3000a\u3000" {
		t.Fatalf("javaTrim ideographic = %q", javaTrim("\u3000a\u3000"))
	}
}
