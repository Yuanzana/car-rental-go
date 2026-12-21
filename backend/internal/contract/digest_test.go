package contract

import (
	"testing"
	"time"
)

func TestSHA256(t *testing.T) {
	if got := sha256Text("abc"); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("sha256(abc) = %s", got)
	}
	if got := sha256Text(""); got != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatalf("sha256(empty) = %s", got)
	}
	if got := sha256Text("您好"); len(got) != 64 {
		t.Fatalf("sha256 utf8 length = %d", len(got))
	}
}

// 期望值由独立 Python hashlib 按 Java 拼接规则计算，验证跨语言存证可复算。
func TestSignDigest_JavaCompatible(t *testing.T) {
	content := "合同正文\n第二行"
	signTime := time.Date(2026, 12, 19, 20, 20, 0, 0, shanghaiLoc) // 秒为 0 → 2026-12-19T20:20
	got := signDigest("CT20261219120000123456", 1, 9001, content, "李四", signTime, "203.0.113.7")
	want := "efd2a4f832ce9b40894a0226c62ba605bd7359dabf34dca893f87e05e53e90a3"
	if got != want {
		t.Fatalf("signDigest = %s want %s", got, want)
	}

	// 带秒版本
	got2 := signDigest("CT20261219120000123456", 2, 9001, content, "王五",
		time.Date(2026, 12, 19, 20, 20, 5, 0, shanghaiLoc), "198.51.100.9")
	want2 := "90464b6d5b82ee573c565ecc4e8465bc822589a5dd8744a2ea5e2d918897bd82"
	if got2 != want2 {
		t.Fatalf("signDigest 2 = %s want %s", got2, want2)
	}
}

func TestSignDigest_TimeUsesJavaToString(t *testing.T) {
	// 秒为 0 时摘要负载里必须是 2026-12-19T20:20，而不是补 :00
	a := signDigestRaw("CT1", 1, 2, "c", "n", "2026-12-19T20:20", "ip")
	b := signDigest("CT1", 1, 2, "c", "n", time.Date(2026, 12, 19, 20, 20, 0, 0, shanghaiLoc), "ip")
	if a != b {
		t.Fatalf("raw/format mismatch: %s != %s", a, b)
	}
	c := signDigest("CT1", 1, 2, "c", "n", time.Date(2026, 12, 19, 20, 20, 1, 0, shanghaiLoc), "ip")
	if a == c {
		t.Fatal("different signTime should change digest")
	}
}

func TestCertSN(t *testing.T) {
	got := certSN("CT20261219120000123456", 3)
	want := "CERT-69EF6090EF1CC653ADBF93F5"
	if got != want {
		t.Fatalf("certSN = %s want %s", got, want)
	}
	if len(got) != len("CERT-")+24 {
		t.Fatalf("certSN length = %d", len(got))
	}
}
