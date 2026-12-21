import { request } from '../client'
import type {
  BenefitCoupon,
  BenefitCouponTemplate,
  BenefitLedgerItem,
  BenefitProfile
} from '../../types/models'

export const benefitApi = {
  profile: () => request<BenefitProfile>('/api/benefits/profile'),
  ledger: () => request<BenefitLedgerItem[]>('/api/benefits/ledger'),
  couponTemplates: () => request<BenefitCouponTemplate[]>('/api/benefits/coupon-templates'),
  coupons: (status = 'UNUSED') =>
    request<BenefitCoupon[]>('/api/benefits/coupons', { query: { status } }),
  claim: (templateId: number | string) =>
    request<unknown>(`/api/benefits/coupons/${templateId}/claim`, { method: 'POST' })
}
