package merchant

import (
	"context"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
)

var maxMoney = decimal.RequireFromString("99999999.99")

// Cars 对应 MerchantMapper.cars：分页默认 size 10，夹到 1–50；可按 status / title OR plate 过滤，按 id 倒序。
func (s *Service) Cars(ctx context.Context, userID int64, page, size int, status *int, keyword *string) (httpx.PageResult[CarListItem], error) {
	m, err := s.requireApproved(ctx, nil, userID)
	if err != nil {
		return httpx.PageResult[CarListItem]{}, err
	}
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 1
	}
	if size > 50 {
		size = 50
	}
	total, err := s.repo.CountCars(ctx, nil, m.ID, status, keyword)
	if err != nil {
		return httpx.PageResult[CarListItem]{}, err
	}
	items, err := s.repo.ListCars(ctx, nil, m.ID, status, keyword, size, (page-1)*size)
	if err != nil {
		return httpx.PageResult[CarListItem]{}, err
	}
	if items == nil {
		items = []CarListItem{}
	}
	return httpx.PageResult[CarListItem]{
		Records: items,
		Total:   total,
		Page:    int64(page),
		Size:    int64(size),
	}, nil
}

// CreateCar 对应 MerchantService.createCar：事务内校验车商资质与 CarReq，插入后返回规范化请求内容。
func (s *Service) CreateCar(ctx context.Context, userID int64, req *CarReq) (*CarView, error) {
	var result *CarView
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		m, err := s.requireApproved(ctx, tx, userID)
		if err != nil {
			return err
		}
		normalized, view, err := s.toCarMap(ctx, tx, m.ID, req)
		if err != nil {
			return err
		}
		id, err := s.repo.InsertCar(ctx, tx, normalized)
		if err != nil {
			if store.IsDuplicateKey(err) {
				return httpx.Biz("车牌已被其他车辆使用")
			}
			return err
		}
		view.ID = id
		view.MerchantID = m.ID
		result = view
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// UpdateCar 对应 MerchantService.updateCar：归属校验 → 校验/规范化 → 整体覆盖；
// 编辑后 status=0、audit_status=0、audit_remark=NULL；影响行数为 0 不报错。
func (s *Service) UpdateCar(ctx context.Context, userID, carID int64, req *CarReq) (*CarView, error) {
	var result *CarView
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		m, err := s.requireApproved(ctx, tx, userID)
		if err != nil {
			return err
		}
		if err := s.requireCarOwner(ctx, tx, m.ID, carID); err != nil {
			return err
		}
		normalized, view, err := s.toCarMap(ctx, tx, m.ID, req)
		if err != nil {
			return err
		}
		normalized.ID = carID
		normalized.MerchantID = m.ID
		if _, err := s.repo.UpdateCar(ctx, tx, normalized); err != nil {
			if store.IsDuplicateKey(err) {
				return httpx.Biz("车牌已被其他车辆使用")
			}
			return err
		}
		view.ID = carID
		view.MerchantID = m.ID
		result = view
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// CarDetail 对应 MerchantService.carDetail：车商查看自己名下车辆的完整信息（不受上下架/审核状态限制）。
func (s *Service) CarDetail(ctx context.Context, userID, carID int64) (*CarDetail, error) {
	m, err := s.requireApproved(ctx, nil, userID)
	if err != nil {
		return nil, err
	}
	if err := s.requireCarOwner(ctx, nil, m.ID, carID); err != nil {
		return nil, err
	}
	detail, err := s.repo.CarDetail(ctx, nil, carID)
	if err != nil {
		return nil, err
	}
	if detail == nil {
		return nil, httpx.Biz("车辆不存在")
	}
	return detail, nil
}

// ChangeCarStatus 对应 MerchantService.changeCarStatus：仅 0/1/2，且车辆必须已审核通过（条件更新）。
func (s *Service) ChangeCarStatus(ctx context.Context, userID, carID int64, status *int) error {
	return s.runTx(ctx, func(tx *sqlx.Tx) error {
		m, err := s.requireApproved(ctx, tx, userID)
		if err != nil {
			return err
		}
		if status == nil || (*status != CarStatusOffline && *status != CarStatusOnline && *status != CarStatusMaintenance) {
			return httpx.Biz("车辆状态只能是 0下架 / 1上架 / 2维护")
		}
		rows, err := s.repo.UpdateCarStatus(ctx, tx, carID, m.ID, *status)
		if err != nil {
			return err
		}
		if rows == 0 {
			return httpx.Biz("车辆不存在或尚未通过审核")
		}
		return nil
	})
}

// toCarMap 逐项校验并规范化 CarReq（校验顺序与 MerchantService.toCarMap 完全一致）。
// 返回数据库写入参数与规范化后的响应视图。
func (s *Service) toCarMap(ctx context.Context, tx *sqlx.Tx, merchantID int64, req *CarReq) (*carWrite, *CarView, error) {
	if req == nil || javaIsBlank(req.Title) {
		return nil, nil, httpx.Biz("车辆名称不能为空")
	}
	title := javaTrim(req.Title)
	if utf16Len(title) > 120 {
		return nil, nil, httpx.Param("车辆名称长度不能超过 120 个字符")
	}
	if req.StoreID == nil || req.CityCode == nil || javaIsBlank(*req.CityCode) {
		return nil, nil, httpx.Biz("取车网点与城市不能为空")
	}
	cityCode := javaTrim(*req.CityCode)
	if utf16Len(cityCode) > 20 {
		return nil, nil, httpx.Param("城市编码长度不能超过 20 个字符")
	}
	if req.DayPrice == nil || req.DayPrice.Sign() <= 0 {
		return nil, nil, httpx.Biz("日租金必须大于 0")
	}
	if -int(req.DayPrice.Exponent()) > 2 {
		return nil, nil, httpx.Param("日租金最多保留两位小数")
	}
	if req.DayPrice.Cmp(maxMoney) > 0 {
		return nil, nil, httpx.Param("日租金超出允许范围")
	}
	if req.Deposit != nil && req.Deposit.Sign() < 0 {
		return nil, nil, httpx.Biz("押金不能为负数")
	}
	if req.Deposit != nil && -int(req.Deposit.Exponent()) > 2 {
		return nil, nil, httpx.Param("押金最多保留两位小数")
	}
	if req.Deposit != nil && req.Deposit.Cmp(maxMoney) > 0 {
		return nil, nil, httpx.Param("押金超出允许范围")
	}
	if req.PlateNo == nil || javaIsBlank(*req.PlateNo) {
		return nil, nil, httpx.Biz("车牌号不能为空")
	}
	plateNo := javaTrim(*req.PlateNo)
	if utf16Len(plateNo) > 20 {
		return nil, nil, httpx.Biz("车牌号长度不能超过 20 个字符")
	}
	stores, err := s.repo.ListStores(ctx, tx, merchantID)
	if err != nil {
		return nil, nil, err
	}
	storeOK := false
	for _, st := range stores {
		if st.ID == *req.StoreID {
			storeOK = true
			break
		}
	}
	if !storeOK {
		return nil, nil, httpx.Biz("取车网点不属于当前车商")
	}
	category := 1
	if req.Category != nil {
		category = *req.Category
	}
	if category < 1 || category > 6 {
		return nil, nil, httpx.Biz("车型分类不合法")
	}
	seatNum := 5
	if req.SeatNum != nil {
		seatNum = *req.SeatNum
	}
	if seatNum < 1 || seatNum > 9 {
		return nil, nil, httpx.Biz("座位数必须在 1-9 之间")
	}
	gearbox := 1
	if req.Gearbox != nil {
		gearbox = *req.Gearbox
	}
	if gearbox != 1 && gearbox != 2 {
		return nil, nil, httpx.Biz("变速箱类型不合法")
	}
	energy := 1
	if req.Energy != nil {
		energy = *req.Energy
	}
	if energy < 1 || energy > 3 {
		return nil, nil, httpx.Biz("能源类型不合法")
	}
	var displacement *string
	if req.Displacement != nil {
		v := javaTrim(*req.Displacement)
		displacement = &v
		if utf16Len(v) > 20 {
			return nil, nil, httpx.Param("排量/续航长度不能超过 20 个字符")
		}
	}
	coverImg := ""
	if req.CoverImg != nil {
		coverImg = javaTrim(*req.CoverImg)
	}
	if utf16Len(coverImg) > 255 {
		return nil, nil, httpx.Param("封面图片地址不能超过 255 个字符")
	}
	description := req.Description
	if description != nil && utf16Len(*description) > 2000 {
		return nil, nil, httpx.Param("车辆描述不能超过 2000 字")
	}
	var tags *string
	if req.Tags != nil {
		v := javaTrim(*req.Tags)
		if v != "" {
			tags = &v
		}
	}
	if tags != nil {
		if utf16Len(*tags) > 255 {
			return nil, nil, httpx.Param("车辆标签总长度不能超过 255 个字符")
		}
		if countTags(*tags) > 10 {
			return nil, nil, httpx.Param("车辆标签最多 10 个")
		}
	}

	deposit := decimal.Zero
	if req.Deposit != nil {
		deposit = *req.Deposit
	}
	mileage := 0
	if req.Mileage != nil {
		mileage = *req.Mileage
	}

	storeID := *req.StoreID
	cityCodeVal := cityCode
	plateNoVal := plateNo
	categoryVal := category
	seatVal := seatNum
	gearboxVal := gearbox
	energyVal := energy
	coverVal := coverImg
	dayPriceVal := *req.DayPrice
	depositVal := deposit
	mileageVal := mileage

	write := &carWrite{
		MerchantID:      merchantID,
		Title:           title,
		StoreID:         storeID,
		CityCode:        cityCodeVal,
		BrandID:         req.BrandID,
		SeriesID:        req.SeriesID,
		Category:        categoryVal,
		PlateNo:         plateNoVal,
		SeatNum:         seatVal,
		Gearbox:         gearboxVal,
		Energy:          energyVal,
		Displacement:    displacement,
		DayPrice:        dayPriceVal,
		Deposit:         depositVal,
		Mileage:         mileageVal,
		RegisterDate:    req.RegisterDate,
		InsuranceExpire: req.InsuranceExpire,
		InspectExpire:   req.InspectExpire,
		CoverImg:        coverVal,
		Description:     description,
		Tags:            tags,
	}
	view := &CarView{
		CarReq: CarReq{
			Title:           title,
			StoreID:         &storeID,
			CityCode:        &cityCodeVal,
			BrandID:         req.BrandID,
			SeriesID:        req.SeriesID,
			Category:        &categoryVal,
			PlateNo:         &plateNoVal,
			SeatNum:         &seatVal,
			Gearbox:         &gearboxVal,
			Energy:          &energyVal,
			Displacement:    displacement,
			DayPrice:        &dayPriceVal,
			Deposit:         &depositVal,
			Mileage:         &mileageVal,
			RegisterDate:    req.RegisterDate,
			InsuranceExpire: req.InsuranceExpire,
			InspectExpire:   req.InspectExpire,
			CoverImg:        &coverVal,
			Description:     description,
			Tags:            tags,
		},
		MerchantID: merchantID,
	}
	return write, view, nil
}

// countTags 统计以英文逗号或中文逗号分隔的非空标签数量（对应 Java split("[,，]") 后 trim 过滤非空）。
func countTags(tags string) int {
	count := 0
	for _, part := range strings.FieldsFunc(tags, func(r rune) bool { return r == ',' || r == '，' }) {
		if javaTrim(part) != "" {
			count++
		}
	}
	return count
}
