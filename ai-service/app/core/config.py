"""应用配置（pydantic-settings，全部通过环境变量覆盖）。"""
from functools import lru_cache

from pydantic import AliasChoices, Field
from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(
        env_file=".env",
        env_file_encoding="utf-8",
        extra="ignore",
        case_sensitive=False,
        populate_by_name=True,
    )

    app_name: str = "car-rental-ai"
    app_env: str = "dev"

    # ---- 内部鉴权 ----
    internal_jwt_secret: str = "internal-service-secret-please-change-32b"
    internal_jwt_aud: str = "ai"
    internal_jwt_alg: str = "HS256"

    # ---- 后端回调 ----
    backend_base_url: str = "http://localhost:8080"

    # ---- 对话模型 ----
    deepseek_api_key: str = ""
    deepseek_base_url: str = "https://api.deepseek.com"
    model_name: str = Field(
        default="deepseek-chat",
        validation_alias=AliasChoices("AI_MODEL", "AI_MODEL_NAME", "MODEL_NAME"),
    )
    model_temperature: float = Field(
        default=0.3,
        validation_alias=AliasChoices("AI_MODEL_TEMPERATURE", "MODEL_TEMPERATURE"),
    )
    model_max_tokens: int = Field(
        default=1024, validation_alias=AliasChoices("AI_MODEL_MAX_TOKENS", "MODEL_MAX_TOKENS")
    )
    model_timeout_seconds: float = Field(
        default=60.0, validation_alias=AliasChoices("AI_MODEL_TIMEOUT_SECONDS", "MODEL_TIMEOUT_SECONDS")
    )
    model_max_retries: int = Field(
        # 默认不做模型层重试：grade / rewrite / groundedness 各自已有一次重试，
        # 两层叠加会把最坏调用次数放大为 4 倍；单轮总时长由 turn_timeout_seconds 兜底。
        default=0,
        validation_alias=AliasChoices("AI_MODEL_MAX_RETRIES", "MODEL_MAX_RETRIES"),
    )
    turn_timeout_seconds: float = Field(
        default=45.0, validation_alias=AliasChoices("AI_TURN_TIMEOUT_SECONDS")
    )
    model_stream_usage: bool = Field(
        default=True, validation_alias=AliasChoices("AI_MODEL_STREAM_USAGE", "MODEL_STREAM_USAGE")
    )

    # ---- 会话记忆 / 卡片 ----
    history_turns: int = Field(
        default=6, validation_alias=AliasChoices("AI_HISTORY_TURNS", "HISTORY_TURNS")
    )
    history_max_chars: int = Field(
        default=12000,
        validation_alias=AliasChoices("AI_HISTORY_MAX_CHARS", "HISTORY_MAX_CHARS"),
    )
    history_max_messages: int = Field(
        default=30,
        validation_alias=AliasChoices("AI_HISTORY_MAX_MESSAGES", "HISTORY_MAX_MESSAGES"),
    )
    max_cards: int = Field(default=3, validation_alias=AliasChoices("AI_MAX_CARDS", "MAX_CARDS"))
    timezone: str = "Asia/Shanghai"

    # ---- DashScope（Embedding + Rerank） ----
    dashscope_api_key: str = ""
    dashscope_base_url: str = "https://dashscope.aliyuncs.com"
    embedding_model: str = Field(
        default="text-embedding-v3",
        validation_alias=AliasChoices("AI_EMBEDDING_MODEL", "EMBEDDING_MODEL"),
    )
    embedding_dim: int = Field(default=1024, validation_alias=AliasChoices("AI_EMBEDDING_DIM"))
    embed_batch_size: int = Field(
        default=10, validation_alias=AliasChoices("AI_EMBED_BATCH_SIZE")
    )
    rerank_model: str = Field(
        default="qwen3-rerank", validation_alias=AliasChoices("AI_RERANK_MODEL")
    )
    rerank_path: str = Field(
        default="/api/v1/services/rerank/text-rerank/text-rerank",
        validation_alias=AliasChoices("AI_RERANK_PATH"),
    )
    rerank_timeout_seconds: float = Field(
        default=3.0, validation_alias=AliasChoices("AI_RAG_RERANK_TIMEOUT_SECONDS")
    )

    # ---- Milvus ----
    milvus_uri: str = "http://milvus:19530"
    milvus_token: str = ""
    milvus_collection: str = "kb_chunks"
    milvus_alias: str = "kb_active"

    # ---- RAG 参数 ----
    rag_dense_top: int = Field(default=50, validation_alias=AliasChoices("AI_RAG_DENSE_TOP"))
    rag_sparse_top: int = Field(default=50, validation_alias=AliasChoices("AI_RAG_SPARSE_TOP"))
    rag_fused_top: int = Field(default=20, validation_alias=AliasChoices("AI_RAG_FUSED_TOP"))
    rag_rerank_top: int = Field(default=8, validation_alias=AliasChoices("AI_RAG_RERANK_TOP"))
    rag_rewrite_max: int = Field(default=2, validation_alias=AliasChoices("AI_RAG_REWRITE_MAX"))
    rag_context_chars: int = Field(
        default=5000, validation_alias=AliasChoices("AI_RAG_CONTEXT_CHARS")
    )
    rag_grade_enabled: bool = Field(
        default=True, validation_alias=AliasChoices("AI_RAG_GRADE_ENABLED")
    )
    rag_rerank_enabled: bool = Field(
        default=True, validation_alias=AliasChoices("AI_RAG_RERANK_ENABLED")
    )
    groundedness_enabled: bool = Field(
        default=True, validation_alias=AliasChoices("AI_GROUNDEDNESS_ENABLED")
    )

    # ---- 外网兜底 ----
    # 外网搜索每日配额默认用 Redis 跨进程/重启共享；未配置 REDIS_HOST 时退回进程内计数。
    redis_host: str = ""
    redis_port: int = 6379
    redis_password: str = ""
    redis_db: int = 0
    web_search_enabled: bool = Field(
        default=False, validation_alias=AliasChoices("AI_WEB_SEARCH_ENABLED")
    )
    web_search_provider: str = Field(
        default="none", validation_alias=AliasChoices("AI_WEB_SEARCH_PROVIDER")
    )
    web_search_api_key: str = Field(
        default="", validation_alias=AliasChoices("AI_WEB_SEARCH_API_KEY")
    )
    web_fetch_top_n: int = Field(
        default=2, validation_alias=AliasChoices("AI_WEB_FETCH_TOP_N")
    )
    web_user_daily_limit: int = Field(
        default=10, validation_alias=AliasChoices("AI_WEB_USER_DAILY_LIMIT")
    )
    web_global_daily_limit: int = Field(
        default=100, validation_alias=AliasChoices("AI_WEB_GLOBAL_DAILY_LIMIT")
    )
    web_search_top_k: int = Field(
        default=8, validation_alias=AliasChoices("AI_WEB_SEARCH_TOP_K")
    )
    web_fetch_timeout_seconds: float = 6.0
    web_fetch_max_bytes: int = 256 * 1024

    # ---- 知识库限制 ----
    kb_file_max_bytes: int = 8388608
    kb_max_child_chunks: int = 2000
    kb_pdf_max_pages: int = Field(
        default=300, validation_alias=AliasChoices("AI_KB_PDF_MAX_PAGES", "KB_PDF_MAX_PAGES")
    )
    kb_max_extracted_chars: int = Field(
        default=2_000_000,
        validation_alias=AliasChoices("AI_KB_MAX_EXTRACTED_CHARS", "KB_MAX_EXTRACTED_CHARS"),
    )
    kb_docx_max_expanded_bytes: int = Field(
        default=64 * 1024 * 1024,
        validation_alias=AliasChoices("AI_KB_DOCX_MAX_EXPANDED_BYTES", "KB_DOCX_MAX_EXPANDED_BYTES"),
    )

    # ---- 可选测试/调试 ----
    ai_scripted_script: str = Field(
        default="", validation_alias=AliasChoices("AI_SCRIPTED_SCRIPT", "AI_SCRIPT")
    )

    def web_provider_configured(self) -> bool:
        provider = (self.web_search_provider or "none").strip().lower()
        return provider not in ("", "none") and bool((self.web_search_api_key or "").strip())

    def web_fallback_enabled(self) -> bool:
        return bool(self.web_search_enabled) and self.web_provider_configured()


@lru_cache
def get_settings() -> Settings:
    return Settings()


settings = get_settings()
