"""对话模型构建（ChatDeepSeek；测试/非生产可用 scripted）。"""
import logging

from app.core.config import settings
from app.core.runtime import state

log = logging.getLogger(__name__)


def build_model(stream_usage: bool | None = None):
    if settings.model_name.strip().lower() == "scripted":
        if settings.app_env.strip().lower() == "production":
            log.warning("生产环境禁止启用脚本化模型，AI 对话将走降级回复")
            return None
        from app.llm.scripted import build_scripted_model

        return build_scripted_model()

    if not settings.deepseek_api_key:
        log.warning("未配置 DEEPSEEK_API_KEY，AI 对话将走降级回复")
        return None

    from langchain_deepseek import ChatDeepSeek

    return ChatDeepSeek(
        model=settings.model_name,
        temperature=settings.model_temperature,
        api_key=settings.deepseek_api_key,
        api_base=settings.deepseek_base_url,
        streaming=True,
        max_tokens=settings.model_max_tokens,
        request_timeout=settings.model_timeout_seconds,
        max_retries=settings.model_max_retries,
        stream_usage=settings.model_stream_usage if stream_usage is None else stream_usage,
    )


def set_current_model(model) -> None:
    state["model"] = model


def get_current_model():
    return state.get("model")
