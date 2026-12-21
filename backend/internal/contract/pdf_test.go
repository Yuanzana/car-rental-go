package contract

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"car-rental-go/backend/internal/platform/timex"
)

type extractedPDF struct {
	text     string
	fontData []byte
	numPages int
}

func extractPDF(t *testing.T, data []byte) extractedPDF {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("%PDF-1.4\n")) {
		t.Fatalf("pdf missing header: %q", data[:min(20, len(data))])
	}
	xrefPos := -1
	if m := regexp.MustCompile(`startxref\s+(\d+)\s+%%EOF`).FindSubmatch(data); m != nil {
		xrefPos, _ = strconv.Atoi(string(m[1]))
	}
	if xrefPos <= 0 || xrefPos >= len(data) {
		t.Fatalf("invalid startxref %d", xrefPos)
	}
	xref := data[xrefPos:]
	lines := strings.Split(string(xref), "\n")
	if len(lines) < 3 || lines[0] != "xref" {
		t.Fatalf("invalid xref: %q", lines[0])
	}
	var offsets []int
	for _, line := range lines[2:] {
		if len(line) == 0 || line[0] == 't' { // trailer
			break
		}
		if len(line) < 18 {
			continue
		}
		if strings.HasSuffix(line, " f ") || strings.HasSuffix(line, " f") {
			continue
		}
		off, err := strconv.Atoi(strings.TrimSpace(line[:10]))
		if err != nil {
			continue
		}
		offsets = append(offsets, off)
	}
	objs := make(map[int][]byte, len(offsets))
	for i, off := range offsets {
		end := xrefPos
		if i+1 < len(offsets) {
			end = offsets[i+1]
		}
		if off < 0 || end > len(data) || end <= off {
			t.Fatalf("invalid object offsets %d..%d", off, end)
		}
		chunk := data[off:end]
		nl := bytes.IndexByte(chunk, '\n')
		if nl < 0 {
			t.Fatalf("obj %d missing newline", i+1)
		}
		body := chunk[nl+1:]
		body = bytes.TrimSuffix(body, []byte("\nendobj\n"))
		body = bytes.TrimSuffix(body, []byte("endobj\n"))
		objs[i+1] = body
	}

	toUnicode := ""
	var contentStreams [][]byte
	var fontData []byte
	objIDs := make([]int, 0, len(objs))
	for id := range objs {
		objIDs = append(objIDs, id)
	}
	sort.Ints(objIDs)
	for _, id := range objIDs {
		body := objs[id]
		idx := bytes.Index(body, []byte("\nstream\n"))
		if idx < 0 {
			if bytes.Contains(body, []byte("/Type /Pages")) {
				if m := regexp.MustCompile(`/Count (\d+)`).FindSubmatch(body); m != nil {
					if n, err := strconv.Atoi(string(m[1])); err == nil {
						// 只记录 Pages 对象的 Count
						if strings.Contains(string(body), "/Kids") {
							_ = n
						}
					}
				}
			}
			continue
		}
		dict := string(body[:idx])
		rest := body[idx+len("\nstream\n"):]
		endIdx := bytes.LastIndex(rest, []byte("\nendstream"))
		if endIdx < 0 {
			t.Fatalf("stream object %d missing endstream", id)
		}
		raw := rest[:endIdx]
		if strings.Contains(dict, "/Filter /FlateDecode") {
			zr, err := zlib.NewReader(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("zlib open obj %d: %v", id, err)
			}
			dec, err := io.ReadAll(zr)
			_ = zr.Close()
			if err != nil {
				t.Fatalf("zlib read obj %d: %v", id, err)
			}
			raw = dec
		}
		switch {
		case strings.Contains(dict, "/Length1"):
			fontData = raw
		case bytes.Contains(raw, []byte("begincmap")):
			toUnicode = string(raw)
		case bytes.Contains(raw, []byte("BT\n/F1")):
			contentStreams = append(contentStreams, raw)
		}
	}
	if toUnicode == "" {
		t.Fatal("ToUnicode CMap not found")
	}
	if len(contentStreams) == 0 {
		t.Fatal("content stream not found")
	}

	cidText := make(map[uint16]string)
	bfcharRe := regexp.MustCompile(`<([0-9A-Fa-f]{4})>\s+<([0-9A-Fa-f]+)>`)
	for _, block := range strings.Split(toUnicode, "beginbfchar")[1:] {
		block = block[:strings.Index(block, "endbfchar")]
		for _, m := range bfcharRe.FindAllStringSubmatch(block, -1) {
			cidVal, err := strconv.ParseUint(m[1], 16, 16)
			if err != nil {
				t.Fatalf("bad cid %q", m[1])
			}
			raw, err := hex.DecodeString(m[2])
			if err != nil || len(raw)%2 != 0 {
				t.Fatalf("bad unicode hex %q", m[2])
			}
			units := make([]uint16, len(raw)/2)
			for i := range units {
				units[i] = uint16(raw[i*2])<<8 | uint16(raw[i*2+1])
			}
			cidText[uint16(cidVal)] = string(utf16.Decode(units))
		}
	}

	var text strings.Builder
	tjRe := regexp.MustCompile(`<([0-9A-Fa-f]+)>\s+Tj`)
	for _, stream := range contentStreams {
		for _, m := range tjRe.FindAllStringSubmatch(string(stream), -1) {
			raw, err := hex.DecodeString(m[1])
			if err != nil || len(raw)%2 != 0 {
				t.Fatalf("bad content hex")
			}
			for i := 0; i < len(raw); i += 2 {
				cid := uint16(raw[i])<<8 | uint16(raw[i+1])
				s, ok := cidText[cid]
				if !ok {
					t.Fatalf("content cid %d has no ToUnicode mapping", cid)
				}
				text.WriteString(s)
			}
			text.WriteByte('\n')
		}
	}
	pages := 0
	for _, body := range objs {
		if bytes.Contains(body, []byte("/Type /Pages")) {
			if m := regexp.MustCompile(`/Count (\d+)`).FindSubmatch(body); m != nil {
				pages, _ = strconv.Atoi(string(m[1]))
			}
		}
	}
	return extractedPDF{text: text.String(), fontData: fontData, numPages: pages}
}

func assertContainsAll(t *testing.T, text string, wants []string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("PDF text missing %q\n--- extracted ---\n%s", want, text)
		}
	}
}

func assertContainsNone(t *testing.T, text string, notWants []string) {
	t.Helper()
	for _, bad := range notWants {
		if strings.Contains(text, bad) {
			t.Errorf("PDF text unexpectedly contains %q", bad)
		}
	}
}

func TestRenderPDF_Unsigned(t *testing.T) {
	order := fixtureOrder()
	c := fixtureContract("CT20261219120000123456", 1)
	archiveTime := time.Date(2026, 12, 20, 12, 0, 0, 0, shanghaiLoc)
	pdf, err := renderPDF(order, c, archiveTime)
	if err != nil {
		t.Fatalf("renderPDF: %v", err)
	}
	got := extractPDF(t, pdf)
	if got.numPages < 1 {
		t.Fatalf("pages = %d, want >= 1", got.numPages)
	}
	if len(got.fontData) == 0 {
		t.Fatal("embedded FontFile2 missing")
	}
	if !bytes.HasPrefix(got.fontData, []byte{0x00, 0x01, 0x00, 0x00}) {
		t.Fatalf("FontFile2 is not TrueType (head=%x)", got.fontData[:4])
	}
	parsed, err := parseTTF(got.fontData)
	if err != nil {
		t.Fatalf("embedded subset font parse: %v", err)
	}
	if parsed.numGlyph <= 1 || parsed.numGlyph > 2000 {
		t.Fatalf("subset glyph count = %d, want small subset", parsed.numGlyph)
	}

	assertContainsAll(t, got.text, []string{
		"汽车租赁服务合同",
		"合同编号：CT20261219120000123456　　/　　版本：V1",
		"一、合同当事人与订单信息",
		"出租方（平台注册车商）：商户编号 7　　承租方（用户）：用户编号 3",
		"订单编号：RO20261219120000123456　　车辆：特斯拉 Model 3 2025款",
		"租赁期间：2026-12-24 10:00:00 至 2026-12-26 10:00:05（2 天）",
		"取车网点：11　　还车网点：12",
		"二、费用与结算",
		"日租金：¥399.00",
		"租金：¥798.00",
		"保险：¥100.00",
		"异地还车费：¥0.00",
		"会员/优惠券优惠：¥50.00",
		"订单应付：¥848.00",
		"已付：¥848.00",
		"押金（仅冻结，不参与营收）：¥3000.00",
		"改期服务费：¥0.00",
		"三、合同正文",
		"★ 星辰租车 · 汽车租赁服务合同",
		"四、签署与存证",
		"当前状态：待签署",
		"说明：本文件为系统生成的归档件；具体权利义务以平台规则及双方确认的合同正文为准。",
		"文件归档时间：2026-12-20 12:00:00",
	})
	assertContainsNone(t, got.text, []string{
		"还车结算时间",
		"签署人：",
		"作废原因：",
		"签署摘要 SHA-256：",
	})
}

func TestRenderPDF_SignedAndSettled(t *testing.T) {
	order := fixtureOrder()
	settled := time.Date(2026, 12, 26, 11, 30, 0, 0, shanghaiLoc)
	order.SettledTime = &settled
	order.LateFee = dec2("50.00")
	order.CleaningFee = dec2("20.00")
	order.EnergyFee = dec2("10.00")
	order.EarlyRefund = dec2("30.00")
	order.DepositDeducted = dec2("40.00")
	order.SettledAmount = dec2("908.00")
	order.RefundAmount = dec2("2960.00")

	c := fixtureContract("CT20261219120000123456", 1)
	c.Status = StatusSigned
	c.SignName = strPtr("李四")
	signTime := timex.LocalDateTime(time.Date(2026, 12, 19, 20, 20, 5, 0, shanghaiLoc))
	c.SignTime = &signTime
	c.SignIP = strPtr("203.0.113.7")
	c.SignCertSN = strPtr("CERT-69EF6090EF1CC653ADBF93F5")
	c.SignDigest = strPtr("efd2a4f832ce9b40894a0226c62ba605bd7359dabf34dca893f87e05e53e90a3")

	archiveTime := time.Date(2026, 12, 20, 12, 0, 0, 0, shanghaiLoc)
	pdf, err := renderPDF(order, c, archiveTime)
	if err != nil {
		t.Fatalf("renderPDF: %v", err)
	}
	got := extractPDF(t, pdf)
	assertContainsAll(t, got.text, []string{
		"还车结算时间：2026-12-26 11:30:00",
		"超时费：¥50.00",
		"整备费：¥20.00",
		"能源差额：¥10.00",
		"提前还车退款：¥30.00",
		"押金抵扣：¥40.00",
		"结算后租金消费：¥908.00",
		"退还至钱包：¥2960.00",
		"当前状态：已签署（电子签名存证）",
		"签署人：李四　　签署时间：2026-12-19 20:20:05",
		"签署终端 IP：203.0.113.7",
		"存证证书序列号：CERT-69EF6090EF1CC653ADBF93F5",
		"签署摘要 SHA-256：efd2a4f832ce9b40894a0226c62ba605bd7359dabf34dca893f87e05e53e90a3",
	})
	assertContainsNone(t, got.text, []string{"作废原因："})
}

func TestRenderPDF_Voided(t *testing.T) {
	order := fixtureOrder()
	c := fixtureContract("CT20261219120000123456", 1)
	c.Status = StatusVoided
	c.VoidReason = strPtr("订单改期，租期或金额变更，原合同失效")
	voidTime := timex.LocalDateTime(time.Date(2026, 12, 19, 20, 39, 50, 0, shanghaiLoc))
	c.VoidTime = &voidTime
	archiveTime := time.Date(2026, 12, 20, 12, 0, 0, 0, shanghaiLoc)
	pdf, err := renderPDF(order, c, archiveTime)
	if err != nil {
		t.Fatalf("renderPDF: %v", err)
	}
	got := extractPDF(t, pdf)
	assertContainsAll(t, got.text, []string{
		"当前状态：已作废（仅存档）",
		"作废时间：2026-12-19 20:39:50",
		"作废原因：订单改期，租期或金额变更，原合同失效",
		"本版本因订单改期、续租或撤销而失效，保留原文与签署记录供审计追溯。",
	})
	assertContainsNone(t, got.text, []string{"签署人：", "签署终端 IP："})
}

func TestRenderPDF_Deterministic(t *testing.T) {
	order := fixtureOrder()
	c := fixtureContract("CT20261219120000123456", 1)
	t1 := time.Date(2026, 12, 20, 12, 0, 0, 0, shanghaiLoc)
	t2 := time.Date(2026, 12, 20, 12, 0, 1, 0, shanghaiLoc)
	a, err := renderPDF(order, c, t1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := renderPDF(order, c, t1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) || sha256Hex(a) != sha256Hex(b) {
		t.Fatal("PDF render must be deterministic for fixed clock")
	}
	other, err := renderPDF(order, c, t2)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a, other) {
		t.Fatal("archive time change should change PDF bytes")
	}
}

func TestRenderPDF_Multipage(t *testing.T) {
	order := fixtureOrder()
	c := fixtureContract("CT20261219120000123456", 1)
	var lines strings.Builder
	for i := 1; i <= 120; i++ {
		lines.WriteString("第")
		lines.WriteString(strconv.Itoa(i))
		lines.WriteString("条 承租方应按约定时间到指定网点取还车，逾期还车的按费用规则计收超时费。\n")
	}
	content := lines.String()
	c.Content = &content
	archiveTime := time.Date(2026, 12, 20, 12, 0, 0, 0, shanghaiLoc)
	pdf, err := renderPDF(order, c, archiveTime)
	if err != nil {
		t.Fatal(err)
	}
	got := extractPDF(t, pdf)
	if got.numPages < 2 {
		t.Fatalf("pages = %d, want >= 2", got.numPages)
	}
	assertContainsAll(t, got.text, []string{"第1条", "第120条", "当前状态：待签署"})
}

func TestRenderPDF_UnmappedCharacter(t *testing.T) {
	// 字体大概率不收录 emoji：仍应生成 PDF，并通过合成空字形保留文本可提取性。
	order := fixtureOrder()
	c := fixtureContract("CT20261219120000123456", 1)
	c.SignName = nil
	content := *c.Content + "附加字符：😀\n"
	c.Content = &content
	archiveTime := time.Date(2026, 12, 20, 12, 0, 0, 0, shanghaiLoc)
	pdf, err := renderPDF(order, c, archiveTime)
	if err != nil {
		t.Fatal(err)
	}
	got := extractPDF(t, pdf)
	assertContainsAll(t, got.text, []string{"附加字符：😀"})
}
