<template>
  <el-dialog v-model="reviewVisible" title="评价本次租车" width="460px">
    <el-form label-width="70px">
      <el-form-item label="车辆">{{ reviewOrder?.carTitle }}</el-form-item>
      <el-form-item label="评分">
        <el-rate v-model="reviewForm.score" />
      </el-form-item>
      <el-form-item label="内容">
        <el-input v-model="reviewForm.content" type="textarea" :rows="4"
                  placeholder="说说车况、取还车体验…" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="reviewVisible = false">取消</el-button>
      <el-button type="primary" :loading="reviewing" :disabled="reviewing" @click="submitReview">提交评价</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { reviewApi } from '../../api/modules/review'
import type { OrderListItem } from '../../types/models'
import { errorMessage } from '../../utils/error'

const reviewVisible = ref(false)
const reviewOrder = ref<OrderListItem | null>(null)
const reviewForm = reactive({ score: 5, content: '' })
const reviewing = ref(false)
let reviewToken = 0

function open(row: OrderListItem) {
  reviewToken += 1
  reviewing.value = false
  reviewOrder.value = row
  reviewForm.score = 5
  reviewForm.content = ''
  reviewVisible.value = true
}

async function submitReview() {
  if (reviewing.value) return
  const target = reviewOrder.value
  if (!target?.orderNo) return
  const token = reviewToken
  reviewing.value = true
  try {
    await reviewApi.submit(target.orderNo, { score: reviewForm.score, content: reviewForm.content })
    if (token === reviewToken) {
      ElMessage.success('评价已提交')
      reviewVisible.value = false
    }
  } catch (e) {
    if (token === reviewToken) ElMessage.error(errorMessage(e))
  } finally {
    if (token === reviewToken) reviewing.value = false
  }
}

defineExpose({ open })
</script>
