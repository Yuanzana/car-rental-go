package auth

import (
	"crypto/sha256"
	"encoding/hex"

	"golang.org/x/crypto/bcrypt"
)

const (
	// BcryptMaxBytes 是 BCrypt（Spring Security 7）按 UTF-8 字节数限制的原始口令上限。
	BcryptMaxBytes   = 72
	BcryptCost       = 10
	MsgBcryptTooLong = "密码 UTF-8 编码不能超过 72 字节，请缩短多字节字符"

	// PlaceholderPassword 是无法登录的占位密文（种子账号）。
	PlaceholderPassword = "!DISABLED!"
	// UserOwnedMarker 是管理端重置口令后写入 demo_managed_hash 的标记。
	UserOwnedMarker = "!USER_OWNED!"
)

// ExceedsBcryptLimit 按 UTF-8 编码后的字节数判断，不是字符数。
func ExceedsBcryptLimit(raw string) bool {
	return len([]byte(raw)) > BcryptMaxBytes
}

// HashPassword 使用 BCrypt 代价因子 10（x/crypto/bcrypt 默认输出 $2a$ 前缀，与存量密文兼容）。
func HashPassword(raw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(raw), BcryptCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// CheckPassword 校验明文与密文。密文不是合法 BCrypt（如 !DISABLED!）时返回 false。
func CheckPassword(hash, raw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(raw)) == nil
}

// Fingerprint 是密文（BCrypt 字符串）的 SHA-256 十六进制，对应 DemoAccountInitializer.fingerprint。
func Fingerprint(encoded string) string {
	sum := sha256.Sum256([]byte(encoded))
	return hex.EncodeToString(sum[:])
}
