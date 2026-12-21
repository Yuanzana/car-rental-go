// Package auth 实现认证与安全模块：登录、注册、当前用户资料、登录限流与演示账号生命周期。
package auth

import (
	"regexp"
	"strings"
	"unicode/utf16"

	"car-rental-go/backend/internal/platform/httpx"
)

// 参数校验文案（与 Spring Hibernate Validator 中文默认文本 / AuthController 注解 message 一致）。
const (
	msgNotBlank        = "不能为空"
	msgUsernameSize    = "个数必须在4和20之间"
	msgPasswordSize    = "密码长度需为 8-32 位"
	msgPasswordPattern = "密码需同时包含字母和数字"
	msgNicknameSize    = "昵称不能超过 50 个字符"
	msgPhoneSize       = "手机号不能超过 20 个字符"
	msgPhonePattern    = "手机号格式不正确"
)

var (
	letterRe = regexp.MustCompile(`[A-Za-z]`)
	digitRe  = regexp.MustCompile(`[0-9]`)
	phoneRe  = regexp.MustCompile(`^1[3-9][0-9]{9}$`)
)

// utf16Len 与 Java String.length() 对齐：按 UTF-16 代码单元计数，增补平面字符算 2。
func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

func isBlank(s string) bool {
	return strings.TrimSpace(s) == ""
}

func fieldErr(field, message string) error {
	return &httpx.FieldError{Field: field, Message: message}
}

// LoginReq 对应 AuthController.LoginReq。
type LoginReq struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (r *LoginReq) Validate() error {
	if isBlank(r.Username) {
		return fieldErr("username", msgNotBlank)
	}
	if isBlank(r.Password) {
		return fieldErr("password", msgNotBlank)
	}
	return nil
}

// RegisterReq 对应 AuthController.RegisterReq。
type RegisterReq struct {
	Username string  `json:"username"`
	Password string  `json:"password"`
	Nickname *string `json:"nickname"`
	Phone    *string `json:"phone"`
}

// Validate 按"字段声明顺序 + 注解顺序"固定返回第一条错误：
// username(NotBlank→Size) → password(NotBlank→Size→Pattern) → nickname(Size) → phone(Size→Pattern)。
func (r *RegisterReq) Validate() error {
	if isBlank(r.Username) {
		return fieldErr("username", msgNotBlank)
	}
	if n := utf16Len(r.Username); n < 4 || n > 20 {
		return fieldErr("username", msgUsernameSize)
	}
	if isBlank(r.Password) {
		return fieldErr("password", msgNotBlank)
	}
	if n := utf16Len(r.Password); n < 8 || n > 32 {
		return fieldErr("password", msgPasswordSize)
	}
	if !letterRe.MatchString(r.Password) || !digitRe.MatchString(r.Password) {
		return fieldErr("password", msgPasswordPattern)
	}
	if r.Nickname != nil && utf16Len(*r.Nickname) > 50 {
		return fieldErr("nickname", msgNicknameSize)
	}
	if r.Phone != nil {
		if utf16Len(*r.Phone) > 20 {
			return fieldErr("phone", msgPhoneSize)
		}
		if *r.Phone != "" && !phoneRe.MatchString(*r.Phone) {
			return fieldErr("phone", msgPhonePattern)
		}
	}
	return nil
}

// TokenPayload 对应 AuthService.tokenPayload（登录、注册成功的 data）。
// 指针 + omitempty：只有 nil（数据库 NULL）才省略键，空串仍然输出，与 Jackson non_null 一致。
type TokenPayload struct {
	Token    string  `json:"token"`
	UserID   int64   `json:"userId"`
	Username string  `json:"username"`
	Nickname *string `json:"nickname,omitempty"`
	Role     string  `json:"role"`
}

// MeData 对应 AuthService.me 返回的 data。
type MeData struct {
	ID         int64   `json:"id"`
	Username   string  `json:"username"`
	Nickname   *string `json:"nickname,omitempty"`
	Phone      *string `json:"phone,omitempty"`
	Avatar     *string `json:"avatar,omitempty"`
	Role       string  `json:"role"`
	AuthStatus int8    `json:"authStatus"`
}
