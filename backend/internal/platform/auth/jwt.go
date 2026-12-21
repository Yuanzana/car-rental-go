// Package auth 提供与 HTTP 无关的安全原语：用户 JWT、内部 JWT、口令哈希与启动密钥校验。
package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	AlgHS256              = "HS256"
	DefaultUserTTLSec     = 7200
	DefaultInternalTTLSec = 300
	DefaultKBAdminTTLSec  = 900
	DefaultInternalAud    = "ai"
	MinHMACKeyBytes       = 32

	ScopeChat        = "chat"
	ScopeKBAdmin     = "kb_admin"
	ScopeCopywriting = "copywriting"

	RoleCustomer = "CUSTOMER"
	RoleMerchant = "MERCHANT"
	RoleAdmin    = "ADMIN"
)

// ParsedUser 是用户 JWT 解析结果，对应 Java security.LoginUser。
type ParsedUser struct {
	ID           int64
	Username     string
	Role         string
	TokenVersion int32
}

// UserClaims 对应 JwtService.issue 写入的载荷：sub, username, role, tv, iat, exp。
// 不内嵌 jwt.RegisteredClaims 是为了精确控制键顺序与 JSON 形状（tv 缺省按 0）。
type UserClaims struct {
	Sub      string `json:"sub"`
	Username string `json:"username"`
	Role     string `json:"role"`
	TV       int32  `json:"tv"`
	Iat      int64  `json:"iat"`
	Exp      int64  `json:"exp"`
}

func (c *UserClaims) GetExpirationTime() (*jwt.NumericDate, error) {
	return jwt.NewNumericDate(time.Unix(c.Exp, 0)), nil
}

func (c *UserClaims) GetIssuedAt() (*jwt.NumericDate, error) {
	return jwt.NewNumericDate(time.Unix(c.Iat, 0)), nil
}

func (c *UserClaims) GetNotBefore() (*jwt.NumericDate, error) { return nil, nil }
func (c *UserClaims) GetIssuer() (string, error)              { return "", nil }
func (c *UserClaims) GetSubject() (string, error)             { return c.Sub, nil }
func (c *UserClaims) GetAudience() (jwt.ClaimStrings, error)  { return nil, nil }

// UserJWT 签发与校验用户令牌。算法固定 HS256（不随密钥长度自动升级）。
type UserJWT struct {
	key []byte
	ttl time.Duration
}

func NewUserJWT(secret string, ttlSec int) (*UserJWT, error) {
	if len([]byte(secret)) < MinHMACKeyBytes {
		return nil, fmt.Errorf("APP_JWT_SECRET 长度不足 32 字节（当前 %d）", len([]byte(secret)))
	}
	return &UserJWT{key: []byte(secret), ttl: time.Duration(ttlSec) * time.Second}, nil
}

func (j *UserJWT) Issue(userID int64, username, role string, tokenVersion int32) (string, error) {
	now := time.Now()
	claims := &UserClaims{
		Sub:      strconv.FormatInt(userID, 10),
		Username: username,
		Role:     role,
		TV:       tokenVersion,
		Iat:      now.Unix(),
		Exp:      now.Add(j.ttl).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(j.key)
}

func (j *UserJWT) Parse(token string) (ParsedUser, error) {
	var claims UserClaims
	parsed, err := jwt.ParseWithClaims(token, &claims, func(t *jwt.Token) (any, error) {
		return j.key, nil
	}, jwt.WithValidMethods([]string{AlgHS256}), jwt.WithExpirationRequired())
	if err != nil {
		return ParsedUser{}, err
	}
	if !parsed.Valid {
		return ParsedUser{}, errors.New("invalid token")
	}
	id, err := strconv.ParseInt(claims.Sub, 10, 64)
	if err != nil {
		return ParsedUser{}, fmt.Errorf("invalid sub claim: %w", err)
	}
	return ParsedUser{ID: id, Username: claims.Username, Role: claims.Role, TokenVersion: claims.TV}, nil
}

// audList 恒以 JSON 数组输出，保持 jjwt 的 ["ai"] 形状；golang-jwt 的 ClaimStrings
// 对单元素受众会输出字符串 "ai"，虽然 PyJWT 两种都接受，但这里复刻原形状。
type audList []string

func (a audList) MarshalJSON() ([]byte, error) {
	if a == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]string(a))
}

// InternalClaims 对应 InternalJwtService.issue：sub, jti, scope, aud, iat, exp。
type InternalClaims struct {
	Sub   string  `json:"sub"`
	Jti   string  `json:"jti"`
	Scope string  `json:"scope"`
	Aud   audList `json:"aud"`
	Iat   int64   `json:"iat"`
	Exp   int64   `json:"exp"`
}

func (c *InternalClaims) GetExpirationTime() (*jwt.NumericDate, error) {
	return jwt.NewNumericDate(time.Unix(c.Exp, 0)), nil
}

func (c *InternalClaims) GetIssuedAt() (*jwt.NumericDate, error) {
	return jwt.NewNumericDate(time.Unix(c.Iat, 0)), nil
}

func (c *InternalClaims) GetNotBefore() (*jwt.NumericDate, error) { return nil, nil }
func (c *InternalClaims) GetIssuer() (string, error)              { return "", nil }
func (c *InternalClaims) GetSubject() (string, error)             { return c.Sub, nil }
func (c *InternalClaims) GetAudience() (jwt.ClaimStrings, error)  { return jwt.ClaimStrings(c.Aud), nil }

// InternalJWT 签发与校验内部令牌（Go → Python，Python 回调 /internal/** 时携带）。
type InternalJWT struct {
	key []byte
	aud string
	ttl time.Duration
}

func NewInternalJWT(secret, audience string, ttlSec int) (*InternalJWT, error) {
	if len([]byte(secret)) < MinHMACKeyBytes {
		return nil, fmt.Errorf("APP_INTERNAL_SECRET 长度不足 32 字节（当前 %d）", len([]byte(secret)))
	}
	if audience == "" {
		audience = DefaultInternalAud
	}
	return &InternalJWT{key: []byte(secret), aud: audience, ttl: time.Duration(ttlSec) * time.Second}, nil
}

func (j *InternalJWT) Issue(userID int64, traceID, scope string) (string, error) {
	if scope != ScopeChat && scope != ScopeKBAdmin && scope != ScopeCopywriting {
		return "", errors.New("不支持的内部凭证 scope")
	}
	if userID <= 0 {
		return "", errors.New("内部凭证 sub 必须为正整数")
	}
	now := time.Now()
	ttl := j.ttl
	if scope == ScopeKBAdmin {
		// 知识库入库任务最长 600 秒，任务末尾还要回传分块；kb_admin 固定 900 秒（模块 19）。
		ttl = DefaultKBAdminTTLSec * time.Second
	}
	claims := &InternalClaims{
		Sub:   strconv.FormatInt(userID, 10),
		Jti:   traceID,
		Scope: scope,
		Aud:   audList{j.aud},
		Iat:   now.Unix(),
		Exp:   now.Add(ttl).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(j.key)
}

func (j *InternalJWT) Verify(token string) (InternalClaims, error) {
	var claims InternalClaims
	parsed, err := jwt.ParseWithClaims(token, &claims, func(t *jwt.Token) (any, error) {
		return j.key, nil
	}, jwt.WithValidMethods([]string{AlgHS256}), jwt.WithAudience(j.aud), jwt.WithExpirationRequired())
	if err != nil {
		return InternalClaims{}, err
	}
	if !parsed.Valid {
		return InternalClaims{}, errors.New("invalid token")
	}
	return claims, nil
}
