package auth

import (
	"context"

	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
)

const (
	msgUserOrPassWrong = "用户名或密码错误"
	msgAccountDisabled = "账号已被禁用"
	msgUsernameExists  = "用户名已存在"
	msgUserNotFound    = "用户不存在"
)

// UserStore 是 Service 需要的用户仓储能力；*Repo 实现它，测试用假实现替换。
type UserStore interface {
	FindByUsername(ctx context.Context, username string) (*User, error)
	FindByID(ctx context.Context, id int64) (*User, error)
	CreateUserWithWallet(ctx context.Context, u NewUser) (int64, error)
}

// PasswordHasher 抽象 BCrypt 调用，便于测试确认"未调用哈希"。
type PasswordHasher interface {
	Hash(raw string) (string, error)
	Compare(hash, raw string) bool
}

// BcryptHasher 是基于 x/crypto/bcrypt 的默认实现（代价 10，$2a$ 前缀）。
type BcryptHasher struct{}

func (BcryptHasher) Hash(raw string) (string, error) { return platformauth.HashPassword(raw) }
func (BcryptHasher) Compare(hash, raw string) bool   { return platformauth.CheckPassword(hash, raw) }

// TokenIssuer 抽象用户 JWT 签发；*platformauth.UserJWT 实现它。
type TokenIssuer interface {
	Issue(userID int64, username, role string, tokenVersion int32) (string, error)
}

// RateLimiter 是登录限流器的接口；*LoginRateLimiter 实现它。
type RateLimiter interface {
	AssertNotLocked(ctx context.Context, username, ip string) error
	RecordFailure(ctx context.Context, username, ip string)
	Reset(ctx context.Context, username string)
}

// TokenRevoker 是可选仓储能力：注销登录时递增 token_version，使已签发的用户 JWT 立即失效。
type TokenRevoker interface {
	RevokeTokens(ctx context.Context, userID int64) error
}

// Service 负责登录、注册与当前用户资料。
type Service struct {
	repo    UserStore
	hasher  PasswordHasher
	tokens  TokenIssuer
	limiter RateLimiter
}

func NewService(repo UserStore, hasher PasswordHasher, tokens TokenIssuer, limiter RateLimiter) *Service {
	if hasher == nil {
		hasher = BcryptHasher{}
	}
	return &Service{repo: repo, hasher: hasher, tokens: tokens, limiter: limiter}
}

// Register 对应 AuthService.register：口令规则 → 重名检查 → 哈希 → 单事务建用户+钱包 → 自动登录。
func (s *Service) Register(ctx context.Context, req RegisterReq) (*TokenPayload, error) {
	raw := req.Password
	if n := utf16Len(raw); n < 8 || n > 32 {
		return nil, httpx.Biz(msgPasswordSize)
	}
	if !letterRe.MatchString(raw) || !digitRe.MatchString(raw) {
		return nil, httpx.Biz(msgPasswordPattern)
	}
	if platformauth.ExceedsBcryptLimit(raw) {
		return nil, httpx.Biz(platformauth.MsgBcryptTooLong)
	}
	existing, err := s.repo.FindByUsername(ctx, req.Username)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, httpx.Biz(msgUsernameExists)
	}
	nickname := req.Username
	if req.Nickname != nil && !isBlank(*req.Nickname) {
		nickname = *req.Nickname
	}
	hashed, err := s.hasher.Hash(raw)
	if err != nil {
		return nil, err
	}
	id, err := s.repo.CreateUserWithWallet(ctx, NewUser{
		Username:     req.Username,
		PasswordHash: hashed,
		Nickname:     nickname,
		Phone:        req.Phone,
	})
	if err != nil {
		return nil, err
	}
	token, err := s.tokens.Issue(id, req.Username, platformauth.RoleCustomer, 0)
	if err != nil {
		return nil, err
	}
	return &TokenPayload{
		Token:    token,
		UserID:   id,
		Username: req.Username,
		Nickname: &nickname,
		Role:     platformauth.RoleCustomer,
	}, nil
}

// Login 对应 AuthService.login：限流检查 → 查用户 → 口令校验（失败计数）→ 禁用判断 → 清理计数 → 签发令牌。
func (s *Service) Login(ctx context.Context, username, rawPassword, clientIP string) (*TokenPayload, error) {
	if err := s.limiter.AssertNotLocked(ctx, username, clientIP); err != nil {
		return nil, err
	}
	user, err := s.repo.FindByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	if user == nil || platformauth.ExceedsBcryptLimit(rawPassword) || !s.hasher.Compare(user.Password, rawPassword) {
		s.limiter.RecordFailure(ctx, username, clientIP)
		return nil, httpx.Biz(msgUserOrPassWrong)
	}
	if user.Status != nil && *user.Status == 0 {
		return nil, httpx.Biz(msgAccountDisabled)
	}
	s.limiter.Reset(ctx, username)
	tv := int32(0)
	if user.TokenVersion != nil {
		tv = *user.TokenVersion
	}
	token, err := s.tokens.Issue(user.ID, user.Username, user.Role, tv)
	if err != nil {
		return nil, err
	}
	return &TokenPayload{
		Token:    token,
		UserID:   user.ID,
		Username: user.Username,
		Nickname: user.Nickname,
		Role:     user.Role,
	}, nil
}

// Me 对应 AuthService.me：按 id 取资料；为空则 Biz("用户不存在")。
func (s *Service) Me(ctx context.Context, userID int64) (*MeData, error) {
	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, httpx.Biz(msgUserNotFound)
	}
	authStatus := int8(0)
	if user.AuthStatus != nil {
		authStatus = *user.AuthStatus
	}
	return &MeData{
		ID:         user.ID,
		Username:   user.Username,
		Nickname:   user.Nickname,
		Phone:      user.Phone,
		Avatar:     user.Avatar,
		Role:       user.Role,
		AuthStatus: authStatus,
	}, nil
}

// Logout 注销当前用户：递增 token_version 使已签发 JWT 在鉴权中间件处立即失效。
// 仓储未实现 TokenRevoker 时仅清除客户端本地凭证（向后兼容）。
func (s *Service) Logout(ctx context.Context, userID int64) error {
	if revoker, ok := s.repo.(TokenRevoker); ok {
		return revoker.RevokeTokens(ctx, userID)
	}
	return nil
}
