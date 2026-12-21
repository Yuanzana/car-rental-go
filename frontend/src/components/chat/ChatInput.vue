<template>
  <div class="chat-input">
    <div class="quick-tips">
      <button :disabled="loadingHistory || sending" @click="emit('fill', '我有哪些订单')">我的订单</button>
      <button :disabled="loadingHistory || sending" @click="emit('fill', '我钱包还有多少钱')">查钱包</button>
      <button :disabled="loadingHistory || sending" @click="emit('fill', '押金多久能退')">押金规则</button>
      <button :disabled="loadingHistory || sending" @click="emit('fill', quickPickText)">帮我选车</button>
    </div>

    <div class="input-row">
      <el-input :model-value="modelValue" type="textarea" :rows="2" resize="none"
                :placeholder="placeholder"
                @update:model-value="(v: string) => emit('update:modelValue', v)"
                @keydown.enter.exact.prevent="emit('send')" :disabled="sending || loadingHistory" />
      <el-button type="primary" :loading="sending" :disabled="loadingHistory || sending" @click="emit('send')">发送</el-button>
    </div>
    <div class="input-tip">AI 生成内容仅供参考，订单与金额以业务接口为准</div>
  </div>
</template>

<script setup lang="ts">
withDefaults(
  defineProps<{
    modelValue: string
    sending?: boolean
    loadingHistory?: boolean
    placeholder?: string
    quickPickText?: string
  }>(),
  { sending: false, loadingHistory: false, placeholder: '', quickPickText: '' }
)
const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'send'): void
  (e: 'fill', text: string): void
}>()
</script>

<style scoped>
.chat-input {
  flex-shrink: 0;
}
.quick-tips {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  padding: 10px 18px 0;
}
.quick-tips button {
  padding: 5px 10px;
  border: 1px solid var(--line);
  border-radius: 100px;
  background: #fff;
  color: var(--muted);
  font-size: 12px;
  cursor: pointer;
  transition: all 0.2s;
}
.quick-tips button:hover:not(:disabled) {
  border-color: var(--brand);
  background: var(--brand-soft);
  color: var(--brand-deep);
}
.quick-tips button:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
.input-row {
  display: flex;
  gap: 10px;
  align-items: flex-end;
  padding: 12px 18px 6px;
}
.input-row :deep(.el-textarea__inner) {
  font-family: var(--font);
  font-size: 14px;
}
.input-row .el-button {
  height: 54px;
  width: 86px;
}
.input-tip {
  padding: 0 18px 12px;
  color: var(--muted-2);
  font-size: 11px;
}
@media (max-width: 640px) {
  .input-row .el-button {
    width: 72px;
  }
}
</style>
