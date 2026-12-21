package contract

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
)

const (
	msgOrderNotFound          = "订单不存在"
	msgContractNotFound       = "合同不存在"
	msgContractNotArchived    = "合同尚未生成归档文件"
	msgPDFRenderFailed        = "合同 PDF 生成失败：render"
	msgFileSaveFailed         = "文件保存失败，请检查存储目录权限"
	msgFileLoadFailed         = "文件不存在或已损坏"
	msgSignNameEmpty          = "签署人姓名不能为空"
	msgSignNameTooLong        = "签署人姓名过长"
	msgOrderStatusNotSignable = "当前状态不可签署合同"
	msgContractSigned         = "合同已签署，请勿重复提交"
	msgContractNotSignable    = "合同当前不可签署，请刷新后重试"
	msgContractStatusChanged  = "合同状态已变更，请刷新后重试"
)

// RepoStore 是 Service 需要的数据访问能力；*Repo 实现它。
type RepoStore interface {
	LockOrderByNo(ctx context.Context, tx *sqlx.Tx, orderNo string) (*OrderSnapshot, error)
	FindOrderByNo(ctx context.Context, tx *sqlx.Tx, orderNo string) (*OrderSnapshot, error)
	FindByOrder(ctx context.Context, tx *sqlx.Tx, orderID int64) (*Contract, error)
	HistoryByOrder(ctx context.Context, tx *sqlx.Tx, orderID int64) ([]Contract, error)
	MaxVersion(ctx context.Context, tx *sqlx.Tx, orderID int64) (int, error)
	Insert(ctx context.Context, tx *sqlx.Tx, contractNo string, orderID, userID int64, content string, versionNo int) error
	VoidByOrder(ctx context.Context, tx *sqlx.Tx, orderID int64, reason string, voidTime time.Time) (int64, error)
	Sign(ctx context.Context, tx *sqlx.Tx, id int64, signName string, signTime time.Time, signIP string) (int64, error)
	SignEvidence(ctx context.Context, tx *sqlx.Tx, id int64, signDigest, signCertSN string) error
	UpdateFile(ctx context.Context, tx *sqlx.Tx, id int64, fileURL, fileSHA256 string) error
}

// Service 提供合同当前版本、版本链、归档下载、签署、校验，以及给订单模块事务内用的 VoidByOrder。
type Service struct {
	repo   RepoStore
	blob   store.BlobStore
	db     *sqlx.DB
	now    func() time.Time
	render func(order *OrderSnapshot, c *Contract, archiveTime time.Time) ([]byte, error)

	blobMu  sync.Mutex
	blobErr error
}

// NewService 构造合同服务。blob 通常传入 *store.LocalBlob（或其它 store.BlobStore 实现）；
// 为 nil 时第一次归档/读取才按 STORAGE_LOCAL_DIR（默认 ./data/uploads）创建本地存储，
// 与 Java StorageService 的默认目录一致。main.go 应传入启动时创建的 LocalBlob。
func NewService(repo RepoStore, blob store.BlobStore, db *sqlx.DB) *Service {
	return &Service{repo: repo, blob: blob, db: db, now: time.Now, render: renderPDF}
}

func (s *Service) currentTime() time.Time {
	return s.now().In(shanghaiLoc)
}

func (s *Service) runTx(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	if s.db == nil {
		return fn(nil)
	}
	return store.Tx(ctx, s.db, fn)
}

func (s *Service) blobStore() (store.BlobStore, error) {
	if s.blob != nil {
		return s.blob, nil
	}
	s.blobMu.Lock()
	defer s.blobMu.Unlock()
	if s.blob != nil {
		return s.blob, nil
	}
	if s.blobErr != nil {
		return nil, s.blobErr
	}
	dir := strings.TrimSpace(os.Getenv("STORAGE_LOCAL_DIR"))
	if dir == "" {
		dir = "./data/uploads"
	}
	blob, err := store.NewLocalBlob(dir)
	if err != nil {
		s.blobErr = err
		return nil, err
	}
	s.blob = blob
	return blob, nil
}

// Current 对应 OrderService.contract：返回订单当前最新合同。
// 无合同或最新版已作废时惰性生成新版本；未归档时渲染 PDF、写存储并回填 file_url/file_sha256。
func (s *Service) Current(ctx context.Context, userID int64, orderNo string) (*Contract, error) {
	return s.currentForOwner(ctx, &userID, orderNo)
}

func (s *Service) currentForOwner(ctx context.Context, ownerID *int64, orderNo string) (*Contract, error) {
	var out *Contract
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		order, err := s.repo.LockOrderByNo(ctx, tx, orderNo)
		if err != nil {
			return err
		}
		if order == nil || (ownerID != nil && order.UserID != *ownerID) {
			return httpx.Biz(msgOrderNotFound)
		}
		c, err := s.currentLocked(ctx, tx, order)
		if err != nil {
			return err
		}
		out = c
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// currentLocked 在订单行锁事务内取当前合同：必要时生成新版本，必要时归档。
func (s *Service) currentLocked(ctx context.Context, tx *sqlx.Tx, order *OrderSnapshot) (*Contract, error) {
	c, err := s.repo.FindByOrder(ctx, tx, order.ID)
	if err != nil {
		return nil, err
	}
	if c == nil || c.Status == StatusVoided {
		maxVersion, err := s.repo.MaxVersion(ctx, tx, order.ID)
		if err != nil {
			return nil, err
		}
		version := maxVersion + 1
		contractNo := buildContractNo(order.OrderNo, version)
		content := buildContract(order, contractNo, version)
		if err := s.repo.Insert(ctx, tx, contractNo, order.ID, order.UserID, content, version); err != nil {
			return nil, err
		}
		c, err = s.repo.FindByOrder(ctx, tx, order.ID)
		if err != nil {
			return nil, err
		}
		if c == nil {
			return nil, errors.New("contract: inserted contract not found")
		}
	}
	if c.FileURL == nil || c.FileSHA256 == nil {
		c, err = s.archive(ctx, tx, order, c)
		if err != nil {
			return nil, err
		}
	}
	return c, nil
}

// archive 渲染 PDF、写入存储，再回填 file_url 与 file_sha256（与 Java 相同：先写文件、后读回）。
func (s *Service) archive(ctx context.Context, tx *sqlx.Tx, order *OrderSnapshot, c *Contract) (*Contract, error) {
	render := s.render
	if render == nil {
		render = renderPDF
	}
	pdfBytes, err := render(order, c, s.currentTime())
	if err != nil {
		return nil, httpx.Biz(msgPDFRenderFailed)
	}
	key := contractKey(order.OrderNo, c.ID, c.VersionNo)
	blob, err := s.blobStore()
	if err != nil {
		return nil, httpx.Biz(msgFileSaveFailed)
	}
	if err := blob.Save(ctx, key, pdfBytes); err != nil {
		if isBizError(err) {
			return nil, err
		}
		return nil, httpx.Biz(msgFileSaveFailed)
	}
	fileURL := "/api/orders/" + order.OrderNo + "/contracts/" + strconv.FormatInt(c.ID, 10) + "/file"
	fileSHA := sha256Hex(pdfBytes)
	if err := s.repo.UpdateFile(ctx, tx, c.ID, fileURL, fileSHA); err != nil {
		return nil, err
	}
	return s.repo.FindByOrder(ctx, tx, order.ID)
}

// History 对应 OrderService.contractHistory：订单本人的全部合同版本（含作废），只读。
func (s *Service) History(ctx context.Context, userID int64, orderNo string) ([]Contract, error) {
	return s.history(ctx, &userID, orderNo)
}

// AdminHistory 对应 ContractAdminController.history：管理员只读，不校验订单归属。
func (s *Service) AdminHistory(ctx context.Context, orderNo string) ([]Contract, error) {
	return s.history(ctx, nil, orderNo)
}

func (s *Service) history(ctx context.Context, ownerID *int64, orderNo string) ([]Contract, error) {
	order, err := s.repo.FindOrderByNo(ctx, nil, orderNo)
	if err != nil {
		return nil, err
	}
	if order == nil || (ownerID != nil && order.UserID != *ownerID) {
		return nil, httpx.Biz(msgOrderNotFound)
	}
	items, err := s.repo.HistoryByOrder(ctx, nil, order.ID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Contract{}
	}
	return items, nil
}

// File 对应 OrderService.contractFile：订单本人下载指定版本（含历史作废版本）的归档 PDF。
func (s *Service) File(ctx context.Context, userID int64, orderNo string, contractID int64) (*FileResult, error) {
	return s.file(ctx, &userID, orderNo, &contractID)
}

// AdminFile 对应 ContractAdminController.file：管理员只读下载，不校验订单归属。
func (s *Service) AdminFile(ctx context.Context, orderNo string, contractID int64) (*FileResult, error) {
	return s.file(ctx, nil, orderNo, &contractID)
}

func (s *Service) file(ctx context.Context, ownerID *int64, orderNo string, contractID *int64) (*FileResult, error) {
	order, err := s.repo.FindOrderByNo(ctx, nil, orderNo)
	if err != nil {
		return nil, err
	}
	if order == nil || (ownerID != nil && order.UserID != *ownerID) {
		return nil, httpx.Biz(msgOrderNotFound)
	}
	var c *Contract
	if contractID == nil {
		c, err = s.repo.FindByOrder(ctx, nil, order.ID)
		if err != nil {
			return nil, err
		}
	} else {
		items, err := s.repo.HistoryByOrder(ctx, nil, order.ID)
		if err != nil {
			return nil, err
		}
		for i := range items {
			if items[i].ID == *contractID {
				c = &items[i]
				break
			}
		}
	}
	if c == nil {
		return nil, httpx.Biz(msgContractNotFound)
	}
	if c.FileURL == nil {
		return nil, httpx.Biz(msgContractNotArchived)
	}
	key := contractKey(order.OrderNo, c.ID, c.VersionNo)
	blob, err := s.blobStore()
	if err != nil {
		return nil, httpx.Biz(msgFileLoadFailed)
	}
	data, err := blob.Load(ctx, key)
	if err != nil {
		if isBizError(err) {
			return nil, err
		}
		return nil, httpx.Biz(msgFileLoadFailed)
	}
	return &FileResult{Bytes: data, FileName: "汽车租赁合同-" + c.ContractNo + ".pdf"}, nil
}

// Verify 对应 OrderService.verifyContract：内部先取当前合同（可能惰性生成并归档），
// 再重算归档文件 SHA-256 与记录的 file_sha256 比较。
func (s *Service) Verify(ctx context.Context, userID int64, orderNo string) (*VerifyResult, error) {
	var out *VerifyResult
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		order, err := s.repo.LockOrderByNo(ctx, tx, orderNo)
		if err != nil {
			return err
		}
		if order == nil || order.UserID != userID {
			return httpx.Biz(msgOrderNotFound)
		}
		c, err := s.currentLocked(ctx, tx, order)
		if err != nil {
			return err
		}
		key := contractKey(order.OrderNo, c.ID, c.VersionNo)
		blob, err := s.blobStore()
		if err != nil {
			return httpx.Biz(msgFileLoadFailed)
		}
		data, err := blob.Load(ctx, key)
		if err != nil {
			if isBizError(err) {
				return err
			}
			return httpx.Biz(msgFileLoadFailed)
		}
		current := sha256Hex(data)
		recorded := c.FileSHA256
		valid := recorded != nil && current == *recorded
		out = &VerifyResult{
			Valid:          valid,
			Algorithm:      "SHA-256",
			FileSHA256:     current,
			RecordedSHA256: recorded,
			SignDigest:     c.SignDigest,
			SignCertSN:     c.SignCertSN,
			VersionNo:      c.VersionNo,
			Status:         c.Status,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Sign 对应 OrderService.signContract：校验 → 锁订单 → 状态校验 → 取当前合同 →
// 条件更新 status 0→1 → 回读取落库 signTime → 摘要/证书序列号 → 存证 → 重新渲染归档。
func (s *Service) Sign(ctx context.Context, userID int64, orderNo, signName, signIP string) (*Contract, error) {
	if signName == "" || javaIsBlank(signName) {
		return nil, httpx.Biz(msgSignNameEmpty)
	}
	trimmed := javaTrim(signName)
	if utf16Len(trimmed) > 50 {
		return nil, httpx.Biz(msgSignNameTooLong)
	}
	name := trimmed
	ip := signIP
	var out *Contract
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		order, err := s.repo.LockOrderByNo(ctx, tx, orderNo)
		if err != nil {
			return err
		}
		if order == nil || order.UserID != userID {
			return httpx.Biz(msgOrderNotFound)
		}
		if order.Status != orderStatusPendingPay && order.Status != orderStatusPendingPickup && order.Status != orderStatusRenting {
			return httpx.Biz(msgOrderStatusNotSignable)
		}
		c, err := s.currentLocked(ctx, tx, order)
		if err != nil {
			return err
		}
		if c.Status == StatusSigned {
			return httpx.Biz(msgContractSigned)
		}
		if c.Status != StatusUnsigned {
			return httpx.Biz(msgContractNotSignable)
		}
		signTime := s.currentTime().Truncate(time.Second)
		rows, err := s.repo.Sign(ctx, tx, c.ID, name, signTime, ip)
		if err != nil {
			return err
		}
		if rows != 1 {
			return httpx.Biz(msgContractStatusChanged)
		}
		c, err = s.repo.FindByOrder(ctx, tx, order.ID)
		if err != nil {
			return err
		}
		if c == nil {
			return errors.New("contract: signed contract not found")
		}
		content := "null"
		if c.Content != nil {
			content = *c.Content
		}
		// 数据库把 sign_time 截断到秒；摘要使用落库后的时间，保证第三方可按库中字段重算复核。
		signTimeStr := "null"
		if c.SignTime != nil {
			signTimeStr = javaLocalDateTime(time.Time(*c.SignTime))
		}
		digest := signDigestRaw(c.ContractNo, c.VersionNo, order.ID, content, name, signTimeStr, ip)
		sn := certSN(c.ContractNo, order.UserID)
		if err := s.repo.SignEvidence(ctx, tx, c.ID, digest, sn); err != nil {
			return err
		}
		c, err = s.repo.FindByOrder(ctx, tx, order.ID)
		if err != nil {
			return err
		}
		if c == nil {
			return errors.New("contract: evidence contract not found")
		}
		c, err = s.archive(ctx, tx, order, c)
		if err != nil {
			return err
		}
		out = c
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// VoidByOrder 供订单模块在取消 / 改期 / 续租 / 超时关单的同一事务内调用：
// 把该订单所有 0/1 状态的合同置为 2，记录作废原因与时间；幂等，重复作废影响 0 行。
// 调用方传入 tx（订单事务）时自动加入事务；nil 时退回普通连接。
func (s *Service) VoidByOrder(ctx context.Context, tx *sqlx.Tx, orderID int64, reason string, voidTime time.Time) error {
	_, err := s.repo.VoidByOrder(ctx, tx, orderID, reason, voidTime.In(shanghaiLoc).Truncate(time.Second))
	return err
}

func buildContractNo(orderNo string, version int) string {
	no := "CT" + strings.TrimPrefix(orderNo, "RO")
	if version > 1 {
		no += "V" + strconv.Itoa(version)
	}
	return no
}

func contractKey(orderNo string, contractID int64, version int) string {
	return "contracts/" + orderNo + "/v" + strconv.Itoa(version) + "-" + strconv.FormatInt(contractID, 10) + ".pdf"
}

func isBizError(err error) bool {
	var biz *httpx.BizError
	return errors.As(err, &biz)
}
