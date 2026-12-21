export type Role = 'CUSTOMER' | 'MERCHANT' | 'ADMIN'

export interface AuthUser {
  userId: number | string | null
  username: string
  nickname: string
  role: Role
}

export const ORDER_STATUS: Record<number, string> = {
  10: '待支付',
  20: '待取车',
  30: '租用中',
  40: '待还车',
  50: '已完成',
  60: '已取消',
  70: '退款中',
  80: '已退款',
  90: '异常'
}

export type TagType = 'primary' | 'success' | 'info' | 'warning' | 'danger'

export function orderTagType(status: number): TagType {
  if (status === 10) return 'warning'
  if (status === 20) return 'primary'
  if (status === 50) return 'success'
  if (status >= 60) return 'info'
  return 'danger'
}

export const ORDER_STATUS_TABS: Array<{ label: string; value: 'all' | number }> = [
  { label: '全部', value: 'all' },
  { label: '待支付', value: 10 },
  { label: '待取车', value: 20 },
  { label: '租用中', value: 30 },
  { label: '已完成', value: 50 },
  { label: '已取消', value: 60 }
]

export const CAR_CATEGORY_LABEL: Record<number, string> = {
  1: '经济型',
  2: '舒适型',
  3: '豪华型',
  4: 'SUV',
  5: 'MPV',
  6: '新能源'
}

export const CAR_CATEGORY_OPTIONS = [
  { label: '经济', value: 1 },
  { label: '舒适', value: 2 },
  { label: '豪华', value: 3 },
  { label: 'SUV', value: 4 },
  { label: 'MPV', value: 5 },
  { label: '新能源', value: 6 }
]

export const CAR_CATEGORY_SHORT: Record<number, string> = {
  1: '经济',
  2: '舒适',
  3: '豪华',
  4: 'SUV',
  5: 'MPV',
  6: '新能源'
}

export const GEARBOX_LABEL: Record<number, string> = { 1: '自动', 2: '手动' }
export const ENERGY_LABEL: Record<number, string> = { 1: '汽油', 2: '纯电', 3: '混动' }
export const CALENDAR_STATUS_LABEL: Record<number, string> = { 0: '可租', 1: '已租', 2: '锁定', 3: '维护' }

export const APPOINTMENT_STATUS: Record<number, string> = { 0: '待确认', 1: '已确认', 2: '已完成', 3: '已取消' }
export function appointmentTagType(status: number): TagType {
  if (status === 0) return 'warning'
  if (status === 1) return 'primary'
  if (status === 2) return 'success'
  return 'info'
}

export const AUDIT_STATUS: Record<number, string> = { 0: '待审核', 1: '已通过', 2: '已驳回' }
export function auditTagType(status: number): TagType {
  if (status === 1) return 'success'
  if (status === 2) return 'danger'
  return 'warning'
}

export const ROLE_LABEL: Record<string, string> = { CUSTOMER: '租客', MERCHANT: '车商', ADMIN: '管理员' }
export const AUTH_STATUS_LABEL: Record<number, string> = { 0: '未提交', 1: '待审核', 2: '已通过', 3: '已驳回' }

export const CAR_STATUS_LABEL: Record<number, string> = { 0: '下架', 1: '上架', 2: '维护中' }
export const CAR_STATUS_OPTIONS = [
  { label: '下架', value: 0 },
  { label: '上架', value: 1 },
  { label: '维护中', value: 2 }
]

export const CONTRACT_STATUS_LABEL: Record<number, string> = { 0: '待签署', 1: '已签署生效', 2: '已作废存档' }

export const INSPECTION_STATUS: Record<string, string> = {
  PENDING: '待审核',
  APPROVED: '已通过',
  REJECTED: '已驳回'
}

export function inspectionStatusTagType(status: string): TagType {
  if (status === 'PENDING') return 'warning'
  if (status === 'APPROVED') return 'success'
  return 'danger'
}

export const INSPECTION_CATEGORY_LABEL: Record<string, string> = {
  BODY: '车身外观',
  INTERIOR: '车内',
  DASHBOARD: '仪表盘',
  ENERGY: '油量/电量',
  DAMAGE: '车损部位',
  OTHER: '其他'
}

export const WALLET_FLOW_TYPE: Record<number, string> = {
  1: '充值',
  2: '支付',
  3: '退款',
  4: '冻结',
  5: '解冻',
  6: '提现'
}

export const FEE_RULE_TYPE_LABEL: Record<string, string> = {
  CANCEL: '取消手续费',
  CHANGE: '改期手续费',
  EARLY_RETURN: '提前还车',
  LATE_RETURN: '逾期还车',
  ENERGY: '能源补给',
  ONE_WAY: '异地还车',
  PREP: '整备清洁'
}

export const FEE_RULE_UNIT_HINT: Record<string, string> = {
  PERCENT: '按租金百分比计（填 0–100）',
  HOURS: '小时',
  PERCENT_OF_DAY: '按日租金百分比 / 小时（填 0–100）',
  AMOUNT: '元（固定金额）',
  AMOUNT_PER_PERCENT: '元 / 每短缺 1%'
}

export const KB_STAGE_LABEL: Record<string, string> = {
  UPLOADED: '待处理',
  PARSING: '解析中',
  CHUNKING: '切分中',
  EMBEDDING: '向量化中',
  INDEXED: '已入库',
  FAILED: '失败'
}

export const KB_STAGE_TAG_TYPE: Record<string, TagType> = {
  UPLOADED: 'info',
  PARSING: 'warning',
  CHUNKING: 'warning',
  EMBEDDING: 'warning',
  INDEXED: 'success',
  FAILED: 'danger'
}

export const KB_LEGACY_STATUS_LABEL: Record<number, string> = { 0: '待处理', 1: '已入库', 2: '失败' }

export const KB_PROCESSING_STAGES = ['PARSING', 'CHUNKING', 'EMBEDDING'] as const
export function isKbProcessing(stage?: string | null): boolean {
  return !!stage && (KB_PROCESSING_STAGES as readonly string[]).includes(stage)
}

export const KB_JOB_TYPE_LABEL: Record<string, string> = {
  INDEX_DOC: '单篇入库',
  REBUILD_DOC: '单篇重建',
  REBUILD_ALL: '全量重建'
}

export const KB_JOB_STATUS_LABEL: Record<string, string> = {
  PENDING: '排队中',
  RUNNING: '执行中',
  SUCCESS: '成功',
  FAILED: '失败'
}

export function kbJobStatusTagType(status: string): TagType {
  if (status === 'SUCCESS') return 'success'
  if (status === 'FAILED') return 'danger'
  if (status === 'RUNNING') return 'warning'
  return 'info'
}

export const KB_GRADE_LABEL: Record<string, string> = {
  relevant: '相关',
  partial: '部分相关',
  irrelevant: '不相关'
}

export function kbGradeTagType(grade?: string | null): TagType {
  if (grade === 'relevant') return 'success'
  if (grade === 'partial') return 'warning'
  if (grade === 'irrelevant') return 'danger'
  return 'info'
}

export const KB_FILE_TYPES = ['pdf', 'docx', 'md', 'txt'] as const
export const KB_UPLOAD_ACCEPT = '.pdf,.docx,.md,.txt'
export const KB_UPLOAD_MAX_BYTES = 8 * 1024 * 1024
