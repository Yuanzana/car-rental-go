import type { ChatEvent, ChatStreamPayload } from '../types/chat'
import { readStoredToken } from '../stores/auth'
import { handleUnauthorized } from './client'

export type ChatStreamHandler = (event: ChatEvent) => void

/**
 * 浏览器端 SSE：EventSource 不支持 POST + Authorization，所以用 fetch + ReadableStream 手工解析。
 * options.signal 供外部中断（切换会话 / 离开页面）；被外部中断时静默结束，不抛错。
 *
 * 只有服务端明确发出 done 或 error 才算本轮结束；半截回答不当作成功。
 * 总超时 300 s、空闲超时 75 s（retrieval / sources 等任意事件都会重置空闲计时）。
 */
export async function chatStream(
  payload: ChatStreamPayload,
  onEvent: ChatStreamHandler,
  options: { signal?: AbortSignal } = {}
): Promise<void> {
  const { signal } = options
  const controller = new AbortController()
  let interrupted = false
  const onInterrupt = () => {
    interrupted = true
    controller.abort()
  }
  if (signal) signal.addEventListener('abort', onInterrupt)
  const timer = setTimeout(() => controller.abort(), 300000)
  let idleTimer: ReturnType<typeof setTimeout> | null = null
  const armIdleTimer = () => {
    if (idleTimer) clearTimeout(idleTimer)
    idleTimer = setTimeout(() => controller.abort(), 75000)
  }
  let reader: ReadableStreamDefaultReader<Uint8Array> | null = null
  let missingTerminal = false
  try {
    let resp: Response
    try {
      resp = await fetch('/api/ai/chat/stream', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${readStoredToken()}`
        },
        body: JSON.stringify(payload),
        signal: controller.signal
      })
    } catch (e) {
      if (interrupted) return
      const err = e as { name?: string } | null
      throw new Error(err?.name === 'AbortError' ? '对话超时，请重试' : '网络异常，请检查连接')
    }
    if (resp.status === 401) throw handleUnauthorized()
    if (!resp.ok || !resp.body) {
      let msg = `HTTP ${resp.status}`
      try {
        const data = (await resp.json()) as { msg?: string }
        msg = data.msg || msg
      } catch {
        /* 非 JSON 错误响应 */
      }
      throw new Error(msg)
    }

    reader = resp.body.getReader()
    armIdleTimer()
    const decoder = new TextDecoder('utf-8')
    let buffer = ''
    // 只有服务端明确发出 done 或 error 才算本轮结束。代理断流、标签页休眠后定时器
    // 唤醒读到 EOF 等情况可能只得到正常关闭的字节流；不能把半截回答当成成功回复。
    let sawTerminal = false
    const handleEvent: ChatStreamHandler = (evt) => {
      if (evt.event === 'done' || evt.event === 'error') sawTerminal = true
      onEvent(evt)
    }

    while (true) {
      const { done, value } = await reader.read()
      if (done) break
      armIdleTimer()
      buffer += decoder.decode(value, { stream: true })

      let idx: number
      while ((idx = buffer.indexOf('\n\n')) >= 0) {
        const raw = buffer.slice(0, idx)
        buffer = buffer.slice(idx + 2)
        dispatchSSE(raw, handleEvent)
      }
    }
    buffer += decoder.decode()
    if (buffer.trim()) dispatchSSE(buffer, handleEvent)
    // 此时已读完正文但可能被外部中断/超时中止；finally 释放计时器后再判定终态。
    if (!sawTerminal && !interrupted) missingTerminal = true
  } catch (e) {
    if (interrupted) return
    if (reader) throw new Error('连接中断或超时，请重试')
    throw e
  } finally {
    clearTimeout(timer)
    if (idleTimer) clearTimeout(idleTimer)
    if (signal) signal.removeEventListener('abort', onInterrupt)
    if (reader) reader.cancel().catch(() => {})
  }
  if (missingTerminal) throw new Error('对话未正常结束，请重试')
}

/** 解析单个 SSE 帧：event: / data: 行，data 尝试 JSON.parse，纯文本保持原样 */
export function dispatchSSE(raw: string, onEvent: ChatStreamHandler): void {
  let event = 'message'
  const dataLines: string[] = []
  for (const line of raw.split('\n')) {
    if (line.startsWith('event:')) event = line.slice(6).trim()
    else if (line.startsWith('data:')) dataLines.push(line.slice(5).trim())
  }
  if (!dataLines.length) return
  const text = dataLines.join('\n')
  let data: unknown = text
  try {
    data = JSON.parse(text)
  } catch {
    /* 纯文本事件保持原样 */
  }
  onEvent({ event, data } as ChatEvent)
}
