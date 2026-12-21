"""钱包余额工具。"""
from langchain_core.tools import tool

from app.tools import base
from app.tools.base import _dumps
from app.tools.logqueue import log_tool_in_background


async def _pkg_get(path, params=None):
    import app.tools as tools_pkg

    return await tools_pkg._get(path, params)

@tool
async def get_wallet() -> str:
    """查询当前用户的钱包余额与冻结押金。用户问"我余额多少""押金退了吗"时调用。"""
    started = base.time.perf_counter()
    ok, err = False, ""
    try:
        result = _dumps(await _pkg_get("/internal/wallet") or {})
        ok = True
        return result
    except base.BusinessError as exc:
        err = str(exc)
        return f"查询失败：{exc}"
    finally:
        log_tool_in_background("get_wallet", {}, started, ok, err)
