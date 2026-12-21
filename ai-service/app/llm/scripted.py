"""脚本化模型：单元测试与非生产环境端到端验证用（不访问网络）。"""
import json
import logging

from langchain_core.language_models.chat_models import BaseChatModel
from langchain_core.messages import AIMessage, AIMessageChunk
from langchain_core.outputs import ChatGeneration, ChatGenerationChunk, ChatResult
from pydantic import Field

from app.core.config import settings

log = logging.getLogger(__name__)


class ScriptedChatModel(BaseChatModel):
    """按顺序返回预设的模型消息（可带 tool_calls / usage_metadata）；元素是异常时直接抛出。"""

    script: list = Field(default_factory=list)
    calls: list = Field(default_factory=list)
    n: int = 0
    streaming: bool = True

    @property
    def _llm_type(self) -> str:
        return "scripted"

    def _next(self, messages):
        item = (
            self.script[self.n]
            if self.n < len(self.script)
            else AIMessage(content="（脚本已用完）")
        )
        self.n += 1
        self.calls.append(list(messages))
        if isinstance(item, BaseException):
            raise item
        if not getattr(item, "id", None):
            usage_meta = item.usage_metadata
            if isinstance(usage_meta, dict) and "total_tokens" not in usage_meta:
                usage_meta = dict(usage_meta)
                usage_meta["total_tokens"] = int(usage_meta.get("input_tokens") or 0) + int(
                    usage_meta.get("output_tokens") or 0
                )
            item = AIMessage(
                content=item.content,
                tool_calls=item.tool_calls,
                usage_metadata=usage_meta,
                id=f"m{self.n}",
            )
        return item

    def _generate(self, messages, stop=None, run_manager=None, **kwargs):
        return ChatResult(generations=[ChatGeneration(message=self._next(messages))])

    def _stream(self, messages, stop=None, run_manager=None, **kwargs):
        message = self._next(messages)
        text = message.content if isinstance(message.content, str) else ""
        for start in range(0, len(text), 6):
            yield ChatGenerationChunk(
                message=AIMessageChunk(content=text[start:start + 6], id=message.id)
            )
        yield ChatGenerationChunk(
            message=AIMessageChunk(
                content="",
                id=message.id,
                tool_calls=message.tool_calls or [],
                usage_metadata=message.usage_metadata,
            )
        )

    def bind_tools(self, tools, **kwargs):
        return self


def _parse_env_script(raw: str) -> list:
    if not raw.strip():
        return []
    try:
        data = json.loads(raw)
    except Exception as exc:
        log.warning("AI_SCRIPTED_SCRIPT 不是合法 JSON，忽略: %s", exc)
        return []
    if isinstance(data, dict):
        data = data.get("script") or [data]
    if not isinstance(data, list):
        return []
    script = []
    for item in data:
        if isinstance(item, str):
            script.append(AIMessage(content=item))
        elif isinstance(item, dict):
            if item.get("error"):
                script.append(RuntimeError(str(item["error"])))
            else:
                usage_meta = item.get("usage_metadata")
                if isinstance(usage_meta, dict) and "total_tokens" not in usage_meta:
                    usage_meta = dict(usage_meta)
                    usage_meta["total_tokens"] = int(usage_meta.get("input_tokens") or 0) + int(
                        usage_meta.get("output_tokens") or 0
                    )
                script.append(
                    AIMessage(
                        content=item.get("content", ""),
                        tool_calls=item.get("tool_calls") or [],
                        usage_metadata=usage_meta,
                    )
                )
    return script


def build_scripted_model() -> ScriptedChatModel:
    script = _parse_env_script(settings.ai_scripted_script)
    if not script:
        script = [AIMessage(content="（脚本化模型已启用，但未配置 AI_SCRIPTED_SCRIPT）")]
    return ScriptedChatModel(script=script)
