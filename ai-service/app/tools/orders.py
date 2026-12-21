"""订单查询工具。"""
import re
from typing import Annotated

from langchain_core.tools import tool
from pydantic import Field

from app.tools import base
from app.tools.base import _brief_time, _dumps, _label, _pick, _untrusted_text
from app.tools.labels import ORDER_STATUS_LABELS
from app.tools.logqueue import log_tool_in_background

_ORDER_NO_PATTERN = re.compile(r"RO\d{14,32}")
_ORDER_FIELDS = (
    "orderNo", "carTitle", "status", "startTime", "endTime", "rentDays", "rentAmount",
    "insuranceAmount", "oneWayFee", "totalAmount", "depositAmount", "payType",
    "payTime", "pickupTime", "returnTime", "cancelReason",
)
_ORDER_TIME_FIELDS = ("startTime", "endTime", "payTime", "pickupTime", "returnTime")
_TIMELINE_FIELDS = ("toStatus", "operatorType", "reason", "createTime")


async def _pkg_get(path, params=None):
    import app.tools as tools_pkg

    return await tools_pkg._get(path, params)

@tool
async def get_my_orders(
    status: Annotated[int, Field(description="订单状态码：10待支付 20待取车 30租用中 40待还车 50已完成；0 表示全部")] = 0,
    limit: Annotated[int, Field(description="返回条数，1-5，默认 3")] = 3,
) -> str:
    """查询当前用户自己的租车订单。只能查本人订单，无法查询他人。
    当用户问"我有哪些订单""我的订单到哪一步了"时调用。"""
    started = base.time.perf_counter()
    ok, err = False, ""
    try:
        data = await _pkg_get("/internal/orders", {"status": status, "limit": max(1, min(limit, 5))})
        if isinstance(data, dict):
            if "orders" not in data:
                err = "订单查询响应格式异常"
                return "查询失败：订单查询响应格式异常"
            rows = data.get("orders") or []
            total = data.get("total")
        elif isinstance(data, list):
            rows = data
            total = len(rows)
        else:
            err = "订单查询响应格式异常"
            return "查询失败：订单查询响应格式异常"
        if not isinstance(rows, list):
            err = "订单查询响应格式异常"
            return "查询失败：订单查询响应格式异常"
        ok = True
        orders = []
        for raw in rows:
            if not isinstance(raw, dict):
                continue
            order = _pick(raw, ("orderNo", "carTitle", "statusLabel", "startTime", "endTime", "totalAmount"))
            if "carTitle" in order:
                order["carTitle"] = _untrusted_text(order["carTitle"], 100)
            for field in ("startTime", "endTime"):
                if field in order:
                    order[field] = _brief_time(order[field])
            orders.append(order)
        if not orders:
            return "当前没有相关订单"
        return _dumps({"total": total if isinstance(total, int) else len(orders), "orders": orders})
    except base.BusinessError as exc:
        err = str(exc)
        return f"查询失败：{exc}"
    finally:
        log_tool_in_background("get_my_orders", {"status": status, "limit": limit}, started, ok, err)


@tool
async def get_order_detail(
    order_no: Annotated[str, Field(description="订单号，形如 RO20261203120000123456")],
) -> str:
    """查询单笔订单的详情与状态时间线。用户给出订单号或问"订单进展"时调用。"""
    started = base.time.perf_counter()
    ok, err = False, ""
    order_no = (order_no or "").strip()
    try:
        if not _ORDER_NO_PATTERN.fullmatch(order_no):
            return "订单号格式不正确，应为 RO 开头的字母数字组合，请让用户核对后再试"
        data = await _pkg_get(f"/internal/orders/{order_no}")
        ok = True
        if not isinstance(data, dict):
            return "没有查到这笔订单"
        order = _pick(data, _ORDER_FIELDS)
        order["status"] = _label(ORDER_STATUS_LABELS, order.get("status"))
        for field in ("carTitle", "cancelReason"):
            if field in order:
                order[field] = _untrusted_text(order[field], 100)
        for field in _ORDER_TIME_FIELDS:
            if field in order:
                order[field] = _brief_time(order[field])
        timeline = []
        for item in (data.get("timeline") or [])[-6:]:
            step = _pick(item, _TIMELINE_FIELDS)
            step["toStatus"] = _label(ORDER_STATUS_LABELS, step.get("toStatus"))
            step["time"] = _brief_time(step.pop("createTime", None))
            if "reason" in step:
                step["reason"] = _untrusted_text(step["reason"], 100)
            timeline.append(step)
        order["timeline"] = timeline
        return _dumps(order)
    except base.BusinessError as exc:
        err = str(exc)
        return f"查询失败：{exc}"
    finally:
        log_tool_in_background("get_order_detail", {"orderNo": order_no}, started, ok, err)
