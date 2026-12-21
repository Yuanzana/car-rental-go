package contract

import (
	"bytes"
	"compress/zlib"
	"embed"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/timex"
)

// 合同 PDF 使用随程序打包的中文字体，归档文件不依赖运行环境字体。
//
//go:embed fonts/CarRentalCJK.ttf
var contractFontFS embed.FS

var (
	contractFontOnce sync.Once
	contractFontObj  *ttfFont
	contractFontErr  error
)

func loadContractFont() (*ttfFont, error) {
	contractFontOnce.Do(func() {
		data, err := contractFontFS.ReadFile("fonts/CarRentalCJK.ttf")
		if err != nil {
			contractFontErr = err
			return
		}
		contractFontObj, contractFontErr = parseTTF(data)
	})
	return contractFontObj, contractFontErr
}

const (
	pdfPageWidth    = 595.0
	pdfPageHeight   = 842.0
	pdfMarginLeft   = 54.0
	pdfMarginRight  = 54.0
	pdfMarginTop    = 48.0
	pdfMarginBottom = 50.0
)

type pdfPara struct {
	text    string
	size    float64
	leading float64
	after   float64
	center  bool
}

type pdfPlacedLine struct {
	text string
	x    float64
	y    float64
	size float64
}

// renderPDF 对应 ContractPdfService.render：A4、中文字体内嵌，四节 + 说明行 + 归档时间。
// archiveTime 由调用方注入（生产为当前时间，测试可固定）以保证可测试与确定性。
func renderPDF(order *OrderSnapshot, c *Contract, archiveTime time.Time) ([]byte, error) {
	font, err := loadContractFont()
	if err != nil {
		return nil, err
	}
	paras := buildPDFParagraphs(order, c, archiveTime)
	pages := layoutPDFPages(paras, font)
	if len(pages) == 0 {
		pages = [][]pdfPlacedLine{{}}
	}

	// 收集文档中用到的全部字符，生成只含所需字形的字体子集。
	runeSet := make(map[rune]bool)
	for _, page := range pages {
		for _, line := range page {
			for _, r := range line.text {
				runeSet[r] = true
			}
		}
	}
	runes := make([]rune, 0, len(runeSet))
	for r := range runeSet {
		runes = append(runes, r)
	}
	sort.Slice(runes, func(i, j int) bool { return runes[i] < runes[j] })
	subset, err := font.subset(runes)
	if err != nil {
		return nil, err
	}

	// 内容流：每页一个 Flate 压缩流。
	contentStreams := make([][]byte, len(pages))
	for i, page := range pages {
		var sb strings.Builder
		for _, line := range page {
			if line.text == "" {
				continue
			}
			codes := make([]byte, 0, len([]rune(line.text))*2)
			for _, r := range line.text {
				cid := subset.cidByRune[r]
				codes = append(codes, byte(cid>>8), byte(cid))
			}
			fmt.Fprintf(&sb, "BT\n/F1 %s Tf\n1 0 0 1 %s %s Tm\n<%s> Tj\nET\n",
				pdfNum(line.size), pdfNum(line.x), pdfNum(line.y), strings.ToUpper(hex.EncodeToString(codes)))
		}
		compressed, err := zlibCompress([]byte(sb.String()))
		if err != nil {
			return nil, err
		}
		contentStreams[i] = compressed
	}

	fontStream, err := zlibCompress(subset.font)
	if err != nil {
		return nil, err
	}
	toUnicode := buildToUnicodeCMap(subset.runeByCID)
	toUnicodeStream, err := zlibCompress(toUnicode)
	if err != nil {
		return nil, err
	}

	// 对象编号：1 Catalog, 2 Pages, [3..2+n] Page, [3+n..2+2n] Content,
	// 随后 Type0 / CIDFont / FontDescriptor / FontFile2 / ToUnicode / Info。
	n := len(pages)
	pageStart := 3
	contentStart := pageStart + n
	type0ID := contentStart + n
	cidFontID := type0ID + 1
	descriptorID := type0ID + 2
	fontFileID := type0ID + 3
	toUnicodeID := type0ID + 4
	infoID := type0ID + 5
	objCount := infoID

	objs := make([][]byte, 0, objCount)
	// 1 Catalog
	objs = append(objs, []byte("<< /Type /Catalog /Pages 2 0 R >>"))
	// 2 Pages
	var kids strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&kids, "%d 0 R ", pageStart+i)
	}
	objs = append(objs, []byte(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.TrimSpace(kids.String()), n)))
	// Page 对象
	for i := 0; i < n; i++ {
		objs = append(objs, []byte(fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R >>",
			pdfNum(pdfPageWidth), pdfNum(pdfPageHeight), type0ID, contentStart+i)))
	}
	// 内容流
	for _, stream := range contentStreams {
		objs = append(objs, pdfStreamObj("/Filter /FlateDecode", stream))
	}
	// Type0 字体
	objs = append(objs, []byte(fmt.Sprintf(
		"<< /Type /Font /Subtype /Type0 /BaseFont /CarRentalCJK /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>",
		cidFontID, toUnicodeID)))
	// CIDFontType2
	wArray := buildWidthArray(subset.widths)
	var cidFont strings.Builder
	fmt.Fprintf(&cidFont, "<< /Type /Font /Subtype /CIDFontType2 /BaseFont /CarRentalCJK ")
	cidFont.WriteString("/CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> ")
	fmt.Fprintf(&cidFont, "/FontDescriptor %d 0 R /DW 1000 /CIDToGIDMap /Identity", descriptorID)
	if wArray != "" {
		cidFont.WriteString(" /W " + wArray)
	}
	cidFont.WriteString(" >>")
	objs = append(objs, []byte(cidFont.String()))
	// FontDescriptor
	ascent := scaleFontUnits(int(font.ascender), font.unitsPer)
	descent := scaleFontUnits(int(font.descender), font.unitsPer)
	bbox := [4]int{
		scaleFontUnits(int(font.bbox[0]), font.unitsPer),
		scaleFontUnits(int(font.bbox[1]), font.unitsPer),
		scaleFontUnits(int(font.bbox[2]), font.unitsPer),
		scaleFontUnits(int(font.bbox[3]), font.unitsPer),
	}
	capHeight := ascent
	objs = append(objs, []byte(fmt.Sprintf(
		"<< /Type /FontDescriptor /FontName /CarRentalCJK /Flags 4 /FontBBox [%d %d %d %d] /ItalicAngle 0 /Ascent %d /Descent %d /CapHeight %d /StemV 80 /FontFile2 %d 0 R >>",
		bbox[0], bbox[1], bbox[2], bbox[3], ascent, descent, capHeight, fontFileID)))
	// FontFile2
	objs = append(objs, pdfStreamObj(fmt.Sprintf("/Filter /FlateDecode /Length1 %d", len(subset.font)), fontStream))
	// ToUnicode
	objs = append(objs, pdfStreamObj("/Filter /FlateDecode", toUnicodeStream))
	// Info
	objs = append(objs, []byte(fmt.Sprintf(
		"<< /Title <%s> /Author <%s> >>",
		utf16BEHex("汽车租赁服务合同 "+c.ContractNo), utf16BEHex("AI智能汽车租赁系统"))))

	if len(objs) != objCount {
		return nil, fmt.Errorf("pdf: object count mismatch %d != %d", len(objs), objCount)
	}
	return assemblePDF(objs, infoID), nil
}

func buildPDFParagraphs(order *OrderSnapshot, c *Contract, archiveTime time.Time) []pdfPara {
	var paras []pdfPara
	add := func(text string, size, leading, after float64, center bool) {
		paras = append(paras, pdfPara{text: text, size: size, leading: leading, after: after, center: center})
	}
	// 对应 ContractPdfService.render 的 Font 定义：title 19、h2 12、body 10.5、small 8.5。
	add("汽车租赁服务合同", 19, 25, 6, true)
	add("合同编号："+c.ContractNo+"　　/　　版本：V"+strconv.Itoa(c.VersionNo), 8.5, 14.5, 15, true)

	state := "已作废（仅存档）"
	if c.Status == StatusUnsigned {
		state = "待签署"
	} else if c.Status == StatusSigned {
		state = "已签署（电子签名存证）"
	}
	nvl := func(s *string) string { return pdfNVL(s) }
	money := func(v decimal.NullDecimal) string { return pdfMoney(v) }
	fmtT := func(t *time.Time) string { return pdfTime(t) }
	fmtLocal := func(t *timex.LocalDateTime) string {
		if t == nil {
			return "—"
		}
		tt := time.Time(*t)
		return pdfTime(&tt)
	}
	carTitle := pdfNVL(order.CarTitle)
	returnStore := order.StoreID
	if order.ReturnStoreID != nil {
		returnStore = *order.ReturnStoreID
	}

	add("一、合同当事人与订单信息", 12, 18, 5, false)
	add("出租方（平台注册车商）：商户编号 "+strconv.FormatInt(order.MerchantID, 10)+
		"　　承租方（用户）：用户编号 "+strconv.FormatInt(order.UserID, 10), 10.5, 16.5, 5, false)
	add("订单编号："+order.OrderNo+"　　车辆："+carTitle, 10.5, 16.5, 5, false)
	add("租赁期间："+fmtT(&order.StartTime)+" 至 "+fmtT(&order.EndTime)+
		"（"+strconv.Itoa(order.RentDays)+" 天）", 10.5, 16.5, 5, false)
	add("取车网点："+strconv.FormatInt(order.StoreID, 10)+"　　还车网点："+strconv.FormatInt(returnStore, 10), 10.5, 16.5, 5, false)

	add("二、费用与结算", 12, 18, 5, false)
	add("日租金：¥"+money(order.DayPrice)+"　　租金：¥"+money(order.RentAmount)+
		"　　保险：¥"+money(order.InsuranceAmount)+"　　异地还车费：¥"+money(order.OneWayFee), 10.5, 16.5, 5, false)
	add("会员/优惠券优惠：¥"+money(order.DiscountAmount)+"　　订单应付：¥"+money(order.TotalAmount)+
		"　　已付：¥"+money(order.PaidAmount), 10.5, 16.5, 5, false)
	add("押金（仅冻结，不参与营收）：¥"+money(order.DepositAmount)+"　　改期服务费：¥"+money(order.ChangeFee), 10.5, 16.5, 5, false)
	if order.SettledTime != nil {
		add("还车结算时间："+fmtT(order.SettledTime)+"　　超时费：¥"+money(order.LateFee)+
			"　　整备费：¥"+money(order.CleaningFee)+"　　能源差额：¥"+money(order.EnergyFee)+
			"　　提前还车退款：¥"+money(order.EarlyRefund), 10.5, 16.5, 5, false)
		add("押金抵扣：¥"+money(order.DepositDeducted)+"　　结算后租金消费：¥"+money(order.SettledAmount)+
			"　　退还至钱包：¥"+money(order.RefundAmount), 10.5, 16.5, 5, false)
	}

	add("三、合同正文", 12, 18, 5, false)
	content := "null"
	if c.Content != nil {
		content = *c.Content
	}
	for _, line := range splitContentLines(content) {
		if javaIsBlank(line) {
			continue
		}
		add(line, 10.5, 16, 2, false)
	}

	add("四、签署与存证", 12, 18, 5, false)
	add("当前状态："+state, 10.5, 16.5, 5, false)
	if c.Status == StatusSigned {
		add("签署人："+nvl(c.SignName)+"　　签署时间："+fmtLocal(c.SignTime), 10.5, 16.5, 5, false)
		add("签署终端 IP："+nvl(c.SignIP), 8.5, 14.5, 5, false)
		add("存证证书序列号："+nvl(c.SignCertSN), 8.5, 14.5, 5, false)
		add("签署摘要 SHA-256："+nvl(c.SignDigest), 8.5, 14.5, 5, false)
	}
	if c.Status == StatusVoided {
		add("作废时间："+fmtLocal(c.VoidTime), 8.5, 14.5, 5, false)
		add("作废原因："+nvl(c.VoidReason), 8.5, 14.5, 5, false)
		add("本版本因订单改期、续租或撤销而失效，保留原文与签署记录供审计追溯。", 8.5, 14.5, 5, false)
	}
	add("说明：本文件为系统生成的归档件；具体权利义务以平台规则及双方确认的合同正文为准。", 8.5, 14.5, 5, false)
	add("文件归档时间："+archiveTime.In(shanghaiLoc).Format("2006-01-02 15:04:05"), 8.5, 14.5, 5, false)
	return paras
}

func splitContentLines(content string) []string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	return strings.Split(content, "\n")
}

func layoutPDFPages(paras []pdfPara, font *ttfFont) [][]pdfPlacedLine {
	contentWidth := pdfPageWidth - pdfMarginLeft - pdfMarginRight
	pages := make([][]pdfPlacedLine, 1)
	cursorY := pdfPageHeight - pdfMarginTop
	for _, p := range paras {
		lines := wrapPDFText(p.text, p.size, contentWidth, font)
		for _, line := range lines {
			if cursorY-p.leading < pdfMarginBottom && len(pages[len(pages)-1]) > 0 {
				pages = append(pages, []pdfPlacedLine{})
				cursorY = pdfPageHeight - pdfMarginTop
			}
			x := pdfMarginLeft
			if p.center {
				w := measurePDFText(line, p.size, font)
				x = (pdfPageWidth - w) / 2
				if x < pdfMarginLeft {
					x = pdfMarginLeft
				}
			}
			baseY := cursorY - p.size*0.86
			pages[len(pages)-1] = append(pages[len(pages)-1], pdfPlacedLine{text: line, x: x, y: baseY, size: p.size})
			cursorY -= p.leading
		}
		cursorY -= p.after
	}
	return pages
}

func runePDFWidth(r rune, size float64, font *ttfFont) float64 {
	gid := font.glyphIndex(r)
	w := 1000
	if gid != 0 {
		w = font.width1000(gid)
	}
	return float64(w) * size / 1000.0
}

func measurePDFText(text string, size float64, font *ttfFont) float64 {
	total := 0.0
	for _, r := range text {
		total += runePDFWidth(r, size, font)
	}
	return total
}

func wrapPDFText(text string, size, maxWidth float64, font *ttfFont) []string {
	if text == "" {
		return []string{""}
	}
	var lines []string
	var cur []rune
	curWidth := 0.0
	for _, r := range text {
		w := runePDFWidth(r, size, font)
		if len(cur) > 0 && curWidth+w > maxWidth {
			lines = append(lines, string(cur))
			cur = cur[:0]
			curWidth = 0
		}
		cur = append(cur, r)
		curWidth += w
	}
	if len(cur) > 0 {
		lines = append(lines, string(cur))
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

func scaleFontUnits(v int, unitsPer uint16) int {
	return int(math.Round(float64(v) * 1000.0 / float64(unitsPer)))
}

func buildWidthArray(widths map[uint16]int) string {
	if len(widths) == 0 {
		return ""
	}
	maxCID := 0
	for cid := range widths {
		if int(cid) > maxCID {
			maxCID = int(cid)
		}
	}
	if maxCID < 1 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("[1 [")
	for cid := 1; cid <= maxCID; cid++ {
		if cid > 1 {
			sb.WriteByte(' ')
		}
		sb.WriteString(strconv.Itoa(widths[uint16(cid)]))
	}
	sb.WriteString("]]")
	return sb.String()
}

func buildToUnicodeCMap(runeByCID map[uint16]rune) []byte {
	cids := make([]uint16, 0, len(runeByCID))
	for cid := range runeByCID {
		cids = append(cids, cid)
	}
	sort.Slice(cids, func(i, j int) bool { return cids[i] < cids[j] })
	var sb strings.Builder
	sb.WriteString("/CIDInit /ProcSet findresource begin\n")
	sb.WriteString("12 dict begin\n")
	sb.WriteString("begincmap\n")
	sb.WriteString("/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n")
	sb.WriteString("/CMapName /Adobe-Identity-UCS def\n")
	sb.WriteString("/CMapType 2 def\n")
	sb.WriteString("1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	for start := 0; start < len(cids); start += 100 {
		end := start + 100
		if end > len(cids) {
			end = len(cids)
		}
		fmt.Fprintf(&sb, "%d beginbfchar\n", end-start)
		for _, cid := range cids[start:end] {
			units := utf16.Encode([]rune{runeByCID[cid]})
			var uhex strings.Builder
			for _, u := range units {
				fmt.Fprintf(&uhex, "%04X", u)
			}
			fmt.Fprintf(&sb, "<%04X> <%s>\n", cid, uhex.String())
		}
		sb.WriteString("endbfchar\n")
	}
	sb.WriteString("endcmap\n")
	sb.WriteString("CMapName currentdict /CMap defineresource pop\n")
	sb.WriteString("end\nend\n")
	return []byte(sb.String())
}

func pdfNum(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64)
}

func zlibCompress(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func pdfStreamObj(dict string, data []byte) []byte {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "<< %s /Length %d >>\nstream\n", dict, len(data))
	buf.Write(data)
	buf.WriteString("\nendstream")
	return buf.Bytes()
}

func utf16BEHex(s string) string {
	units := utf16.Encode([]rune(s))
	raw := make([]byte, 0, 2+len(units)*2)
	raw = append(raw, 0xFE, 0xFF)
	for _, u := range units {
		raw = append(raw, byte(u>>8), byte(u))
	}
	return strings.ToUpper(hex.EncodeToString(raw))
}

func assemblePDF(objs [][]byte, infoID int) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	buf.Write([]byte{'%', 0xE2, 0xE3, 0xCF, 0xD3, '\n'})
	offsets := make([]int, len(objs)+1)
	for i, body := range objs {
		offsets[i+1] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n", i+1)
		buf.Write(body)
		buf.WriteString("\nendobj\n")
	}
	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(objs)+1)
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objs); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		len(objs)+1, infoID, xrefPos)
	return buf.Bytes()
}
