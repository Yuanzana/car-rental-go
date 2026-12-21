package inspection

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
)

// detectImage 复刻 InspectionService.detectImage：按文件头判断真实图片类型，不足 12 字节视为无效。
func detectImage(b []byte) string {
	if len(b) < 12 {
		return ""
	}
	if b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF {
		return "image/jpeg"
	}
	if b[0] == 0x89 && b[1] == 0x50 && b[2] == 0x4E && b[3] == 0x47 {
		return "image/png"
	}
	if b[0] == 'R' && b[1] == 'I' && b[2] == 'F' && b[3] == 'F' &&
		b[8] == 'W' && b[9] == 'E' && b[10] == 'B' && b[11] == 'P' {
		return "image/webp"
	}
	return ""
}

func extOf(mime string) string {
	switch mime {
	case "image/png":
		return "png"
	case "image/webp":
		return "webp"
	default:
		return "jpg"
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

// truncateUTF16Tail 保留末尾 max 个 UTF-16 码元（对应 Java substring(length-200)）。
func truncateUTF16Tail(s string, max int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= max {
		return s
	}
	return string(utf16.Decode(u[len(u)-max:]))
}

// javaTrim 对应 Java String.trim()：去除首尾 <= U+0020 的字符。
func javaTrim(s string) string {
	start, end := 0, len(s)
	for start < end && s[start] <= ' ' {
		start++
	}
	for end > start && s[end-1] <= ' ' {
		end--
	}
	return s[start:end]
}

func isJavaBlank(s string) bool {
	return javaTrim(s) == ""
}

// percentEncodeRFC5987 对应 Spring ContentDisposition 的 filename* 编码（attr-char 原样保留）。
func percentEncodeRFC5987(s string) string {
	const attr = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789!#$&+-.^_`|~"
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if strings.IndexByte(attr, ch) >= 0 {
			sb.WriteByte(ch)
		} else {
			sb.WriteString(fmt.Sprintf("%%%02X", ch))
		}
	}
	return sb.String()
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
