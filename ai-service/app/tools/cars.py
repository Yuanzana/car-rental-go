"""车辆查询与推荐卡片工具。"""
from typing import Annotated

from langchain_core.tools import tool
from pydantic import Field

from app.core.config import settings
from app.core.regions import resolve_city_code
from app.tools import base
from app.tools.base import _as_card, _dumps, _label, _pick, _untrusted_text
from app.tools.labels import CATEGORY_LABELS, ENERGY_LABELS, GEARBOX_LABELS
from app.tools.logqueue import log_tool_in_background

_CAR_LIST_FIELDS = ("id", "title", "dayPrice", "seatNum", "category", "tags")
_CAR_DETAIL_TEXT_LIMITS = {
    "title": 100,
    "tags": 100,
    "description": 200,
    "storeName": 100,
    "storeAddress": 150,
    "displacement": 20,
}
_CAR_DETAIL_FIELDS = (
    "id", "title", "category", "seatNum", "gearbox", "energy", "displacement",
    "mileage", "dayPrice", "deposit", "score", "rentCount", "tags",
    "description", "storeName", "storeAddress",
)


async def _pkg_get(path, params=None):
    import app.tools as tools_pkg

    return await tools_pkg._get(path, params)

@tool
async def query_available_cars(
    city_code: Annotated[str, Field(description="城市编码或城市中文名，如上海/310100、北京/110100；不确定就传空")] = "",
    start_date: Annotated[str, Field(description="取车日期，格式 YYYY-MM-DD；不确定就传空（只给了还车日期时按还车日当天取车）")] = "",
    end_date: Annotated[str, Field(description="还车日期，格式 YYYY-MM-DD；不确定就传空（只取车时按取车日当天算）")] = "",
    seats: Annotated[int, Field(description="最少座位数，例如 7；0 表示不限")] = 0,
    max_price: Annotated[float, Field(description="日租金上限（元），0 表示不限")] = 0,
) -> str:
    """查询可租车辆，返回最多 5 条（车名、日租金、座位数、标签）。
    当用户问"有什么车可租""7 座的车多少钱""明天上海取车推荐"时调用。"""
    started = base.time.perf_counter()
    resolved_city_code = resolve_city_code(city_code)
    dates: dict[str, str] = {}
    if start_date or end_date:
        start_date = start_date or end_date
        end_date = end_date or start_date
        dates = {"startDate": start_date, "endDate": end_date}
    args = {"cityCode": resolved_city_code, **dates, "seats": seats, "maxPrice": max_price}
    ok, err = False, ""
    try:
        data = await _pkg_get(
            "/internal/cars/available",
            {
                "cityCode": resolved_city_code, **dates,
                "seats": seats, "maxPrice": max_price, "limit": 5,
            },
        )
        if isinstance(data, dict):
            if "cars" not in data:
                err = "车辆查询响应格式异常"
                return "查询失败：车辆查询响应格式异常"
            rows = data.get("cars") or []
            total = data.get("total")
        elif isinstance(data, list):
            rows = data
            total = len(rows)
        else:
            err = "车辆查询响应格式异常"
            return "查询失败：车辆查询响应格式异常"
        if not isinstance(rows, list):
            err = "车辆查询响应格式异常"
            return "查询失败：车辆查询响应格式异常"
        ok = True
        cars = []
        for raw in rows:
            if not isinstance(raw, dict):
                continue
            car = _pick(raw, _CAR_LIST_FIELDS)
            car["category"] = _label(CATEGORY_LABELS, car.get("category"))
            for field, limit in (("title", 100), ("tags", 100)):
                if field in car:
                    car[field] = _untrusted_text(car[field], limit)
            cars.append(car)
            card = _as_card(raw)
            ctx = base.run_context.get()
            if card and ctx is not None:
                ctx["cars"][card["carId"]] = card
        if not cars:
            return "没有查到可租车辆"
        return _dumps({"total": total if isinstance(total, int) else len(cars), "cars": cars})
    except base.BusinessError as exc:
        err = str(exc)
        return f"查询失败：{exc}"
    finally:
        log_tool_in_background("query_available_cars", args, started, ok, err)


@tool
async def get_car_detail(
    car_id: Annotated[int, Field(description="车辆 ID，必须是正整数")],
) -> str:
    """查询单辆车的详细参数、价格、押金与评分。用户问"这车怎么样""押金多少"时调用。"""
    started = base.time.perf_counter()
    ok, err = False, ""
    try:
        car = _pick(await _pkg_get(f"/internal/cars/{int(car_id)}"), _CAR_DETAIL_FIELDS)
        ok = True
        for field, labels in (("category", CATEGORY_LABELS), ("energy", ENERGY_LABELS), ("gearbox", GEARBOX_LABELS)):
            if field in car:
                car[field] = _label(labels, car[field])
        for field, limit in _CAR_DETAIL_TEXT_LIMITS.items():
            if field in car:
                car[field] = _untrusted_text(car[field], limit)
        return _dumps(car)
    except base.BusinessError as exc:
        err = str(exc)
        return f"查询失败：{exc}"
    finally:
        log_tool_in_background("get_car_detail", {"carId": car_id}, started, ok, err)


@tool
async def recommend_cars(
    car_ids: Annotated[list[int], Field(description="要展示给用户的车辆 ID 列表，按推荐顺序排列，最多 3 个")],
) -> str:
    """把你决定推荐的车辆以卡片展示给用户。先用 query_available_cars 查到候选车辆，
    再从中挑出最合适的调用本工具，最后用一两句话说明推荐理由。"""
    started = base.time.perf_counter()
    ok, err = False, ""
    ids: list[int] = []
    for car_id in car_ids or []:
        if isinstance(car_id, int) and not isinstance(car_id, bool) and car_id not in ids:
            ids.append(car_id)
    ids = ids[: settings.max_cards]
    try:
        known = (base.run_context.get() or {}).get("cars", {})
        cards: list[dict] = []
        for car_id in ids:
            card = known.get(car_id)
            if card is None:
                try:
                    card = _as_card(await _pkg_get(f"/internal/cars/{car_id}"))
                except base.BusinessError:
                    continue
            if card:
                cards.append(card)
        ok = True
        ctx = base.run_context.get()
        if ctx is not None:
            ctx["cards"] = cards
        if not cards:
            return "没有找到可以展示的车辆，请不要声称已经展示了卡片。"
        names = "、".join(f"{_untrusted_text(c['title'], 100)}（ID {c['carId']}）" for c in cards)
        return f"已向用户展示 {len(cards)} 辆车的卡片：{names}。请接着用文字简要说明推荐理由。"
    except base.BusinessError as exc:
        err = str(exc)
        return f"查询失败：{exc}"
    finally:
        log_tool_in_background("recommend_cars", {"carIds": ids}, started, ok, err)
