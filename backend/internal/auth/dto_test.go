package auth

import (
	"errors"
	"strings"
	"testing"

	"car-rental-go/backend/internal/platform/httpx"
)

func sp(s string) *string { return &s }

func TestRegisterReq_Validate(t *testing.T) {
	valid := []RegisterReq{
		{Username: "user0001", Password: "Passw0rdX", Nickname: sp("小明"), Phone: nil},
		{Username: "user0001", Password: "Passw0rdX", Nickname: sp("小明"), Phone: sp("")},
		{Username: "user0001", Password: "Passw0rdX", Nickname: sp("小明"), Phone: sp("13800138000")},
		{Username: "user0001", Password: "Passw0rdX", Nickname: sp(strings.Repeat("昵", 50)), Phone: sp("13800138000")},
		{Username: "user0001", Password: "Passw0rdX", Nickname: nil, Phone: nil},
	}
	for i, req := range valid {
		if err := req.Validate(); err != nil {
			t.Errorf("valid case %d: unexpected error %v", i, err)
		}
	}

	bad := []struct {
		name string
		req  RegisterReq
		want string
	}{
		{"blank username", RegisterReq{Username: "   ", Password: "Passw0rdX"}, "username 不能为空"},
		{"short username", RegisterReq{Username: "abc", Password: "Passw0rdX"}, "username 个数必须在4和20之间"},
		{"long username", RegisterReq{Username: strings.Repeat("a", 21), Password: "Passw0rdX"}, "username 个数必须在4和20之间"},
		{"blank password", RegisterReq{Username: "user0001", Password: "  "}, "password 不能为空"},
		{"short password", RegisterReq{Username: "user0001", Password: "abc123"}, "password 密码长度需为 8-32 位"},
		{"letters only", RegisterReq{Username: "user0001", Password: "abcdefgh"}, "password 密码需同时包含字母和数字"},
		{"digits only", RegisterReq{Username: "user0001", Password: "12345678"}, "password 密码需同时包含字母和数字"},
		{"long nickname", RegisterReq{Username: "user0001", Password: "Passw0rdX", Nickname: sp(strings.Repeat("昵", 51))}, "nickname 昵称不能超过 50 个字符"},
		{"emoji nickname utf16", RegisterReq{Username: "user0001", Password: "Passw0rdX", Nickname: sp(strings.Repeat("😀", 26))}, "nickname 昵称不能超过 50 个字符"},
		{"long phone", RegisterReq{Username: "user0001", Password: "Passw0rdX", Phone: sp(strings.Repeat("1", 21))}, "phone 手机号不能超过 20 个字符"},
		{"phone too short", RegisterReq{Username: "user0001", Password: "Passw0rdX", Phone: sp("12345")}, "phone 手机号格式不正确"},
		{"phone bad prefix", RegisterReq{Username: "user0001", Password: "Passw0rdX", Phone: sp("23800138000")}, "phone 手机号格式不正确"},
		{"phone letter", RegisterReq{Username: "user0001", Password: "Passw0rdX", Phone: sp("1380013800a")}, "phone 手机号格式不正确"},
		{"phone 12 digits", RegisterReq{Username: "user0001", Password: "Passw0rdX", Phone: sp("138001380001")}, "phone 手机号格式不正确"},
		{"phone spaces", RegisterReq{Username: "user0001", Password: "Passw0rdX", Phone: sp("138 0013 8000")}, "phone 手机号格式不正确"},
		// 多字段同时非法时固定取声明顺序的第一条
		{"order username before password", RegisterReq{Username: "x", Password: "x"}, "username 个数必须在4和20之间"},
		{"order password before nickname", RegisterReq{Username: "user0001", Password: "abcdefgh", Nickname: sp(strings.Repeat("昵", 51))}, "password 密码需同时包含字母和数字"},
		{"order nickname before phone", RegisterReq{Username: "user0001", Password: "Passw0rdX", Nickname: sp(strings.Repeat("昵", 51)), Phone: sp("12345")}, "nickname 昵称不能超过 50 个字符"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.req.Validate()
			if err == nil {
				t.Fatalf("expected error %q, got nil", tc.want)
			}
			var fe *httpx.FieldError
			if !errors.As(err, &fe) {
				t.Fatalf("error type = %T, want *httpx.FieldError", err)
			}
			if got := fe.Field + " " + fe.Message; got != tc.want {
				t.Fatalf("error = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLoginReq_Validate(t *testing.T) {
	if err := (&LoginReq{Username: "u", Password: "p"}).Validate(); err != nil {
		t.Fatalf("valid login req: %v", err)
	}
	if err := (&LoginReq{Username: "", Password: "p"}).Validate(); err == nil || err.Error() != "username 不能为空" {
		t.Fatalf("blank username error = %v", err)
	}
	if err := (&LoginReq{Username: "u", Password: " "}).Validate(); err == nil || err.Error() != "password 不能为空" {
		t.Fatalf("blank password error = %v", err)
	}
}
