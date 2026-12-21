<template>
  <div ref="listRef" class="messages">
    <div v-if="loadingHistory" class="history-loading">正在加载历史消息…</div>
    <div v-for="(m, i) in messages" :key="i" :class="['msg', m.role]">
      <span v-if="m.role === 'assistant'" class="msg-avatar">AI</span>
      <div class="msg-column">
        <div class="bubble">
          <RetrievalSteps v-if="m.role === 'assistant' && m.retrievalSteps && m.retrievalSteps.length"
                          :steps="m.retrievalSteps" :collapsed="!!m.content" :summary="m.retrievalSummary" />
          <span v-if="m.content" class="msg-content"><template v-for="(seg, si) in contentSegments(m.content)" :key="si"><span :class="{ 'grounding-warning': seg.warning }">{{ seg.text }}</span></template></span>
          <span v-else class="typing">思考中…</span>
          <div v-if="m.cards && m.cards.length" class="cards">
            <div v-for="c in m.cards" :key="c.carId" class="card" @click="router.push(`/cars/${c.carId}`)">
              <div class="card-title">{{ c.title }}</div>
              <div class="card-price">¥{{ c.price }}/天</div>
              <span class="card-link">查看详情 →</span>
            </div>
          </div>
        </div>
        <SourceList v-if="m.role === 'assistant' && m.sources && m.sources.length" :sources="m.sources" />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { useRouter } from 'vue-router'
import RetrievalSteps from './RetrievalSteps.vue'
import SourceList from './SourceList.vue'
import type { ChatMessage } from '../../types/chat'

defineProps<{
  messages: ChatMessage[]
  loadingHistory?: boolean
}>()

const router = useRouter()
const listRef = ref<HTMLElement | null>(null)

/** 无据提示由后端追加在正文末尾；这里只把这一句用不同颜色渲染，正文仍是纯文本插值 */
const GROUNDING_WARNING = '提示：以上回答的部分内容在知识库中找不到依据，请以平台规则为准。'
interface ContentSegment {
  text: string
  warning: boolean
}
function contentSegments(content: string): ContentSegment[] {
  const text = content || ''
  const segments: ContentSegment[] = []
  let cursor = 0
  let index = text.indexOf(GROUNDING_WARNING)
  while (index >= 0) {
    if (index > cursor) segments.push({ text: text.slice(cursor, index), warning: false })
    segments.push({ text: GROUNDING_WARNING, warning: true })
    cursor = index + GROUNDING_WARNING.length
    index = text.indexOf(GROUNDING_WARNING, cursor)
  }
  if (cursor < text.length) segments.push({ text: text.slice(cursor), warning: false })
  return segments.length ? segments : [{ text, warning: false }]
}

async function scrollBottom() {
  await nextTick()
  if (listRef.value) listRef.value.scrollTop = listRef.value.scrollHeight
}

defineExpose({ scrollBottom, contentSegments })
</script>

<style scoped>
.messages {
  flex: 1;
  overflow-y: auto;
  padding: 18px;
  background: #fcfcfd;
}
.history-loading {
  padding: 24px 0;
  color: var(--muted);
  font-size: 13px;
  text-align: center;
}
.msg {
  display: flex;
  gap: 10px;
  margin-bottom: 16px;
}
.msg.user {
  justify-content: flex-end;
}
.msg-column {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  min-width: 0;
  max-width: 74%;
}
.msg.user .msg-column {
  align-items: flex-end;
}
.msg.user .bubble {
  background: var(--brand-soft);
  border-color: #ffe9b8;
  border-bottom-right-radius: 3px;
}
.bubble {
  max-width: 100%;
  padding: 11px 14px;
  border: 1px solid var(--line);
  border-radius: 8px;
  border-bottom-left-radius: 3px;
  background: #fff;
  color: var(--text);
  white-space: pre-wrap;
  line-height: 1.75;
  font-size: 14px;
}
.msg-avatar {
  width: 32px;
  height: 32px;
  border-radius: 8px;
  background: var(--brand);
  color: var(--ink);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 11px;
  font-weight: 700;
  flex-shrink: 0;
}
.typing {
  color: var(--muted-2);
}
.msg-content {
  white-space: pre-wrap;
}
.grounding-warning {
  color: #b45309;
  font-weight: 500;
}
.cards {
  display: flex;
  gap: 8px;
  margin-top: 10px;
  flex-wrap: wrap;
}
.card {
  min-width: 150px;
  padding: 10px 12px;
  border: 1px solid var(--line);
  border-radius: 6px;
  background: var(--bg-warm);
  cursor: pointer;
  transition: border-color 0.2s, transform 0.2s;
}
.card:hover {
  border-color: var(--brand);
  transform: translateY(-2px);
}
.card-title {
  font-size: 13px;
  font-weight: 600;
}
.card-price {
  margin-top: 5px;
  color: var(--brand-deep);
  font-size: 13px;
  font-weight: 600;
}
.card-link {
  display: inline-block;
  margin-top: 6px;
  color: var(--muted-2);
  font-size: 11px;
}
@media (max-width: 900px) {
  .msg-column {
    max-width: 86%;
  }
}
</style>
