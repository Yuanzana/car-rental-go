package aigw

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

var shanghaiLoc = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}()

func fmtInt(v int64) string { return strconv.FormatInt(v, 10) }

func randomTraceID() string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return "t_" + hex.EncodeToString(b[:])
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// truncateUTF16Head 对应 Java substring(0, max)（UTF-16 码元）。
func truncateUTF16Head(s string, max int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= max {
		return s
	}
	return string(utf16.Decode(u[:max]))
}

// clampHistoryJava 对应 clampHistory：超长保留尾部 7999 码元并加前缀 "…"，总长 8000。
func clampHistoryJava(s string, max int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= max {
		return s
	}
	return "…" + string(utf16.Decode(u[len(u)-(max-1):]))
}

// javaTrim 对应 String.trim()（去除首尾 <= U+0020 字符）。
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

// isBlank 对应 String.isBlank()（Unicode 空白视为空）。
func isBlank(s string) bool {
	return strings.TrimSpace(javaTrim(s)) == ""
}
