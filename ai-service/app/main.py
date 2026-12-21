"""FastAPI 应用入口：健康检查 + 对话/会话/文案路由 + 知识库路由。"""
import logging
from contextlib import asynccontextmanager

from fastapi import FastAPI

from app.chat.graph import build_graph, current_time_text, session_thread_id, system_prompt, text_of
from app.chat.prompts import SYSTEM_PROMPT, SUMMARY_PROMPT
from app.chat.routes import router as chat_router
from app.chat.schemas import ChatRequest, HistoryMessage
from app.chat.service import (
    _add_usage,
    _check_context,
    _estimate_tokens,
    _graph_config,
    _graph_input,
    _label,
    _page_brief,
    _rejects_stream_usage,
    _resolve_session_id,
    _usage_payload,
    chat,
    chat_stream,
    delete_session,
    internal_post,
)
from app.chat.copywriting import CopywritingCar, copywriting_car
from app.core.config import settings
from app.core.runtime import state
from app.core.security import (
    Claims,
    require_chat,
    require_copywriting,
    require_kb_admin,
    require_internal,
)
from app.kb.routes import (
    kb_delete,
    kb_evaluate,
    kb_index,
    kb_rebuild,
    kb_search_test,
    kb_status,
)
from app.kb.routes import router as kb_router
from app.llm.model import build_model
from app.tools import close_http
from app.tools.base import new_run_context

logging.basicConfig(
    level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s %(message)s"
)
log = logging.getLogger("car-rental-ai")

_PUBLIC_SECRETS = {
    "internal-service-secret-please-change-32b",
    "change-me-to-another-random-32-bytes",
}


def _assert_production_secret() -> None:
    if settings.app_env.lower() != "production":
        return
    secret = settings.internal_jwt_secret or ""
    if (
        not secret
        or secret in _PUBLIC_SECRETS
        or "change-me" in secret
        or "please-change" in secret
        or len(secret.encode("utf-8")) < 32
    ):
        raise RuntimeError("INTERNAL_JWT_SECRET 为默认值 / 示例值或长度不足，生产环境禁止启动")


@asynccontextmanager
async def lifespan(_: FastAPI):
    _assert_production_secret()
    model = build_model()
    state["model"] = model
    state["graph"] = build_graph(model, use_checkpointer=False) if model is not None else None
    log.info("AI 服务启动，模型就绪=%s，工具数=%d", model is not None, 7)
    yield
    await close_http()
    state["graph"] = None
    state["model"] = None


app = FastAPI(title="car-rental-ai", version="0.2.0", lifespan=lifespan)
app.include_router(chat_router)
app.include_router(kb_router)


@app.get("/v1/health")
async def health():
    return {"status": "UP"}


__all__ = [
    "app",
    "state",
    "ChatRequest",
    "HistoryMessage",
    "Claims",
    "CopywritingCar",
    "SYSTEM_PROMPT",
    "SUMMARY_PROMPT",
    "build_model",
    "build_graph",
    "chat_stream",
    "chat",
    "delete_session",
    "copywriting_car",
    "kb_index",
    "kb_rebuild",
    "kb_delete",
    "kb_search_test",
    "kb_evaluate",
    "kb_status",
    "internal_post",
    "new_run_context",
    "_assert_production_secret",
    "_check_context",
    "_page_brief",
    "_graph_input",
    "_resolve_session_id",
    "_graph_config",
    "_label",
    "_usage_payload",
    "_estimate_tokens",
    "_add_usage",
    "_rejects_stream_usage",
    "current_time_text",
    "system_prompt",
    "session_thread_id",
    "text_of",
    "require_chat",
    "require_kb_admin",
    "require_copywriting",
    "require_internal",
]


if __name__ == "__main__":
    import uvicorn

    uvicorn.run("app.main:app", host="0.0.0.0", port=8000, reload=False)
