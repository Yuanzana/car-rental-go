<template>
<el-dialog v-model="calendarVisible" title="批量设置日历" width="440px">
      <el-form label-width="90px">
        <el-form-item label="车辆">{{ calendarCar?.title }}</el-form-item>
        <el-form-item label="日期区间">
          <el-date-picker v-model="calendarRange" type="daterange" value-format="YYYY-MM-DD"
                          style="width: 100%" />
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="calendarForm.status" style="width: 100%">
            <el-option label="可租" :value="0" />
            <el-option label="不可租" :value="1" />
            <el-option label="维护中" :value="3" />
          </el-select>
        </el-form-item>
        <el-form-item label="当日价格">
          <el-input-number v-model="calendarForm.price" :min="0" :step="50" style="width: 100%"
                           placeholder="留空则沿用原价" />
        </el-form-item>
        <el-alert type="info" :closable="false" title="已被订单占用的日期不会被覆盖" />
      </el-form>
      <template #footer>
        <el-button @click="calendarVisible = false">取消</el-button>
        <el-button type="primary" :loading="savingCalendar" @click="submitCalendar">保存</el-button>
      </template>
    </el-dialog>

</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { merchantApi } from '../../api/modules/merchant'
import type { MerchantCarItem } from '../../types/models'
import { errorMessage } from '../../utils/error'

const emit = defineEmits<{ (e: 'updated'): void }>()

const calendarVisible = ref(false)
const calendarCar = ref<MerchantCarItem | null>(null)
const calendarRange = ref<string[]>([])
const calendarForm = reactive<{ status: number; price: number | null }>({ status: 3, price: null })
const savingCalendar = ref(false)

function open(row: MerchantCarItem) {
  calendarCar.value = row
  calendarRange.value = []
  calendarForm.status = 3
  calendarForm.price = null
  calendarVisible.value = true
}

async function submitCalendar() {
  if (!calendarRange.value || calendarRange.value.length !== 2) {
    ElMessage.warning('请选择日期区间')
    return
  }
  if (!calendarCar.value) return
  savingCalendar.value = true
  try {
    const data = await merchantApi.setCalendar(calendarCar.value.id, {
      from: calendarRange.value[0],
      to: calendarRange.value[1],
      status: calendarForm.status,
      price: calendarForm.price
    })
    ElMessage.success(`已更新 ${data.updated ?? 0} 天`)
    calendarVisible.value = false
    emit('updated')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    savingCalendar.value = false
  }
}

defineExpose({ open })
</script>
