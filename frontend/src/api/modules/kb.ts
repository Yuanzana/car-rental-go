import { request } from '../client'
import { apiUpload } from '../upload'
import type {
  KbCreatedResult,
  KbCreateDocReq,
  KbDeleteResult,
  KbDoc,
  KbDocRebuildResult,
  KbEvaluateReq,
  KbEvaluateResult,
  KbJob,
  KbRebuildAllResult,
  KbRetrievalLog,
  KbSearchTestReq,
  KbSearchTestResult,
  KbUpdateDocReq,
  KbUpdatedResult,
  KbUploadMeta,
  KbUploadResult,
  PageResult
} from '../../types/kb'

export const kbApi = {
  /** A1 文档列表（支持 stage 过滤） */
  listDocs: (query: { page?: number; size?: number; stage?: string } = {}) =>
    request<PageResult<KbDoc>>('/api/admin/kb/docs', {
      query: { page: query.page ?? 1, size: query.size ?? 20, stage: query.stage || '' }
    }),
  /** A2 新建纯文本 / Markdown 文档（异步入库） */
  createDoc: (body: KbCreateDocReq) =>
    request<KbCreatedResult>('/api/admin/kb/docs', { method: 'POST', body }),
  /** A3 上传 PDF / Word / Markdown / 文本文件（multipart，单文件 ≤ 8MB） */
  uploadDoc: (file: File, meta: KbUploadMeta = {}) => {
    const fd = new FormData()
    fd.append('file', file)
    if (meta.title) fd.append('title', meta.title)
    if (meta.category) fd.append('category', meta.category)
    if (meta.version) fd.append('version', meta.version)
    if (meta.effectiveFrom) fd.append('effectiveFrom', meta.effectiveFrom)
    if (meta.effectiveTo) fd.append('effectiveTo', meta.effectiveTo)
    return apiUpload<KbUploadResult>('/api/admin/kb/docs/file', fd, {
      networkErrorMessage: '网络异常，文件上传失败'
    })
  },
  /** A4 修改文档元数据；文本类文档可替换正文（重新入库） */
  updateDoc: (docId: number | string, body: KbUpdateDocReq) =>
    request<KbUpdatedResult>(`/api/admin/kb/docs/${docId}`, { method: 'PUT', body }),
  /** A5 重建单篇（重新解析、切分、向量化） */
  rebuildDoc: (docId: number | string) =>
    request<KbDocRebuildResult>(`/api/admin/kb/${docId}/rebuild`, { method: 'POST' }),
  /** A6 全量重建（旁路集合 + 原子切换） */
  rebuildAll: () => request<KbRebuildAllResult>('/api/admin/kb/rebuild', { method: 'POST' }),
  /** A7 召回测试（返回检索管线每一步的结果） */
  searchTest: (body: KbSearchTestReq) =>
    request<KbSearchTestResult>('/api/admin/kb/search-test', { method: 'POST', body }),
  /** A8 删除文档（先删向量，再删数据库） */
  deleteDoc: (docId: number | string) =>
    request<KbDeleteResult>(`/api/admin/kb/${docId}`, { method: 'DELETE' }),
  /** A9 索引任务列表 */
  jobs: (query: { page?: number; size?: number; status?: string; docId?: number | null } = {}) =>
    request<PageResult<KbJob>>('/api/admin/kb/jobs', {
      query: {
        page: query.page ?? 1,
        size: query.size ?? 20,
        status: query.status || '',
        docId: query.docId ?? ''
      }
    }),
  /** A10 重试失败任务 */
  retryJob: (jobId: number | string) =>
    request<void>(`/api/admin/kb/jobs/${jobId}/retry`, { method: 'POST' }),
  /** A11 跑检索评测集 */
  evaluate: (body: KbEvaluateReq) =>
    request<KbEvaluateResult>('/api/admin/kb/evaluate', { method: 'POST', body }),
  /** A12 对话中的检索日志 */
  retrievalLogs: (query: { page?: number; size?: number; webFallback?: number | string; sessionId?: string } = {}) =>
    request<PageResult<KbRetrievalLog>>('/api/admin/kb/retrieval-logs', {
      query: {
        page: query.page ?? 1,
        size: query.size ?? 20,
        webFallback: query.webFallback ?? '',
        sessionId: query.sessionId || ''
      }
    })
}
