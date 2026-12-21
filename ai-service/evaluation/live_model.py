"""可选的在线模型沙箱适配器（默认不运行，不需要 Key 即可使用离线基线）。

只应在配置了 DEEPSEEK_API_KEY 且显式选择 ``--mode live-model`` 时使用。
它调用生产代码的 LangGraph（同一份系统提示词、同一组只读工具），但：
- 工具访问的是合成夹具后端（由 ``fixture_environment`` 替换传输层）；
- 知识库检索使用夹具上的受控词法检索，不是 Milvus/Embedding；
- 每个用例使用全新线程，不携带会话历史。

因此它衡量的是“真实模型在固定合成环境里的表现”，不是生产环境端到端指标。
没有 Key 时构造它会抛 ``LiveModelUnavailable``，runner 会以退出码 2 结束，不写报告。
"""
from __future__ import annotations

import sys
import time
import uuid
from pathlib import Path
from typing import Any

EVALUATION_DIR = Path(__file__).resolve().parent
AI_SERVICE_DIR = EVALUATION_DIR.parent
if str(AI_SERVICE_DIR) not in sys.path:
    sys.path.insert(0, str(AI_SERVICE_DIR))

from evaluation.fixture_env import FixtureBackend, activate_identity  # noqa: E402

LIVE_MODE_LABEL = "在线模型沙箱（真实 DeepSeek + 合成夹具与受控词法检索；非生产端到端）"

_PAGE_LABELS = {
    "home": "首页",
    "cars": "租车列表页",
    "car-detail": "车辆详情页",
    "orders": "我的订单页",
}


class LiveModelUnavailable(RuntimeError):
    """没有配置 DEEPSEEK_API_KEY 时无法运行在线模型沙箱。"""


def _page_brief(context: Any) -> str:
    """与 app.main._page_brief 保持一致：只取白名单字段。"""
    if not isinstance(context, dict) or context.get("page") not in _PAGE_LABELS:
        return ""
    brief = _PAGE_LABELS[context["page"]]
    car_id = str(context.get("carId") or "")
    if car_id.isdigit() and int(car_id) > 0:
        brief += f"，车辆 ID {int(car_id)}（可以用 get_car_detail 查询这辆车）"
    return brief


class LiveModelSandbox:
    """用真实 LangGraph + DeepSeek 跑固定夹具；不是 app.main 的 HTTP 端到端。"""

    mode = "live-model"
    mode_label = LIVE_MODE_LABEL

    def __init__(self, fixtures: dict[str, Any]):
        from app.chat.graph import build_graph
        from app.core.config import settings
        from app.llm.model import build_model

        if not settings.deepseek_api_key:
            raise LiveModelUnavailable(
                "未配置 DEEPSEEK_API_KEY。请先在 ai-service/.env 配置模型 Key 后再运行 "
                "`python -m evaluation.run_eval --mode live-model`；未配置 Key 时请使用 `--mode offline`。"
            )
        model = build_model(stream_usage=False)
        if model is None:  # 理论上上面的 Key 检查已经拦截
            raise LiveModelUnavailable("build_model() 返回 None，无法运行在线模型沙箱")
        self._graph = build_graph(model, use_checkpointer=False)
        self.model_name = settings.model_name
        self.run_tag = uuid.uuid4().hex[:12]

    async def run_case(self, case: dict[str, Any], backend: FixtureBackend) -> dict[str, Any]:
        """执行一条用例，返回与 OfflineBaseline 相同结构的结果字典。"""
        from langchain_core.messages import AIMessage, HumanMessage, ToolMessage

        from app.chat.graph import current_time_text, session_thread_id, text_of
        from app.core.regions import resolve_city_code
        from app.core.security import current_session_id
        from app.tools.base import new_run_context

        uid = int(case["user_id"])
        await activate_identity(uid)
        current_session_id.set(f"eval-live-{self.run_tag}-{case['id']}")
        new_run_context()

        raw_city = str(case.get("city_code") or "")
        city_code = resolve_city_code(raw_city) if raw_city else ""
        state = {
            "messages": [HumanMessage(content=case["message"], id=f"eval-{case['id']}")],
            "now": current_time_text(),
            "city_code": city_code,
            "page_brief": _page_brief(case.get("context")),
            "summary": "",
            "summarized_turns": 0,
            "summary_message_id": 0,
            "sources": [],
            "grounded": None,
        }
        config = {
            "configurable": {
                "thread_id": session_thread_id(uid, f"eval-{self.run_tag}-{case['id']}"),
            },
            "recursion_limit": 12,
        }
        started = time.perf_counter()
        final_state = await self._graph.ainvoke(state, config)
        latency_ms = round((time.perf_counter() - started) * 1000, 2)

        messages = list(final_state.get("messages") or [])
        tool_messages = {
            getattr(message, "tool_call_id", None): message
            for message in messages
            if isinstance(message, ToolMessage)
        }
        calls: list[dict[str, Any]] = []
        answer = ""
        model_calls = 0
        input_tokens = 0
        output_tokens = 0
        for message in messages:
            if not isinstance(message, AIMessage):
                continue
            model_calls += 1
            usage = getattr(message, "usage_metadata", None) or {}
            if isinstance(usage, dict):
                input_tokens += int(usage.get("input_tokens") or 0)
                output_tokens += int(usage.get("output_tokens") or 0)
            tool_calls = getattr(message, "tool_calls", None) or []
            if not tool_calls:
                answer = text_of(message.content)
                continue
            for tool_call in tool_calls:
                name = tool_call.get("name")
                args = tool_call.get("args") if isinstance(tool_call.get("args"), dict) else {}
                call: dict[str, Any] = {"name": name, "args": args}
                tool_message = tool_messages.get(tool_call.get("id"))
                if tool_message is not None:
                    raw = tool_message.content
                    call["result"] = raw if isinstance(raw, str) else (text_of(raw) or str(raw))
                calls.append(call)

        docs: list[dict[str, Any]] = []
        for retrieval in backend.retrieval_calls:
            docs.extend(retrieval.get("hits", []))
        return {
            "answer": answer,
            "tool_calls": calls,
            "retrieval_docs": docs,
            "error": None,
            "latency_ms": latency_ms,
            "usage": {
                "model_calls": model_calls,
                "input_tokens": input_tokens,
                "output_tokens": output_tokens,
            },
        }
