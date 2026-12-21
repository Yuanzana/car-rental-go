package contract

import (
	"strings"
	"testing"
	"time"
)

func TestBuildContract_ExactTemplate(t *testing.T) {
	order := fixtureOrder()
	contractNo := "CT20261219120000123456"
	got := buildContract(order, contractNo, 1)
	want := `★ 星辰租车 · 汽车租赁服务合同

合同编号：CT20261219120000123456
订单编号：RO20261219120000123456
版本：V1

出租方：星辰租车
承租方：用户 #3

一、租赁车辆
车辆名称：特斯拉 Model 3 2025款

二、租赁期限
取车时间：2026-12-24T10:00
还车时间：2026-12-26T10:00:05
租期天数：2 天

三、费用明细
日租金：¥399.00
租金合计：¥798.00
保险费用：¥100.00
异地还车费：¥0.00
优惠金额：¥50.00
应付合计：¥848.00
押金（还车后解冻）：¥3000.00

四、双方约定
1. 承租方应按约定时间到指定网点取还车。逾期还车的，按费用规则计收超时费；提前还车的，仅退还未使用整日的租金及保险的约定比例。
2. 取还车须按要求提交车辆检查单及照片（含车身、内饰、仪表、油/电量），异常检查单经车商审核通过后方可结算；押金仅用于抵扣应付费用，其余原路解冻。
3. 租赁期间产生的违章、事故按平台规则与保险条款处理。
4. 本合同为电子合同，签署即生效。
5. 改期、续租或订单取消时，原合同版本作废并保留存档，新版本按最新订单信息生成。
`
	if got != want {
		t.Fatalf("contract content mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	if !strings.HasSuffix(got, "生成。\n") {
		t.Fatalf("contract content must end with newline like Java text block: %q", got[len(got)-10:])
	}
}

func TestBuildContract_NullAndZeroFormatting(t *testing.T) {
	order := fixtureOrder()
	order.CarTitle = nil
	order.InsuranceAmount = nullDec()
	order.OneWayFee = dec2("0.00")
	order.DiscountAmount = nullDec()
	order.DepositAmount = nullDec()
	got := buildContract(order, "CTX", 2)
	for _, want := range []string{
		"版本：V2\n",
		"车辆名称：null\n",
		"保险费用：¥0\n",
		"异地还车费：¥0.00\n",
		"优惠金额：¥0\n",
		"押金（还车后解冻）：¥0\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("content missing %q\n%s", want, got)
		}
	}
}

func TestJavaLocalDateTime(t *testing.T) {
	loc := shanghaiLoc
	cases := []struct {
		name string
		t    time.Time
		want string
	}{
		{"seconds zero omitted", time.Date(2026, 12, 24, 10, 0, 0, 0, loc), "2026-12-24T10:00"},
		{"seconds nonzero", time.Date(2026, 12, 24, 10, 0, 5, 0, loc), "2026-12-24T10:00:05"},
		{"hour minute zero", time.Date(2026, 12, 24, 0, 0, 0, 0, loc), "2026-12-24T00:00"},
		{"fraction trimmed", time.Date(2026, 12, 24, 10, 0, 5, 120000000, loc), "2026-12-24T10:00:05.12"},
		{"converted to shanghai", time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC), "2026-12-24T10:00"},
	}
	for _, tc := range cases {
		if got := javaLocalDateTime(tc.t); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestStringHelpers(t *testing.T) {
	if got := javaTrim(" \t 李四 \r\n"); got != "李四" {
		t.Fatalf("javaTrim = %q", got)
	}
	// Java trim 只去 <= U+0020，不去全角空格
	if got := javaTrim("\u3000李四\u3000"); got != "\u3000李四\u3000" {
		t.Fatalf("javaTrim fullwidth = %q", got)
	}
	if !javaIsBlank(" \t\r\n\u3000") {
		t.Fatal("javaIsBlank should treat unicode whitespace as blank")
	}
	if javaIsBlank("\u00A0") {
		t.Fatal("javaIsBlank must not treat NBSP as blank like Character.isWhitespace")
	}
	if javaIsBlank("李四") || javaIsBlank(" a ") {
		t.Fatal("non-blank should not be blank")
	}
	if utf16Len("李四") != 2 || utf16Len("😀") != 2 || utf16Len("a😀") != 3 {
		t.Fatalf("utf16Len mismatch: %d %d %d", utf16Len("李四"), utf16Len("😀"), utf16Len("a😀"))
	}
}

func TestBuildContractNo(t *testing.T) {
	cases := []struct {
		no      string
		version int
		want    string
	}{
		{"RO20261219120000123456", 1, "CT20261219120000123456"},
		{"RO20261219120000123456", 2, "CT20261219120000123456V2"},
		{"ROABC", 3, "CTABCV3"},
		{"XX123", 1, "CTXX123"},
	}
	for _, tc := range cases {
		if got := buildContractNo(tc.no, tc.version); got != tc.want {
			t.Errorf("buildContractNo(%q,%d) = %q want %q", tc.no, tc.version, got, tc.want)
		}
	}
}
