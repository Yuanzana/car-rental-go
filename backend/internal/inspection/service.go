package inspection

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/order"
	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
)

var shanghaiLoc = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}()

// OrderAPI 是检查模块依赖的订单事务内能力；*order.Service 实现它。
type OrderAPI interface {
	CompleteReturnTx(ctx context.Context, tx *sqlx.Tx, orderNo string, returnMileage, energyLevel *int,
		cleanliness string, damageFlag bool, returnTime *time.Time, operatorID *int64, operatorType string,
		remark *string, damageAmount *decimal.Decimal) (*order.OrderDetail, error)
	HoldReturnForReviewTx(ctx context.Context, tx *sqlx.Tx, userID int64, orderNo string, inspectionID int64,
		returnMileage *int, remark *string) (*order.OrderDetail, error)
	ReopenReturnForRecheckTx(ctx context.Context, tx *sqlx.Tx, orderID int64, operatorID *int64,
		operatorType, reason string) (bool, error)
}

// Service 实现检查照片上传、暂存配额、检查单提交与审核、查询及过期清理。
type Service struct {
	repo   *Repo
	blob   store.BlobStore
	orders OrderAPI
	db     *sqlx.DB
	now    func() time.Time
}

func NewService(repo *Repo, blob store.BlobStore, orders OrderAPI, db *sqlx.DB) *Service {
	return &Service{repo: repo, blob: blob, orders: orders, db: db, now: time.Now}
}

func (s *Service) currentTime() time.Time { return s.now().In(shanghaiLoc) }

func (s *Service) nowSec() time.Time { return s.currentTime().Truncate(time.Second) }

func (s *Service) runTx(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	if s.db == nil {
		return fn(nil)
	}
	return store.Tx(ctx, s.db, fn)
}

// checkQuota 复刻 InspectionStagingService.checkQuota（顺序与文案逐条一致）。
func (s *Service) checkQuota(ctx context.Context, tx *sqlx.Tx, userID, orderID int64, incomingBytes int64, now time.Time) error {
	orderCount, orderBytes, err := s.repo.StagingQuota(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if orderCount+1 > MaxPendingPerOrder {
		return httpx.Param("该订单待提交的检查照片已达上限（30 张），请先提交检查单或等待过期照片清理")
	}
	if orderBytes+incomingBytes > MaxPendingBytesPerOrder {
		return httpx.Param("该订单待提交的检查照片总大小已达上限（200MB），请先提交检查单或等待过期照片清理")
	}
	userCount, userBytes, err := s.repo.UserStagingQuota(ctx, tx, userID)
	if err != nil {
		return err
	}
	if userCount+1 > MaxPendingPerUser {
		return httpx.Param("待提交的检查照片总数已达上限（80 张），请先提交检查单或等待过期照片清理")
	}
	if userBytes+incomingBytes > MaxPendingBytesPerUser {
		return httpx.Param("待提交的检查照片总大小已达上限（400MB），请先提交检查单或等待过期照片清理")
	}
	recent, err := s.repo.RecentUploadCount(ctx, tx, userID, now.Add(-time.Minute))
	if err != nil {
		return err
	}
	if recent+1 > MaxUploadsPerMinute {
		return httpx.TooMany("上传照片过于频繁，请稍后再试")
	}
	return nil
}

// Upload 上传一张检查照片到暂存区：先写盘再在锁用户行的事务内复核配额并登记暂存；
// 任一步失败都会删除刚写入的文件。
func (s *Service) Upload(ctx context.Context, userID int64, orderNo, category string,
	filename string, content []byte) (*UploadResp, error) {
	o, err := s.repo.FindOrderByNo(ctx, nil, orderNo, false)
	if err != nil {
		return nil, err
	}
	if o == nil || o.UserID != userID {
		return nil, httpx.Biz("订单不存在")
	}
	if o.Status != int(order.StatusRenting) {
		return nil, httpx.Biz("仅在租用中订单可上传还车检查照片")
	}
	cat := strings.ToUpper(javaTrim(category))
	if !validCategories[cat] {
		return nil, httpx.Biz("不支持的检查照片分类")
	}
	if len(content) == 0 {
		return nil, httpx.Biz("请选择要上传的照片")
	}
	if len(content) > MaxPhotoBytes {
		return nil, httpx.Biz("单张照片不能超过 8MB")
	}
	mime := detectImage(content)
	if mime == "" {
		return nil, httpx.Biz("仅支持 JPG、PNG、WEBP 真实图片，请重新选择")
	}
	ext := extOf(mime)
	objectKey := "inspection-staging/" + itoa(userID) + "/" + newUUID() + "." + ext
	uploadedAt := s.nowSec()
	// 写盘前无锁预检，快速失败；最终配额在 register 的行锁事务内复核。
	if err := s.checkQuota(ctx, nil, userID, o.ID, int64(len(content)), uploadedAt); err != nil {
		return nil, err
	}
	if err := s.blob.Save(ctx, objectKey, content); err != nil {
		return nil, err
	}
	registerErr := s.runTx(ctx, func(tx *sqlx.Tx) error {
		if err := s.repo.LockUserStrict(ctx, tx, userID); err != nil {
			return err
		}
		if err := s.checkQuota(ctx, tx, userID, o.ID, int64(len(content)), uploadedAt); err != nil {
			return err
		}
		return s.repo.InsertStaging(ctx, tx, userID, o.ID, objectKey, int64(len(content)), mime, uploadedAt)
	})
	if registerErr != nil {
		s.blob.DeleteQuietly(ctx, objectKey)
		return nil, registerErr
	}
	original := filename
	if original == "" {
		original = "photo." + ext
	}
	original = strings.ReplaceAll(original, `\`, "/")
	if i := strings.LastIndex(original, "/"); i >= 0 {
		original = original[i+1:]
	}
	original = truncateUTF16Tail(original, 200)
	return &UploadResp{
		ObjectKey:   objectKey,
		Category:    cat,
		OriginName:  original,
		ContentType: mime,
		SizeBytes:   int64(len(content)),
		SHA256:      sha256Hex(content),
	}, nil
}

// Submit 提交并校验检查单；正常单自动结算，异常单挂起订单等待审核。
func (s *Service) Submit(ctx context.Context, userID int64, orderNo string, req *SubmitReq) (*Detail, error) {
	// 先做不依赖数据库的请求体校验分支需要等拿到订单状态后按 Java 顺序执行；
	// 空请求体在 Java 中由 @RequestBody 校验前拦截，这里仍保留 req==nil 防御。
	var result *Detail
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		o, err := s.repo.FindOrderByNo(ctx, tx, orderNo, true)
		if err != nil {
			return err
		}
		if o == nil || o.UserID != userID {
			return httpx.Biz("订单不存在")
		}
		if o.Status != int(order.StatusRenting) {
			return httpx.Biz("当前订单不在租用中，无法提交还车检查")
		}
		if req == nil {
			return httpx.Biz("请填写还车检查单")
		}
		typ := TypeReturn
		if req.Type != nil && !isJavaBlank(*req.Type) {
			typ = strings.ToUpper(javaTrim(*req.Type))
		}
		if typ != TypeReturn {
			return httpx.Biz("当前仅支持还车检查单（RETURN）")
		}
		if req.Mileage == nil || *req.Mileage < 0 || *req.Mileage > maxMileage {
			return httpx.Biz("请填写有效的还车里程（0–2000000 km）")
		}
		mileage := *req.Mileage
		if o.PickupMileage != nil && mileage < *o.PickupMileage {
			return httpx.Biz("还车里程不能小于取车里程 " + itoa(int64(*o.PickupMileage)) + " km")
		}
		if req.EnergyLevel == nil || *req.EnergyLevel < 0 || *req.EnergyLevel > 100 {
			return httpx.Biz("请填写还车油/电量（0–100%）")
		}
		energy := *req.EnergyLevel
		cleanliness := ""
		if req.Cleanliness != nil {
			cleanliness = strings.ToUpper(javaTrim(*req.Cleanliness))
		}
		if cleanliness != CleanClean && cleanliness != CleanDirty {
			return httpx.Biz("请选择还车清洁情况")
		}
		damage := req.DamageFlag
		damageDesc := ""
		if req.DamageDesc != nil {
			damageDesc = javaTrim(*req.DamageDesc)
		}
		if damage && damageDesc == "" {
			return httpx.Biz("存在车损时必须填写损伤描述")
		}
		if utf16Len(damageDesc) > 500 {
			return httpx.Biz("损伤描述不能超过 500 字")
		}
		submitted := req.Photos
		if submitted == nil {
			submitted = []PhotoReq{}
		}
		if len(submitted) < MinPhotos {
			return httpx.Biz("至少上传 6 张检查照片（车身四面、仪表盘、油/电量等）")
		}
		if len(submitted) > MaxPhotos {
			return httpx.Biz("检查照片不能超过 20 张")
		}
		photos := make([]PreparedPhoto, 0, len(submitted))
		keys := make([]string, 0, len(submitted))
		seen := make(map[string]bool, len(submitted))
		body, dashboard, energyPhotos := 0, 0, 0
		prefix := "inspection-staging/" + itoa(userID) + "/"
		for i := range submitted {
			photo := submitted[i]
			if photo.Category == nil || photo.ObjectKey == nil {
				return httpx.Biz("检查照片信息不完整，请重新上传")
			}
			cat := strings.ToUpper(javaTrim(*photo.Category))
			if !validCategories[cat] {
				return httpx.Biz("不支持的检查照片分类：" + cat)
			}
			key := strings.TrimSpace(*photo.ObjectKey)
			if seen[key] {
				continue
			}
			seen[key] = true
			if !strings.HasPrefix(key, prefix) {
				return httpx.Biz("检查照片不属于当前账号，请重新上传")
			}
			// 锁定暂存行并校验照片确为当前用户为当前订单上传（防伪造 key 绕过配额）。
			if _, err := s.repo.LockStaged(ctx, tx, userID, o.ID, key); err != nil {
				return err
			}
			bytes, err := s.blob.Load(ctx, key)
			if err != nil {
				return err
			}
			if len(bytes) == 0 {
				return httpx.Biz("检查照片为空，请重新上传")
			}
			if len(bytes) > MaxPhotoBytes {
				return httpx.Biz("单张照片不能超过 8MB")
			}
			mime := detectImage(bytes)
			if mime == "" {
				return httpx.Biz("检查照片格式无效，仅支持 JPG、PNG、WEBP")
			}
			used, err := s.repo.CountPhotoByKey(ctx, tx, key)
			if err != nil {
				return err
			}
			if used > 0 {
				return httpx.Biz("照片已被其他检查单使用，请重新上传")
			}
			ext := extOf(mime)
			photos = append(photos, PreparedPhoto{
				Category:    cat,
				ObjectKey:   key,
				OriginName:  "photo." + ext,
				ContentType: mime,
				SizeBytes:   int64(len(bytes)),
				SHA256:      sha256Hex(bytes),
			})
			keys = append(keys, key)
			switch cat {
			case CatBody:
				body++
			case CatDashboard:
				dashboard++
			case CatEnergy:
				energyPhotos++
			}
		}
		if len(photos) < MinPhotos || body < 4 || dashboard < 1 || energyPhotos < 1 {
			return httpx.Biz("照片不完整：至少 6 张，需含车身四面（4 张 BODY）、仪表盘（DASHBOARD）和油/电量（ENERGY）各至少 1 张")
		}
		abnormal := damage || cleanliness == CleanDirty
		status := StatusApproved
		if abnormal {
			status = StatusPending
		}
		now := s.nowSec()
		var desc *string
		if damageDesc != "" {
			v := damageDesc
			desc = &v
		}
		inspectionID, err := s.repo.InsertInspection(ctx, tx, o.ID, userID, mileage, energy,
			cleanliness, damage, desc, len(photos), status, now)
		if err != nil {
			return err
		}
		for _, p := range photos {
			if err := s.repo.InsertPhoto(ctx, tx, inspectionID, o.ID, p, now); err != nil {
				return err
			}
		}
		// 照片转正为 inspection_photo：删除暂存元数据（文件保留，仍位于 inspection-staging 前缀下）。
		for _, key := range keys {
			if err := s.repo.DeleteStagingByKey(ctx, tx, userID, o.ID, key); err != nil {
				return err
			}
		}
		if abnormal {
			reason := "车辆脏污需整备"
			if damage {
				reason = "车损：" + damageDesc
			}
			if _, err := s.orders.HoldReturnForReviewTx(ctx, tx, userID, orderNo, inspectionID, &mileage, &reason); err != nil {
				return err
			}
		} else {
			note := "自助还车检查通过（正常单自动结算）"
			if _, err := s.orders.CompleteReturnTx(ctx, tx, orderNo, &mileage, &energy, cleanliness, false,
				&now, &userID, "USER", &note, nil); err != nil {
				return err
			}
		}
		detail, err := s.repo.Detail(ctx, tx, inspectionID)
		if err != nil {
			return err
		}
		detail.OrderNo = orderNo
		abn := abnormal
		auto := !abnormal
		detail.Abnormal = &abn
		detail.AutoSettled = &auto
		result = detail
		return nil
	})
	return result, err
}

func validateDamageAmount(damage bool, amount *decimal.Decimal) (decimal.Decimal, error) {
	if !damage {
		if amount != nil && amount.Sign() != 0 {
			return decimal.Zero, httpx.Param("该检查单未标记车损，车损金额只能为 0 或不传")
		}
		return decimal.New(0, -2), nil
	}
	if amount == nil {
		return decimal.Zero, httpx.Param("该检查单存在车损，审核通过时必须填写车损金额（0 表示本次不收费）")
	}
	if amount.Sign() < 0 || amount.Cmp(decimal.NewFromInt(maxDamageAmount)) > 0 {
		return decimal.Zero, httpx.Param("车损金额需在 0–100000 元之间")
	}
	if !amount.Mul(decimal.NewFromInt(100)).IsInteger() {
		return decimal.Zero, httpx.Param("车损金额最多保留两位小数")
	}
	return amount.Round(2), nil
}

// Review 车商/管理员审核异常还车单：通过→完成结算并解冻；驳回→回到租用中等待重新检查。
func (s *Service) Review(ctx context.Context, reviewerID int64, role string, inspectionID int64, req *ReviewReq) (*Detail, error) {
	if req == nil || req.Approved == nil {
		return nil, httpx.Biz("请选择审核通过或驳回")
	}
	var result *Detail
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		row, err := s.repo.FindInspectionForUpdate(ctx, tx, inspectionID)
		if err != nil {
			return err
		}
		if row == nil {
			return httpx.Biz("检查单不存在")
		}
		if row.Status != StatusPending {
			return httpx.Biz("该检查单已审核，请勿重复操作")
		}
		o, err := s.repo.FindOrderByIDForUpdate(ctx, tx, row.OrderID)
		if err != nil {
			return err
		}
		if o == nil {
			return httpx.Biz("检查单关联订单不存在")
		}
		roleUpper := strings.ToUpper(role)
		if roleUpper == "MERCHANT" {
			mid, err := s.repo.MerchantIDByUserID(ctx, tx, reviewerID)
			if err != nil {
				return err
			}
			if mid == nil || o.MerchantID == nil || *o.MerchantID != *mid {
				return httpx.Biz("无权审核其他车商的订单")
			}
		} else if roleUpper != "ADMIN" {
			return httpx.Biz("无权限审核还车检查单")
		}
		note := ""
		if req.Remark != nil {
			note = javaTrim(*req.Remark)
		}
		if utf16Len(note) > 500 {
			return httpx.Biz("审核备注不能超过 500 字")
		}
		reviewTime := s.nowSec()
		if *req.Approved {
			if o.Status != int(order.StatusAbnormal) {
				return httpx.Biz("订单状态已变更，无法审核通过")
			}
			damage := row.DamageFlag != 0
			damageFee, err := validateDamageAmount(damage, req.DamageAmount)
			if err != nil {
				return err
			}
			remark := note
			if remark == "" {
				remark = "审核通过"
			}
			if err := s.repo.ApproveInspection(ctx, tx, inspectionID, reviewerID, remark, reviewTime, damageFee); err != nil {
				return err
			}
			actualReturn := row.CreateTime
			mileage := row.Mileage
			energy := row.EnergyLevel
			opRemark := note
			if opRemark == "" {
				opRemark = "异常还车审核通过"
			}
			if _, err := s.orders.CompleteReturnTx(ctx, tx, o.OrderNo, &mileage, &energy,
				row.Cleanliness, damage, &actualReturn, &reviewerID, roleUpper, &opRemark, &damageFee); err != nil {
				return err
			}
		} else {
			if note == "" {
				return httpx.Biz("驳回检查单时请填写原因")
			}
			if o.Status != int(order.StatusAbnormal) {
				return httpx.Biz("订单状态已变更，无法驳回")
			}
			ok, err := s.orders.ReopenReturnForRecheckTx(ctx, tx, row.OrderID, &reviewerID, roleUpper, note)
			if err != nil {
				return err
			}
			if !ok {
				return httpx.Biz("订单状态已变更，无法驳回")
			}
			if err := s.repo.RejectInspection(ctx, tx, inspectionID, reviewerID, note, reviewTime); err != nil {
				return err
			}
		}
		detail, err := s.repo.Detail(ctx, tx, inspectionID)
		if err != nil {
			return err
		}
		detail.OrderNo = o.OrderNo
		result = detail
		return nil
	})
	return result, err
}

// Latest 用户查看当前订单最近一次还车检查单；从未提交返回 nil（data 为空）。
func (s *Service) Latest(ctx context.Context, userID int64, orderNo string) (*Detail, error) {
	o, err := s.repo.FindOrderByNo(ctx, nil, orderNo, false)
	if err != nil {
		return nil, err
	}
	if o == nil || o.UserID != userID {
		return nil, httpx.Biz("订单不存在")
	}
	id, err := s.repo.LatestInspectionIDByOrder(ctx, nil, o.ID)
	if err != nil {
		return nil, err
	}
	if id == nil {
		return nil, nil
	}
	return s.repo.Detail(ctx, nil, *id)
}

// History 车商/管理员查看某订单检查单历史（按 id 倒序）。
func (s *Service) History(ctx context.Context, reviewerID int64, role, orderNo string) ([]Detail, error) {
	o, err := s.repo.FindOrderByNo(ctx, nil, orderNo, false)
	if err != nil {
		return nil, err
	}
	if o == nil {
		return nil, httpx.Biz("订单不存在")
	}
	roleUpper := strings.ToUpper(role)
	if roleUpper == "MERCHANT" {
		mid, err := s.repo.MerchantIDByUserID(ctx, nil, reviewerID)
		if err != nil {
			return nil, err
		}
		if mid == nil || o.MerchantID == nil || *o.MerchantID != *mid {
			return nil, httpx.Biz("无权查看其他车商订单的检查单")
		}
	} else if roleUpper != "ADMIN" {
		return nil, httpx.Biz("无权限查看检查单历史")
	}
	ids, err := s.repo.InspectionIDsByOrder(ctx, nil, o.ID)
	if err != nil {
		return nil, err
	}
	return s.detailsByIDs(ctx, ids)
}

func (s *Service) detailsByIDs(ctx context.Context, ids []int64) ([]Detail, error) {
	result := make([]Detail, 0, len(ids))
	for _, id := range ids {
		d, err := s.repo.Detail(ctx, nil, id)
		if err != nil {
			return nil, err
		}
		result = append(result, *d)
	}
	return result, nil
}

// PendingForMerchant 车商待审核检查单；账号没有车商资料返回空数组。
func (s *Service) PendingForMerchant(ctx context.Context, userID int64) ([]Detail, error) {
	mid, err := s.repo.MerchantIDByUserID(ctx, nil, userID)
	if err != nil {
		return nil, err
	}
	if mid == nil {
		return []Detail{}, nil
	}
	ids, err := s.repo.PendingIDsForMerchant(ctx, nil, *mid)
	if err != nil {
		return nil, err
	}
	return s.detailsByIDs(ctx, ids)
}

// PendingForAdmin 管理员待审核检查单（全部）。
func (s *Service) PendingForAdmin(ctx context.Context) ([]Detail, error) {
	ids, err := s.repo.PendingIDsForAdmin(ctx, nil)
	if err != nil {
		return nil, err
	}
	return s.detailsByIDs(ctx, ids)
}

// Photo 读取检查单照片原图；仅租客本人、所属车商或平台管理员可访问。
func (s *Service) Photo(ctx context.Context, photoID, userID int64, role string) (*PhotoContent, error) {
	owner, err := s.repo.PhotoOwner(ctx, nil, photoID)
	if err != nil {
		return nil, err
	}
	if owner == nil {
		return nil, httpx.Biz("检查照片不存在")
	}
	roleUpper := strings.ToUpper(role)
	allowed := roleUpper == "ADMIN" || owner.UserID == userID
	if !allowed && roleUpper == "MERCHANT" && owner.MerchantID != nil {
		mid, err := s.repo.MerchantIDByUserID(ctx, nil, userID)
		if err != nil {
			return nil, err
		}
		allowed = mid != nil && *mid == *owner.MerchantID
	}
	if !allowed {
		return nil, httpx.Biz("无权查看该检查照片")
	}
	if !strings.HasPrefix(owner.ObjectKey, "inspection-staging/") {
		return nil, httpx.Biz("检查照片存储位置无效")
	}
	bytes, err := s.blob.Load(ctx, owner.ObjectKey)
	if err != nil {
		return nil, err
	}
	return &PhotoContent{Bytes: bytes, ContentType: owner.ContentType, OriginName: owner.OriginName}, nil
}

// CleanupExpired 清理超过 24 小时且未被引用的暂存文件与元数据，单条独立事务。
func (s *Service) CleanupExpired(ctx context.Context) {
	cutoff := s.now().Add(-StagingTTL)
	ids, err := s.repo.ExpiredStagingIDs(ctx, cutoff, 200)
	if err != nil {
		slog.Warn("检查照片暂存清理：查询过期记录失败: " + err.Error())
		return
	}
	cleaned := 0
	for _, id := range ids {
		ok, err := s.CleanupOne(ctx, id)
		if err != nil {
			slog.Warn("检查照片暂存清理失败 id="+itoa(id)+": "+err.Error(), "id", id, "err", err)
			continue
		}
		if ok {
			cleaned++
		}
	}
	if cleaned > 0 {
		slog.Info("检查照片暂存清理：已清理过期暂存 " + itoa(int64(cleaned)) + " 条")
	}
}

// CleanupOne 清理单条过期暂存（独立事务）；返回是否删除了暂存记录。
func (s *Service) CleanupOne(ctx context.Context, id int64) (bool, error) {
	done := false
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		row, err := s.repo.LockStagingByID(ctx, tx, id)
		if err != nil {
			return err
		}
		if row == nil {
			return nil
		}
		used, err := s.repo.CountPhotoByKey(ctx, tx, row.ObjectKey)
		if err != nil {
			return err
		}
		if used == 0 && strings.HasPrefix(row.ObjectKey, "inspection-staging/") {
			// 文件不存在视为成功；I/O 失败必须回滚并保留元数据，留待下次重试。
			if err := s.blob.DeleteStrict(ctx, row.ObjectKey); err != nil {
				return err
			}
		}
		if err := s.repo.DeleteStagingByID(ctx, tx, id); err != nil {
			return err
		}
		done = true
		return nil
	})
	return done, err
}
