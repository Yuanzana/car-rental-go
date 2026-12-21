"""业务工具包：只做参数清洗与结果裁剪，真实业务在 Go /internal/**。"""
from app.core import backend as _backend
from app.tools import base as _base
from app.tools import logqueue as _logqueue
from app.tools.base import (
    BusinessError,
    _clean,
    _dumps,
    _post as _base_post,
    new_run_context,
    run_context,
)
from app.tools.cars import get_car_detail, query_available_cars, recommend_cars
from app.tools.labels import TOOL_LABELS
from app.tools.logqueue import flush_logs, log_tool_in_background
from app.tools.orders import get_my_orders, get_order_detail
from app.tools.policy import search_policy
from app.tools.sanitize import _REMOVED_INSTRUCTION, _untrusted_text
from app.tools.wallet import get_wallet


async def _get(path: str, params=None):
    """兼容旧测试 / 调用方的补丁点：转发到 base._get。"""
    return await _base._get(path, params)


async def _post(path: str, payload, timeout: float = 2.0):
    return await _base._post(path, payload, timeout=timeout)


async def _log_tool(name: str, args, started: float, ok: bool, error: str = "") -> None:
    """兼容旧测试 / 调用方的补丁点：转发到 logqueue._log_tool。"""
    return await _logqueue._log_tool(name, args, started, ok, error)


TOOLS = [
    query_available_cars,
    get_car_detail,
    get_my_orders,
    get_order_detail,
    get_wallet,
    search_policy,
    recommend_cars,
]


async def close_http() -> None:
    await _logqueue.close()
    await _backend.close()
