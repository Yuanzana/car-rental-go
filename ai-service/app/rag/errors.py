"""RAG 领域异常。"""


class RagUnavailable(RuntimeError):
    """向量库 / Embedding 等依赖不可用。消息直接作为 HTTP 503 detail。"""


class ParseError(RuntimeError):
    """文档解析失败（B1 返回 400 文档解析失败：...）。"""


class ChunkLimitError(RuntimeError):
    """子块数超过上限；携带数量用于拼接提示。"""

    def __init__(self, count: int):
        self.count = count
        super().__init__(f"文档过长（{count} 个片段），请拆分后重新上传")


class RevisionConflictError(RuntimeError):
    """回传分块时版本号不一致（409）。"""


class EmptyDocumentError(RuntimeError):
    """文本类文档正文为空（B1 返回 400 文档内容为空，无法入库）。"""
