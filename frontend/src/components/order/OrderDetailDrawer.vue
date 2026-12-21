<template>
  <el-drawer :model-value="modelValue" title="订单详情" size="480px"
             @update:model-value="(v: boolean) => emit('update:modelValue', v)">
    <template v-if="order">
      <el-descriptions :column="1" border size="small">
        <el-descriptions-item label="订单号">{{ order.orderNo }}</el-descriptions-item>
        <el-descriptions-item label="车辆">{{ order.carTitle }}</el-descriptions-item>
        <el-descriptions-item label="租期">{{ fmt(order.startTime) }} ~ {{ fmt(order.endTime) }}</el-descriptions-item>
        <el-descriptions-item label="状态">{{ order.statusLabel }}</el-descriptions-item>
        <el-descriptions-item label="租金">¥{{ order.rentAmount }}</el-descriptions-item>
        <el-descriptions-item label="保险">¥{{ order.insuranceAmount }}</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.oneWayFee) > 0" label="异地还车费">¥{{ order.oneWayFee }}</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.memberDiscount) > 0" label="会员优惠">-¥{{ order.memberDiscount }}（{{ order.memberLevel }}）</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.couponDiscount) > 0" label="优惠券">-¥{{ order.couponDiscount }}（{{ order.couponName || '优惠券' }}）</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.discountAmount) > 0 && !order.couponDiscount && !order.memberDiscount" label="优惠减免">-¥{{ order.discountAmount }}</el-descriptions-item>
        <el-descriptions-item label="押金">¥{{ order.depositAmount }}（还车解冻）</el-descriptions-item>
        <el-descriptions-item label="应付合计">¥{{ order.totalAmount }}</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.paidAmount) > 0" label="已付金额">¥{{ order.paidAmount }}</el-descriptions-item>
        <el-descriptions-item v-if="order.pickupTime" label="实际取车">{{ fmt(order.pickupTime) }}</el-descriptions-item>
        <el-descriptions-item v-if="order.pickupMileage !== null && order.pickupMileage !== undefined" label="取车里程">{{ order.pickupMileage }} km</el-descriptions-item>
        <el-descriptions-item v-if="order.pickupEnergy !== null && order.pickupEnergy !== undefined" label="取车油/电量">{{ order.pickupEnergy }}%</el-descriptions-item>
        <el-descriptions-item v-if="order.returnTime" label="实际还车">{{ fmt(order.returnTime) }}</el-descriptions-item>
        <el-descriptions-item v-if="order.returnMileage" label="还车里程">{{ order.returnMileage }} km</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.changeFee) > 0" label="改期手续费">¥{{ order.changeFee }}</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.cancelFee) > 0" label="取消手续费">¥{{ order.cancelFee }}</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.lateFee) > 0" label="逾期还车费">¥{{ order.lateFee }}</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.cleaningFee) > 0" label="整备清洁费">¥{{ order.cleaningFee }}</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.energyFee) > 0" label="能源补给费">¥{{ order.energyFee }}</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.extraFee) > 0" label="其他费用">¥{{ order.extraFee }}</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.earlyRefund) > 0" label="提前还车退款">-¥{{ order.earlyRefund }}</el-descriptions-item>
        <el-descriptions-item v-if="order.settledAmount !== null && order.settledAmount !== undefined" label="结算金额">¥{{ order.settledAmount }}</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.refundAmount) > 0" label="退回金额">¥{{ order.refundAmount }}</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.depositDeducted) > 0" label="押金抵扣">¥{{ order.depositDeducted }}</el-descriptions-item>
        <el-descriptions-item v-if="order.settlementNote" label="结算说明">{{ order.settlementNote }}</el-descriptions-item>
        <el-descriptions-item v-if="Number(order.growthEarned) > 0" label="会员成长">+{{ order.growthEarned }} 成长值 / +{{ order.pointsEarned }} 积分</el-descriptions-item>
        <el-descriptions-item v-if="order.cancelReason" label="取消原因">{{ order.cancelReason }}</el-descriptions-item>
      </el-descriptions>
      <OrderTimeline :timeline="order.timeline || []" />
    </template>
  </el-drawer>
</template>

<script setup lang="ts">
import OrderTimeline from './OrderTimeline.vue'
import type { OrderDetail } from '../../types/models'

defineProps<{
  modelValue: boolean
  order: OrderDetail | null
}>()
const emit = defineEmits<{ (e: 'update:modelValue', value: boolean): void }>()

const fmt = (v?: string | null) => (v ? String(v).replace('T', ' ').slice(0, 19) : '')
</script>
