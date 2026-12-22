<template>
  <div v-if="variant === 'grid'" class="photo-grid">
    <div v-for="slot in gridSlots" :key="slot.key" class="photo-slot">
      <el-upload class="photo-uploader" accept="image/jpeg,image/png,image/webp" :show-file-list="false"
                 :disabled="slot.uploading || disabled" :http-request="requestFor(slot)">
        <div :class="['photo-box', { filled: slot.preview, loading: slot.uploading }]">
          <img v-if="slot.preview" :src="slot.preview" :alt="slot.title" />
          <div v-else class="photo-placeholder">
            <el-icon :size="24"><Camera /></el-icon>
            <span>{{ slot.uploading ? '上传中…' : '点击拍照 / 上传' }}</span>
          </div>
          <div v-if="slot.preview" class="photo-change"><el-icon><Refresh /></el-icon>点击更换</div>
          <span v-if="slot.objectKey" class="photo-ok"><el-icon><CircleCheckFilled /></el-icon>已上传</span>
        </div>
      </el-upload>
      <div class="photo-label"><b>{{ slot.title }}</b><span>{{ slot.hint }}</span></div>
    </div>
  </div>
  <el-upload v-else accept="image/jpeg,image/png,image/webp" :show-file-list="false"
             :disabled="damageSlot.uploading || disabled" :http-request="requestFor(damageSlot)">
    <div :class="['damage-upload', damageSlot.preview ? 'has-preview' : '']">
      <img v-if="damageSlot.preview" :src="damageSlot.preview" alt="车损照片" />
      <div v-else class="photo-placeholder">
        <el-icon :size="22"><Picture /></el-icon>
        <span>{{ damageSlot.uploading ? '上传中…' : '上传车损部位照片' }}</span>
      </div>
      <span v-if="damageSlot.objectKey" class="photo-ok"><el-icon><CircleCheckFilled /></el-icon>已上传</span>
    </div>
  </el-upload>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive } from 'vue'
import { ElMessage } from 'element-plus'
import type { UploadRequestOptions } from 'element-plus'
import { Camera, CircleCheckFilled, Picture, Refresh } from '@element-plus/icons-vue'
import { inspectionApi } from '../../api/modules/inspection'
import type { PhotoUploadSlot, PhotoUploaderExpose } from '../../types/models'
import { errorMessage } from '../../utils/error'

const props = withDefaults(
  defineProps<{
    orderNo: string
    disabled?: boolean
    variant?: 'grid' | 'single'
  }>(),
  { disabled: false, variant: 'grid' }
)
const emit = defineEmits<{ (e: 'uploading-change', count: number): void }>()

const gridSlots = reactive<PhotoUploadSlot[]>([
  { key: 'front', title: '车身前方', hint: '正面整体', category: 'BODY', objectKey: '', preview: '', uploading: false },
  { key: 'left', title: '车身左侧', hint: '含左侧车轮与车门', category: 'BODY', objectKey: '', preview: '', uploading: false },
  { key: 'right', title: '车身右侧', hint: '含右侧车轮与车门', category: 'BODY', objectKey: '', preview: '', uploading: false },
  { key: 'rear', title: '车身后方', hint: '含后保险杠', category: 'BODY', objectKey: '', preview: '', uploading: false },
  { key: 'dashboard', title: '仪表盘', hint: '同时拍到里程数与故障灯', category: 'DASHBOARD', objectKey: '', preview: '', uploading: false },
  { key: 'energy', title: '油量 / 电量', hint: '仪表油表或电量显示', category: 'ENERGY', objectKey: '', preview: '', uploading: false }
])
const damageSlot = reactive<PhotoUploadSlot>({
  key: 'damage',
  title: '车损照片',
  category: 'DAMAGE',
  objectKey: '',
  preview: '',
  uploading: false
})

const activeSlots = computed(() => (props.variant === 'single' ? [damageSlot] : gridSlots))
// 上传请求可能在组件卸载后才返回：卸载后不得再创建对象 URL，否则无人回收
let unmounted = false

function emitUploading() {
  emit('uploading-change', activeSlots.value.filter((s) => s.uploading).length)
}

function requestFor(slot: PhotoUploadSlot) {
  return (opt: UploadRequestOptions) => doUpload(slot, opt.file)
}

async function doUpload(slot: PhotoUploadSlot, file: File) {
  if (!file) return
  if (!['image/jpeg', 'image/png', 'image/webp'].includes(file.type)) {
    ElMessage.warning('仅支持 JPG、PNG、WEBP 格式的真实图片')
    return
  }
  if (file.size > 8 * 1024 * 1024) {
    ElMessage.warning('单张照片不能超过 8MB，请压缩后重试')
    return
  }
  slot.uploading = true
  emitUploading()
  try {
    const fd = new FormData()
    fd.append('orderNo', props.orderNo)
    fd.append('category', slot.category)
    fd.append('file', file)
    const data = await inspectionApi.uploadPhoto(fd)
    if (unmounted) return
    if (slot.preview) URL.revokeObjectURL(slot.preview)
    slot.preview = URL.createObjectURL(file)
    slot.objectKey = data.objectKey
    ElMessage.success(`${slot.title}上传成功`)
  } catch (e) {
    if (!unmounted) ElMessage.error(errorMessage(e))
  } finally {
    if (!unmounted) {
      slot.uploading = false
      emitUploading()
    }
  }
}

function getState() {
  return {
    slots: activeSlots.value,
    uploading: activeSlots.value.filter((s) => s.uploading)
  }
}

onBeforeUnmount(() => {
  unmounted = true
  activeSlots.value.forEach((s) => {
    if (s.preview) {
      URL.revokeObjectURL(s.preview)
      s.preview = ''
    }
  })
})

defineExpose<PhotoUploaderExpose>({ getState })
</script>

<style scoped>
.photo-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 16px 20px;
  margin-bottom: 18px;
}
.photo-uploader {
  width: 100%;
  display: block;
}
.photo-uploader :deep(.el-upload) {
  width: 100%;
  display: block;
}
.photo-box {
  position: relative;
  aspect-ratio: 16 / 10;
  border: 1px dashed #c9d0dc;
  border-radius: 10px;
  overflow: hidden;
  background: #f7f9fc;
  cursor: pointer;
  transition: border-color 0.2s;
}
.photo-box:hover {
  border-color: var(--brand);
}
.photo-box.filled {
  border-style: solid;
}
.photo-box.loading {
  opacity: 0.55;
}
.photo-box > img,
.damage-upload > img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}
.photo-placeholder {
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: #8b98aa;
  font-size: 12px;
}
.photo-change {
  position: absolute;
  inset: auto 0 0;
  padding: 6px;
  text-align: center;
  color: #fff;
  background: rgba(17, 24, 39, 0.55);
  font-size: 11px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
}
.photo-ok {
  position: absolute;
  left: 8px;
  top: 8px;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  color: #fff;
  background: rgba(24, 160, 88, 0.9);
  border-radius: 20px;
  padding: 2px 8px;
  font-size: 10px;
}
.photo-label {
  display: flex;
  flex-direction: column;
  gap: 3px;
  margin-top: 7px;
}
.photo-label b {
  font-size: 13px;
  font-weight: 500;
}
.photo-label span {
  font-size: 11px;
  color: var(--muted-2);
}
.damage-upload {
  position: relative;
  width: 220px;
  aspect-ratio: 16 / 10;
  border: 1px dashed #c9d0dc;
  border-radius: 10px;
  overflow: hidden;
  background: #f7f9fc;
  cursor: pointer;
}
@media (max-width: 760px) {
  .photo-grid {
    grid-template-columns: repeat(2, 1fr);
    gap: 12px;
  }
}
</style>
