package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// sha256Hex 对应 ContractPdfService.sha256：小写十六进制 SHA-256。
func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sha256Text(text string) string {
	return sha256Hex([]byte(text))
}

// signDigest 对应 OrderService.signContract 的存证摘要：
// SHA-256(contractNo | versionNo | orderId | content | signName | signTime | ip)，UTF-8。
// signTime 必须使用落库后（截断到秒）的值，任何第三方可按库中字段重算。
func signDigest(contractNo string, versionNo int, orderID int64, content, signName string, signTime time.Time, signIP string) string {
	return signDigestRaw(contractNo, versionNo, orderID, content, signName, javaLocalDateTime(signTime), signIP)
}

// signDigestRaw 接收已格式化的 signTime 字符串（Java LocalDateTime.toString() 拼法）。
func signDigestRaw(contractNo string, versionNo int, orderID int64, content, signName, signTime, signIP string) string {
	payload := contractNo + "|" +
		strconv.Itoa(versionNo) + "|" +
		strconv.FormatInt(orderID, 10) + "|" +
		content + "|" +
		signName + "|" +
		signTime + "|" +
		signIP
	return sha256Text(payload)
}

// certSN 对应 OrderService.signContract 的存证证书序列号：
// "CERT-" + SHA-256(contractNo + ":" + userId) 十六进制前 24 位（大写）。
// 是系统派生标识，不是 CA 证书。
func certSN(contractNo string, userID int64) string {
	hash := sha256Text(contractNo + ":" + strconv.FormatInt(userID, 10))
	return "CERT-" + strings.ToUpper(hash[:24])
}
