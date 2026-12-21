<template>
  <div class="kb-page">
    <div class="toolbar">
      <h3 class="page-title">AI 知识库</h3>
      <div class="filters">
        <el-button @click="refreshAll">刷新</el-button>
        <el-button :loading="rebuilding" @click="rebuildAll">全量重建</el-button>
        <el-button @click="uploadVisible = true">上传文件</el-button>
        <el-button type="primary" @click="openCreate">新增文档</el-button>
      </div>
    </div>

    <el-card shadow="never" class="block">
      <template #header>
        <div class="table-head">
          <span>文档列表</span>
          <div class="filters">
            <el-select v-model="stageFilter" clearable placeholder="全部阶段" style="width: 130px" @change="searchDocs">
              <el-option v-for="(label, code) in KB_STAGE_LABEL" :key="code" :label="label" :value="code" />
            </el-select>
            <el-button size="small" :loading="loadingDocs" @click="loadDocs">刷新</el-button>
          </div>
        </div>
      </template>

      <el-table :data="docs" v-loading="loadingDocs" row-key="id" empty-text="还没有知识库文档">
        <el-table-column type="expand" width="42">
          <template #default="{ row }">
            <div class="doc-expand">
              <div v-if="row.embedError" class="doc-error">
                <b>失败原因：</b>{{ row.embedError }}
              </div>
              <div v-if="row.fileType || row.fileName" class="doc-extra">
                源文件：{{ row.fileName || '—' }}（{{ fileTypeLabel(row.fileType) }}）
              </div>
              <div v-if="row.contentHash" class="doc-extra">
                正文哈希：<code>{{ row.contentHash }}</code>
              </div>
              <div v-if="row.embeddingModel" class="doc-extra">向量模型：{{ row.embeddingModel }}</div>
              <div class="doc-extra">
                创建时间：{{ formatDateTime(row.createTime, '—') }}
                <span v-if="row.lastJobId"> · 最近任务 #{{ row.lastJobId }}</span>
              </div>
              <div v-if="row.stage === 'FAILED'" class="doc-expand-actions">
                <el-button v-if="row.lastJobId" size="small" type="primary"
                           :loading="retryingDocId === row.id" @click="retryDocJob(row)">
                  重试任务 #{{ row.lastJobId }}
                </el-button>
                <el-button size="small" :loading="rebuildingId === row.id" @click="rebuild(row)">重新入库</el-button>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="id" label="ID" width="58" />
        <el-table-column label="标题" min-width="180" show-overflow-tooltip>
          <template #default="{ row }">
            <b class="doc-title">{{ row.title }}</b>
            <span v-if="row.category" class="doc-cat">{{ row.category }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="version" label="版本" width="64" />
        <el-table-column label="来源" width="150" show-overflow-tooltip>
          <template #default="{ row }">
            <span v-if="row.fileType" class="file-chip">{{ fileTypeLabel(row.fileType) }} · {{ row.fileName || '文件' }}</span>
            <span v-else class="text-chip">粘贴文本</span>
          </template>
        </el-table-column>
        <el-table-column label="阶段 / 进度" width="190">
          <template #default="{ row }">
            <DocStageTag :stage="row.stage" :status="row.status" :progress="row.progress" />
          </template>
        </el-table-column>
        <el-table-column prop="chunkCount" label="分块数" width="76" />
        <el-table-column label="生效期" width="170">
          <template #default="{ row }">
            <span v-if="row.effectiveFrom || row.effectiveTo" class="effective">
              {{ row.effectiveFrom || '—' }} ~ {{ row.effectiveTo || '长期' }}
            </span>
            <span v-else class="muted">长期</span>
          </template>
        </el-table-column>
        <el-table-column label="更新时间" width="160">
          <template #default="{ row }">{{ formatDateTime(row.updateTime || row.createTime, '—') }}</template>
        </el-table-column>
        <el-table-column label="操作" width="196" fixed="right">
          <template #default="{ row }">
            <el-tooltip :disabled="!isProcessing(row)" content="文档正在处理中，请稍后再操作" placement="top">
              <span class="row-actions">
                <el-button size="small" :disabled="isProcessing(row)" @click="openEdit(row)">编辑</el-button>
                <el-button size="small" :disabled="isProcessing(row)" :loading="rebuildingId === row.id" @click="rebuild(row)">重建</el-button>
                <el-button size="small" type="danger" :disabled="isProcessing(row)" @click="remove(row)">删除</el-button>
              </span>
            </el-tooltip>
          </template>
        </el-table-column>
      </el-table>
      <div class="pager">
        <el-pagination layout="total, prev, pager, next" :total="total" :page-size="size"
                       :current-page="page" @current-change="changePage" />
      </div>
    </el-card>

    <el-card shadow="never" class="block">
      <el-tabs v-model="activeTab">
        <el-tab-pane label="召回测试" name="search">
          <SearchTestPanel />
        </el-tab-pane>
        <el-tab-pane label="入库任务" name="jobs" lazy>
          <JobPanel ref="jobPanelRef" @retried="loadDocs" />
        </el-tab-pane>
        <el-tab-pane label="检索评测" name="eval" lazy>
          <EvalPanel />
        </el-tab-pane>
        <el-tab-pane label="检索日志" name="logs" lazy>
          <RetrievalLogTable />
        </el-tab-pane>
      </el-tabs>
    </el-card>

    <DocUpload v-model="uploadVisible" @uploaded="handleUploaded" />

    <el-dialog v-model="createVisible" title="新增知识库文档" width="680px">
      <el-form label-width="84px">
        <el-form-item label="标题">
          <el-input v-model="createForm.title" maxlength="150" placeholder="押金与退改规则" />
        </el-form-item>
        <el-row :gutter="10">
          <el-col :span="8">
            <el-form-item label="分类">
              <el-select v-model="createForm.category" clearable filterable allow-create default-first-option
                         placeholder="选择或输入分类" style="width: 100%">
                <el-option label="流程" value="流程" />
                <el-option label="押金" value="押金" />
                <el-option label="保险" value="保险" />
                <el-option label="违章" value="违章" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="版本">
              <el-input v-model="createForm.version" maxlength="20" placeholder="v1" />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="正文格式">
              <el-radio-group v-model="createForm.format">
                <el-radio-button value="text">纯文本</el-radio-button>
                <el-radio-button value="markdown">Markdown</el-radio-button>
              </el-radio-group>
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="10">
          <el-col :span="12">
            <el-form-item label="生效日">
              <el-date-picker v-model="createForm.effectiveFrom" type="date" value-format="YYYY-MM-DD"
                              clearable placeholder="可留空" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="失效日">
              <el-date-picker v-model="createForm.effectiveTo" type="date" value-format="YYYY-MM-DD"
                              clearable placeholder="可留空（长期有效）" style="width: 100%" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="正文">
          <el-input v-model="createForm.content" type="textarea" :rows="12"
                    placeholder="支持 Markdown 或纯文本；Markdown 会按标题层级切分，纯文本整篇作为一节" />
        </el-form-item>
      </el-form>
      <el-alert type="info" :closable="false"
                title="保存后会在后台异步入库（解析 → 切分 → 向量化）；可在文档列表与「入库任务」中查看进度" />
      <template #footer>
        <el-button :disabled="savingCreate" @click="createVisible = false">取消</el-button>
        <el-button type="primary" :loading="savingCreate" @click="submitCreate">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="editVisible" title="编辑文档" width="680px">
      <el-form v-if="editDoc" label-width="86px">
        <el-form-item label="标题">
          <el-input v-model="editForm.title" maxlength="150" placeholder="文档标题" />
        </el-form-item>
        <el-row :gutter="10">
          <el-col :span="9">
            <el-form-item label="分类">
              <el-input v-model="editForm.category" maxlength="50" placeholder="可留空" />
            </el-form-item>
          </el-col>
          <el-col :span="7">
            <el-form-item label="版本">
              <el-input v-model="editForm.version" maxlength="20" />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="当前阶段">
              <DocStageTag :stage="editDoc.stage" :status="editDoc.status" :progress="editDoc.progress"
                           :show-progress="false" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="10">
          <el-col :span="12">
            <el-form-item label="生效日">
              <el-date-picker v-model="editForm.effectiveFrom" type="date" value-format="YYYY-MM-DD"
                              clearable placeholder="可留空" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="失效日">
              <el-date-picker v-model="editForm.effectiveTo" type="date" value-format="YYYY-MM-DD"
                              clearable placeholder="可留空（长期有效）" style="width: 100%" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item v-if="isTextDoc(editDoc)" label="替换正文">
          <el-input v-model="editForm.content" type="textarea" :rows="10" maxlength="200000"
                    placeholder="留空则只修改元数据；粘贴新正文将替换原内容并重新入库" />
          <div class="field-tip">列表接口不返回原正文；需要修改正文时请粘贴完整的新内容，保存后会重新切分与向量化。</div>
        </el-form-item>
        <el-alert v-else type="info" :closable="false" show-icon
                  :title="`文件类文档（${editDoc.fileName || editDoc.fileType || '文件'}）不能直接修改正文，请重新上传。`" />
      </el-form>
      <template #footer>
        <el-button :disabled="editSaving" @click="editVisible = false">取消</el-button>
        <el-button type="primary" :loading="editSaving" @click="submitEdit">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { kbApi } from '../../../api/modules/kb'
import DocStageTag from '../../../components/kb/DocStageTag.vue'
import DocUpload from '../../../components/kb/DocUpload.vue'
import EvalPanel from '../../../components/kb/EvalPanel.vue'
import JobPanel from '../../../components/kb/JobPanel.vue'
import RetrievalLogTable from '../../../components/kb/RetrievalLogTable.vue'
import SearchTestPanel from '../../../components/kb/SearchTestPanel.vue'
import { KB_STAGE_LABEL, isKbProcessing } from '../../../types/enums'
import type { KbCreateDocReq, KbDoc, KbUpdateDocReq, KbUploadResult } from '../../../types/kb'
import { errorMessage } from '../../../utils/error'
import { formatDateTime } from '../../../utils/format'

const docs = ref<KbDoc[]>([])
const loadingDocs = ref(false)
const page = ref(1)
const size = 20
const total = ref(0)
const stageFilter = ref('')
const rebuilding = ref(false)
const rebuildingId = ref<number | null>(null)
const retryingDocId = ref<number | null>(null)
const activeTab = ref('search')
const uploadVisible = ref(false)
const jobPanelRef = ref<{ reload: () => Promise<void> | void } | null>(null)
let docsSeq = 0
let docsPollTimer: ReturnType<typeof setTimeout> | null = null
let unmounted = false

const needsPolling = computed(() =>
  docs.value.some((d) => d.stage === 'UPLOADED' || isKbProcessing(d.stage))
)

function isProcessing(doc: KbDoc): boolean {
  return isKbProcessing(doc.stage)
}

function isTextDoc(doc: KbDoc | null): boolean {
  return !!doc && (!doc.fileType || doc.fileType === 'TEXT')
}

function fileTypeLabel(type?: string | null): string {
  const map: Record<string, string> = { PDF: 'PDF', DOCX: 'Word', MD: 'Markdown', TXT: '文本', TEXT: '文本' }
  return map[type || ''] || type || '文件'
}

function stopDocsPolling() {
  if (docsPollTimer) {
    clearTimeout(docsPollTimer)
    docsPollTimer = null
  }
}

function scheduleDocsPolling() {
  stopDocsPolling()
  if (unmounted || !needsPolling.value) return
  docsPollTimer = setTimeout(() => {
    docsPollTimer = null
    void loadDocs()
  }, 3000)
}

async function loadDocs() {
  const seq = ++docsSeq
  loadingDocs.value = true
  try {
    const data = await kbApi.listDocs({ page: page.value, size, stage: stageFilter.value })
    if (seq !== docsSeq) return
    docs.value = data.records || []
    total.value = data.total || 0
  } catch (e) {
    if (seq !== docsSeq) return
    ElMessage.error(errorMessage(e))
  } finally {
    if (seq === docsSeq) {
      loadingDocs.value = false
      scheduleDocsPolling()
    }
  }
}

function searchDocs() {
  page.value = 1
  loadDocs()
}

function changePage(p: number) {
  page.value = p
  loadDocs()
}

function reloadJobs() {
  void jobPanelRef.value?.reload?.()
}

function refreshAll() {
  void loadDocs()
  reloadJobs()
}

function handleUploaded(_result: KbUploadResult) {
  uploadVisible.value = false
  // 新文档 id 最大，列表按 id 倒序；回到第一页并清空阶段筛选，确保新行出现在顶部并显示进度
  stageFilter.value = ''
  page.value = 1
  void loadDocs()
  reloadJobs()
}

/* ---------- 新建（粘贴） ---------- */
const createVisible = ref(false)
const savingCreate = ref(false)
const createForm = reactive<{
  title: string
  category: string
  version: string
  content: string
  format: 'text' | 'markdown'
  effectiveFrom: string
  effectiveTo: string
}>({
  title: '',
  category: '押金',
  version: 'v1',
  content: '',
  format: 'text',
  effectiveFrom: '',
  effectiveTo: ''
})

function openCreate() {
  createForm.title = ''
  createForm.category = '押金'
  createForm.version = 'v1'
  createForm.content = ''
  createForm.format = 'text'
  createForm.effectiveFrom = ''
  createForm.effectiveTo = ''
  createVisible.value = true
}

async function submitCreate() {
  if (savingCreate.value) return
  if (!createForm.title.trim() || !createForm.content.trim()) {
    ElMessage.warning('标题与正文不能为空')
    return
  }
  if (createForm.effectiveFrom && createForm.effectiveTo && createForm.effectiveTo < createForm.effectiveFrom) {
    ElMessage.warning('生效期的结束日期不能早于开始日期')
    return
  }
  const payload: KbCreateDocReq = {
    title: createForm.title.trim(),
    content: createForm.content,
    version: createForm.version.trim() || 'v1',
    format: createForm.format
  }
  if (createForm.category.trim()) payload.category = createForm.category.trim()
  if (createForm.effectiveFrom) payload.effectiveFrom = createForm.effectiveFrom
  if (createForm.effectiveTo) payload.effectiveTo = createForm.effectiveTo
  savingCreate.value = true
  try {
    const data = await kbApi.createDoc(payload)
    ElMessage.success(`已保存文档 #${data.docId}，已提交入库任务 #${data.jobId}`)
    createVisible.value = false
    stageFilter.value = ''
    page.value = 1
    await loadDocs()
    reloadJobs()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    savingCreate.value = false
  }
}

/* ---------- 编辑 ---------- */
const editVisible = ref(false)
const editSaving = ref(false)
const editDoc = ref<KbDoc | null>(null)
const editForm = reactive({
  title: '',
  category: '',
  version: '',
  effectiveFrom: '',
  effectiveTo: '',
  content: ''
})

function openEdit(row: KbDoc) {
  if (isProcessing(row)) {
    ElMessage.warning('文档正在处理中，请稍后再试')
    return
  }
  editDoc.value = row
  editForm.title = row.title || ''
  editForm.category = row.category || ''
  editForm.version = row.version || ''
  editForm.effectiveFrom = row.effectiveFrom || ''
  editForm.effectiveTo = row.effectiveTo || ''
  editForm.content = ''
  editVisible.value = true
}

async function submitEdit() {
  const doc = editDoc.value
  if (!doc || editSaving.value) return
  if (isProcessing(doc)) {
    ElMessage.warning('文档正在处理中，请稍后再试')
    return
  }
  const title = editForm.title.trim()
  if (!title) {
    ElMessage.warning('文档标题不能为空')
    return
  }
  if (editForm.effectiveFrom && editForm.effectiveTo && editForm.effectiveTo < editForm.effectiveFrom) {
    ElMessage.warning('生效期的结束日期不能早于开始日期')
    return
  }
  const payload: KbUpdateDocReq = {
    title,
    category: editForm.category.trim(),
    version: editForm.version.trim()
  }
  if (editForm.effectiveFrom) payload.effectiveFrom = editForm.effectiveFrom
  if (editForm.effectiveTo) payload.effectiveTo = editForm.effectiveTo
  // 仅文本类文档可替换正文；留空表示不修改正文
  if (isTextDoc(doc) && editForm.content.trim()) payload.content = editForm.content
  editSaving.value = true
  try {
    const data = await kbApi.updateDoc(doc.id, payload)
    if (data.jobId) {
      ElMessage.success(`已保存，正文已更新并提交入库任务 #${data.jobId}`)
    } else {
      ElMessage.success('已保存')
    }
    editVisible.value = false
    await loadDocs()
    reloadJobs()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    editSaving.value = false
  }
}

/* ---------- 重建 / 删除 / 重试 ---------- */
async function rebuild(row: KbDoc) {
  if (isProcessing(row)) {
    ElMessage.warning('文档正在处理中，请稍后再试')
    return
  }
  try {
    await ElMessageBox.confirm(`确认重建《${row.title}》？将重新解析、切分并向量化。`, '提示', { type: 'warning' })
  } catch {
    return
  }
  rebuildingId.value = row.id
  try {
    const data = await kbApi.rebuildDoc(row.id)
    ElMessage.success(`已提交重建任务 #${data.jobId}，正在后台处理`)
    await loadDocs()
    reloadJobs()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    rebuildingId.value = null
  }
}

async function rebuildAll() {
  try {
    await ElMessageBox.confirm(
      '将把全部已入库文档在旁路集合中重新向量化，校验数量后原子切换，期间旧知识库仍可检索。确认继续？',
      '全量重建知识库',
      { type: 'warning' }
    )
  } catch {
    return
  }
  rebuilding.value = true
  try {
    const data = await kbApi.rebuildAll()
    ElMessage.success(`已提交全量重建任务 #${data.jobId}，可在「入库任务」中查看进度`)
    await loadDocs()
    reloadJobs()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    rebuilding.value = false
  }
}

async function remove(row: KbDoc) {
  if (isProcessing(row)) {
    ElMessage.warning('文档正在处理中，请稍后再试')
    return
  }
  try {
    await ElMessageBox.confirm(`确认删除《${row.title}》？向量库将同步清理。`, '危险操作', { type: 'warning' })
  } catch {
    return
  }
  try {
    const data = await kbApi.deleteDoc(row.id)
    ElMessage.success(data.vectorDeleted ? '已删除' : (data.warning || '数据库已删除'))
    await loadDocs()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

async function retryDocJob(row: KbDoc) {
  if (!row.lastJobId || retryingDocId.value !== null) return
  retryingDocId.value = row.id
  try {
    await kbApi.retryJob(row.lastJobId)
    ElMessage.success(`已重试任务 #${row.lastJobId}`)
    await loadDocs()
    reloadJobs()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    retryingDocId.value = null
  }
}

onMounted(loadDocs)
onBeforeUnmount(() => {
  unmounted = true
  stopDocsPolling()
})
</script>

<style scoped>
.kb-page {
  min-height: 200px;
}
.filters {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  align-items: center;
}
.block {
  margin-bottom: 16px;
}
.table-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.table-head > span {
  font-size: 14px;
  font-weight: 600;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}
.doc-title {
  font-weight: 600;
  margin-right: 6px;
}
.doc-cat {
  display: inline-block;
  padding: 1px 6px;
  border-radius: 3px;
  background: var(--bg-soft);
  color: var(--muted);
  font-size: 11px;
}
.file-chip {
  color: var(--ink);
  font-size: 12px;
}
.text-chip {
  color: var(--muted);
  font-size: 12px;
}
.effective {
  font-size: 12px;
  color: var(--text);
}
.row-actions {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}
.doc-expand {
  padding: 8px 14px 8px 44px;
  font-size: 12px;
  line-height: 1.8;
  color: var(--muted);
}
.doc-error {
  margin-bottom: 4px;
  color: var(--danger);
  word-break: break-word;
}
.doc-extra {
  word-break: break-all;
}
.doc-extra code {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 11px;
  color: var(--text);
}
.doc-expand-actions {
  margin-top: 8px;
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.field-tip {
  width: 100%;
  margin-top: 4px;
  color: var(--muted, #909399);
  font-size: 11px;
  line-height: 1.5;
}
</style>
