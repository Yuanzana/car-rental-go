<template>
  <div class="session-list-inner">
    <div v-for="s in sessions" :key="s.sessionId"
         :class="['session', { active: s.sessionId === activeId }]"
         @click="emit('select', s)">
      <div class="session-main">
        <div class="session-title">{{ s.title || '未命名会话' }}</div>
        <div class="session-meta">{{ short(s.updateTime || s.createTime) }} · {{ s.messageCount }} 条</div>
      </div>
      <button class="session-del" title="删除会话" @click.stop="emit('remove', s)">×</button>
    </div>
    <el-empty v-if="!sessions.length" description="还没有历史会话" :image-size="64" />
  </div>
</template>

<script setup lang="ts">
import type { AISession } from '../../types/models'
import { formatDateTimeMinute } from '../../utils/format'

defineProps<{
  sessions: AISession[]
  activeId?: string
}>()
const emit = defineEmits<{
  (e: 'select', session: AISession): void
  (e: 'remove', session: AISession): void
}>()

const short = (v?: string | null) => formatDateTimeMinute(v, '')
</script>

<style scoped>
.session {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 11px 10px;
  border-radius: 6px;
  cursor: pointer;
  transition: background 0.2s;
}
.session:hover {
  background: var(--bg-soft);
}
.session.active {
  background: var(--brand-soft);
}
.session-main {
  flex: 1;
  min-width: 0;
}
.session-title {
  font-size: 13px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.session-meta {
  margin-top: 4px;
  color: var(--muted-2);
  font-size: 11px;
}
.session-del {
  border: none;
  background: transparent;
  color: var(--muted-2);
  font-size: 18px;
  line-height: 1;
  cursor: pointer;
  padding: 2px 5px;
  border-radius: 4px;
}
.session-del:hover {
  background: #fee;
  color: var(--danger);
}
</style>
