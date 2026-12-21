package admin

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"

	"car-rental-go/backend/internal/aigw"
	"car-rental-go/backend/internal/order"
	platformauth "car-rental-go/backend/internal/platform/auth"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
)

// OrderRefunder 是管理端退款依赖的订单能力；*order.Service 实现它。
type OrderRefunder interface {
	AdminRefund(ctx context.Context, orderNo, reason string) (*order.OrderDetail, error)
}

type Service struct {
	repo           *Repo
	db             *sqlx.DB
	blob           store.BlobStore
	rdb            redis.UniversalClient
	orders         OrderRefunder
	ai             *aigw.Client
	kbFileMaxBytes int64
	localKBMu      sync.Mutex
	now            func() time.Time
}

func NewService(db *sqlx.DB, blob store.BlobStore, rdb redis.UniversalClient, orders OrderRefunder,
	ai *aigw.Client, kbFileMaxBytes int64) *Service {
	if kbFileMaxBytes <= 0 {
		kbFileMaxBytes = 8 << 20
	}
	return &Service{
		repo:           NewRepo(db),
		db:             db,
		blob:           blob,
		rdb:            rdb,
		orders:         orders,
		ai:             ai,
		kbFileMaxBytes: kbFileMaxBytes,
		now:            time.Now,
	}
}

const (
	defaultPasswordChars = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789"
	msgKBProcessing      = "文档正在处理中，请稍后再试"
	msgKBDocNotFound     = "文档不存在"
	msgKBEndBeforeStart  = "生效期的结束日期不能早于开始日期"
	msgKBUnsupportedType = "不支持的文件类型，仅支持 PDF、Word（.docx）、Markdown、纯文本"
	msgKBFileTooLarge    = "文件不能超过 8MB"
	msgKBFileUTF8        = "文本文件必须是 UTF-8 编码"
	msgKBContentEmpty    = "文档内容不能为空"
	msgKBContentTooLong  = "文档内容不能超过 200000 个字符"
	msgKBTitleEmpty      = "文档标题不能为空"
	msgKBTitleTooLong    = "文档标题不能超过 150 个字符"
	msgKBCategoryTooLong = "文档分类不能超过 50 个字符"
	msgKBVersionTooLong  = "文档版本不能超过 20 个字符"
	msgKBFormatInvalid   = "文档格式不合法"
	msgKBBadDate         = "日期格式不正确，应为 yyyy-MM-dd"
	kbSyncLockKey        = "kb:sync-lock"
)

// ---------------- 看板 ----------------

func (s *Service) Overview(ctx context.Context) (*Overview, error) {
	return s.repo.overview(ctx)
}

func (s *Service) Trend(ctx context.Context, days int) ([]TrendPoint, error) {
	if days < 1 {
		days = 1
	}
	if days > 90 {
		days = 90
	}
	return s.repo.trend(ctx, days)
}

func (s *Service) Category(ctx context.Context) ([]CategoryPoint, error) {
	return s.repo.category(ctx)
}

func (s *Service) City(ctx context.Context) ([]CityPoint, error) {
	return s.repo.city(ctx)
}

func (s *Service) AiDashboard(ctx context.Context) (*AiDashboard, error) {
	summary, err := s.repo.aiSummary(ctx)
	if err != nil {
		return nil, err
	}
	tools, err := s.repo.aiToolStats(ctx)
	if err != nil {
		return nil, err
	}
	return &AiDashboard{Summary: summary, Tools: tools}, nil
}

// ---------------- 车商 / 车辆 / 订单 / 用户 ----------------

func clampPage(page, size, maxSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 1
	}
	if size > maxSize {
		size = maxSize
	}
	return page, size
}

func (s *Service) Merchants(ctx context.Context, page, size int, auditStatus *int) (*httpx.PageResult[MerchantItem], error) {
	page, size = clampPage(page, size, 50)
	records, total, err := s.repo.merchants(ctx, page, size, auditStatus)
	if err != nil {
		return nil, err
	}
	return &httpx.PageResult[MerchantItem]{Records: records, Total: total, Page: int64(page), Size: int64(size)}, nil
}

func (s *Service) AuditMerchant(ctx context.Context, id int64, status *int, remark *string) error {
	if status == nil || (*status != 1 && *status != 2) {
		return httpx.Biz("审核结果只能是 1通过 / 2驳回")
	}
	return store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		uid, err := s.repo.merchantUserID(ctx, tx, id)
		if err != nil {
			return err
		}
		if uid == nil {
			return httpx.Biz("车商不存在")
		}
		if *status == 2 {
			n, err := s.repo.countActiveOrders(ctx, tx, id)
			if err != nil {
				return err
			}
			if n > 0 {
				return httpx.Biz("该车商名下仍有进行中的订单，请先在「订单监管」处理完毕再驳回")
			}
		}
		if err := s.repo.updateMerchantAudit(ctx, tx, id, *status, remark); err != nil {
			return err
		}
		if *status == 1 {
			return s.repo.promoteToMerchant(ctx, tx, *uid)
		}
		if err := s.repo.demoteToCustomer(ctx, tx, *uid); err != nil {
			return err
		}
		return s.repo.offlineCarsOfMerchant(ctx, tx, id)
	})
}

func (s *Service) Cars(ctx context.Context, page, size int, auditStatus *int, keyword string) (*httpx.PageResult[CarItem], error) {
	page, size = clampPage(page, size, 50)
	records, total, err := s.repo.cars(ctx, page, size, auditStatus, keyword)
	if err != nil {
		return nil, err
	}
	return &httpx.PageResult[CarItem]{Records: records, Total: total, Page: int64(page), Size: int64(size)}, nil
}

func (s *Service) AuditCar(ctx context.Context, id int64, status *int, remark *string) error {
	if status == nil || (*status != 1 && *status != 2) {
		return httpx.Biz("审核结果只能是 1通过 / 2驳回")
	}
	carStatus := 0
	if *status == 1 {
		carStatus = 1
	}
	rows, err := s.repo.auditCar(ctx, id, *status, remark, carStatus)
	if err != nil {
		return err
	}
	if rows == 0 {
		return httpx.Biz("车辆不存在")
	}
	return nil
}

func (s *Service) Orders(ctx context.Context, page, size int, status *int, keyword string) (*httpx.PageResult[OrderItem], error) {
	page, size = clampPage(page, size, 50)
	records, total, err := s.repo.orders(ctx, page, size, status, keyword)
	if err != nil {
		return nil, err
	}
	return &httpx.PageResult[OrderItem]{Records: records, Total: total, Page: int64(page), Size: int64(size)}, nil
}

func (s *Service) Refund(ctx context.Context, orderNo string, reason *string) (*order.OrderDetail, error) {
	r := ""
	if reason != nil {
		r = *reason
	}
	return s.orders.AdminRefund(ctx, orderNo, r)
}

func (s *Service) Users(ctx context.Context, page, size int, role, keyword string) (*httpx.PageResult[UserItem], error) {
	page, size = clampPage(page, size, 50)
	records, total, err := s.repo.users(ctx, page, size, role, keyword)
	if err != nil {
		return nil, err
	}
	return &httpx.PageResult[UserItem]{Records: records, Total: total, Page: int64(page), Size: int64(size)}, nil
}

func (s *Service) UpdateUserStatus(ctx context.Context, id int64, status *int) error {
	if status == nil || (*status != 0 && *status != 1) {
		return httpx.Biz("用户状态只能是 0禁用 / 1正常")
	}
	rows, err := s.repo.updateUserStatus(ctx, id, *status)
	if err != nil {
		return err
	}
	if rows == 0 {
		return httpx.Biz("用户不存在或管理员账号不可禁用")
	}
	return nil
}

func (s *Service) ResetPassword(ctx context.Context, id int64, password *string) (*PasswordResult, error) {
	generated := password == nil || javaBlank(*password)
	raw := ""
	if generated {
		raw = randomPassword(10)
	} else {
		raw = *password
	}
	if utf16Len(raw) < 6 {
		return nil, httpx.Biz("密码至少 6 位")
	}
	if utf16Len(raw) > 32 {
		return nil, httpx.Biz("密码长度不能超过 32 位")
	}
	if platformauth.ExceedsBcryptLimit(raw) {
		return nil, httpx.Biz(platformauth.MsgBcryptTooLong)
	}
	hash, err := platformauth.HashPassword(raw)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.resetPassword(ctx, id, hash)
	if err != nil {
		return nil, err
	}
	if rows == 0 {
		return nil, httpx.Biz("用户不存在或管理员账号不可重置")
	}
	return &PasswordResult{Password: raw, Generated: generated}, nil
}

// ---------------- 配置 / 网点 ----------------

func (s *Service) Configs(ctx context.Context) ([]ConfigItem, error) {
	return s.repo.configs(ctx)
}

func (s *Service) UpdateConfig(ctx context.Context, key, value *string) error {
	if key == nil || javaBlank(*key) {
		return httpx.Biz("配置键不能为空")
	}
	return store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		enc, err := s.repo.configEncrypted(ctx, tx, *key)
		if err != nil {
			return err
		}
		if enc == nil {
			return httpx.Biz("配置项不存在")
		}
		if *enc == 1 {
			return httpx.Biz("敏感配置仅由部署环境变量提供，不支持在管理后台修改")
		}
		rows, err := s.repo.updateConfig(ctx, tx, *key, value)
		if err != nil {
			return err
		}
		if rows == 0 {
			return httpx.Biz("配置项不存在")
		}
		return nil
	})
}

func (s *Service) Stores(ctx context.Context, page, size int) (*httpx.PageResult[StoreItem], error) {
	page, size = clampPage(page, size, 100)
	records, total, err := s.repo.stores(ctx, page, size)
	if err != nil {
		return nil, err
	}
	return &httpx.PageResult[StoreItem]{Records: records, Total: total, Page: int64(page), Size: int64(size)}, nil
}

func (s *Service) CreateStore(ctx context.Context, req *StoreReq) error {
	if req.MerchantID == nil || req.Name == nil || javaBlank(*req.Name) ||
		req.CityCode == nil || javaBlank(*req.CityCode) {
		return httpx.Biz("车商、网点名称与城市不能为空")
	}
	return store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		ok, err := s.repo.merchantExists(ctx, tx, *req.MerchantID)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.Biz("所属车商不存在")
		}
		if req.Status != nil && *req.Status != 0 && *req.Status != 1 {
			return httpx.Biz("网点状态只能是 0停用 / 1营业")
		}
		if req.SupportReturn != nil && *req.SupportReturn != 0 && *req.SupportReturn != 1 {
			return httpx.Biz("异地还车参数不合法")
		}
		openTime := "08:00"
		if req.OpenTime != nil {
			openTime = *req.OpenTime
		}
		closeTime := "20:00"
		if req.CloseTime != nil {
			closeTime = *req.CloseTime
		}
		supportReturn := 1
		if req.SupportReturn != nil {
			supportReturn = *req.SupportReturn
		}
		status := 1
		if req.Status != nil {
			status = *req.Status
		}
		return s.repo.insertStore(ctx, tx, req, openTime, closeTime, supportReturn, status)
	})
}

func (s *Service) UpdateStore(ctx context.Context, id int64, req *StoreReq) error {
	if req.Name == nil || javaBlank(*req.Name) || req.CityCode == nil || javaBlank(*req.CityCode) {
		return httpx.Biz("网点名称与城市不能为空")
	}
	if req.Status != nil && *req.Status != 0 && *req.Status != 1 {
		return httpx.Biz("网点状态只能是 0停用 / 1营业")
	}
	if req.SupportReturn != nil && *req.SupportReturn != 0 && *req.SupportReturn != 1 {
		return httpx.Biz("异地还车参数不合法")
	}
	if req.MerchantID == nil {
		return httpx.Biz("所属车商不能为空")
	}
	return store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		ok, err := s.repo.merchantExists(ctx, tx, *req.MerchantID)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.Biz("所属车商不存在")
		}
		supportReturn := 0
		if req.SupportReturn != nil {
			supportReturn = *req.SupportReturn
		}
		status := 1
		if req.Status != nil {
			status = *req.Status
		}
		rows, err := s.repo.updateStore(ctx, tx, id, req, supportReturn, status)
		if err != nil {
			return err
		}
		if rows == 0 {
			return httpx.Biz("网点不存在")
		}
		return nil
	})
}

// ---------------- 知识库：文档 ----------------

func (s *Service) KBDocs(ctx context.Context, page, size int, stage string) (*httpx.PageResult[KBDocItem], error) {
	page, size = clampPage(page, size, 100)
	records, total, err := s.repo.kbDocs(ctx, page, size, stage)
	if err != nil {
		return nil, err
	}
	return &httpx.PageResult[KBDocItem]{Records: records, Total: total, Page: int64(page), Size: int64(size)}, nil
}

type kbCreateFields struct {
	title         string
	category      *string
	version       string
	format        string
	effectiveFrom *string
	effectiveTo   *string
}

func parseOptionalDate(field string, v *string) (*string, error) {
	if v == nil || javaBlank(*v) {
		return nil, nil
	}
	t := javaTrim(*v)
	if _, err := time.Parse("2006-01-02", t); err != nil {
		return nil, httpx.Biz(msgKBBadDate)
	}
	return &t, nil
}

func validateEffectiveRange(from, to *string) error {
	if from != nil && to != nil && *to <= *from {
		return httpx.Biz(msgKBEndBeforeStart)
	}
	return nil
}

func validateKBTitle(title *string) (string, error) {
	if title == nil || javaBlank(*title) {
		return "", httpx.Biz(msgKBTitleEmpty)
	}
	clean := javaTrim(*title)
	if utf16Len(clean) > 150 {
		return "", httpx.Biz(msgKBTitleTooLong)
	}
	return clean, nil
}

func validateKBCategory(category *string) (*string, error) {
	if category == nil || javaBlank(*category) {
		return nil, nil
	}
	clean := javaTrim(*category)
	if utf16Len(clean) > 50 {
		return nil, httpx.Biz(msgKBCategoryTooLong)
	}
	return &clean, nil
}

func validateKBVersion(version *string) (string, error) {
	if version == nil || javaBlank(*version) {
		return "v1", nil
	}
	v := javaTrim(*version)
	if utf16Len(v) > 20 {
		return "", httpx.Biz(msgKBVersionTooLong)
	}
	return v, nil
}

func (s *Service) CreateKBDoc(ctx context.Context, adminID int64, req *KBDocReq) (*KBDocCreated, error) {
	title, err := validateKBTitle(req.Title)
	if err != nil {
		return nil, err
	}
	category, err := validateKBCategory(req.Category)
	if err != nil {
		return nil, err
	}
	if req.Content == nil || javaBlank(*req.Content) {
		return nil, httpx.Biz(msgKBContentEmpty)
	}
	content := *req.Content
	if utf16Len(content) > 200000 {
		return nil, httpx.Biz(msgKBContentTooLong)
	}
	version, err := validateKBVersion(req.Version)
	if err != nil {
		return nil, err
	}
	format := "text"
	if req.Format != nil && !javaBlank(*req.Format) {
		f := javaTrim(*req.Format)
		if f != "text" && f != "markdown" {
			return nil, httpx.Biz(msgKBFormatInvalid)
		}
		format = f
	}
	from, err := parseOptionalDate("effectiveFrom", req.EffectiveFrom)
	if err != nil {
		return nil, err
	}
	to, err := parseOptionalDate("effectiveTo", req.EffectiveTo)
	if err != nil {
		return nil, err
	}
	if err := validateEffectiveRange(from, to); err != nil {
		return nil, err
	}

	var docID, jobID int64
	err = store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		id, err := s.repo.insertKBDoc(ctx, tx, title, category, &content, version, format, "",
			from, to, adminID)
		if err != nil {
			return err
		}
		docID = id
		rev := int64(0)
		jobID, err = s.repo.enqueueJob(ctx, tx, "INDEX_DOC", &docID, &rev, adminID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &KBDocCreated{DocID: docID, JobID: jobID, Async: true}, nil
}

func (s *Service) UploadKBDoc(ctx context.Context, adminID int64, in *KBUploadInput) (*KBUploadResult, error) {
	if len(in.Content) == 0 {
		return nil, httpx.Biz("请选择要上传的文件")
	}
	if int64(len(in.Content)) > s.kbFileMaxBytes {
		return nil, httpx.Biz(msgKBFileTooLarge)
	}
	fileName := in.FileName
	ext := strings.ToLower(filepath.Ext(fileName))
	var fileType, format string
	switch ext {
	case ".pdf":
		if !bytes.HasPrefix(in.Content, []byte("%PDF-")) {
			return nil, httpx.Biz(msgKBUnsupportedType)
		}
		fileType, format = "PDF", "text"
	case ".docx":
		if len(in.Content) < 4 || !bytes.HasPrefix(in.Content, []byte("PK\x03\x04")) {
			return nil, httpx.Biz(msgKBUnsupportedType)
		}
		fileType, format = "DOCX", "text"
	case ".md":
		if !utf8.Valid(in.Content) {
			return nil, httpx.Biz(msgKBFileUTF8)
		}
		fileType, format = "MD", "markdown"
	case ".txt":
		if !utf8.Valid(in.Content) {
			return nil, httpx.Biz(msgKBFileUTF8)
		}
		fileType, format = "TXT", "text"
	default:
		return nil, httpx.Biz(msgKBUnsupportedType)
	}

	var title string
	var err error
	if in.Title != nil && !javaBlank(*in.Title) {
		title, err = validateKBTitle(in.Title)
	} else {
		base := strings.TrimSuffix(fileName, filepath.Ext(fileName))
		title, err = validateKBTitle(&base)
	}
	if err != nil {
		return nil, err
	}
	category, err := validateKBCategory(in.Category)
	if err != nil {
		return nil, err
	}
	version, err := validateKBVersion(in.Version)
	if err != nil {
		return nil, err
	}
	from, err := parseOptionalDate("effectiveFrom", in.EffectiveFrom)
	if err != nil {
		return nil, err
	}
	to, err := parseOptionalDate("effectiveTo", in.EffectiveTo)
	if err != nil {
		return nil, err
	}
	if err := validateEffectiveRange(from, to); err != nil {
		return nil, err
	}

	uuidPart, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	var docID, jobID int64
	savedKey := ""
	err = store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		id, err := s.repo.insertKBDoc(ctx, tx, title, category, nil, version, format, fileType,
			from, to, adminID)
		if err != nil {
			return err
		}
		docID = id
		key := fmt.Sprintf("kb/%d/%s%s", docID, uuidPart, ext)
		if err := s.blob.Save(ctx, key, in.Content); err != nil {
			return err
		}
		savedKey = key
		if err := s.repo.updateKBDocFile(ctx, tx, docID, key, fileName, fileType); err != nil {
			return err
		}
		rev := int64(0)
		jobID, err = s.repo.enqueueJob(ctx, tx, "INDEX_DOC", &docID, &rev, adminID)
		return err
	})
	if err != nil {
		if savedKey != "" {
			s.blob.DeleteQuietly(ctx, savedKey)
		}
		return nil, err
	}
	return &KBUploadResult{DocID: docID, JobID: jobID, FileName: fileName, FileType: fileType, Async: true}, nil
}

func isProcessingStage(stage string) bool {
	return stage == "PARSING" || stage == "CHUNKING" || stage == "EMBEDDING"
}

func docHasFile(doc *kbDocRow) bool {
	return (doc.FileURL != nil && strings.TrimSpace(*doc.FileURL) != "") ||
		(doc.FileType != nil && strings.TrimSpace(*doc.FileType) != "" &&
			!strings.EqualFold(strings.TrimSpace(*doc.FileType), "TEXT"))
}

func datePtrText(t *time.Time) *string {
	if t == nil {
		return nil
	}
	v := t.Format("2006-01-02")
	return &v
}

func (s *Service) UpdateKBDoc(ctx context.Context, adminID, docID int64, req *KBDocUpdateReq) (*KBDocUpdated, error) {
	var jobID *int64
	err := store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		doc, err := s.repo.findKBDoc(ctx, tx, docID, true)
		if err != nil {
			return err
		}
		if doc == nil {
			return httpx.Biz(msgKBDocNotFound)
		}
		if req.Content != nil && docHasFile(doc) {
			return httpx.Biz("文件类文档不能直接修改正文，请重新上传")
		}
		if isProcessingStage(doc.Stage) {
			return httpx.Biz(msgKBProcessing)
		}
		title := doc.Title
		if req.Title != nil {
			title, err = validateKBTitle(req.Title)
			if err != nil {
				return err
			}
		}
		category := doc.Category
		if req.Category != nil {
			category, err = validateKBCategory(req.Category)
			if err != nil {
				return err
			}
		}
		version := "v1"
		if doc.Version != nil && !javaBlank(*doc.Version) {
			version = *doc.Version
		}
		if req.Version != nil && !javaBlank(*req.Version) {
			v := javaTrim(*req.Version)
			if utf16Len(v) > 20 {
				return httpx.Biz(msgKBVersionTooLong)
			}
			version = v
		}
		from := datePtrText(doc.EffectiveFrom)
		to := datePtrText(doc.EffectiveTo)
		if req.EffectiveFrom != nil {
			from, err = parseOptionalDate("effectiveFrom", req.EffectiveFrom)
			if err != nil {
				return err
			}
		}
		if req.EffectiveTo != nil {
			to, err = parseOptionalDate("effectiveTo", req.EffectiveTo)
			if err != nil {
				return err
			}
		}
		if err := validateEffectiveRange(from, to); err != nil {
			return err
		}
		if err := s.repo.updateKBDocMeta(ctx, tx, docID, title, category, version, from, to); err != nil {
			return err
		}
		if req.Content != nil {
			content := *req.Content
			if javaBlank(content) {
				return httpx.Biz(msgKBContentEmpty)
			}
			if utf16Len(content) > 200000 {
				return httpx.Biz(msgKBContentTooLong)
			}
			if err := s.repo.updateKBDocContentReset(ctx, tx, docID, content); err != nil {
				return err
			}
			newRev := doc.Revision + 1
			id, err := s.repo.enqueueJob(ctx, tx, "INDEX_DOC", &docID, &newRev, adminID)
			if err != nil {
				return err
			}
			jobID = &id
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &KBDocUpdated{DocID: docID, JobID: jobID}, nil
}

func (s *Service) RebuildKBDoc(ctx context.Context, adminID, docID int64) (*KBDocCreated, error) {
	var jobID int64
	err := store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		doc, err := s.repo.findKBDoc(ctx, tx, docID, true)
		if err != nil {
			return err
		}
		if doc == nil {
			return httpx.Biz(msgKBDocNotFound)
		}
		if isProcessingStage(doc.Stage) {
			return httpx.Biz(msgKBProcessing)
		}
		if !docHasFile(doc) && (doc.Content == nil || javaBlank(*doc.Content)) {
			return httpx.Biz("文档内容为空，无法重建")
		}
		if err := s.repo.updateKBDocResetPending(ctx, tx, docID); err != nil {
			return err
		}
		rev := doc.Revision
		jobID, err = s.repo.enqueueJob(ctx, tx, "REBUILD_DOC", &docID, &rev, adminID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &KBDocCreated{DocID: docID, JobID: jobID, Async: true}, nil
}

func (s *Service) RebuildAllKB(ctx context.Context, adminID int64) (*KBRebuildAllResult, error) {
	var jobID int64
	err := store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		var err error
		jobID, err = s.repo.enqueueJob(ctx, tx, "REBUILD_ALL", nil, nil, adminID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &KBRebuildAllResult{JobID: jobID, Async: true}, nil
}

// ---------------- 知识库：检索测试 / 删除 / 任务 / 评测 / 日志 ----------------

func wrapKBRemoteError(err error) error {
	if err == nil {
		return nil
	}
	var ae *aigw.APIError
	if errors.As(err, &ae) {
		return httpx.Biz(ae.Error())
	}
	return httpx.Biz("AI 服务暂不可用：" + truncateUTF16(aigw.RootMessage(err), 120))
}

func (s *Service) SearchTestKB(ctx context.Context, adminID int64, question *string, topK *int) (json.RawMessage, error) {
	if question == nil || javaBlank(*question) {
		return nil, httpx.Biz("请输入测试问题")
	}
	if utf16Len(*question) > 500 {
		return nil, httpx.Biz("测试问题不能超过 500 个字符")
	}
	k := 4
	if topK != nil {
		k = *topK
	}
	if k < 1 {
		k = 1
	}
	if k > 10 {
		k = 10
	}
	data, err := s.ai.KBSearchTest(ctx, adminID, *question, k)
	if err != nil {
		return nil, wrapKBRemoteError(err)
	}
	return data, nil
}

func (s *Service) DeleteKBDoc(ctx context.Context, adminID, docID int64) (*KBDeleteResult, error) {
	unlock, err := s.lockKBSync(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()

	doc, err := s.repo.findKBDoc(ctx, nil, docID, false)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, httpx.Biz(msgKBDocNotFound)
	}
	if isProcessingStage(doc.Stage) {
		return nil, httpx.Biz(msgKBProcessing)
	}
	res, err := s.ai.KBDelete(ctx, adminID, docID)
	if err != nil {
		return nil, httpx.Biz("向量库清理失败，文档未删除：" + aigw.RootMessage(err))
	}
	if res == nil || res.Skipped {
		// B3 在向量库不可用时返回 {"deleted":0,"skipped":true}；按 A8 约定必须保留文档。
		return nil, httpx.Biz("向量库清理失败，文档未删除：向量库不可用")
	}
	if err := store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		return s.repo.deleteKBDocData(ctx, tx, docID)
	}); err != nil {
		return nil, err
	}
	if doc.FileURL != nil && strings.TrimSpace(*doc.FileURL) != "" {
		s.blob.DeleteQuietly(ctx, *doc.FileURL)
	}
	return &KBDeleteResult{Deleted: 1, VectorDeleted: true}, nil
}

var kbUnlockScript = redis.NewScript(`
if redis.call('get', KEYS[1]) == ARGV[1] then
  return redis.call('del', KEYS[1])
else
  return 0
end`)

func (s *Service) lockKBSync(ctx context.Context) (func(), error) {
	if s.rdb == nil {
		// 单进程 / 单元测试降级：本地互斥即可。
		s.localKBMu.Lock()
		return s.localKBMu.Unlock, nil
	}
	token, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		ok, err := s.rdb.SetNX(ctx, kbSyncLockKey, token, 60*time.Second).Result()
		if err != nil {
			return nil, err
		}
		if ok {
			return func() {
				rctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = kbUnlockScript.Run(rctx, s.rdb, []string{kbSyncLockKey}, token).Err()
			}, nil
		}
		if time.Now().After(deadline) {
			return nil, httpx.Biz("知识库正在同步，请稍后重试")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (s *Service) EvaluateKB(ctx context.Context, adminID int64, topK *int) (json.RawMessage, error) {
	k := 5
	if topK != nil {
		k = *topK
	}
	if k < 1 {
		k = 1
	}
	if k > 10 {
		k = 10
	}
	data, err := s.ai.KBEvaluate(ctx, adminID, k)
	if err != nil {
		return nil, wrapKBRemoteError(err)
	}
	return data, nil
}

func (s *Service) KBJobs(ctx context.Context, page, size int, status string, docID *int64) (*httpx.PageResult[KBJobItem], error) {
	page, size = clampPage(page, size, 100)
	records, total, err := s.repo.kbJobs(ctx, page, size, status, docID)
	if err != nil {
		return nil, err
	}
	return &httpx.PageResult[KBJobItem]{Records: records, Total: total, Page: int64(page), Size: int64(size)}, nil
}

func (s *Service) RetryKBJob(ctx context.Context, jobID int64) error {
	return store.Tx(ctx, s.db, func(tx *sqlx.Tx) error {
		var row struct {
			ID     int64  `db:"id"`
			Status string `db:"status"`
			DocID  *int64 `db:"doc_id"`
		}
		err := tx.GetContext(ctx, &row,
			`SELECT id, status, doc_id FROM ai_kb_index_job WHERE id = ? FOR UPDATE`, jobID)
		if errors.Is(err, sql.ErrNoRows) {
			return httpx.Biz("任务不存在")
		}
		if err != nil {
			return err
		}
		if row.Status != "FAILED" {
			return httpx.Biz("只有失败的任务可以重试")
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE ai_kb_index_job SET status = 'PENDING', attempts = 0, error = NULL,
			       start_time = NULL, finish_time = NULL, next_run_time = NOW()
			 WHERE id = ?`, jobID); err != nil {
			return err
		}
		if row.DocID != nil {
			if _, err := tx.ExecContext(ctx, `
				UPDATE ai_kb_doc SET stage = 'UPLOADED', progress = 0, status = 0, embed_error = NULL,
				       update_time = NOW()
				 WHERE id = ?`, *row.DocID); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) RetrievalLogs(ctx context.Context, page, size int, webFallback *int, sessionID string) (*httpx.PageResult[RetrievalLogItem], error) {
	page, size = clampPage(page, size, 100)
	records, total, err := s.repo.retrievalLogs(ctx, page, size, webFallback, sessionID)
	if err != nil {
		return nil, err
	}
	return &httpx.PageResult[RetrievalLogItem]{Records: records, Total: total, Page: int64(page), Size: int64(size)}, nil
}

// ---------------- 工具函数 ----------------

func javaTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r <= ' ' })
}

func javaBlank(s string) bool {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func truncateUTF16(s string, max int) string {
	n := 0
	for i, r := range s {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if n+w > max {
			return s[:i]
		}
		n += w
	}
	return s
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func randomPassword(length int) string {
	out := make([]byte, 0, length)
	max := big.NewInt(int64(len(defaultPasswordChars)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			// crypto/rand 失败几乎不可能；退回确定性索引避免 panic。
			out = append(out, defaultPasswordChars[i%len(defaultPasswordChars)])
			continue
		}
		out = append(out, defaultPasswordChars[n.Int64()])
	}
	return string(out)
}
