import type { CarCard } from './models'

/** 检索管线进度（19 · D1） */
export interface RetrievalProgress {
  stage: 'retrieve' | 'rerank' | 'grade' | 'rewrite' | 'web' | 'assemble' | string
  message: string
  query?: string
  hits?: number
  kept?: number
}

/** 来源：知识库片段或网络资料（19 · D2）。数组顺序即正文里 [1] [2] 的编号 */
export type Source =
  | {
      type: 'KB'
      docId: number
      title: string
      version: string
      sectionPath: string
      chunkIds: number[]
      score: number
    }
  | {
      type: 'WEB'
      title: string
      url: string
      site: string
      snippet: string
    }

export interface RagStats {
  used: boolean
  rewrites: number
  hits: number
  kept: number
  webFallback: boolean
  grounded?: boolean | null
}

export interface DoneData {
  tokens?: number
  promptTokens?: number
  completionTokens?: number
  usageEstimated?: boolean
  degraded?: boolean
  rag?: RagStats
}

export interface ChatErrorData {
  code?: string
  msg?: string
  detail?: string
}

export type ChatEvent =
  | { event: 'meta'; data: { sessionId: string; traceId?: string; model?: string } }
  | { event: 'tool'; data: { name: string; label?: string; status: 'running' | 'done' } }
  | { event: 'cards'; data: CarCard[] }
  | { event: 'message'; data: { delta?: string } }
  | { event: 'retrieval'; data: RetrievalProgress }
  | { event: 'sources'; data: Source[] }
  | { event: 'done'; data: DoneData }
  | { event: 'error'; data: ChatErrorData }
  | { event: string; data: unknown }

export interface ChatStreamPayload {
  sessionId?: string
  message: string
  cityCode?: string
  context?: Record<string, unknown>
}

/** 对话页里的单条消息模型（含 19 的检索进度、来源与 rag 统计） */
export interface ChatMessage {
  role: 'user' | 'assistant'
  content: string
  cards?: CarCard[]
  tokens?: number
  usageEstimated?: boolean
  /** 收到的 retrieval 事件，按顺序展示；回答开始后可折叠 */
  retrievalSteps?: RetrievalProgress[]
  /** 回答开始后折叠成的一行摘要 */
  retrievalSummary?: string
  /** 本轮回答的来源（sources 事件） */
  sources?: Source[]
  /** done 事件里的 rag 统计 */
  rag?: RagStats
  /** 是否正在流式生成 */
  streaming?: boolean
}
