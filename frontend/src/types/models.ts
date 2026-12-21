import type { Role } from './enums'
export type { Role, AuthUser } from './enums'

export interface PageResult<T> {
  records: T[]
  total: number
  page?: number
  size?: number
}

/* ---------- auth ---------- */
export interface LoginReq {
  username: string
  password: string
}

export interface RegisterReq {
  username: string
  password: string
  nickname?: string
}

export interface TokenPayload {
  token: string
  userId: number | string
  username: string
  nickname?: string | null
  role: Role
}

export interface MeData {
  id?: number
  userId?: number
  username?: string
  nickname?: string | null
  phone?: string | null
  avatar?: string | null
  role?: Role
  authStatus?: number
}

/* ---------- public data ---------- */
export interface Brand {
  id: number
  name: string
  logo?: string | null
  initial?: string | null
}

export interface InsurancePackage {
  id: number
  name: string
  price: number
  coverage?: string | null
}

export interface PublicStore {
  id: number
  name: string
  cityCode: string
  address?: string | null
  lng?: number | null
  lat?: number | null
  phone?: string | null
  supportReturn: number
}

/* ---------- car ---------- */
export interface CarItem {
  id: number
  title: string
  coverImg?: string | null
  dayPrice: number
  deposit: number
  seatNum?: number | null
  gearbox?: number | null
  energy?: number | null
  displacement?: string | null
  category?: number | null
  tags?: string | null
  score?: number | null
  rentCount?: number | null
  cityCode: string
  storeName?: string | null
  reason?: string
}

export interface RecommendCard extends CarItem {
  reason?: string
}

export interface CarDetail extends CarItem {
  mileage?: number | null
  description?: string | null
  merchantId: number
  storeId: number
  brandId?: number | null
  seriesId?: number | null
  registerDate?: string | null
  insuranceExpire?: string | null
  inspectExpire?: string | null
  storeAddress?: string | null
  plateNo?: string | null
  status?: number
  auditStatus?: number
  auditRemark?: string | null
}

export interface CarQuery {
  cityCode?: string
  category?: number | null
  brandId?: number | null
  seats?: number
  minPrice?: number | null
  maxPrice?: number | null
  keyword?: string
  sort?: string
  startDate?: string
  endDate?: string
  page?: number
  size?: number
}

export interface CalendarDay {
  bizDate: string
  status: number
  price: number
}

export interface ReviewItem {
  id: number
  score: number
  content?: string | null
  images?: string | null
  reply?: string | null
  createTime: string
  nickname: string
}

/* ---------- favorite / appointment ---------- */
export interface FavoriteItem {
  carId: number
  createTime: string
  title: string
  coverImg?: string | null
  dayPrice: number
  deposit: number
  seatNum?: number | null
  category?: number | null
  tags?: string | null
  score?: number | null
  cityCode: string
}

export interface AppointmentItem {
  id: number
  carId: number
  carTitle: string
  coverImg?: string | null
  storeId?: number | null
  storeName?: string | null
  appointTime: string
  type: number
  status: number
  remark?: string | null
  createTime: string
}

export interface AppointmentCreateReq {
  carId: number
  storeId?: number | null
  appointTime: string
  type?: number
  remark?: string
}

/* ---------- order / contract ---------- */
export interface OrderPreview {
  carId: number
  carTitle: string
  days: number
  dayPrice: number
  rentAmount: number
  insuranceAmount: number
  oneWayFee: number
  discountAmount: number
  depositAmount: number
  totalAmount: number
  memberLevel?: string
  memberLevelName?: string
  memberDiscount?: number
  couponDiscount?: number
  userCouponId?: number
  couponName?: string
}

export interface OrderPreviewReq {
  carId: number
  startTime: string
  endTime: string
  insuranceId?: number | string | null
  returnStoreId?: number | null
  couponId?: number | string | null
}

export interface OrderCreateReq {
  carId: number
  startTime: string
  endTime: string
  insuranceId?: number | string | null
  returnStoreId?: number | null
  couponId?: number | string | null
}

export interface OrderTimelineItem {
  fromStatus?: number
  toStatus?: number
  operatorType?: string
  reason?: string
  createTime?: string
}

export interface OrderListItem {
  id: number
  orderNo: string
  userId?: number
  merchantId?: number
  carId: number
  carTitle?: string
  storeId?: number
  returnStoreId?: number
  startTime: string
  endTime: string
  rentDays: number
  dayPrice?: number
  rentAmount?: number
  insuranceAmount?: number
  oneWayFee?: number
  discountAmount?: number
  depositAmount?: number
  totalAmount: number
  status: number
  payTime?: string
  payType?: number
  payNo?: string
  pickupTime?: string
  pickupMileage?: number | null
  pickupEnergy?: number | null
  returnTime?: string
  returnMileage?: number | null
  cancelReason?: string
  remark?: string
  createTime?: string
  paidAmount?: number
  changeFee?: number
  cancelFee?: number
  lateFee?: number
  earlyRefund?: number
  cleaningFee?: number
  energyFee?: number
  extraFee?: number
  depositDeducted?: number
  settledAmount?: number | null
  refundAmount?: number
  settledTime?: string
  settlementNote?: string
  growthEarned?: number
  pointsEarned?: number
  memberLevel?: string
  memberDiscount?: number
  couponDiscount?: number
  couponName?: string
  userCouponId?: number
  carCover?: string | null
  carCategory?: number | null
}

export interface OrderDetail extends OrderListItem {
  statusLabel?: string
  timeline?: OrderTimelineItem[]
  idempotentReplay?: boolean
  unchanged?: boolean
}

export interface OrderRenewPreview {
  orderNo: string
  currentEndTime?: string
  newEndTime?: string
  dayPrice: number
  extraDays: number
  rentAmount: number
  insuranceAmount: number
  payableAmount: number
  available: boolean
  reason?: string
}

export interface Contract {
  id: number
  contractNo: string
  orderId?: number
  userId?: number
  content?: string
  signName?: string | null
  signTime?: string | null
  signIp?: string | null
  status: number
  versionNo: number
  fileUrl?: string | null
  fileSha256?: string
  signDigest?: string
  signCertSn?: string
  voidReason?: string | null
  voidTime?: string | null
  createTime?: string
}

export interface ContractVerifyResult {
  valid: boolean
  algorithm?: string
  fileSha256?: string
  recordedSha256?: string
  signDigest?: string
  signCertSn?: string
  versionNo?: number
  status?: number
}

/* ---------- wallet / benefits ---------- */
export interface WalletBalance {
  balance?: number | string
  frozen?: number | string
}

export interface WalletFlowItem {
  id?: number
  createTime?: string
  type: number
  amount: number
  balanceAfter?: number | string
  remark?: string
}

export interface BenefitLevel {
  code: string
  name: string
  benefits?: string
  minGrowth?: number
}

export interface BenefitProfile {
  levelCode: string
  levelName: string
  benefits?: string
  growth?: number
  points?: number
  couponCount?: number
  nextLevel?: BenefitLevel | null
  growthToNext?: number
  levelProgress?: number
  discountPercent?: number
  pointsMultiplier?: number
  levels?: BenefitLevel[]
}

export interface BenefitLedgerItem {
  kind: string
  changeValue: number
  balanceAfter?: number
  remark?: string
  createTime?: string
}

export interface BenefitCouponTemplate {
  id: number
  name: string
  amount: number
  minSpend: number
  validDays: number
  description?: string
  remainingStock: number
  perUserLimit: number
  claimedByMe: number
  canClaim: boolean
}

export interface BenefitCoupon {
  id: number
  name: string
  amount: number
  minSpend: number
  status: string
  description?: string
  expireTime?: string
  orderId?: number | null
}

/* ---------- fee rules ---------- */
export interface FeeRuleItem {
  id: number
  ruleCode: string
  name: string
  ruleType: string
  unit: string
  value: number
  minValue?: number | null
  maxValue?: number | null
  enabled: boolean
  description?: string
}

/* ---------- inspection ---------- */
export interface InspectionPhoto {
  id: number
  category: string
  originName: string
  contentType?: string
  sizeBytes?: number
  sha256?: string
  createTime?: string
}

export interface InspectionDetail {
  id: number
  orderId?: number
  type?: string
  submitterId?: number
  mileage?: number | null
  energyLevel?: number | null
  cleanliness?: 'CLEAN' | 'DIRTY' | string
  damageFlag?: boolean
  damageDesc?: string | null
  damageAmount?: number | null
  photoCount?: number
  status: 'PENDING' | 'APPROVED' | 'REJECTED' | string
  reviewerId?: number | null
  reviewRemark?: string | null
  reviewTime?: string | null
  createTime?: string
  orderNo: string
  orderStatus?: number
  userId?: number
  photos?: InspectionPhoto[]
  abnormal?: boolean
  autoSettled?: boolean
}

export interface InspectionPhotoReq {
  category: string
  objectKey: string
}

export interface InspectionSubmitReq {
  type?: 'RETURN'
  mileage: number
  energyLevel: number
  cleanliness: 'CLEAN' | 'DIRTY' | string
  damageFlag: boolean
  damageDesc?: string
  photos: InspectionPhotoReq[]
}

export interface InspectionReviewReq {
  approved: boolean
  remark?: string
  damageAmount?: number
}

export interface InspectionUploadData {
  objectKey: string
  category: string
  originName: string
  contentType: string
  sizeBytes: number
  sha256: string
}

export interface PhotoUploadSlot {
  key: string
  title: string
  hint?: string
  category: string
  objectKey: string
  preview: string
  uploading: boolean
}

export interface PhotoUploaderExpose {
  getState: () => { slots: PhotoUploadSlot[]; uploading: PhotoUploadSlot[] }
}

/* ---------- merchant ---------- */
export interface MerchantInfo {
  id: number
  userId?: number
  name: string
  licenseNo: string
  licenseImg?: string | null
  legalPerson: string
  contactPhone: string
  cityCode?: string | null
  address?: string | null
  intro?: string | null
  auditStatus: number
  auditRemark?: string | null
  score?: number
  status?: number
  createTime?: string
}

export interface MerchantStore {
  id: number
  name: string
  cityCode: string
  address?: string | null
  lng?: number | null
  lat?: number | null
  phone?: string | null
  openTime?: string
  closeTime?: string
  supportReturn?: number
  status?: number
  merchantName?: string | null
}

export interface MerchantProfile {
  merchant?: MerchantInfo
  stores?: MerchantStore[]
}

export interface MerchantApplyReq {
  name: string
  licenseNo: string
  legalPerson: string
  contactPhone: string
  licenseImg?: string
  cityCode?: string
  address?: string
  intro?: string
}

export interface MerchantRecentOrder {
  orderNo: string
  carTitle?: string
  startTime?: string
  endTime?: string
  totalAmount?: number
  status: number
  userName?: string
  createTime?: string
}

export interface MerchantDashboard {
  merchantName?: string
  cars?: {
    carCount?: number
    onlineCarCount?: number
    maintenanceCarCount?: number
  }
  orders?: {
    orderCount?: number
    pendingPayCount?: number
    pendingPickupCount?: number
    rentingCount?: number
    finishedCount?: number
    revenue?: number | string
  }
  recentOrders?: MerchantRecentOrder[]
}

export interface MerchantCarItem {
  id: number
  title: string
  category?: number
  plateNo?: string
  seatNum?: number
  gearbox?: number
  energy?: number
  displacement?: string | null
  dayPrice: number
  deposit: number
  mileage?: number
  coverImg?: string | null
  tags?: string | null
  status: number
  auditStatus: number
  auditRemark?: string | null
  rentCount?: number
  createTime?: string
  storeName?: string | null
}

export interface MerchantCarDetail extends CarDetail {
  plateNo?: string | null
  status: number
  auditStatus: number
  auditRemark?: string | null
}

export interface MerchantCarReq {
  title: string
  storeId: number | null
  cityCode: string
  brandId?: number | null
  seriesId?: number | null
  category: number
  plateNo: string
  seatNum: number
  gearbox: number
  energy: number
  displacement?: string
  dayPrice: number | null
  deposit: number | null
  mileage: number | null
  registerDate?: string | null
  insuranceExpire?: string | null
  inspectExpire?: string | null
  coverImg?: string
  description?: string
  tags?: string
}

export interface MerchantCarCalendarReq {
  from: string
  to: string
  price?: number | null
  status?: number
}

export interface MerchantOrderItem {
  orderNo: string
  carTitle?: string
  startTime?: string
  endTime?: string
  rentDays?: number
  totalAmount?: number
  depositAmount?: number
  status: number
  pickupTime?: string
  returnTime?: string
  createTime?: string
  userName?: string
  userPhone?: string
}

export interface MerchantAppointmentItem {
  id: number
  appointTime: string
  type: number
  status: number
  remark?: string | null
  createTime?: string
  carId?: number
  carTitle?: string
  userName?: string
  userPhone?: string
}

export interface PickupReq {
  mileage: number
  energyLevel: number
}

/* ---------- admin ---------- */
export interface AdminOverview {
  userCount?: number
  carCount?: number
  orderCount?: number
  gmv?: number | string
  pendingMerchants?: number
  pendingCars?: number
  todayOrders?: number
}

export interface AdminTrendItem {
  bizDate: string
  orders: number
  revenue: number
}

export interface AdminCategoryItem {
  category: number
  total: number
}

export interface AdminCityItem {
  cityCode: string
  total: number
}

export interface AdminAiSummary {
  calls?: number
  successCalls?: number
  failedCalls?: number
}

export interface AdminAiTool {
  toolName: string
  calls: number
  successCount: number
  avgCost: number
}

export interface AdminAiData {
  summary?: AdminAiSummary
  tools?: AdminAiTool[]
}

export interface AdminMerchantItem extends MerchantInfo {
  username?: string
  nickname?: string
  phone?: string
}

export interface AdminCarItem {
  id: number
  title: string
  merchantId?: number
  merchantName?: string
  cityCode?: string
  category?: number
  dayPrice?: number
  deposit?: number
  status?: number
  auditStatus?: number
  auditRemark?: string | null
  createTime?: string
}

export interface AdminOrderItem {
  orderNo: string
  carTitle?: string
  startTime?: string
  endTime?: string
  rentDays?: number
  totalAmount?: number
  depositAmount?: number
  status: number
  createTime?: string
  cancelReason?: string | null
  userName?: string
  userPhone?: string
  merchantName?: string | null
}

export interface AdminUserItem {
  id: number
  username: string
  nickname?: string | null
  phone?: string | null
  role: string
  status: number
  authStatus?: number
  createTime?: string
}

export interface AdminConfigItem {
  configKey: string
  configValue?: string | null
  encrypted: number
  remark?: string
  editValue?: string
}

export interface AdminStoreItem extends MerchantStore {
  merchantId: number
  merchantName?: string | null
  address?: string | null
  lng?: number | null
  lat?: number | null
  phone?: string | null
  openTime?: string
  closeTime?: string
  supportReturn: number
  status: number
}

export interface AuditReq {
  status: 1 | 2
  remark?: string
}

export interface AdminStoreReq {
  merchantId: number | null
  name: string
  cityCode: string
  address?: string | null
  phone?: string | null
  lng?: number | null
  lat?: number | null
  openTime: string
  closeTime: string
  supportReturn: number
  status: number
}

/* ---------- AI ---------- */
export interface AISession {
  sessionId: string
  title?: string
  messageCount?: number
  createTime?: string
  updateTime?: string
}

export interface AIMessage {
  role: string
  content: string
}

export interface CarCard {
  carId: number | string
  title: string
  price: number | string
  cover?: string
}
