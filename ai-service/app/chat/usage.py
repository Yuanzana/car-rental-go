"""token 统计与估算（模块 17 原样迁移）。"""
from app.chat.prompts import SYSTEM_PROMPT
from app.core.tokens import estimate_tokens


def _add_usage(usage: dict, message) -> None:
    meta = getattr(message, "usage_metadata", None)
    if isinstance(meta, dict):
        usage["in"] += int(meta.get("input_tokens") or 0)
        usage["out"] += int(meta.get("output_tokens") or 0)
        usage["seen"] = True


def _usage_payload(usage: dict, answer: str) -> dict:
    """模型返回了 usage 就用真实值；否则按字数估算并标 usageEstimated。"""
    if usage.get("seen"):
        prompt, completion, estimated = usage["in"], usage["out"], False
    else:
        prompt = estimate_tokens(SYSTEM_PROMPT, usage.get("question") or "")
        completion = estimate_tokens(answer)
        estimated = True
    return {
        "tokens": prompt + completion,
        "promptTokens": prompt,
        "completionTokens": completion,
        "usageEstimated": estimated,
    }


def _estimate_tokens(*texts: str) -> int:
    return estimate_tokens(*texts)


def _rejects_stream_usage(exc: Exception) -> bool:
    text = str(exc).lower()
    return "stream_options" in text or "include_usage" in text
