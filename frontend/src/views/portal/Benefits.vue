<template>
  <div class="benefits-page">
    <section v-if="profile" class="member-hero">
      <div class="member-main">
        <div class="member-kicker">MEMBER CLUB · 星级会员成长体系</div>
        <div class="member-name">
          <span class="member-badge">{{ profile.levelName }}</span>
          <span class="member-level-code">{{ profile.levelCode }}</span>
        </div>
        <p class="member-benefits">{{ profile.benefits || '基础权益' }}</p>
        <div class="progress-head">
          <span v-if="profile.nextLevel">距 {{ profile.nextLevel.name }} 还差 <b>{{ profile.growthToNext }}</b> 成长值</span>
          <span v-else>您已是最高等级会员，感谢一路同行</span>
          <span>租金折扣 {{ profile.discountPercent }}% · 积分 {{ profile.pointsMultiplier }} 倍</span>
        </div>
        <el-progress :percentage="progressPercent" :stroke-width="8" :show-text="false" color="#ffc75d" />
      </div>
      <div class="member-stats">
        <div><b>{{ profile.growth }}</b><span>成长值</span></div>
        <div><b>{{ profile.points }}</b><span>可用积分</span></div>
        <div><b>{{ profile.couponCount }}</b><span>可用优惠券</span></div>
      </div>
    </section>
    <el-skeleton v-else :rows="4" animated />

    <section v-if="profile" class="level-strip">
      <button v-for="lv in profile.levels" :key="lv.code" type="button"
              :class="['level-item', { current: lv.code === profile.levelCode }]" @click="openLevel(lv)">
        <span class="level-dot"></span>
        <span class="level-copy">
          <b>{{ lv.name }}<i v-if="lv.code === profile.levelCode">当前</i></b>
          <small>{{ lv.benefits }}</small>
        </span>
        <em>成长值 ≥ {{ lv.minGrowth }}</em>
      </button>
    </section>

    <el-card shadow="never" class="benefit-card">
      <el-tabs v-model="tab" @tab-change="onTabChange">
        <el-tab-pane label="我的优惠券" name="mine">
          <div class="sub-bar">
            <el-radio-group v-model="couponStatus" size="small" @change="loadCoupons">
              <el-radio-button value="UNUSED">未使用</el-radio-button>
              <el-radio-button value="USED">已使用</el-radio-button>
              <el-radio-button value="EXPIRED">已过期</el-radio-button>
            </el-radio-group>
            <router-link to="/cars"><el-button type="primary" plain>去选车用券</el-button></router-link>
          </div>
          <div v-if="coupons.length" class="coupon-grid">
            <div v-for="c in coupons" :key="c.id" :class="['coupon', c.status.toLowerCase()]">
              <div class="coupon-amount"><b>¥{{ money(c.amount) }}</b><span>满 ¥{{ money(c.minSpend) }} 可用</span></div>
              <div class="coupon-info">
                <div class="coupon-top"><strong>{{ c.name }}</strong><span>{{ couponLabel(c.status) }}</span></div>
                <p>{{ c.description || '仅限平台在线租车订单使用' }}</p>
                <small>有效期至 {{ time(c.expireTime) }}<template v-if="c.orderId"> · 已用于订单</template></small>
              </div>
            </div>
          </div>
          <el-empty v-else :description="`暂无${couponLabel(couponStatus)}优惠券`" />
        </el-tab-pane>

        <el-tab-pane label="领券中心" name="center">
          <div class="sub-bar">
            <span class="muted">每人每券限领一次；优惠券领取后按券面有效天数计算，支付前自动抵扣。</span>
            <el-button :loading="loading" @click="loadAll">刷新</el-button>
          </div>
          <div v-if="templates.length" class="coupon-grid">
            <div v-for="t in templates" :key="t.id" class="coupon template">
              <div class="coupon-amount"><b>¥{{ money(t.amount) }}</b><span>满 ¥{{ money(t.minSpend) }} 可用</span></div>
              <div class="coupon-info">
                <div class="coupon-top"><strong>{{ t.name }}</strong><span>剩 {{ t.remainingStock }} 张</span></div>
                <p>{{ t.description || `领取后 ${t.validDays} 天内有效` }}</p>
                <small>已领 {{ t.claimedByMe }} / {{ t.perUserLimit }} 张</small>
              </div>
              <el-button class="claim-btn" type="warning" round :disabled="!t.canClaim"
                         @click="claim(t)">{{ claimLabel(t) }}</el-button>
            </div>
          </div>
          <el-empty v-else description="暂无可领取的优惠券" />
        </el-tab-pane>

        <el-tab-pane label="成长与积分明细" name="ledger">
          <el-table :data="ledger" empty-text="订单完成后将自动发放成长值与积分">
            <el-table-column label="类型" width="100">
              <template #default="{ row }">
                <el-tag :type="row.kind === 'GROWTH' ? 'warning' : 'success'" effect="plain">
                  {{ row.kind === 'GROWTH' ? '成长值' : '积分' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="变动" width="100">
              <template #default="{ row }"><b class="plus">+{{ row.changeValue }}</b></template>
            </el-table-column>
            <el-table-column prop="balanceAfter" label="变动后余额" width="120" />
            <el-table-column prop="remark" label="说明" min-width="180" />
            <el-table-column label="时间" width="160">
              <template #default="{ row }">{{ time(row.createTime) }}</template>
            </el-table-column>
          </el-table>
          <p class="ledger-foot">规则：完成租车后按实付金额累计 1 元 = 1 成长值，积分 = 实付金额 × 当前等级积分倍数（向下取整）。取消或未完成订单不发放。</p>
        </el-tab-pane>
      </el-tabs>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { benefitApi } from '../../api/modules/benefit'
import type {
  BenefitCoupon,
  BenefitCouponTemplate,
  BenefitLedgerItem,
  BenefitLevel,
  BenefitProfile
} from '../../types/models'
import { errorMessage } from '../../utils/error'
import { formatDateTimeMinute, formatMoney } from '../../utils/format'

const profile = ref<BenefitProfile | null>(null)
const ledger = ref<BenefitLedgerItem[]>([])
const templates = ref<BenefitCouponTemplate[]>([])
const coupons = ref<BenefitCoupon[]>([])
const tab = ref('mine')
const couponStatus = ref('UNUSED')
const loading = ref(false)

const progressPercent = computed(() => {
  const p = profile.value
  if (!p) return 0
  if (!p.nextLevel) return 100
  return Math.min(100, Math.max(0, Math.round(Number(p.levelProgress) || 0)))
})

const money = (v: number | string | null | undefined) => formatMoney(v)
const time = (v?: string | null) => formatDateTimeMinute(v, '—')
const couponLabel = (s: string) => ({ UNUSED: '未使用', USED: '已使用', EXPIRED: '已过期' } as Record<string, string>)[s] || s

function claimLabel(t: BenefitCouponTemplate) {
  if (Number(t.remainingStock) <= 0) return '已领完'
  if (Number(t.claimedByMe) >= Number(t.perUserLimit)) return '已达领取上限'
  return Number(t.claimedByMe) > 0 ? '再领一张' : '立即领取'
}

function openLevel(lv: BenefitLevel) {
  ElMessage.info(`${lv.name}：${lv.benefits}（成长值门槛 ${lv.minGrowth}）`)
}

async function loadCoupons() {
  coupons.value = await benefitApi.coupons(couponStatus.value)
}

async function loadAll() {
  loading.value = true
  try {
    const [p, l, t] = await Promise.all([
      benefitApi.profile(),
      benefitApi.ledger(),
      benefitApi.couponTemplates()
    ])
    profile.value = p
    ledger.value = l || []
    templates.value = t || []
    await loadCoupons()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    loading.value = false
  }
}

async function onTabChange(name: string | number) {
  if (name === 'center') {
    try {
      templates.value = await benefitApi.couponTemplates()
    } catch (e) {
      ElMessage.error(errorMessage(e))
    }
  }
}

async function claim(t: BenefitCouponTemplate) {
  try {
    await ElMessageBox.confirm(`确认领取「${t.name}」？领取后 ${t.validDays} 天内有效。`, '领取优惠券', { type: 'info' })
  } catch {
    return
  }
  try {
    await benefitApi.claim(t.id)
    ElMessage.success('领取成功，已放入“未使用”优惠券')
    await loadAll()
    tab.value = 'mine'
    couponStatus.value = 'UNUSED'
    await loadCoupons()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

onMounted(loadAll)
</script>

<style scoped>
.benefits-page {
  max-width: var(--container);
  margin: 0 auto;
  padding: 26px 20px 56px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.member-hero {
  display: flex;
  justify-content: space-between;
  gap: 32px;
  padding: 30px 34px;
  border-radius: 16px;
  color: #fff;
  background: radial-gradient(circle at 88% 15%, rgba(255, 199, 93, 0.25), transparent 34%), linear-gradient(125deg, #121c27 10%, #22364b 100%);
  box-shadow: var(--shadow);
}
.member-main { flex: 1; min-width: 0; }
.member-kicker { color: var(--brand); font-size: 11px; letter-spacing: 2px; margin-bottom: 14px; }
.member-name { display: flex; align-items: center; gap: 12px; }
.member-badge { font-size: 30px; font-weight: 700; letter-spacing: 1px; }
.member-level-code { font-size: 11px; border: 1px solid rgba(255, 199, 93, 0.55); color: var(--brand); padding: 2px 8px; border-radius: 20px; }
.member-benefits { color: #ccd4de; font-size: 13px; margin: 8px 0 22px; }
.progress-head { display: flex; justify-content: space-between; gap: 12px; font-size: 12px; color: #b9c3cf; margin-bottom: 8px; }
.progress-head b { color: var(--brand); }
.member-stats { display: flex; gap: 30px; align-items: center; padding-left: 28px; border-left: 1px solid rgba(255, 255, 255, 0.14); }
.member-stats div { display: flex; flex-direction: column; align-items: center; gap: 5px; }
.member-stats b { font-size: 25px; color: var(--brand); }
.member-stats span { font-size: 12px; color: #b9c3cf; white-space: nowrap; }
.level-strip { display: grid; grid-template-columns: repeat(4, 1fr); gap: 10px; }
.level-item { display: flex; align-items: flex-start; gap: 10px; position: relative; text-align: left; border: 1px solid var(--line); background: #fff; border-radius: 10px; padding: 13px 14px; color: var(--ink); cursor: pointer; }
.level-item:hover { border-color: var(--brand); }
.level-item.current { border-color: var(--brand); background: var(--brand-soft); }
.level-dot { width: 8px; height: 8px; background: var(--brand); border-radius: 50%; margin-top: 5px; flex-shrink: 0; }
.level-copy { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.level-copy b { font-size: 13px; }
.level-copy b i { font-style: normal; color: var(--brand-deep); font-size: 10px; margin-left: 6px; }
.level-copy small { color: var(--muted); font-size: 11px; line-height: 1.5; }
.level-item em { position: absolute; right: 10px; top: 13px; font-size: 10px; color: var(--muted-2); font-style: normal; display: none; }
.benefit-card { border-radius: 12px; border: 1px solid var(--line); }
.benefit-card :deep(.el-card__body) { padding: 8px 24px 24px; }
.sub-bar { display: flex; justify-content: space-between; align-items: center; gap: 12px; margin-bottom: 18px; flex-wrap: wrap; }
.coupon-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(360px, 1fr)); gap: 14px; }
.coupon { display: flex; align-items: stretch; min-height: 122px; border: 1px solid #ffe1ad; border-radius: 10px; background: #fffdf7; overflow: hidden; position: relative; }
.coupon-amount { width: 118px; flex-shrink: 0; display: flex; flex-direction: column; justify-content: center; align-items: center; gap: 4px; color: #8b5913; background: linear-gradient(135deg, #ffd77a, #ffedc2); }
.coupon-amount b { font-size: 27px; line-height: 1.1; }
.coupon-amount span { font-size: 10px; }
.coupon-info { flex: 1; padding: 13px 14px; display: flex; flex-direction: column; gap: 6px; min-width: 0; }
.coupon-top { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.coupon-top strong { font-size: 14px; }
.coupon-top span { font-size: 11px; color: var(--brand-deep); white-space: nowrap; }
.coupon-info p { color: var(--muted); font-size: 11px; line-height: 1.6; margin: 0; flex: 1; }
.coupon-info small { color: var(--muted-2); font-size: 10px; }
.coupon.used, .coupon.expired { filter: grayscale(0.8); opacity: 0.7; border-color: var(--line); background: #f8f8fa; }
.coupon.template { padding-right: 0; }
.claim-btn { align-self: center; margin-right: 12px; flex-shrink: 0; }
.plus { color: var(--success); }
.ledger-foot { color: var(--muted-2); font-size: 12px; margin: 16px 0 0; line-height: 1.7; }
.muted { color: var(--muted); font-size: 12px; }
@media (max-width: 1000px) {
  .level-strip { grid-template-columns: repeat(2, 1fr); }
  .member-hero { flex-direction: column; gap: 22px; }
  .member-stats { padding-left: 0; border-left: none; justify-content: space-between; }
}
@media (max-width: 640px) {
  .benefits-page { padding: 14px 12px 40px; }
  .member-hero { padding: 22px 20px; }
  .level-strip { grid-template-columns: 1fr; }
  .coupon-grid { grid-template-columns: 1fr; }
  .coupon-amount { width: 96px; }
  .progress-head { align-items: flex-start; flex-direction: column; gap: 4px; }
}
</style>
