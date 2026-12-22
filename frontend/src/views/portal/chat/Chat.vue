<template>
  <div class="chat-page">
    <div class="page-shell">
      <div class="chat-head">
        <div>
          <h1>AI 助手</h1>
          <p>找车、查订单、查钱包、解答押金与退改规则</p>
        </div>
        <el-button class="mobile-history" @click="sessionDrawer = true">历史会话</el-button>
      </div>

      <div class="chat-layout">
        <aside class="session-panel">
          <div class="session-head">
            <b>历史会话</b>
            <el-button size="small" text @click="newChat">＋ 新对话</el-button>
          </div>
          <div class="session-list">
            <SessionList :sessions="sessions" :active-id="sessionId"
                         @select="useSession" @remove="removeSession" />
          </div>
        </aside>

        <section class="chat-panel">
          <div class="chat-top">
            <div class="assistant-info">
              <span class="ai-avatar">AI</span>
              <div>
                <b>星辰租车助手</b>
                <span>在线 · 可查车辆 / 订单 / 钱包 / 政策</span>
              </div>
            </div>
            <div class="chat-top-right">
              <RegionPicker v-model="cityCode" size="small" class="chat-region" />
              <ToolBadge :status="toolStatus" />
            </div>
          </div>

          <div v-if="focusCar" class="focus-bar">
            <span>正在咨询：<b>{{ focusCar.title }}</b></span>
            <button class="focus-clear" title="不再针对这辆车提问" @click="focusCar = null">×</button>
          </div>

          <MessageList ref="messageListRef" :messages="messages" :loading-history="loadingHistory" />

          <ChatInput v-model="input" :sending="sending" :loading-history="loadingHistory"
                     :placeholder="chatPlaceholder" :quick-pick-text="quickPickText"
                     @send="send" @fill="fill" />
        </section>
      </div>
    </div>

    <el-drawer v-model="sessionDrawer" title="历史会话" direction="rtl" size="82%">
      <div class="drawer-new">
        <el-button type="primary" style="width: 100%" @click="newChat">＋ 新对话</el-button>
      </div>
      <SessionList :sessions="sessions" :active-id="sessionId"
                   @select="useSession" @remove="removeSession" />
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { aiApi } from '../../../api/modules/ai'
import { carApi } from '../../../api/modules/car'
import { chatStream } from '../../../api/sse'
import ChatInput from '../../../components/chat/ChatInput.vue'
import MessageList from '../../../components/chat/MessageList.vue'
import SessionList from '../../../components/chat/SessionList.vue'
import ToolBadge from '../../../components/chat/ToolBadge.vue'
import RegionPicker from '../../../components/car/RegionPicker.vue'
import { useCityStore } from '../../../stores/city'
import type { ChatMessage, DoneData, RetrievalProgress, Source } from '../../../types/chat'
import type { AISession, CarCard, CarDetail } from '../../../types/models'
import { errorMessage } from '../../../utils/error'
import { cityShortName } from '../../../utils/regions'

const cityStore = useCityStore()
const cityCode = computed<string>({
  get: () => cityStore.cityCode,
  set: (value: string) => cityStore.setCity(value)
})
const cityLabel = computed(() => cityShortName(cityCode.value))
const quickPickText = computed(() => `明天${cityLabel.value}取车，7 座，预算 500 以内有什么推荐？`)
const chatPlaceholder = computed(() => `试试：${quickPickText.value}`)

const GREETING: ChatMessage = { role: 'assistant', content: '你好，我是星辰租车助手。可以帮你找车、查订单、查钱包，也能解答押金和退改规则。' }
const messages = ref<ChatMessage[]>([{ ...GREETING }])
const input = ref('')
const sending = ref(false)
const toolStatus = ref('')
const sessionId = ref('')
const sessions = ref<AISession[]>([])
const sessionDrawer = ref(false)
// 正在拉取某个会话的历史记录：期间禁止发送，且只有最新一次会话切换的响应可以落地
const loadingHistory = ref(false)
// 从车辆详情页点“问 AI”进来时带着的车：助手会知道用户正在看哪一辆
const focusCar = ref<CarDetail | null>(null)
const messageListRef = ref<{ scrollBottom: () => Promise<void> } | null>(null)
let streamAbort: AbortController | null = null
// 会话代号：切换/新建会话时自增；历史响应与流式回调只在代号仍匹配时写入状态
let chatToken = 0
// 最近一次已确认加载完成的会话（用于历史加载失败时只回滚到真实可恢复的状态）
let loadedSessionId = ''
let sessionsSeq = 0
let focusSeq = 0
let disposed = false

const route = useRoute()

function scrollBottom() {
  void messageListRef.value?.scrollBottom()
}

async function loadFocusCar() {
  const carId = Number(route.query.carId) || 0
  const seq = ++focusSeq
  if (!carId) {
    focusCar.value = null
    return
  }
  if (focusCar.value?.id === carId) return
  try {
    const data = await carApi.detail(carId)
    if (seq !== focusSeq) return
    focusCar.value = data
    if (focusCar.value?.cityCode) cityCode.value = String(focusCar.value.cityCode)
  } catch {
    if (seq === focusSeq) focusCar.value = null
  }
}

/** 中断进行中的回复（切换会话 / 新建对话 / 离开页面时调用） */
function stopStream() {
  // 自增会话代号：任何仍在途的流式回调/历史响应立即失效，不能再写入当前状态
  chatToken += 1
  sending.value = false
  if (streamAbort) {
    streamAbort.abort()
    streamAbort = null
  }
  toolStatus.value = ''
}

function fill(text: string) {
  input.value = text
  send()
}

async function loadSessions() {
  const seq = ++sessionsSeq
  try {
    const data = await aiApi.sessions()
    if (seq !== sessionsSeq) return
    sessions.value = data || []
  } catch {
    if (seq !== sessionsSeq) return
    sessions.value = []
  }
}

async function useSession(s: AISession) {
  const targetId = s?.sessionId
  if (!targetId) return
  stopStream()
  const token = ++chatToken
  const prevSessionId = sessionId.value
  const prevMessages = messages.value
  // 先在 await 之前确定目标会话并清空旧的展示内容：加载期间既不能把消息发到旧会话，也不能残留另一会话的消息
  sessionId.value = targetId
  messages.value = []
  sessionDrawer.value = false
  loadingHistory.value = true
  try {
    const history = await aiApi.messages(targetId)
    if (token !== chatToken) return
    const mapped: ChatMessage[] = (history || [])
      .filter((m) => m.role === 'user' || m.role === 'assistant')
      .map((m) => ({ role: m.role as 'user' | 'assistant', content: m.content }))
    messages.value = mapped.length ? mapped : [{ ...GREETING }]
    loadedSessionId = targetId
    scrollBottom()
  } catch (e) {
    if (token !== chatToken) return
    // 加载失败：只有加载前的会话确实是已加载完成的才回滚；连续快速切换时 prev 会话本身仍在加载，
    // 此时退回到干净的新对话，避免停在"有会话 id 但没有内容"的半状态。
    if (loadedSessionId === prevSessionId) {
      sessionId.value = prevSessionId
      messages.value = prevMessages
    } else {
      sessionId.value = ''
      messages.value = [{ ...GREETING }]
      loadedSessionId = ''
    }
    ElMessage.error(errorMessage(e, '历史消息加载失败，请稍后重试'))
  } finally {
    if (token === chatToken) loadingHistory.value = false
  }
}

async function removeSession(s: AISession) {
  try {
    await ElMessageBox.confirm('确认删除该会话及全部消息？', '提示', { type: 'warning' })
  } catch {
    return
  }
  try {
    await aiApi.deleteSession(s.sessionId)
    if (sessionId.value === s.sessionId) newChat()
    loadSessions()
    ElMessage.success('已删除')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

function newChat() {
  stopStream()
  chatToken += 1
  loadingHistory.value = false
  sessionId.value = ''
  loadedSessionId = ''
  messages.value = [{ ...GREETING }]
  sessionDrawer.value = false
}

async function send() {
  // 历史加载期间禁止发送：输入框/按钮已 disabled，这里再兜底，避免把消息发到尚未确认的旧上下文
  if (loadingHistory.value) return
  const text = input.value.trim()
  if (!text || sending.value) return
  const ownerToken = chatToken
  const ownerSessionId = sessionId.value
  input.value = ''
  messages.value.push({ role: 'user', content: text })
  // 直接持有这条回复的对象：流式过程中可能切换会话，messages 会被整体替换，按下标访问会失效
  const reply = reactive<ChatMessage>({
    role: 'assistant',
    content: '',
    cards: [],
    tokens: 0,
    usageEstimated: false,
    retrievalSteps: [],
    sources: [],
    streaming: true
  })
  messages.value.push(reply)
  const controller = new AbortController()
  streamAbort = controller
  sending.value = true
  toolStatus.value = ''
  scrollBottom()

  const payload: { sessionId: string; message: string; cityCode: string; context?: Record<string, unknown> } = {
    sessionId: ownerSessionId,
    message: text,
    cityCode: cityCode.value
  }
  if (focusCar.value) payload.context = { page: 'car-detail', carId: focusCar.value.id }

  try {
    await chatStream(payload, (evt) => {
      // 已经切走/新建/切换会话：残留的流式事件不得写入当前会话
      if (ownerToken !== chatToken) return
      if (evt.event === 'meta') {
        const data = evt.data as { sessionId?: string }
        if (data && data.sessionId) {
          sessionId.value = data.sessionId
          loadedSessionId = data.sessionId
        }
      } else if (evt.event === 'message') {
        const data = evt.data as { delta?: string }
        reply.content += data?.delta || ''
      } else if (evt.event === 'tool') {
        // label 是 AI 服务给的中文说明（如“查询我的订单”），旧版本只有英文内部名
        const data = evt.data as { name?: string; label?: string; status?: string }
        toolStatus.value = data?.status === 'running' ? `${data.label || data.name}…` : ''
      } else if (evt.event === 'cards') {
        reply.cards = Array.isArray(evt.data) ? (evt.data as CarCard[]) : []
      } else if (evt.event === 'retrieval') {
        // 19 · D1：按收到顺序记录检索阶段，回答开始后在气泡顶部折叠成摘要
        const data = evt.data as RetrievalProgress
        if (data && (data.stage || data.message)) {
          if (!reply.retrievalSteps) reply.retrievalSteps = []
          reply.retrievalSteps.push(data)
        }
      } else if (evt.event === 'sources') {
        // 19 · D2：本轮回答用到的来源（KB / WEB），数组顺序即正文引用编号
        reply.sources = Array.isArray(evt.data) ? (evt.data as Source[]) : []
      } else if (evt.event === 'error') {
        const data = evt.data as { msg?: string }
        reply.content += `\n[${data?.msg || '服务异常'}] 你可以稍后重试。`
        reply.streaming = false
      } else if (evt.event === 'done') {
        const data = evt.data as DoneData
        toolStatus.value = ''
        if ((data?.tokens ?? 0) > 0) {
          reply.tokens = data.tokens
          reply.usageEstimated = !!data.usageEstimated
        }
        // 19 · D3：done.rag 为新增字段；旧 Python 不返回时保持原有行为
        if (data?.rag) {
          reply.rag = data.rag
          if (reply.retrievalSteps?.length && data.rag.used) {
            const times = Math.max(1, (data.rag.rewrites || 0) + 1)
            reply.retrievalSummary = `查了 ${times} 次知识库，保留 ${data.rag.kept || 0} 条`
          }
        }
        reply.streaming = false
      }
      scrollBottom()
    }, { signal: controller.signal })
  } catch (e) {
    if (ownerToken !== chatToken) return
    reply.content = `连接失败：${errorMessage(e)}（可重试）`
  } finally {
    // 只在自己的请求上收尾：若中途切换了会话并已开始新的对话，sending 由新的请求管理
    if (streamAbort === controller) {
      streamAbort = null
      sending.value = false
    }
    // 只有仍属于当前会话的回复才收尾；切走后的旧回复随旧 messages 一起被丢弃
    if (ownerToken === chatToken) {
      reply.streaming = false
      // 被中断且没有收到内容：移除这条空回复，不留下"没有返回内容"
      if (controller.signal.aborted && !reply.content) {
        const index = messages.value.indexOf(reply)
        if (index >= 0) messages.value.splice(index, 1)
      } else if (!reply.content) {
        reply.content = '（没有返回内容）'
      }
      toolStatus.value = ''
    }
    // 组件已卸载时不再发起会话列表请求，避免卸载后的多余网络请求与状态写入
    if (!disposed) loadSessions()
  }
}

onMounted(() => {
  loadSessions()
  loadFocusCar()
})
watch(() => route.query.carId, loadFocusCar)
onBeforeUnmount(() => {
  disposed = true
  // 使在途的会话列表 / 车辆详情响应全部失效，再中止流式请求
  sessionsSeq += 1
  focusSeq += 1
  stopStream()
})
</script>

<style scoped>
.chat-page {
  background: var(--bg-soft);
  min-height: calc(100vh - 64px);
  padding-bottom: 32px;
}
.chat-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  padding: 30px 0 18px;
}
.chat-head h1 {
  font-size: 30px;
  font-weight: 500;
}
.chat-head p {
  margin-top: 8px;
  color: var(--muted);
  font-size: 13px;
}
.mobile-history {
  display: none;
}
.chat-layout {
  display: grid;
  grid-template-columns: 280px 1fr;
  gap: 16px;
  height: calc(100vh - 220px);
  min-height: 520px;
}
.session-panel,
.chat-panel {
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 10px;
  overflow: hidden;
}
.session-panel {
  display: flex;
  flex-direction: column;
}
.session-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 16px 16px 12px;
  border-bottom: 1px solid var(--line);
}
.session-list {
  flex: 1;
  overflow-y: auto;
  padding: 8px;
}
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
.chat-panel {
  display: flex;
  flex-direction: column;
}
.chat-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 18px;
  border-bottom: 1px solid var(--line);
}
.chat-top-right {
  display: flex;
  align-items: center;
  gap: 8px;
}
.chat-region {
  width: 170px;
}
.assistant-info {
  display: flex;
  align-items: center;
  gap: 10px;
}
.ai-avatar,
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
.assistant-info b {
  display: block;
  font-size: 14px;
}
.assistant-info span {
  display: block;
  margin-top: 2px;
  color: var(--muted-2);
  font-size: 11px;
}
.tool-pill {
  padding: 5px 10px;
  border-radius: 100px;
  background: var(--brand-soft);
  color: var(--brand-deep);
  font-size: 11px;
}
.focus-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 6px 18px;
  border-bottom: 1px solid var(--line);
  background: var(--bg-warm);
  color: var(--muted);
  font-size: 12px;
}
.focus-bar b {
  color: var(--ink);
  font-weight: 600;
}
.focus-clear {
  border: none;
  background: transparent;
  color: var(--muted-2);
  font-size: 16px;
  line-height: 1;
  cursor: pointer;
  padding: 0 4px;
}
.focus-clear:hover {
  color: var(--danger);
}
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
.msg.user .bubble {
  background: var(--brand-soft);
  border-color: #ffe9b8;
  border-bottom-right-radius: 3px;
}
.bubble {
  max-width: 74%;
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
.typing {
  color: var(--muted-2);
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
.drawer-new {
  margin-bottom: 12px;
}

@media (max-width: 900px) {
  .mobile-history {
    display: inline-flex;
  }
  .chat-layout {
    grid-template-columns: 1fr;
    height: calc(100vh - 240px);
  }
  .session-panel {
    display: none;
  }
  .bubble {
    max-width: 86%;
  }
}
@media (max-width: 640px) {
  .chat-head {
    align-items: flex-start;
    flex-direction: column;
    padding-top: 22px;
  }
  .chat-layout {
    height: calc(100vh - 250px);
    min-height: 480px;
  }
  .input-row .el-button {
    width: 72px;
  }
  .chat-region {
    width: 132px;
  }
}
</style>
