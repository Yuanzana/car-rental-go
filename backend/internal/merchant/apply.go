package merchant

import (
	"context"

	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/platform/httpx"
)

// ApplyReq 对应 MerchantController.ApplyReq（8 个可空字符串字段）。
// 指针用于区分缺省/null 与空串：可选字段空串写入 ""，缺省写入 NULL（与 Jackson/MyBatis 一致）。
type ApplyReq struct {
	Name         *string `json:"name"`
	LicenseNo    *string `json:"licenseNo"`
	LicenseImg   *string `json:"licenseImg"`
	LegalPerson  *string `json:"legalPerson"`
	ContactPhone *string `json:"contactPhone"`
	CityCode     *string `json:"cityCode"`
	Address      *string `json:"address"`
	Intro        *string `json:"intro"`
}

// validateApplyReq 复刻 ApplyReq 上的 Jakarta Bean Validation：
// 字段声明顺序 name → licenseNo → licenseImg → legalPerson → contactPhone → cityCode → address → intro，
// 每个字段只有 @Size(max=…)，null 通过；超长返回 400 字段错误 "<field> 个数必须在0和N之间"。
func validateApplyReq(req *ApplyReq) error {
	type rule struct {
		field string
		value *string
		max   int
	}
	rules := []rule{
		{"name", req.Name, 50},
		{"licenseNo", req.LicenseNo, 50},
		{"licenseImg", req.LicenseImg, 255},
		{"legalPerson", req.LegalPerson, 30},
		{"contactPhone", req.ContactPhone, 20},
		{"cityCode", req.CityCode, 20},
		{"address", req.Address, 255},
		{"intro", req.Intro, 1000},
	}
	for _, r := range rules {
		if r.value != nil && utf16Len(*r.value) > r.max {
			return &httpx.FieldError{Field: r.field, Message: "个数必须在0和" + itoa(r.max) + "之间"}
		}
	}
	return nil
}

// Profile 对应 MerchantService.profile：任意登录用户查看自己的车商资料与营业中网点。
func (s *Service) Profile(ctx context.Context, userID int64) (*ProfileData, error) {
	return s.profile(ctx, nil, userID)
}

func (s *Service) profile(ctx context.Context, tx *sqlx.Tx, userID int64) (*ProfileData, error) {
	m, err := s.repo.FindMerchantByUserID(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	data := &ProfileData{Stores: []Store{}}
	if m == nil {
		return data, nil
	}
	data.Merchant = m
	stores, err := s.repo.ListStores(ctx, tx, m.ID)
	if err != nil {
		return nil, err
	}
	if stores == nil {
		stores = []Store{}
	}
	data.Stores = stores
	return data, nil
}

// Apply 对应 MerchantService.apply：首次申请插入（audit_status=0, status=1）；
// 被驳回（audit_status=2）时覆盖资料并重置为待审，licenseImg 为空沿用旧图；
// 待审或已通过时拒绝重复提交。整个流程在同一事务内并返回最新 profile。
func (s *Service) Apply(ctx context.Context, userID int64, req ApplyReq) (*ProfileData, error) {
	if req.Name == nil || javaIsBlank(*req.Name) {
		return nil, httpx.Biz("车商名称不能为空")
	}
	if req.LicenseNo == nil || javaIsBlank(*req.LicenseNo) {
		return nil, httpx.Biz("营业执照号不能为空")
	}
	if req.LegalPerson == nil || javaIsBlank(*req.LegalPerson) {
		return nil, httpx.Biz("法人姓名不能为空")
	}
	if req.ContactPhone == nil || javaIsBlank(*req.ContactPhone) {
		return nil, httpx.Biz("联系电话不能为空")
	}
	var trimmedLicenseImg *string
	if req.LicenseImg != nil {
		v := javaTrim(*req.LicenseImg)
		trimmedLicenseImg = &v
		// 与 Java 一致：长度按 UTF-16 码元计数（通常已被控制器 @Size(max=255) 提前拦截）
		if utf16Len(v) > 255 {
			return nil, httpx.Param("营业执照图片地址不能超过 255 个字符")
		}
	}

	var result *ProfileData
	err := s.runTx(ctx, func(tx *sqlx.Tx) error {
		existing, err := s.repo.FindMerchantByUserID(ctx, tx, userID)
		if err != nil {
			return err
		}
		p := merchantApply{
			UserID:       userID,
			Name:         javaTrim(*req.Name),
			LicenseNo:    javaTrim(*req.LicenseNo),
			LicenseImg:   trimmedLicenseImg,
			LegalPerson:  javaTrim(*req.LegalPerson),
			ContactPhone: javaTrim(*req.ContactPhone),
			CityCode:     req.CityCode,
			Address:      req.Address,
			Intro:        req.Intro,
		}
		if existing != nil {
			// 被驳回的申请允许修改后重新提交；待审 / 已通过的不允许重复提交
			if existing.AuditStatus != AuditRejected {
				return httpx.Biz("已提交过入驻申请，请勿重复提交")
			}
			if _, err := s.repo.UpdateMerchantProfile(ctx, tx, existing.ID, p); err != nil {
				return err
			}
		} else {
			if err := s.repo.InsertMerchant(ctx, tx, p); err != nil {
				return err
			}
		}
		data, err := s.profile(ctx, tx, userID)
		if err != nil {
			return err
		}
		result = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
