export type KbStage = 'UPLOADED' | 'PARSING' | 'CHUNKING' | 'EMBEDDING' | 'INDEXED' | 'FAILED'

export type { PageResult } from './models'

export type KbFileType = 'PDF' | 'DOCX' | 'MD' | 'TXT' | 'TEXT'

export interface KbDoc {
  id: number
  title: string
  category?: string | null
  chunkCount: number
  version: string
  /** 旧字段，0/1/2；新前端以 stage/progress 为准 */
  status: number
  embedError?: string | null
  stage?: KbStage | string | null
  progress?: number | null
  fileType?: KbFileType | string | null
  fileName?: string | null
  effectiveFrom?: string | null
  effectiveTo?: string | null
  contentHash?: string | null
  embeddingModel?: string | null
  lastJobId?: number | null
  createTime?: string
  updateTime?: string | null
  /** 文本类文档的正文格式：text / markdown（C2 返回，列表不一定有） */
  format?: 'text' | 'markdown' | string | null
}

export interface KbCreateDocReq {
  title: string
  category?: string
  content: string
  version?: string
  format?: 'text' | 'markdown'
  effectiveFrom?: string
  effectiveTo?: string
}

export interface KbUpdateDocReq {
  title?: string
  category?: string
  version?: string
  effectiveFrom?: string
  effectiveTo?: string
  content?: string
}

export interface KbUploadMeta {
  title?: string
  category?: string
  version?: string
  effectiveFrom?: string
  effectiveTo?: string
}

export interface KbCreatedResult {
  docId: number
  jobId: number
  async?: boolean
}

export interface KbUploadResult {
  docId: number
  jobId: number
  fileName: string
  fileType: KbFileType | string
  async?: boolean
}

export interface KbUpdatedResult {
  docId: number
  jobId?: number
}

export interface KbDocRebuildResult {
  docId: number
  jobId: number
  async?: boolean
}

export interface KbRebuildAllResult {
  jobId: number
  async?: boolean
}

export interface KbDeleteResult {
  deleted: number
  vectorDeleted?: boolean
  /** 旧后端字段，仅兼容展示 */
  warning?: string
}

export interface KbSearchTestReq {
  question: string
  topK?: number
}

/** 兼容字段：最终保留的片段（与旧版同字段） */
export interface KbSearchHit {
  content: string
  source: string
  score?: number
  distance?: number
}

export interface KbKeptItem {
  chunkId: number
  docId: number
  title?: string
  sectionPath?: string | null
  grade?: string | null
  rerankScore?: number | null
}

export interface KbSearchCandidate {
  chunkId: number
  docId: number
  title?: string
  sectionPath?: string | null
  denseRank?: number | null
  sparseRank?: number | null
  fusedRank?: number | null
  fusedScore?: number | null
}

export interface KbRerankResult {
  chunkId: number
  fusedRank?: number | null
  rerankRank?: number | null
  rerankScore?: number | null
}

export interface KbGradeResult {
  chunkId: number
  grade?: string | null
  reason?: string | null
}

export interface KbWebResult {
  title?: string
  url?: string
  site?: string
  snippet?: string
  score?: number
}

export interface KbTimings {
  retrieveMs?: number
  rerankMs?: number
  gradeMs?: number
  rewriteMs?: number
  webMs?: number
  totalMs?: number
}

export interface KbSearchStages {
  queries?: string[]
  retrieval?: {
    denseTop?: number
    sparseTop?: number
    fusedTop?: number
    candidates?: KbSearchCandidate[]
  }
  rerank?: {
    used?: boolean
    model?: string
    results?: KbRerankResult[]
  }
  grade?: {
    used?: boolean
    results?: KbGradeResult[]
  }
  web?: {
    used?: boolean
    results?: KbWebResult[]
  }
  timings?: KbTimings
}

export interface KbSearchTestResult {
  question: string
  hits: KbSearchHit[]
  kept?: KbKeptItem[]
  stages?: KbSearchStages
  contextChars?: number
}

export type KbJobType = 'INDEX_DOC' | 'REBUILD_DOC' | 'REBUILD_ALL'
export type KbJobStatus = 'PENDING' | 'RUNNING' | 'SUCCESS' | 'FAILED'

export interface KbJob {
  id: number
  jobType: KbJobType | string
  docId?: number | null
  docTitle?: string | null
  status: KbJobStatus | string
  attempts: number
  maxAttempts: number
  error?: string | null
  createdBy?: number | null
  createTime?: string
  startTime?: string | null
  finishTime?: string | null
}

export interface KbEvaluateReq {
  topK?: number
}

export interface KbEvaluateFailure {
  question: string
  expectedDocIds: number[]
  topDocIds: number[]
}

export interface KbEvaluateResult {
  cases: number
  hitAtK: number
  mrr: number
  ndcgAtK: number
  failures: KbEvaluateFailure[]
  elapsedMs: number
}

export interface KbLogHit {
  chunkId: number
  docId: number
  denseRank?: number | null
  sparseRank?: number | null
  fusedRank?: number | null
  rerankScore?: number | null
  grade?: string | null
}

export interface KbWebSource {
  title: string
  url: string
  site: string
}

export interface KbRetrievalLog {
  id: number
  sessionId?: string | null
  requestId?: string | null
  userId: number
  question: string
  rewrittenQueries?: string[] | null
  rewrites: number
  hits?: KbLogHit[] | null
  keptChunkIds?: number[] | null
  webFallback?: number | boolean | null
  webSources?: KbWebSource[] | null
  grounded?: number | boolean | null
  timings?: KbTimings | null
  promptTokens?: number | null
  completionTokens?: number | null
  latencyMs?: number
  createTime?: string
}
