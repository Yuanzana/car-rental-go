<template>
  <div class="rules-page">
    <div class="rules-head">
      <div>
        <span class="eyebrow">PRICING & POLICY ENGINE</span>
        <h2>费用规则</h2>
        <p>统一配置取消、改期、提前还车、逾期、能源补给、异地还车与整备清洁费用。保存后对后续新计算即时生效，历史订单已结算金额不变。</p>
      </div>
      <el-button :loading="loading" @click="load"><el-icon><Refresh /></el-icon>刷新规则</el-button>
    </div>

    <el-alert type="info" :closable="false" show-icon
              title="阶梯规则按“距取车时间”匹配区间；区间为左闭右开，例如 24–48 小时适用于提前 24 小时（含）至 48 小时（不含）。停用某条阶梯后该区间按 0 处理。">
    </el-alert>

    <el-card shadow="never" class="rules-card">
      <template #header>
        <div class="card-head">
          <b>规则清单</b>
          <span>{{ rules.length }} 条 · 已启用 {{ enabledCount }} 条</span>
        </div>
      </template>
      <el-table :data="rules" v-loading="loading" row-key="id">
        <el-table-column label="规则" min-width="240">
          <template #default="{ row }">
            <div class="rule-name">
              <b>{{ row.name }}</b>
              <code>{{ row.ruleCode }}</code>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="业务分类" width="130">
          <template #default="{ row }"><el-tag effect="plain" size="small">{{ TYPE_LABEL[row.ruleType] || row.ruleType }}</el-tag></template>
        </el-table-column>
        <el-table-column label="适用区间" min-width="150">
          <template #default="{ row }">
            <span v-if="row.minValue !== null || row.maxValue !== null" class="range">{{ row.minValue ?? '−∞' }} ~ {{ row.maxValue ?? '+∞' }} 小时</span>
            <span v-else class="muted">全局</span>
          </template>
        </el-table-column>
        <el-table-column label="当前值" min-width="160">
          <template #default="{ row }">
            <b class="rule-value">{{ formatValue(row) }}</b>
            <small class="unit-hint">{{ UNIT_HINT[row.unit] || row.unit }}</small>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="85">
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'" size="small" effect="plain" round>{{ row.enabled ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="description" label="说明" min-width="190" show-overflow-tooltip>
          <template #default="{ row }">{{ row.description || '—' }}</template>
        </el-table-column>
        <el-table-column label="操作" width="86" fixed="right">
          <template #default="{ row }"><el-button link type="primary" @click="openEdit(row)">编辑</el-button></template>
        </el-table-column>
      </el-table>
    </el-card>

    <div class="formula-grid">
      <div class="formula"><span>取消手续费</span><b>申请取消时租金 × 对应阶梯比例</b><small>提前 ≥48 小时免费；不足 24 小时按最高档；临近取车已支付费用原路退款规则以订单结算为准。</small></div>
      <div class="formula"><span>改期手续费</span><b>改期时已付租金 × 对应阶梯比例</b><small>重新占位并按新车期重算租金；新旧租金差额与手续费一并结算。</small></div>
      <div class="formula"><span>逾期还车</span><b>超期时长 × 日租金 × 逾期比例</b><small>宽限小时内不计费；超出最大计费时长后按规则上限处理并进入异常流程。</small></div>
      <div class="formula"><span>能源补给</span><b>短缺百分比 × 每 1% 单价</b><small>燃油与新能源车分别使用对应的补给单价规则。</small></div>
    </div>

    <el-dialog v-model="editVisible" title="编辑费用规则" width="520px" @closed="editing = null">
      <template v-if="editing">
        <el-descriptions :column="1" border size="small" class="edit-info">
          <el-descriptions-item label="规则">{{ editing.name }}（{{ editing.ruleCode }}）</el-descriptions-item>
          <el-descriptions-item label="分类">{{ TYPE_LABEL[editing.ruleType] || editing.ruleType }}</el-descriptions-item>
          <el-descriptions-item label="单位">{{ UNIT_HINT[editing.unit] || editing.unit }}（{{ editing.unit }}）</el-descriptions-item>
        </el-descriptions>
        <el-form label-width="88px" class="edit-form">
          <el-form-item label="规则值" required>
            <el-input-number v-model="editForm.value" :min="0" :step="editing.unit === 'HOURS' ? 1 : 1" :precision="2" controls-position="right" style="width: 220px" />
            <span class="edit-unit">{{ UNIT_HINT[editing.unit] || editing.unit }}</span>
          </el-form-item>
          <el-form-item label="启用状态">
            <el-switch v-model="editForm.enabled" active-text="启用" inactive-text="停用" />
          </el-form-item>
          <el-form-item label="规则说明">
            <el-input v-model="editForm.description" type="textarea" :rows="3" maxlength="255" show-word-limit
                      placeholder="给运营同事看的计算口径说明（选填）" />
          </el-form-item>
        </el-form>
        <el-alert v-if="editing.unit === 'PERCENT' || editing.unit === 'PERCENT_OF_DAY'" type="warning" :closable="false"
                  title="百分比规则请填 0–100 的数值；例如 30 表示 30%，而不是 0.3。" />
        <el-alert v-else-if="editing.unit === 'HOURS'" type="warning" :closable="false" title="时长规则单位为小时，可填小数。" />
      </template>
      <template #footer>
        <el-button @click="editVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存规则</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { feeRuleApi } from '../../api/modules/feeRule'
import { FEE_RULE_TYPE_LABEL as TYPE_LABEL, FEE_RULE_UNIT_HINT as UNIT_HINT } from '../../types/enums'
import type { FeeRuleItem } from '../../types/models'
import { errorMessage } from '../../utils/error'

const rules = ref<FeeRuleItem[]>([])
const loading = ref(false)
const editVisible = ref(false)
const editing = ref<FeeRuleItem | null>(null)
const saving = ref(false)
const editForm = reactive<{ value: number | null; enabled: boolean; description: string }>({
  value: 0,
  enabled: true,
  description: ''
})
const enabledCount = computed(() => rules.value.filter((r) => r.enabled).length)

function formatValue(row: FeeRuleItem) {
  const n = Number(row.value)
  if (row.unit === 'PERCENT' || row.unit === 'PERCENT_OF_DAY') return `${n}%`
  if (row.unit === 'HOURS') return `${n} 小时`
  if (row.unit === 'AMOUNT') return `¥${n.toFixed(2)}`
  return `¥${n.toFixed(2)} / 1%`
}

async function load() {
  loading.value = true
  try {
    rules.value = await feeRuleApi.list()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    loading.value = false
  }
}

function openEdit(row: FeeRuleItem) {
  editing.value = row
  editForm.value = Number(row.value)
  editForm.enabled = !!row.enabled
  editForm.description = row.description || ''
  editVisible.value = true
}

async function save() {
  if (editing.value == null) return
  if (editForm.value === null || editForm.value === undefined || Number(editForm.value) < 0) {
    ElMessage.warning('规则值不能为空或负数')
    return
  }
  saving.value = true
  try {
    await feeRuleApi.update(editing.value.id, {
      value: Number(editForm.value),
      enabled: editForm.enabled,
      description: editForm.description.trim()
    })
    ElMessage.success('规则已保存，将应用于新的费用计算')
    editVisible.value = false
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.rules-page { display: flex; flex-direction: column; gap: 14px; }
.rules-head { display: flex; justify-content: space-between; align-items: flex-end; gap: 16px; }
.eyebrow { color: var(--brand-deep); font-size: 11px; font-weight: 600; letter-spacing: 2px; }
.rules-head h2 { margin-top: 4px; font-size: 24px; font-weight: 500; }
.rules-head p { color: var(--muted); font-size: 12px; margin-top: 8px; line-height: 1.7; max-width: 720px; }
.rules-card { border-radius: 12px; border: 1px solid var(--line); }
.rules-card :deep(.el-card__header) { padding: 15px 18px; border-bottom-color: var(--line); }
.rules-card :deep(.el-card__body) { padding: 4px 18px 16px; }
.card-head { display: flex; align-items: center; justify-content: space-between; }
.card-head b { font-size: 14px; }
.card-head span { color: var(--muted); font-size: 12px; }
.rule-name { display: flex; flex-direction: column; gap: 2px; }
.rule-name b { font-size: 13px; font-weight: 500; }
.rule-name code { color: var(--muted-2); font-size: 10px; letter-spacing: 0.4px; }
.range { font-size: 12px; color: var(--muted); }
.muted { color: var(--muted-2); font-size: 12px; }
.rule-value { font-size: 14px; color: var(--brand-deep); }
.unit-hint { display: block; font-size: 10px; color: var(--muted-2); margin-top: 2px; }
.formula-grid { display: grid; grid-template-columns: repeat(4, 1fr); gap: 12px; margin-top: 4px; }
.formula { display: flex; flex-direction: column; gap: 5px; background: #fff; border: 1px solid var(--line); border-radius: 10px; padding: 14px 15px; }
.formula span { font-size: 11px; color: var(--muted); }
.formula b { font-size: 13px; font-weight: 500; color: var(--ink); }
.formula small { font-size: 11px; color: var(--muted); line-height: 1.65; }
.edit-info { margin-bottom: 18px; }
.edit-form { margin-top: 4px; }
.edit-unit { color: var(--muted); font-size: 12px; margin-left: 10px; }
@media (max-width: 1000px) { .formula-grid { grid-template-columns: repeat(2, 1fr); } }
@media (max-width: 640px) { .rules-head { flex-direction: column; align-items: flex-start; } .formula-grid { grid-template-columns: 1fr; } }
</style>
