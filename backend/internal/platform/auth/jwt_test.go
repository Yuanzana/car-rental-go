package auth

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func decodeJWTPart(t *testing.T, token string, index int) map[string]any {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token should have 3 parts, got %d", len(parts))
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[index])
	if err != nil {
		t.Fatalf("decode part %d: %v", index, err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal part %d: %v", index, err)
	}
	return m
}

func TestUserJWT_IssueParse(t *testing.T) {
	service, err := NewUserJWT(testSecret, 3600)
	if err != nil {
		t.Fatalf("NewUserJWT: %v", err)
	}
	token, err := service.Issue(7, "tester", "CUSTOMER", 0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	user, err := service.Parse(token)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if user.ID != 7 || user.Username != "tester" || user.Role != "CUSTOMER" || user.TokenVersion != 0 {
		t.Fatalf("unexpected parsed user: %+v", user)
	}

	claims := decodeJWTPart(t, token, 1)
	for _, key := range []string{"sub", "username", "role", "tv", "iat", "exp"} {
		if _, ok := claims[key]; !ok {
			t.Errorf("claim %s missing in payload %v", key, claims)
		}
	}
	if claims["sub"] != "7" || claims["username"] != "tester" || claims["role"] != "CUSTOMER" || claims["tv"] != float64(0) {
		t.Errorf("unexpected claims: %v", claims)
	}
	if claims["exp"].(float64)-claims["iat"].(float64) != 3600 {
		t.Errorf("exp-iat should be 3600, got %v", claims["exp"].(float64)-claims["iat"].(float64))
	}

	tvToken, _ := service.Issue(8, "u2", "ADMIN", 3)
	u2, err := service.Parse(tvToken)
	if err != nil || u2.TokenVersion != 3 {
		t.Fatalf("tv claim roundtrip failed: %+v err=%v", u2, err)
	}
}

func TestUserJWT_Expired(t *testing.T) {
	service, err := NewUserJWT(testSecret, -1)
	if err != nil {
		t.Fatalf("NewUserJWT: %v", err)
	}
	token, err := service.Issue(7, "tester", "CUSTOMER", 0)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if _, err := service.Parse(token); err == nil {
		t.Fatal("expired token should fail to parse")
	}
}

func TestUserJWT_WrongKey(t *testing.T) {
	issuer, _ := NewUserJWT(testSecret, 3600)
	token, _ := issuer.Issue(7, "tester", "CUSTOMER", 0)
	other, _ := NewUserJWT("ffffffffffffffffffffffffffffffff", 3600)
	if _, err := other.Parse(token); err == nil {
		t.Fatal("token signed with another key should fail")
	}
}

func TestInternalJWT_Claims(t *testing.T) {
	internal, err := NewInternalJWT(testSecret, "ai", 60)
	if err != nil {
		t.Fatalf("NewInternalJWT: %v", err)
	}
	token, err := internal.Issue(9, "t_abc123", ScopeChat)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	claims, err := internal.Verify(token)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if claims.Sub != "9" || claims.Jti != "t_abc123" || claims.Scope != "chat" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if len(claims.Aud) != 1 || claims.Aud[0] != "ai" {
		t.Fatalf("unexpected aud: %v", claims.Aud)
	}
	// 载荷形状必须是 aud: ["ai"]（一元数组），不是字符串 "ai"。
	payload := decodeJWTPart(t, token, 1)
	aud, ok := payload["aud"].([]any)
	if !ok || len(aud) != 1 || aud[0] != "ai" {
		t.Fatalf("aud in payload must be [\"ai\"], got %#v", payload["aud"])
	}
	for _, key := range []string{"sub", "jti", "scope", "aud", "iat", "exp"} {
		if _, ok := payload[key]; !ok {
			t.Errorf("claim %s missing in payload", key)
		}
	}
}

func TestInternalJWT_BadScope(t *testing.T) {
	internal, _ := NewInternalJWT(testSecret, "ai", 60)
	if _, err := internal.Issue(9, "t_bad", "admin"); err == nil {
		t.Fatal("unknown scope should be rejected")
	}
	if _, err := internal.Issue(0, "t_bad", ScopeChat); err == nil {
		t.Fatal("sub=0 should be rejected")
	}
}

func TestInternalJWT_VerifyRejectsWrongAudience(t *testing.T) {
	internal, _ := NewInternalJWT(testSecret, "ai", 60)
	token, _ := internal.Issue(9, "t_aud", ScopeChat)
	other, _ := NewInternalJWT(testSecret, "other", 60)
	if _, err := other.Verify(token); err == nil {
		t.Fatal("verify with different audience should fail")
	}
	// 过期
	expired, _ := NewInternalJWT(testSecret, "ai", -1)
	expiredToken, _ := expired.Issue(9, "t_exp", ScopeChat)
	if _, err := internal.Verify(expiredToken); err == nil {
		t.Fatal("expired internal token should fail")
	}
}

func TestJWT_AlgorithmPinnedHS256(t *testing.T) {
	// Python 侧固定按 HS256 校验；密钥达到 64 字节时不能自动升级为 HS512。
	longSecret := strings.Repeat("0123456789abcdef", 4)
	internal, err := NewInternalJWT(longSecret, "ai", 60)
	if err != nil {
		t.Fatalf("NewInternalJWT: %v", err)
	}
	internalToken, err := internal.Issue(9, "t_long", ScopeKBAdmin)
	if err != nil {
		t.Fatalf("internal Issue: %v", err)
	}
	if alg := decodeJWTPart(t, internalToken, 0)["alg"]; alg != "HS256" {
		t.Fatalf("internal token alg = %v, want HS256", alg)
	}

	userJWT, err := NewUserJWT(longSecret, 3600)
	if err != nil {
		t.Fatalf("NewUserJWT: %v", err)
	}
	userToken, err := userJWT.Issue(7, "tester", "CUSTOMER", 0)
	if err != nil {
		t.Fatalf("user Issue: %v", err)
	}
	if alg := decodeJWTPart(t, userToken, 0)["alg"]; alg != "HS256" {
		t.Fatalf("user token alg = %v, want HS256", alg)
	}
}

func TestNewJWT_RejectsShortSecret(t *testing.T) {
	if _, err := NewUserJWT("too-short", 3600); err == nil {
		t.Fatal("short user secret should be rejected")
	}
	if _, err := NewInternalJWT("too-short", "ai", 300); err == nil {
		t.Fatal("short internal secret should be rejected")
	}
}

func TestUserJWT_ParseRejectsNoneAlg(t *testing.T) {
	// alg=none 的伪造令牌必须被拒绝（ValidMethods 白名单）。
	noneToken := "eyJhbGciOiJub25lIn0.eyJzdWIiOiI3IiwidXNlcm5hbWUiOiJ0ZXN0ZXIiLCJyb2xlIjoiQ1VTVE9NRVIiLCJ0diI6MCwiaWF0IjoxNzAwMDAwMDAwLCJleHAiOjQxMDI0NDQ4MDB9."
	service, _ := NewUserJWT(testSecret, 3600)
	if _, err := service.Parse(noneToken); err == nil {
		t.Fatal("alg=none token must be rejected")
	}
}
