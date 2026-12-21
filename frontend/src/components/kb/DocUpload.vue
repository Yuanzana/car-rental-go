<template>
  <el-dialog :model-value="modelValue" title="上传文件入库" width="620px"
             :close-on-click-modal="!uploading" :close-on-press-escape="!uploading"
             @update:model-value="(v: boolean) => emit('update:modelValue', v)" @closed="reset">
    <el-alert type="info" :closable="false" show-icon class="upload-tip"
              title="支持 PDF、Word（.docx）、Markdown（.md）、纯文本（.txt）；单文件 ≤ 8MB；扫描件 PDF 无法提取文字，任务会失败并提示。" />
    <el-upload
      ref="uploadRef"
      v-model:file-list="fileList"
      class="uploader"
      drag
      accept=".pdf,.docx,.md,.txt"
      :auto-upload="false"
      :limit="1"
      :disabled="uploading"
      :on-change="onFileChange"
      :on-remove="onFileRemove"
      :on-exceed="onExceed"
    >
      <el-icon class="el-icon--upload"><UploadFilled /></el-icon>
      <div class="el-upload__text">将文件拖到此处，或 <em>点击选择文件</em></div>
      <template #tip>
        <div class="el-upload__tip">仅支持单个文件，≤ 8MB；扩展名与文件头都会校验</div>
      </template>
    </el-upload>
    <div v-if="selectedFile" class="selected-file">
      <span class="file-name">{{ selectedFile.name }}</span>
      <span class="file-size">{{ formatFileSize(selectedFile.size) }}</span>
    </div>
    <el-form label-width="86px" class="upload-form">
      <el-row :gutter="12">
        <el-col :span="12">
          <el-form-item label="标题">
            <el-input v-model="form.title" maxlength="150" placeholder="留空则使用文件名" />
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item label="分类">
            <el-select v-model="form.category" clearable filterable allow-create default-first-option
                       placeholder="选择或输入分类" style="width: 100%">
              <el-option label="流程" value="流程" />
              <el-option label="押金" value="押金" />
              <el-option label="保险" value="保险" />
              <el-option label="违章" value="违章" />
            </el-select>
          </el-form-item>
        </el-col>
      </el-row>
      <el-row :gutter="12">
        <el-col :span="12">
          <el-form-item label="版本">
            <el-input v-model="form.version" maxlength="20" placeholder="v1" />
          </el-form-item>
        </el-col>
        <el-col :span="6">
          <el-form-item label="生效日" label-width="64px">
            <el-date-picker v-model="form.effectiveFrom" type="date" value-format="YYYY-MM-DD"
                            clearable placeholder="可留空" style="width: 100%" />
          </el-form-item>
        </el-col>
        <el-col :span="6">
          <el-form-item label="失效日" label-width="64px">
            <el-date-picker v-model="form.effectiveTo" type="date" value-format="YYYY-MM-DD"
                            clearable placeholder="可留空" style="width: 100%" />
          </el-form-item>
        </el-col>
      </el-row>
    </el-form>
    <template #footer>
      <el-button :disabled="uploading" @click="close">取消</el-button>
      <el-button type="primary" :loading="uploading" :disabled="!selectedFile || uploading" @click="submit">上传并入库</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { UploadFilled } from '@element-plus/icons-vue'
import type { UploadFile, UploadInstance, UploadUserFile } from 'element-plus'
import { kbApi } from '../../api/modules/kb'
import { KB_UPLOAD_ACCEPT, KB_UPLOAD_MAX_BYTES } from '../../types/enums'
import type { KbUploadMeta, KbUploadResult } from '../../types/kb'
import { errorMessage } from '../../utils/error'
import { formatFileSize } from '../../utils/format'

defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'uploaded', result: KbUploadResult): void
}>()

const uploadRef = ref<UploadInstance | null>(null)
const fileList = ref<UploadUserFile[]>([])
const selectedFile = ref<File | null>(null)
const uploading = ref(false)
const form = reactive({
  title: '',
  category: '',
  version: 'v1',
  effectiveFrom: '',
  effectiveTo: ''
})

function close() {
  if (uploading.value) return
  emit('update:modelValue', false)
}

function reset() {
  uploadRef.value?.clearFiles()
  fileList.value = []
  selectedFile.value = null
  uploading.value = false
  form.title = ''
  form.category = ''
  form.version = 'v1'
  form.effectiveFrom = ''
  form.effectiveTo = ''
}

function onFileChange(file: UploadFile) {
  const raw = file.raw
  selectedFile.value = null
  if (!raw) return
  const lower = raw.name.toLowerCase()
  const allowed = KB_UPLOAD_ACCEPT.split(',').some((ext) => lower.endsWith(ext))
  if (!allowed) {
    ElMessage.warning('不支持的文件类型，仅支持 PDF、Word（.docx）、Markdown、纯文本')
    fileList.value = []
    return
  }
  if (raw.size <= 0) {
    ElMessage.warning('请选择要上传的文件')
    fileList.value = []
    return
  }
  if (raw.size > KB_UPLOAD_MAX_BYTES) {
    ElMessage.warning('文件不能超过 8MB')
    fileList.value = []
    return
  }
  selectedFile.value = raw
}

function onFileRemove() {
  selectedFile.value = null
}

function onExceed() {
  ElMessage.warning('一次只能上传一个文件，请先移除已选文件')
}

async function submit() {
  if (!selectedFile.value || uploading.value) return
  if (form.effectiveFrom && form.effectiveTo && form.effectiveTo < form.effectiveFrom) {
    ElMessage.warning('生效期的结束日期不能早于开始日期')
    return
  }
  const meta: KbUploadMeta = {}
  if (form.title.trim()) meta.title = form.title.trim()
  if (form.category.trim()) meta.category = form.category.trim()
  if (form.version.trim()) meta.version = form.version.trim()
  if (form.effectiveFrom) meta.effectiveFrom = form.effectiveFrom
  if (form.effectiveTo) meta.effectiveTo = form.effectiveTo
  uploading.value = true
  try {
    const data = await kbApi.uploadDoc(selectedFile.value, meta)
    ElMessage.success(`已上传《${data.fileName || selectedFile.value.name}》，已提交入库任务 #${data.jobId}`)
    emit('uploaded', data)
    emit('update:modelValue', false)
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    uploading.value = false
  }
}
</script>

<style scoped>
.upload-tip {
  margin-bottom: 12px;
}
.uploader {
  width: 100%;
}
.uploader :deep(.el-upload) {
  width: 100%;
}
.uploader :deep(.el-upload-dragger) {
  padding: 22px 12px;
}
.selected-file {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-top: 10px;
  padding: 8px 12px;
  border-radius: 6px;
  background: var(--brand-soft);
  color: var(--ink);
  font-size: 12px;
}
.file-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 600;
}
.file-size {
  color: var(--muted);
  flex-shrink: 0;
}
.upload-form {
  margin-top: 14px;
}
</style>
