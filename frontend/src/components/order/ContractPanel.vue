<template>
<el-dialog v-model="contractVisible" title="电子合同与归档" width="760px">
      <!-- 三态：加载中 / 加载失败 / 内容。加载与出错期间不渲染任何可操作的合同按钮，杜绝误操作上一份合同 -->
      <div v-if="contractLoading" class="contract-state">正在加载合同与版本记录…</div>
      <div v-else-if="contractError" class="contract-state contract-error">
        <p>{{ contractError }}</p>
        <el-button size="small" :loading="contractLoading" @click="retryLoadContract">重新加载</el-button>
      </div>
      <template v-else>
        <template v-if="contract">
          <div class="contract-meta">
            <div class="contract-meta-main">
              <el-tag :type="contract.status === 1 ? 'success' : contract.status === 2 ? 'info' : 'warning'" size="small">
                {{ contractStatusLabel(contract.status) }}
              </el-tag>
              <span>合同编号 {{ contract.contractNo }} · 第 {{ contract.versionNo }} 版</span>
            </div>
            <div class="contract-tools">
              <el-button size="small" type="primary" plain :disabled="contractBusy || !contract.fileUrl"
                         :loading="downloadingId === contract.id" @click="downloadContract(contract)">
                下载归档 PDF
              </el-button>
              <el-button size="small" plain :loading="verifying" :disabled="contractBusy" @click="verifyContract">
                校验文件完整性
              </el-button>
            </div>
          </div>
          <el-alert v-if="verifyResult" :type="verifyResult.valid ? 'success' : 'error'" :closable="true" show-icon class="verify-result"
                    :title="verifyResult.valid ? '归档一致性校验通过：当前 PDF 的 SHA-256 与归档存证一致' : '校验未通过：PDF 文件与归档存证不一致，请勿信任该文件'"
                    @close="verifyResult = null">
            <template #default>
              <div class="hash-line">文件摘要：<code>{{ verifyResult.fileSha256 }}</code></div>
              <div v-if="verifyResult.signDigest" class="hash-line">签署摘要：<code>{{ verifyResult.signDigest.slice(0, 32) }}…</code> · 证据编号 {{ verifyResult.signCertSn || '—' }}</div>
            </template>
          </el-alert>
          <pre class="contract">{{ contract.content }}</pre>
          <div v-if="contract.status === 0" class="sign-row">
            <el-input v-model="signName" placeholder="请输入签署人姓名" style="width: 220px"
                      :disabled="contractBusy" @keyup.enter="sign" />
            <el-button type="primary" :loading="signing" :disabled="contractBusy" @click="sign">签署合同</el-button>
          </div>
          <el-alert v-else-if="contract.signTime" type="success" :closable="false"
                    :title="`已由 ${contract.signName} 于 ${fmt(contract.signTime)} 签署`" />
        </template>
        <div v-else class="contract-state">暂无合同内容</div>
        <h4 class="version-title">合同版本记录 <small>改期、续租或取消后旧版本自动作废并保留归档</small></h4>
        <el-table :data="contractVersions" size="small" empty-text="暂无版本记录">
          <el-table-column label="版本" width="66"><template #default="{ row }">v{{ row.versionNo }}</template></el-table-column>
          <el-table-column prop="contractNo" label="合同编号" min-width="170" />
          <el-table-column label="状态" width="92">
            <template #default="{ row }"><el-tag size="small" effect="plain" :type="row.status === 1 ? 'success' : row.status === 2 ? 'info' : 'warning'">{{ contractStatusLabel(row.status) }}</el-tag></template>
          </el-table-column>
          <el-table-column label="签署信息" min-width="150">
            <template #default="{ row }">{{ row.signTime ? `${row.signName || '—'} · ${fmt(row.signTime)}` : '未签署' }}</template>
          </el-table-column>
          <el-table-column label="操作" width="88">
            <template #default="{ row }">
              <el-button link type="primary" size="small" :disabled="contractBusy || !row.fileUrl"
                         :loading="downloadingId === row.id" @click="downloadContract(row)">下载</el-button>
            </template>
          </el-table-column>
        </el-table>
      </template>
      <template #footer><el-button :disabled="contractBusy" @click="contractVisible = false">关闭</el-button></template>
    </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { contractApi } from '../../api/modules/contract'
import { saveBlobFile } from '../../api/download'
import { CONTRACT_STATUS_LABEL } from '../../types/enums'
import type { Contract, ContractVerifyResult } from '../../types/models'
import { errorMessage } from '../../utils/error'

const contractVisible = ref(false)
const contract = ref<Contract | null>(null)
const contractOrderNo = ref('')
const contractVersions = ref<Contract[]>([])
const verifyResult = ref<ContractVerifyResult | null>(null)
const verifying = ref(false)
const signing = ref(false)
const contractLoading = ref(false)
const contractError = ref('')
const downloadingId = ref<number | null>(null)
const signName = ref('')
// 合同：任何写入都需同时通过 contractSeq（代次）与当前展示的 orderNo 校验
let contractSeq = 0

const fmt = (v?: string | null) => (v ? String(v).replace('T', ' ').slice(0, 19) : '')
const contractStatusLabel = (s: number) => CONTRACT_STATUS_LABEL[s] || '待签署'
const contractBusy = computed(() => contractLoading.value || signing.value || verifying.value || downloadingId.value !== null)

/** 关闭 / 切换订单时立即作废所有在途合同请求，并清空上一份合同的状态 */
function clearContractState() {
  contractSeq += 1
  contractLoading.value = false
  contractError.value = ''
  signing.value = false
  verifying.value = false
  downloadingId.value = null
  contract.value = null
  contractVersions.value = []
  verifyResult.value = null
  signName.value = ''
}

function open(orderNo: string) {
  if (!orderNo) return
  clearContractState()
  contractOrderNo.value = orderNo
  contractVisible.value = true
  // 先展示 loading 空态，加载成功后才允许渲染内容与操作按钮
  loadContract(orderNo, contractSeq)
}

/**
 * 加载合同与版本链。orderNo / seq 都是调用瞬间的快照：
 * 旧请求返回时若弹窗已关闭或已切到另一订单，不写入任何状态，也不负责 loading 收尾。
 */
async function loadContract(orderNo: string, seq: number) {
  if (!orderNo || seq !== contractSeq) return
  contract.value = null
  contractVersions.value = []
  verifyResult.value = null
  contractError.value = ''
  contractLoading.value = true
  try {
    const [currentContract, versions] = await Promise.all([
      contractApi.get(orderNo),
      contractApi.versions(orderNo)
    ])
    if (seq !== contractSeq || contractOrderNo.value !== orderNo) return
    contract.value = currentContract || null
    contractVersions.value = Array.isArray(versions) ? versions : []
    if (!contract.value) contractError.value = '该订单暂无合同内容'
  } catch (e) {
    if (seq !== contractSeq || contractOrderNo.value !== orderNo) return
    contract.value = null
    contractVersions.value = []
    verifyResult.value = null
    contractError.value = errorMessage(e, '合同加载失败，请稍后重试')
    ElMessage.error(contractError.value)
  } finally {
    if (seq === contractSeq) contractLoading.value = false
  }
}

function retryLoadContract() {
  if (contractLoading.value) return
  loadContract(contractOrderNo.value, contractSeq)
}

async function sign() {
  if (contractBusy.value) return
  const orderNo = contractOrderNo.value
  const seq = contractSeq
  const name = signName.value.trim()
  if (!orderNo || !contract.value || contract.value.status !== 0) return
  if (!name) {
    ElMessage.warning('请输入签署人姓名')
    return
  }
  signing.value = true
  try {
    await contractApi.sign(orderNo, { signName: name })
    // 已关闭或已切换订单：不提示、不重载，绝不把结果写进新订单的合同弹窗
    if (seq !== contractSeq || contractOrderNo.value !== orderNo) return
    verifyResult.value = null
    ElMessage.success('签署成功，合同归档已更新')
    // 只按当前展示合同对应的 orderNo 与代次重载
    await loadContract(orderNo, seq)
  } catch (e) {
    if (seq !== contractSeq || contractOrderNo.value !== orderNo) return
    ElMessage.error(errorMessage(e))
  } finally {
    if (seq === contractSeq) signing.value = false
  }
}

async function downloadContract(row: Contract) {
  if (contractBusy.value || !row) return
  const orderNo = contractOrderNo.value
  const seq = contractSeq
  const rowId = row.id
  const fallbackName = `汽车租赁合同-${row.contractNo || 'archive'}.pdf`
  if (!orderNo || rowId === undefined || rowId === null) return
  // 只能下载当前展示的版本列表里的版本（防止点到上一份合同残留的 row）
  if (!contractVersions.value.some((v) => v.id === rowId) && contract.value?.id !== rowId) return
  downloadingId.value = rowId
  try {
    const file = await contractApi.downloadFile(orderNo, rowId, fallbackName)
    // 下载返回前若已关闭/切换订单，丢弃这份旧合同文件，不触发浏览器保存
    if (seq !== contractSeq || contractOrderNo.value !== orderNo) return
    saveBlobFile(file)
  } catch (e) {
    if (seq !== contractSeq || contractOrderNo.value !== orderNo) return
    ElMessage.error(errorMessage(e))
  } finally {
    if (seq === contractSeq) downloadingId.value = null
  }
}

async function verifyContract() {
  if (contractBusy.value) return
  const orderNo = contractOrderNo.value
  const seq = contractSeq
  if (!orderNo) return
  verifying.value = true
  verifyResult.value = null
  try {
    const result = await contractApi.verify(orderNo)
    if (seq !== contractSeq || contractOrderNo.value !== orderNo) return
    verifyResult.value = result
  } catch (e) {
    if (seq !== contractSeq || contractOrderNo.value !== orderNo) return
    ElMessage.error(errorMessage(e))
  } finally {
    if (seq === contractSeq) verifying.value = false
  }
}

// 弹窗关闭（含 ESC / 点击遮罩）第一时间作废在途请求
watch(contractVisible, (visible) => {
  if (!visible) clearContractState()
})

defineExpose({ open })
</script>

<style scoped>
.contract-state {
  padding: 28px 12px;
  text-align: center;
  color: var(--muted, #888);
  font-size: 13px;
  background: #fafafa;
  border-radius: 8px;
  margin-bottom: 12px;
}
.contract-error {
  color: #c45656;
}
.contract-error p {
  margin: 0 0 10px;
  word-break: break-word;
}
.contract {
  white-space: pre-wrap;
  font-family: inherit;
  font-size: 13px;
  line-height: 1.8;
  background: #fafafa;
  padding: 14px;
  border-radius: 8px;
  max-height: 420px;
  overflow-y: auto;
}
.sign-row {
  display: flex;
  gap: 10px;
  margin-top: 12px;
}
.contract-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 12px;
  padding: 10px 12px;
  border-radius: 8px;
  background: #f5f7fb;
  color: var(--ink-2);
  font-size: 13px;
}
.contract-meta-main,
.contract-tools {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.verify-result {
  margin-bottom: 12px;
}
.hash-line {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.7;
  word-break: break-all;
}
.hash-line code {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.version-title {
  margin: 20px 0 8px;
  font-size: 15px;
  color: var(--ink);
}
.version-title small {
  margin-left: 8px;
  font-weight: 400;
  color: var(--ink-3);
  font-size: 12px;
}
</style>
