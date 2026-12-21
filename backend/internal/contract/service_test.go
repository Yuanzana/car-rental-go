package contract

import (
	"bytes"
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/timex"
)

type fakeRepo struct {
	calls     []string
	orders    map[string]*OrderSnapshot
	contracts map[int64]*Contract
	nextID    int64

	lockErr      error
	findOrderErr error
	findErr      error
	historyErr   error
	maxErr       error
	insertErr    error
	voidErr      error
	signErr      error
	evidenceErr  error
	updateErr    error
	signRows     *int64
	signCalls    int
}

func newFakeRepo(orders ...*OrderSnapshot) *fakeRepo {
	r := &fakeRepo{
		orders:    make(map[string]*OrderSnapshot),
		contracts: make(map[int64]*Contract),
		nextID:    100,
	}
	for _, o := range orders {
		cp := *o
		r.orders[o.OrderNo] = &cp
	}
	return r
}

func cloneContract(c *Contract) *Contract {
	if c == nil {
		return nil
	}
	cp := *c
	return &cp
}

func (r *fakeRepo) LockOrderByNo(_ context.Context, _ *sqlx.Tx, orderNo string) (*OrderSnapshot, error) {
	r.calls = append(r.calls, "lockOrder")
	if r.lockErr != nil {
		return nil, r.lockErr
	}
	if r.findOrderErr != nil {
		return nil, r.findOrderErr
	}
	o := r.orders[orderNo]
	if o == nil {
		return nil, nil
	}
	cp := *o
	return &cp, nil
}

func (r *fakeRepo) FindOrderByNo(_ context.Context, _ *sqlx.Tx, orderNo string) (*OrderSnapshot, error) {
	r.calls = append(r.calls, "findOrder")
	if r.findOrderErr != nil {
		return nil, r.findOrderErr
	}
	o := r.orders[orderNo]
	if o == nil {
		return nil, nil
	}
	cp := *o
	return &cp, nil
}

func (r *fakeRepo) FindByOrder(_ context.Context, _ *sqlx.Tx, orderID int64) (*Contract, error) {
	r.calls = append(r.calls, "findByOrder")
	if r.findErr != nil {
		return nil, r.findErr
	}
	var latest *Contract
	for _, c := range r.contracts {
		if c.OrderID != orderID {
			continue
		}
		if latest == nil || c.ID > latest.ID {
			latest = c
		}
	}
	return cloneContract(latest), nil
}

func (r *fakeRepo) HistoryByOrder(_ context.Context, _ *sqlx.Tx, orderID int64) ([]Contract, error) {
	r.calls = append(r.calls, "history")
	if r.historyErr != nil {
		return nil, r.historyErr
	}
	var list []Contract
	for _, c := range r.contracts {
		if c.OrderID == orderID {
			list = append(list, *cloneContract(c))
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].VersionNo != list[j].VersionNo {
			return list[i].VersionNo > list[j].VersionNo
		}
		return list[i].ID > list[j].ID
	})
	if list == nil {
		list = []Contract{}
	}
	return list, nil
}

func (r *fakeRepo) MaxVersion(_ context.Context, _ *sqlx.Tx, orderID int64) (int, error) {
	r.calls = append(r.calls, "maxVersion")
	if r.maxErr != nil {
		return 0, r.maxErr
	}
	max := 0
	for _, c := range r.contracts {
		if c.OrderID == orderID && c.VersionNo > max {
			max = c.VersionNo
		}
	}
	return max, nil
}

func (r *fakeRepo) Insert(_ context.Context, _ *sqlx.Tx, contractNo string, orderID, userID int64, content string, versionNo int) error {
	r.calls = append(r.calls, "insert")
	if r.insertErr != nil {
		return r.insertErr
	}
	id := r.nextID
	r.nextID++
	ct := time.Date(2026, 12, 19, 20, 16, 1, 0, shanghaiLoc)
	r.contracts[id] = &Contract{
		ID: id, ContractNo: contractNo, OrderID: orderID, UserID: userID, Content: &content,
		Status: StatusUnsigned, VersionNo: versionNo, CreateTime: timex.LocalDateTime(ct),
	}
	return nil
}

func (r *fakeRepo) VoidByOrder(_ context.Context, _ *sqlx.Tx, orderID int64, reason string, voidTime time.Time) (int64, error) {
	r.calls = append(r.calls, "void")
	if r.voidErr != nil {
		return 0, r.voidErr
	}
	var rows int64
	for _, c := range r.contracts {
		if c.OrderID != orderID || (c.Status != StatusUnsigned && c.Status != StatusSigned) {
			continue
		}
		c.Status = StatusVoided
		c.VoidReason = strPtr(reason)
		vt := timex.LocalDateTime(voidTime)
		c.VoidTime = &vt
		rows++
	}
	return rows, nil
}

func (r *fakeRepo) Sign(_ context.Context, _ *sqlx.Tx, id int64, signName string, signTime time.Time, signIP string) (int64, error) {
	r.calls = append(r.calls, "sign")
	r.signCalls++
	if r.signErr != nil {
		return 0, r.signErr
	}
	if r.signRows != nil {
		return *r.signRows, nil
	}
	c := r.contracts[id]
	if c == nil || c.Status != StatusUnsigned {
		return 0, nil
	}
	c.SignName = strPtr(signName)
	st := timex.LocalDateTime(signTime.Truncate(time.Second))
	c.SignTime = &st
	c.SignIP = strPtr(signIP)
	c.Status = StatusSigned
	return 1, nil
}

func (r *fakeRepo) SignEvidence(_ context.Context, _ *sqlx.Tx, id int64, signDigest, signCertSN string) error {
	r.calls = append(r.calls, "evidence")
	if r.evidenceErr != nil {
		return r.evidenceErr
	}
	if c := r.contracts[id]; c != nil && c.Status == StatusSigned {
		c.SignDigest = strPtr(signDigest)
		c.SignCertSN = strPtr(signCertSN)
	}
	return nil
}

func (r *fakeRepo) UpdateFile(_ context.Context, _ *sqlx.Tx, id int64, fileURL, fileSHA256 string) error {
	r.calls = append(r.calls, "updateFile")
	if r.updateErr != nil {
		return r.updateErr
	}
	if c := r.contracts[id]; c != nil {
		c.FileURL = strPtr(fileURL)
		c.FileSHA256 = strPtr(fileSHA256)
	}
	return nil
}

type fakeBlob struct {
	data      map[string][]byte
	saveErr   error
	loadErr   error
	saveCalls int
	loadCalls int
}

func newFakeBlob() *fakeBlob {
	return &fakeBlob{data: make(map[string][]byte)}
}

func (b *fakeBlob) Save(_ context.Context, objectKey string, content []byte) error {
	b.saveCalls++
	if b.saveErr != nil {
		return b.saveErr
	}
	b.data[objectKey] = append([]byte(nil), content...)
	return nil
}

func (b *fakeBlob) Load(_ context.Context, objectKey string) ([]byte, error) {
	b.loadCalls++
	if b.loadErr != nil {
		return nil, b.loadErr
	}
	data, ok := b.data[objectKey]
	if !ok {
		return nil, httpx.Biz("文件不存在或已损坏")
	}
	return append([]byte(nil), data...), nil
}

func (b *fakeBlob) DeleteQuietly(_ context.Context, _ string)      {}
func (b *fakeBlob) DeleteStrict(_ context.Context, _ string) error { return nil }

func fixedTestNow() time.Time {
	return time.Date(2026, 12, 19, 20, 20, 5, 0, shanghaiLoc)
}

func newUnitService(repo RepoStore, blob *fakeBlob) *Service {
	s := NewService(repo, blob, nil)
	s.now = fixedTestNow
	return s
}

func TestCurrent_GeneratesArchivesAndIsIdempotent(t *testing.T) {
	order := fixtureOrder()
	order.Status = orderStatusPendingPickup
	repo := newFakeRepo(order)
	blob := newFakeBlob()
	svc := newUnitService(repo, blob)
	ctx := context.Background()

	c, err := svc.Current(ctx, 3, order.OrderNo)
	if err != nil {
		t.Fatalf("Current: %v", err)
	}
	if c.ID != 100 || c.VersionNo != 1 || c.Status != StatusUnsigned ||
		c.ContractNo != "CT20261219120000123456" || c.OrderID != 9001 || c.UserID != 3 {
		t.Fatalf("contract = %+v", c)
	}
	if c.Content == nil || *c.Content != buildContract(order, c.ContractNo, 1) {
		t.Fatalf("content mismatch: %q", *c.Content)
	}
	wantURL := "/api/orders/" + order.OrderNo + "/contracts/100/file"
	if c.FileURL == nil || *c.FileURL != wantURL {
		t.Fatalf("fileUrl = %v, want %s", c.FileURL, wantURL)
	}
	key := "contracts/" + order.OrderNo + "/v1-100.pdf"
	data := blob.data[key]
	if len(data) == 0 {
		t.Fatalf("archive file not saved at %s; keys=%v", key, blob.data)
	}
	if c.FileSHA256 == nil || *c.FileSHA256 != sha256Hex(data) {
		t.Fatalf("fileSha256 = %v, want %s", c.FileSHA256, sha256Hex(data))
	}
	if blob.saveCalls != 1 {
		t.Fatalf("saveCalls = %d", blob.saveCalls)
	}

	// 第二次访问：已生成且已归档 → 只读返回，不再写文件
	svc.now = func() time.Time { return fixedTestNow().Add(time.Hour) }
	c2, err := svc.Current(ctx, 3, order.OrderNo)
	if err != nil {
		t.Fatalf("Current second: %v", err)
	}
	if c2.ID != c.ID || *c2.FileSHA256 != *c.FileSHA256 || blob.saveCalls != 1 {
		t.Fatalf("second call not idempotent: %+v saveCalls=%d", c2, blob.saveCalls)
	}

	// 非本人 / 不存在 → 订单不存在
	if _, err := svc.Current(ctx, 4, order.OrderNo); err == nil || err.Error() != "订单不存在" {
		t.Fatalf("other user error = %v", err)
	}
	if _, err := svc.Current(ctx, 3, "RO-NOPE"); err == nil || err.Error() != "订单不存在" {
		t.Fatalf("missing order error = %v", err)
	}
}

func TestCurrent_VersionChainAfterVoid(t *testing.T) {
	order := fixtureOrder()
	order.Status = orderStatusPendingPickup
	repo := newFakeRepo(order)
	blob := newFakeBlob()
	svc := newUnitService(repo, blob)
	ctx := context.Background()

	first, err := svc.Current(ctx, 3, order.OrderNo)
	if err != nil {
		t.Fatal(err)
	}
	oldKey := "contracts/" + order.OrderNo + "/v1-100.pdf"
	oldBytes := append([]byte(nil), blob.data[oldKey]...)

	voidTime := time.Date(2026, 12, 19, 20, 39, 50, 500000000, shanghaiLoc)
	if err := svc.VoidByOrder(ctx, nil, order.ID, "订单改期，租期或金额变更，原合同失效", voidTime); err != nil {
		t.Fatalf("VoidByOrder: %v", err)
	}
	row := repo.contracts[first.ID]
	if row.Status != StatusVoided || row.VoidReason == nil || *row.VoidReason != "订单改期，租期或金额变更，原合同失效" {
		t.Fatalf("voided row = %+v", row)
	}
	if row.VoidTime == nil || row.VoidTime.String() != "2026-12-19T20:39:50" {
		t.Fatalf("voidTime = %v", row.VoidTime)
	}
	// 幂等：再次作废影响 0 行
	rows, err := repo.VoidByOrder(ctx, nil, order.ID, "再一次", voidTime)
	if err != nil || rows != 0 {
		t.Fatalf("second void rows=%d err=%v", rows, err)
	}

	// 订单改期后内容变化
	newStart := time.Date(2026, 12, 25, 10, 0, 0, 0, shanghaiLoc)
	newEnd := time.Date(2026, 12, 27, 10, 0, 0, 0, shanghaiLoc)
	order.StartTime, order.EndTime = newStart, newEnd
	order.RentDays = 2
	repo.orders[order.OrderNo] = order

	second, err := svc.Current(ctx, 3, order.OrderNo)
	if err != nil {
		t.Fatal(err)
	}
	if second.VersionNo != 2 || second.ContractNo != "CT20261219120000123456V2" || second.Status != StatusUnsigned {
		t.Fatalf("second contract = %+v", second)
	}
	if !strings.Contains(*second.Content, "取车时间：2026-12-25T10:00") {
		t.Fatalf("second content not updated: %s", *second.Content)
	}
	// 旧文件保留，新文件另存
	if !bytes.Equal(blob.data[oldKey], oldBytes) {
		t.Fatal("old archived PDF must be preserved")
	}
	newKey := "contracts/" + order.OrderNo + "/v2-101.pdf"
	if len(blob.data[newKey]) == 0 {
		t.Fatalf("new archive missing; keys=%v", blob.data)
	}
	// 历史顺序 version DESC
	history, err := svc.History(ctx, 3, order.OrderNo)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0].VersionNo != 2 || history[1].VersionNo != 1 || history[1].Status != StatusVoided {
		t.Fatalf("history = %+v", history)
	}
}

func TestCurrent_RenderAndSaveErrors(t *testing.T) {
	order := fixtureOrder()
	repo := newFakeRepo(order)
	blob := newFakeBlob()
	svc := newUnitService(repo, blob)
	svc.render = func(*OrderSnapshot, *Contract, time.Time) ([]byte, error) {
		return nil, errors.New("boom")
	}
	if _, err := svc.Current(context.Background(), 3, order.OrderNo); err == nil || err.Error() != "合同 PDF 生成失败：render" {
		t.Fatalf("render err = %v", err)
	}

	repo = newFakeRepo(order)
	blob = newFakeBlob()
	blob.saveErr = errors.New("disk full")
	svc = newUnitService(repo, blob)
	if _, err := svc.Current(context.Background(), 3, order.OrderNo); err == nil || err.Error() != "文件保存失败，请检查存储目录权限" {
		t.Fatalf("save err = %v", err)
	}

	// 存储层 Biz 错误原样返回
	repo = newFakeRepo(order)
	blob = newFakeBlob()
	blob.saveErr = httpx.Biz("非法文件路径")
	svc = newUnitService(repo, blob)
	if _, err := svc.Current(context.Background(), 3, order.OrderNo); err == nil || err.Error() != "非法文件路径" {
		t.Fatalf("biz save err = %v", err)
	}
}

func TestHistory_NoLazyGeneration(t *testing.T) {
	order := fixtureOrder()
	repo := newFakeRepo(order)
	blob := newFakeBlob()
	svc := newUnitService(repo, blob)
	ctx := context.Background()

	items, err := svc.History(ctx, 3, order.OrderNo)
	if err != nil || items == nil || len(items) != 0 {
		t.Fatalf("history = %v err=%v", items, err)
	}
	if len(repo.contracts) != 0 || blob.saveCalls != 0 {
		t.Fatalf("history must be read-only: contracts=%d saves=%d", len(repo.contracts), blob.saveCalls)
	}
	if _, err := svc.History(ctx, 4, order.OrderNo); err == nil || err.Error() != "订单不存在" {
		t.Fatalf("other user = %v", err)
	}
	// 管理端不校验归属
	adminItems, err := svc.AdminHistory(ctx, order.OrderNo)
	if err != nil || len(adminItems) != 0 {
		t.Fatalf("admin history = %v err=%v", adminItems, err)
	}
	if _, err := svc.AdminHistory(ctx, "RO-NOPE"); err == nil || err.Error() != "订单不存在" {
		t.Fatalf("admin missing = %v", err)
	}
}

func TestFile_ErrorsAndSuccess(t *testing.T) {
	order := fixtureOrder()
	repo := newFakeRepo(order)
	blob := newFakeBlob()
	svc := newUnitService(repo, blob)
	ctx := context.Background()

	// 没有合同 → 合同不存在
	if _, err := svc.File(ctx, 3, order.OrderNo, 999); err == nil || err.Error() != "合同不存在" {
		t.Fatalf("no contract = %v", err)
	}
	// 手工插入未归档合同
	content := "x"
	repo.contracts[50] = &Contract{ID: 50, ContractNo: "CTX", OrderID: order.ID, UserID: 3, Content: &content,
		Status: 0, VersionNo: 1, CreateTime: timex.LocalDateTime(fixedTestNow())}
	if _, err := svc.File(ctx, 3, order.OrderNo, 50); err == nil || err.Error() != "合同尚未生成归档文件" {
		t.Fatalf("unarchived = %v", err)
	}
	// 访问当前合同会为已有的未归档版本补归档（不新建版本）
	current, err := svc.Current(ctx, 3, order.OrderNo)
	if err != nil {
		t.Fatal(err)
	}
	if current.ID != 50 || current.VersionNo != 1 || current.FileURL == nil {
		t.Fatalf("Current should archive existing unarchived contract: %+v", current)
	}
	if _, err := svc.File(ctx, 3, order.OrderNo, 50); err != nil {
		t.Fatalf("File after archive: %v", err)
	}
	// 别订单的合同 id → 合同不存在
	other := fixtureOrder()
	other.ID = 9002
	other.OrderNo = "RO_OTHER"
	repo.orders[other.OrderNo] = other
	repo.contracts[60] = &Contract{ID: 60, ContractNo: "CTO", OrderID: other.ID, UserID: 3, Content: &content,
		Status: 0, VersionNo: 1, FileURL: strPtr("/u"), FileSHA256: strPtr("sha"), CreateTime: timex.LocalDateTime(fixedTestNow())}
	if _, err := svc.File(ctx, 3, order.OrderNo, 60); err == nil || err.Error() != "合同不存在" {
		t.Fatalf("foreign contract = %v", err)
	}

	file, err := svc.File(ctx, 3, order.OrderNo, 50)
	if err != nil {
		t.Fatalf("File: %v", err)
	}
	wantName := "汽车租赁合同-CTX.pdf"
	if file.FileName != wantName || !bytes.HasPrefix(file.Bytes, []byte("%PDF-1.4")) {
		t.Fatalf("file = name=%q len=%d", file.FileName, len(file.Bytes))
	}
	// 管理端可下载且不校验归属
	af, err := svc.AdminFile(ctx, order.OrderNo, 50)
	if err != nil || af.FileName != wantName {
		t.Fatalf("AdminFile = %+v err=%v", af, err)
	}
	// 非本人
	if _, err := svc.File(ctx, 4, order.OrderNo, 50); err == nil || err.Error() != "订单不存在" {
		t.Fatalf("other user = %v", err)
	}
	if _, err := svc.File(ctx, 3, "RO-NOPE", 50); err == nil || err.Error() != "订单不存在" {
		t.Fatalf("missing order = %v", err)
	}
	// 存储读不到文件
	delete(blob.data, "contracts/"+order.OrderNo+"/v1-50.pdf")
	if _, err := svc.File(ctx, 3, order.OrderNo, 50); err == nil || err.Error() != "文件不存在或已损坏" {
		t.Fatalf("missing blob = %v", err)
	}
	blob.loadErr = errors.New("io")
	if _, err := svc.File(ctx, 3, order.OrderNo, 50); err == nil || err.Error() != "文件不存在或已损坏" {
		t.Fatalf("generic load err = %v", err)
	}
}

func TestVerify_ValidTamperedAndLazy(t *testing.T) {
	order := fixtureOrder()
	repo := newFakeRepo(order)
	blob := newFakeBlob()
	svc := newUnitService(repo, blob)
	ctx := context.Background()

	// 无合同时校验也会惰性生成并归档
	res, err := svc.Verify(ctx, 3, order.OrderNo)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !res.Valid || res.Algorithm != "SHA-256" || res.RecordedSHA256 == nil ||
		res.FileSHA256 != *res.RecordedSHA256 || res.VersionNo != 1 || res.Status != 0 ||
		res.SignDigest != nil || res.SignCertSN != nil {
		t.Fatalf("verify result = %+v", res)
	}
	key := "contracts/" + order.OrderNo + "/v1-100.pdf"
	if _, err := svc.Current(ctx, 3, order.OrderNo); err != nil {
		t.Fatal(err)
	}
	// 篡改文件
	blob.data[key] = append(blob.data[key], []byte("tampered")...)
	res, err = svc.Verify(ctx, 3, order.OrderNo)
	if err != nil {
		t.Fatalf("Verify tampered: %v", err)
	}
	if res.Valid || res.FileSHA256 == *res.RecordedSHA256 {
		t.Fatalf("tampered verify = %+v", res)
	}
	if _, err := svc.Verify(ctx, 4, order.OrderNo); err == nil || err.Error() != "订单不存在" {
		t.Fatalf("other user = %v", err)
	}
	// 存储缺失
	delete(blob.data, key)
	if _, err := svc.Verify(ctx, 3, order.OrderNo); err == nil || err.Error() != "文件不存在或已损坏" {
		t.Fatalf("missing blob = %v", err)
	}
}

func TestSign_SuccessAndDigest(t *testing.T) {
	order := fixtureOrder()
	order.Status = orderStatusPendingPickup
	repo := newFakeRepo(order)
	blob := newFakeBlob()
	svc := newUnitService(repo, blob)
	ctx := context.Background()

	// 20:20:05 固定时钟
	c, err := svc.Sign(ctx, 3, order.OrderNo, "  李四  ", "203.0.113.7")
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if c.Status != StatusSigned || c.SignName == nil || *c.SignName != "李四" {
		t.Fatalf("signed contract = %+v", c)
	}
	if c.SignTime == nil || c.SignTime.String() != "2026-12-19T20:20:05" {
		t.Fatalf("signTime = %v", c.SignTime)
	}
	if c.SignIP == nil || *c.SignIP != "203.0.113.7" {
		t.Fatalf("signIp = %v", c.SignIP)
	}
	content := *c.Content
	wantDigest := signDigest(c.ContractNo, c.VersionNo, order.ID, content, "李四", time.Time(*c.SignTime), "203.0.113.7")
	if c.SignDigest == nil || *c.SignDigest != wantDigest {
		t.Fatalf("signDigest = %v, want %s", c.SignDigest, wantDigest)
	}
	if c.SignCertSN == nil || *c.SignCertSN != "CERT-69EF6090EF1CC653ADBF93F5" {
		t.Fatalf("signCertSn = %v", c.SignCertSN)
	}
	key := "contracts/" + order.OrderNo + "/v1-100.pdf"
	if blob.saveCalls != 2 {
		t.Fatalf("expected unsigned archive then signed re-archive, saveCalls=%d", blob.saveCalls)
	}
	if c.FileSHA256 == nil || *c.FileSHA256 != sha256Hex(blob.data[key]) {
		t.Fatalf("fileSha256 mismatch after re-archive")
	}
	// 签署后的 PDF 应包含签署信息
	extracted := extractPDF(t, blob.data[key])
	assertContainsAll(t, extracted.text, []string{"当前状态：已签署（电子签名存证）", "签署人：李四", "签署终端 IP：203.0.113.7"})
	// 重复签署
	if _, err := svc.Sign(ctx, 3, order.OrderNo, "李四", "203.0.113.7"); err == nil || err.Error() != "合同已签署，请勿重复提交" {
		t.Fatalf("repeat sign err = %v", err)
	}
}

func TestSign_SecondsZeroDigestUsesJavaFormat(t *testing.T) {
	order := fixtureOrder()
	order.Status = 20
	repo := newFakeRepo(order)
	blob := newFakeBlob()
	svc := newUnitService(repo, blob)
	svc.now = func() time.Time { return time.Date(2026, 12, 19, 20, 20, 0, 0, shanghaiLoc) }
	c, err := svc.Sign(context.Background(), 3, order.OrderNo, "李四", "203.0.113.7")
	if err != nil {
		t.Fatal(err)
	}
	content := *c.Content
	want := signDigestRaw(c.ContractNo, 1, order.ID, content, "李四", "2026-12-19T20:20", "203.0.113.7")
	if c.SignDigest == nil || *c.SignDigest != want {
		t.Fatalf("digest = %v want %s", c.SignDigest, want)
	}
}

func TestSign_ValidationAndStatusErrors(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		signName string
		status   int
		existing func(*fakeRepo, *OrderSnapshot)
		wantErr  string
	}{
		{"empty", "", 20, nil, "签署人姓名不能为空"},
		{"blank", "   ", 20, nil, "签署人姓名不能为空"},
		{"too long after trim", strings.Repeat("名", 51), 20, nil, "签署人姓名过长"},
		{"order status 40", "李四", 40, nil, "当前状态不可签署合同"},
		{"order status 50", "李四", 50, nil, "当前状态不可签署合同"},
		{"contract already signed", "李四", 20, func(r *fakeRepo, o *OrderSnapshot) {
			r.contracts[100] = &Contract{ID: 100, ContractNo: "CTX", OrderID: o.ID, UserID: 3, Status: StatusSigned,
				VersionNo: 1, FileURL: strPtr("/u"), FileSHA256: strPtr("sha"), CreateTime: timex.LocalDateTime(fixedTestNow())}
		}, "合同已签署，请勿重复提交"},
		{"contract weird status", "李四", 20, func(r *fakeRepo, o *OrderSnapshot) {
			r.contracts[100] = &Contract{ID: 100, ContractNo: "CTX", OrderID: o.ID, UserID: 3, Status: 9,
				VersionNo: 1, FileURL: strPtr("/u"), FileSHA256: strPtr("sha"), CreateTime: timex.LocalDateTime(fixedTestNow())}
		}, "合同当前不可签署，请刷新后重试"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			order := fixtureOrder()
			order.Status = tc.status
			repo := newFakeRepo(order)
			if tc.existing != nil {
				tc.existing(repo, order)
			}
			blob := newFakeBlob()
			svc := newUnitService(repo, blob)
			_, err := svc.Sign(ctx, 3, order.OrderNo, tc.signName, "ip")
			if err == nil || err.Error() != tc.wantErr {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
			if tc.status == 40 || tc.status == 50 {
				if len(repo.contracts) != 0 {
					t.Fatalf("ineligible order must not generate contract: %v", repo.calls)
				}
			}
		})
	}

	// 订单不存在 / 非本人
	order := fixtureOrder()
	order.Status = 20
	repo := newFakeRepo(order)
	svc := newUnitService(repo, newFakeBlob())
	if _, err := svc.Sign(ctx, 4, order.OrderNo, "李四", "ip"); err == nil || err.Error() != "订单不存在" {
		t.Fatalf("other user err = %v", err)
	}
	if _, err := svc.Sign(ctx, 3, "RO-NOPE", "李四", "ip"); err == nil || err.Error() != "订单不存在" {
		t.Fatalf("missing order err = %v", err)
	}
}

func TestSign_ConditionalUpdateRace(t *testing.T) {
	order := fixtureOrder()
	order.Status = 20
	repo := newFakeRepo(order)
	zero := int64(0)
	repo.signRows = &zero
	svc := newUnitService(repo, newFakeBlob())
	if _, err := svc.Sign(context.Background(), 3, order.OrderNo, "李四", "ip"); err == nil || err.Error() != "合同状态已变更，请刷新后重试" {
		t.Fatalf("race err = %v", err)
	}
}

func TestSign_AllowedOrderStatuses(t *testing.T) {
	for _, st := range []int{10, 20, 30} {
		order := fixtureOrder()
		order.Status = st
		repo := newFakeRepo(order)
		svc := newUnitService(repo, newFakeBlob())
		c, err := svc.Sign(context.Background(), 3, order.OrderNo, "李四", "ip")
		if err != nil || c.Status != StatusSigned {
			t.Fatalf("status %d: c=%+v err=%v", st, c, err)
		}
	}
}

func TestVoidByOrder(t *testing.T) {
	repo := newFakeRepo()
	blob := newFakeBlob()
	svc := newUnitService(repo, blob)
	ctx := context.Background()
	repo.contracts[1] = &Contract{ID: 1, OrderID: 10, Status: 0}
	repo.contracts[2] = &Contract{ID: 2, OrderID: 10, Status: 1}
	repo.contracts[3] = &Contract{ID: 3, OrderID: 10, Status: 2}
	repo.contracts[4] = &Contract{ID: 4, OrderID: 11, Status: 0}
	voidAt := time.Date(2026, 12, 19, 21, 0, 0, 999000000, shanghaiLoc)
	if err := svc.VoidByOrder(ctx, nil, 10, "订单取消，合同失效", voidAt); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{1, 2} {
		c := repo.contracts[id]
		if c.Status != 2 || c.VoidReason == nil || *c.VoidReason != "订单取消，合同失效" ||
			c.VoidTime == nil || c.VoidTime.String() != "2026-12-19T21:00:00" {
			t.Fatalf("contract %d = %+v", id, c)
		}
	}
	if repo.contracts[4].Status != 0 {
		t.Fatal("other order contract must not be voided")
	}
	// 再作废一次幂等
	if err := svc.VoidByOrder(ctx, nil, 10, "again", voidAt); err != nil {
		t.Fatal(err)
	}
}

func TestBlobDefaultFromEnv(t *testing.T) {
	t.Setenv("STORAGE_LOCAL_DIR", t.TempDir())
	order := fixtureOrder()
	repo := newFakeRepo(order)
	svc := NewService(repo, nil, nil)
	svc.now = fixedTestNow
	c, err := svc.Current(context.Background(), 3, order.OrderNo)
	if err != nil {
		t.Fatalf("Current with default blob: %v", err)
	}
	if c.FileURL == nil || c.FileSHA256 == nil {
		t.Fatalf("not archived: %+v", c)
	}
	// 读取回同一文件（走懒初始化的同一个 LocalBlob）
	file, err := svc.File(context.Background(), 3, order.OrderNo, c.ID)
	if err != nil || len(file.Bytes) == 0 {
		t.Fatalf("File after default blob: %v", err)
	}
}
