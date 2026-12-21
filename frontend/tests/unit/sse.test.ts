import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { chatStream, dispatchSSE } from '../../src/api/sse'
import type { ChatEvent } from '../../src/types/chat'
import { loginDismissed, loginPrompt } from '../../src/composables/useLoginPrompt'

function streamResponse(chunks: string[], init: { status?: number; ok?: boolean; jsonBody?: unknown } = {}) {
  const encoder = new TextEncoder()
  let index = 0
  const reader = {
    read: vi.fn(async () => {
      if (index >= chunks.length) return { done: true, value: undefined }
      return { done: false, value: encoder.encode(chunks[index++]) }
    }),
    cancel: vi.fn(async () => undefined)
  }
  return {
    status: init.status ?? 200,
    ok: init.ok ?? (init.status ?? 200) < 400,
    body: { getReader: () => reader },
    json: vi.fn(async () => init.jsonBody ?? {}),
    reader
  }
}

describe('dispatchSSE', () => {
  it('parses JSON events and plain text events', () => {
    const events: ChatEvent[] = []
    dispatchSSE('event: meta\ndata: {"sessionId":"s1","traceId":"t1"}', (e) => events.push(e))
    dispatchSSE('event: message\ndata: {"delta":"你"}\n', (e) => events.push(e))
    dispatchSSE('event: ping\ndata: pong', (e) => events.push(e))
    dispatchSSE('data: {"x":1}', (e) => events.push(e))
    expect(events).toHaveLength(4)
    expect(events[0]).toEqual({ event: 'meta', data: { sessionId: 's1', traceId: 't1' } })
    expect(events[1]).toEqual({ event: 'message', data: { delta: '你' } })
    expect(events[2]).toEqual({ event: 'ping', data: 'pong' })
    expect(events[3]).toEqual({ event: 'message', data: { x: 1 } })
  })

  it('joins multi-line data and ignores frames without data', () => {
    const events: ChatEvent[] = []
    dispatchSSE('event: note\ndata: line1\ndata: line2', (e) => events.push(e))
    dispatchSSE('event: empty', (e) => events.push(e))
    expect(events).toEqual([{ event: 'note', data: 'line1\nline2' }])
  })
})

describe('chatStream', () => {
  beforeEach(() => {
    localStorage.clear()
    vi.restoreAllMocks()
  })
  afterEach(() => {
    loginDismissed()
    vi.unstubAllGlobals()
  })

  it('streams SSE events and requires a terminal done/error event', async () => {
    localStorage.setItem('cr_token', 'jwt-1')
    const resp = streamResponse([
      'event: meta\ndata: {"sessionId":"s1"}\n\n',
      'event: message\ndata: {"delta":"还车"}',
      '\n\nevent: done\ndata: {"tokens":12}\n\n'
    ])
    const fetchMock = vi.fn(async () => resp)
    vi.stubGlobal('fetch', fetchMock)
    const events: ChatEvent[] = []
    await chatStream({ message: '押金多久退？', cityCode: '310100' }, (e) => events.push(e))
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/ai/chat/stream')
    expect(init.method).toBe('POST')
    expect((init.headers as Record<string, string>).Authorization).toBe('Bearer jwt-1')
    expect(JSON.parse(String(init.body))).toEqual({ message: '押金多久退？', cityCode: '310100' })
    expect(events.map((e) => e.event)).toEqual(['meta', 'message', 'done'])
    expect(events[1]).toEqual({ event: 'message', data: { delta: '还车' } })
  })

  it('fails when the stream closes without done/error', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => streamResponse(['event: message\ndata: {"delta":"半截"}\n\n'])))
    const events: ChatEvent[] = []
    await expect(chatStream({ message: 'hi' }, (e) => events.push(e))).rejects.toThrow('对话未正常结束，请重试')
    expect(events).toHaveLength(1)
  })

  it('surfaces business error messages from non-OK responses', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => streamResponse([], { status: 429, ok: false, jsonBody: { msg: '请求过于频繁' } }))
    )
    await expect(chatStream({ message: 'hi' }, () => undefined)).rejects.toThrow('请求过于频繁')
  })

  it('asks a guest to log in on 401', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => streamResponse([], { status: 401, ok: false })))
    await expect(chatStream({ message: 'hi' }, () => undefined)).rejects.toThrow('请先登录')
    expect(loginPrompt.visible).toBe(true)
  })

  it('ends silently when externally aborted', async () => {
    localStorage.setItem('cr_token', 'jwt-1')
    const controller = new AbortController()
    const fetchMock = vi.fn(async (_url: string, init: RequestInit) => {
      return await new Promise((_resolve, reject) => {
        init.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
      })
    })
    vi.stubGlobal('fetch', fetchMock)
    const pending = chatStream({ message: 'hi' }, () => undefined, { signal: controller.signal })
    controller.abort()
    await expect(pending).resolves.toBeUndefined()
  })
})
