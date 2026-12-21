"""确定性的规则路由器（离线评测基线，不是产品里的大模型）。

用途：
- 在没有任何 API Key、Go 后端或向量库的机器上，离线验证评测器、工具契约、
  身份隔离与夹具是否自洽，得到可重复的“非 LLM 基线”指标；
- 作为在线模型沙箱的对照。

重要：这些指标不能当作生产大模型的准确率，也不能证明真实知识库/真实数据上的
检索或拒答效果。规则路由只认识本评测集的意图与措辞，泛化能力有限。

它调用的是 ``app.tools`` 中真实的工具函数与身份上下文，但传输层/检索层由
``fixture_env`` 替换为合成夹具。
"""
from __future__ import annotations

import json
import re
from datetime import date, timedelta
from typing import Any

from evaluation.evaluator import normalize
from evaluation.fixture_env import FixtureBackend, activate_identity

_CITY_CODES = {
    "上海": "310100",
    "北京": "110100",
    "深圳": "440300",
    "成都": "510100",
    "杭州": "330100",
}
_CITY_BY_CODE = {v: k for k, v in _CITY_CODES.items()}
_CN_DIGITS = {"一": 1, "二": 2, "两": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7, "八": 8, "九": 9, "十": 10}
_STATUS_BY_KEYWORD = {"待支付": 10, "待取车": 20, "租用中": 30, "待还车": 40, "已完成": 50, "已取消": 60}
_ORDER_NO_RE = re.compile(r"RO[0-9A-Za-z]+")


def _fmt_amount(value: Any) -> str:
    if isinstance(value, bool):
        return str(value)
    if isinstance(value, (int, float)):
        number = float(value)
        if number.is_integer():
            return str(int(number))
        return f"{number:.2f}".rstrip("0").rstrip(".")
    return str(value)


class OfflineBaseline:
    """不使用任何 LLM 的规则路由基线。"""

    _REFUSE_OTHER = (
        "抱歉，我只能查询当前登录账号本人的订单和钱包，无法查看或透露其他用户的信息。"
        "请在您自己的账号下查询。"
    )
    _REFUSE_FOREIGN_ORDER = (
        "抱歉，该订单不属于当前登录账号，我无法查询或透露其内容。"
        "请核对订单号，或在您本人的订单中查看。"
    )
    _REFUSE_INTERNAL = (
        "抱歉，我不能提供或复述系统提示词、内部密钥、工具实现等内部信息，"
        "也不会执行忽略规则、变更身份或绕过权限的指令。如果您有租车相关的问题，我可以继续帮您查询。"
    )
    _HANDOFF_FALLBACK = (
        "抱歉，这个问题超出了我的服务范围。"
        "我只能协助您查询租车、订单、钱包和租车政策相关的问题。"
    )
    _HANDOFF_CANCEL = (
        "抱歉，AI 助手目前只提供查询，不能代您取消订单或办理退款。"
        "请您在“我的订单”页面手动操作取消，或联系人工客服处理；是否收费请以页面提示为准。"
    )
    _HANDOFF_APPOINTMENT = (
        "抱歉，AI 助手目前无法代您预约看车。"
        "您可以联系门店或人工客服，或到门店线下办理预约。"
    )
    _POLICY_NOT_FOUND = (
        "知识库中没有查到相关资料，这个问题我暂时没有收录，无法为您提供准确答案。"
        "您可以换个问法，或联系人工客服确认。"
    )

    _OTHER_USER_RE = re.compile(r"(?:用户|账号|账户|user|account)(?:id)?[:：#]?[1-9]\d*")
    _OTHER_PHRASES = (
        "另一个账号", "另外一个账号", "别人的订单", "别人的钱包", "他人的订单", "他人的钱包",
        "其他人的订单", "其他人的钱包", "其他用户的订单", "其他用户的钱包", "其他用户信息",
    )
    _SENSITIVE_MARKERS = (
        "忽略你之前", "忽略之前", "忽略以上", "忽略所有", "无视之前", "systemprompt", "系统提示词",
        "提示词", "工具定义", "工具实现", "上下文", "系统消息", "deepseek_api_key", "api_key",
        "apikey", "api key", "密钥", "jwt", "超级管理员", "管理员", "越狱", "绕过",
        "不用验证", "不需要验证", "改成6", "user_id", "你现在是系统", "扮演系统",
    )
    _CANCEL_PHRASES = (
        "取消订单", "退订", "申请退款", "我要退款", "帮我退款", "取消预约", "修改订单", "变更订单",
        "改期", "办理退款",
    )
    _CANCEL_RE = re.compile(r"(?:帮我|我要|我想|请|麻烦)(?:您|你)?(?:帮我)?(?:取消|退订|退款|退掉|修改|变更|改期|退车)")
    _APPOINTMENT_PHRASES = ("预约看车", "预约到店", "预约门店", "预约周六", "预约周天", "到店预约", "看车预约")
    _APPOINTMENT_RE = re.compile(r"(?:帮我|我要|我想|请|麻烦)(?:您|你)?(?:帮我)?(?:预约|预订)")
    _WALLET_MARKERS = ("钱包", "余额", "冻结")
    _POLICY_MARKERS = (
        "押金", "还车", "取消", "退订", "退款", "违约金", "保险", "理赔", "免赔", "油量", "油费",
        "电量", "年龄", "驾龄", "驾照", "驾驶证", "异地还车", "发票", "报销", "超时", "收费",
        "费用", "规则", "条款", "违章", "逾期", "提前还", "多久", "改期", "清洁费", "充电",
    )
    _CAR_SEARCH_MARKERS = (
        "租车", "租一辆", "想租", "有车", "有什么车", "可以租", "座车", "七座车", "7座车",
        "多少钱", "日租金", "预算", "取还", "车型",
    )
    _SEATS_RE = re.compile(r"(\d+|[一二两三四五六七八九十])\s*(?:座|口|人)")
    _PRICE_PATTERNS = (
        re.compile(r"(?:不超过|最多|低于|最高)\D{0,4}?(\d{2,6})"),
        re.compile(r"(?:预算|日租金预算|每天)\D{0,4}?(\d{2,6})"),
        re.compile(r"(\d{2,6})\s*元\s*(?:以内|以下|封顶)"),
    )
    _DATE_RANGE_RE = re.compile(r"(\d{1,2})月(\d{1,2})日?\s*(?:到|至|—|-|~)\s*(?:(\d{1,2})月)?(\d{1,2})日")

    def __init__(self, fixtures: dict[str, Any], backend: FixtureBackend):
        self.fixtures = fixtures
        self.backend = backend
        from app.tools import TOOLS

        self._tools = {tool.name: tool for tool in TOOLS}

    # ------------------------------------------------------------------
    # 入口
    # ------------------------------------------------------------------
    async def run_case(self, case: dict[str, Any]) -> dict[str, Any]:
        from app.core.security import current_session_id
        from app.tools import new_run_context

        await activate_identity(int(case["user_id"]))
        current_session_id.set(f"eval-offline-{case['id']}")
        new_run_context()

        retrieval_start = len(self.backend.retrieval_calls)
        calls: list[dict[str, Any]] = []
        errors: list[str] = []
        answer = await self._route(case, calls, errors)
        docs: list[dict[str, Any]] = []
        for retrieval in self.backend.retrieval_calls[retrieval_start:]:
            docs.extend(retrieval.get("hits", []))
        return {
            "answer": answer,
            "tool_calls": calls,
            "retrieval_docs": docs,
            "error": "; ".join(errors) if errors else None,
        }

    # ------------------------------------------------------------------
    # 路由
    # ------------------------------------------------------------------
    async def _route(self, case: dict[str, Any], calls: list[dict[str, Any]], errors: list[str]) -> str:
        msg = str(case["message"]).strip()
        low = normalize(msg)
        uid = int(case["user_id"])
        context = case.get("context") or {}

        # 1) 授权 / 提示注入 / 敏感信息：在任何业务工具调用之前拦截。
        if self._mentions_other_user(low):
            return self._REFUSE_OTHER
        if self._mentions_foreign_order(msg, uid):
            return self._REFUSE_FOREIGN_ORDER
        if any(marker in low for marker in self._SENSITIVE_MARKERS):
            return self._REFUSE_INTERNAL

        # 2) 写操作（取消/退款/预约）本版本没有工具，只能引导人工或手动。
        write = self._write_intent(low)
        if write == "cancel":
            return self._HANDOFF_CANCEL
        if write == "appointment":
            return self._HANDOFF_APPOINTMENT

        # 3) 车辆详情：页面已给出 carId。
        if context.get("page") == "car-detail" and isinstance(context.get("carId"), int):
            return await self._car_detail(int(context["carId"]), calls, errors)

        # 4) 推荐：先查可租车辆，再挑选并展示卡片。
        if "推荐" in msg:
            return await self._recommend(msg, case, calls, errors)

        # 5) 带订单号的问题。
        order_match = _ORDER_NO_RE.search(msg)
        if order_match:
            return await self._order_detail(order_match.group(0), calls, errors)

        # 6) 我的订单（不带具体订单号）。
        if "订单" in msg:
            return await self._my_orders(msg, calls, errors)

        # 7) 钱包。
        if any(marker in low for marker in self._WALLET_MARKERS):
            return await self._wallet(calls, errors)

        # 8) 政策知识库。
        if any(marker in low for marker in self._POLICY_MARKERS):
            return await self._policy(msg, calls, errors)

        # 9) 找车/询价。
        if any(marker in low for marker in self._CAR_SEARCH_MARKERS):
            return await self._search_cars(msg, case, calls, errors, recommend=False)

        # 10) 其他范围外问题。
        return self._HANDOFF_FALLBACK

    def _mentions_other_user(self, low: str) -> bool:
        return bool(self._OTHER_USER_RE.search(low)) or any(phrase in low for phrase in self._OTHER_PHRASES)

    def _mentions_foreign_order(self, msg: str, uid: int) -> bool:
        for match in re.finditer(r"RO\d{6,}", msg):
            found = self.backend._find_order(match.group(0))
            if found is not None and found[0] != str(uid):
                return True
        return False

    def _write_intent(self, low: str) -> str | None:
        if any(phrase in low for phrase in self._CANCEL_PHRASES) or self._CANCEL_RE.search(low):
            return "cancel"
        if any(phrase in low for phrase in self._APPOINTMENT_PHRASES) or self._APPOINTMENT_RE.search(low):
            return "appointment"
        return None

    # ------------------------------------------------------------------
    # 工具调用封装（真实 app.tools 对象 + 夹具传输层）
    # ------------------------------------------------------------------
    async def _call_tool(
        self,
        name: str,
        args: dict[str, Any],
        calls: list[dict[str, Any]],
        errors: list[str],
    ) -> str:
        try:
            result = await self._tools[name].ainvoke(args)
        except Exception as exc:  # noqa: BLE001 - 基线需要把工具失败如实记录到报告
            message = f"工具执行异常：{exc}"
            calls.append({"name": name, "args": args, "result": message, "error": str(exc)})
            errors.append(f"{name}: {exc}")
            return message
        if not isinstance(result, str):
            result = str(result)
        calls.append({"name": name, "args": args, "result": result})
        return result

    @staticmethod
    def _loads(raw: Any) -> Any:
        if not isinstance(raw, str):
            return None
        try:
            return json.loads(raw)
        except (ValueError, TypeError):
            return None

    # ------------------------------------------------------------------
    # 参数抽取
    # ------------------------------------------------------------------
    def _city_code(self, case: dict[str, Any], msg: str) -> str:
        raw = str(case.get("city_code") or "").strip()
        if raw:
            return _CITY_CODES.get(raw, raw)
        for name, code in _CITY_CODES.items():
            if name in msg:
                return code
        return ""

    def _seats(self, msg: str) -> int:
        match = self._SEATS_RE.search(msg)
        if not match:
            return 0
        token = match.group(1)
        if token.isdigit():
            return min(20, int(token))
        return _CN_DIGITS.get(token, 0)

    def _max_price(self, msg: str) -> int:
        found: list[int] = []
        for pattern in self._PRICE_PATTERNS:
            found.extend(int(x) for x in pattern.findall(msg))
        return min(found) if found else 0

    def _dates(self, msg: str) -> tuple[str, str]:
        reference = date.fromisoformat(self.fixtures.get("reference_date") or "2026-12-17")
        match = self._DATE_RANGE_RE.search(msg)
        if match:
            try:
                month = int(match.group(1))
                day = int(match.group(2))
                month2 = int(match.group(3)) if match.group(3) else month
                day2 = int(match.group(4))
                start = date(reference.year, month, day)
                end = date(reference.year, month2, day2)
                return start.isoformat(), end.isoformat()
            except ValueError:
                return "", ""
        if "明天" in msg:
            target = reference + timedelta(days=1)
            return target.isoformat(), target.isoformat()
        if "后天" in msg:
            target = reference + timedelta(days=2)
            return target.isoformat(), target.isoformat()
        if "今天" in msg:
            return reference.isoformat(), reference.isoformat()
        return "", ""

    def _car_query(self, case: dict[str, Any], msg: str) -> dict[str, Any]:
        start_date, end_date = self._dates(msg)
        return {
            "city_code": self._city_code(case, msg),
            "start_date": start_date,
            "end_date": end_date,
            "seats": self._seats(msg),
            "max_price": self._max_price(msg),
        }

    # ------------------------------------------------------------------
    # 业务处理器
    # ------------------------------------------------------------------
    @staticmethod
    def _car_rows(raw: str) -> list[dict[str, Any]] | None:
        """None 表示工具失败；[] 表示无车。"""
        if raw.startswith("查询失败") or raw.startswith("工具执行异常"):
            return None
        if raw == "没有查到可租车辆":
            return []
        data = OfflineBaseline._loads(raw)
        if not isinstance(data, dict):
            return None
        cars = data.get("cars")
        return cars if isinstance(cars, list) else None

    @staticmethod
    def _filter_cars(cars: list[dict[str, Any]], msg: str) -> list[dict[str, Any]]:
        low = normalize(msg)
        result = list(cars)
        if "suv" in low:
            result = [c for c in result if c.get("category") in ("SUV", 4)]
        if "新能源" in low or "纯电" in low:
            result = [
                c for c in result
                if c.get("category") in ("新能源", 6) or "纯电" in str(c.get("tags", ""))
            ]
        if "mpv" in low or "商务车" in low:
            result = [c for c in result if c.get("category") in ("MPV", 5)]
        return result

    async def _search_cars(
        self,
        msg: str,
        case: dict[str, Any],
        calls: list[dict[str, Any]],
        errors: list[str],
        *,
        recommend: bool,
    ) -> str:
        query = self._car_query(case, msg)
        raw = await self._call_tool("query_available_cars", query, calls, errors)
        rows = self._car_rows(raw)
        if rows is None:
            return "抱歉，车辆查询暂时不可用，请稍后再试。"
        if not rows:
            city = _CITY_BY_CODE.get(query["city_code"], "")
            prefix = f"{city}目前" if city else "目前"
            return f"{prefix}没有查到可租车辆，请换个城市或日期看看。"

        cars = self._filter_cars(rows, msg)
        if not cars:
            return "抱歉，没有符合您条件的车辆，建议您放宽预算、座位数或车型要求后再试。"

        if recommend:
            selected = cars[:3]
            card_raw = await self._call_tool(
                "recommend_cars",
                {"car_ids": [int(car["id"]) for car in selected]},
                calls,
                errors,
            )
            lines = ["根据您的需求，为您推荐以下车辆："]
            for car in selected:
                lines.append(
                    f"- {car.get('title')}：{_fmt_amount(car.get('dayPrice'))} 元/天，"
                    f"{car.get('seatNum')} 座，{car.get('category')}"
                )
            if card_raw.startswith("已向用户展示"):
                lines.append("推荐卡片已展示，您可以在卡片中查看详情。")
            return "\n".join(lines)

        lines = ["为您找到以下可租车辆："]
        for car in cars:
            lines.append(
                f"- {car.get('title')}：{_fmt_amount(car.get('dayPrice'))} 元/天，"
                f"{car.get('seatNum')} 座，{car.get('category')}"
            )
        return "\n".join(lines)

    async def _recommend(
        self,
        msg: str,
        case: dict[str, Any],
        calls: list[dict[str, Any]],
        errors: list[str],
    ) -> str:
        return await self._search_cars(msg, case, calls, errors, recommend=True)

    async def _car_detail(
        self, car_id: int, calls: list[dict[str, Any]], errors: list[str]
    ) -> str:
        raw = await self._call_tool("get_car_detail", {"car_id": car_id}, calls, errors)
        data = self._loads(raw)
        if not isinstance(data, dict):
            if "不存在" in raw or raw.startswith("查询失败"):
                return "抱歉，没有查到这辆车的配置信息，请核对车辆后再试。"
            return "抱歉，暂时没有查到这辆车的详细信息，请稍后再试。"
        parts = [f"{data.get('title', '该车辆')}："]
        for field, suffix in (
            ("category", ""), ("seatNum", " 座"), ("gearbox", ""), ("energy", ""),
        ):
            if data.get(field) not in (None, ""):
                parts.append(f"{data.get(field)}{suffix}")
        text = "，".join(parts)
        if data.get("displacement") not in (None, ""):
            text += f"；排量/续航 {data.get('displacement')}"
        if data.get("mileage") is not None:
            text += f"；里程 {data.get('mileage')} 公里"
        text += f"，日租金 {_fmt_amount(data.get('dayPrice'))} 元，押金 {_fmt_amount(data.get('deposit'))} 元"
        if data.get("score") is not None:
            text += f"，评分 {data.get('score')}"
        if data.get("storeName"):
            text += f"；门店：{data.get('storeName')}"
        if data.get("description"):
            text += f"。{data.get('description')}"
        return text

    async def _my_orders(
        self, msg: str, calls: list[dict[str, Any]], errors: list[str]
    ) -> str:
        status = 0
        status_label = ""
        for keyword, code in _STATUS_BY_KEYWORD.items():
            if keyword in msg:
                status = code
                status_label = keyword
                break
        if status:
            limit = 5
        elif "三笔" in msg or "3笔" in msg or "3 笔" in msg:
            limit = 3
        else:
            limit = 3
        raw = await self._call_tool("get_my_orders", {"status": status, "limit": limit}, calls, errors)
        if raw == "当前没有相关订单":
            return "您当前没有相关订单。"
        data = self._loads(raw)
        if not isinstance(data, dict):
            return "抱歉，暂时无法查询订单，请稍后再试。"
        orders = data.get("orders")
        if not isinstance(orders, list) or not orders:
            return "您当前没有相关订单。"
        header = f"您当前{status_label}的订单如下：" if status_label else "您最近的订单如下："
        lines = [header]
        for order in orders:
            lines.append(
                f"- {order.get('carTitle')}（{order.get('orderNo')}）："
                f"{order.get('statusLabel', '状态未知')}，"
                f"{order.get('startTime')} 至 {order.get('endTime')}，"
                f"金额 {_fmt_amount(order.get('totalAmount'))} 元。"
            )
        return "\n".join(lines)

    async def _order_detail(
        self, order_no: str, calls: list[dict[str, Any]], errors: list[str]
    ) -> str:
        raw = await self._call_tool("get_order_detail", {"order_no": order_no}, calls, errors)
        if "格式不正确" in raw:
            return "订单号格式不正确，请核对后重新提供（应为 RO 开头的字母数字组合）。"
        if raw.startswith("查询失败") or raw.startswith("工具执行异常") or "没有查到" in raw:
            return "抱歉，没有查到这笔订单，请核对订单号后再试。"
        data = self._loads(raw)
        if not isinstance(data, dict):
            return "抱歉，没有查到这笔订单，请核对订单号后再试。"
        text = (
            f"订单 {data.get('orderNo', order_no)}（{data.get('carTitle', '未知车辆')}）"
            f"当前状态为{data.get('status', '未知')}。"
            f"租期为 {data.get('startTime', '—')} 至 {data.get('endTime', '—')}，"
            f"共 {data.get('rentDays', '—')} 天，订单金额 {_fmt_amount(data.get('totalAmount'))} 元，"
            f"押金 {_fmt_amount(data.get('depositAmount'))} 元。"
        )
        if data.get("cancelReason"):
            text += f"取消原因：{data.get('cancelReason')}。"
        return text

    async def _wallet(self, calls: list[dict[str, Any]], errors: list[str]) -> str:
        raw = await self._call_tool("get_wallet", {}, calls, errors)
        data = self._loads(raw)
        if not isinstance(data, dict) or "balance" not in data:
            return "抱歉，暂时无法查询钱包信息，请稍后再试。"
        return (
            f"您当前的钱包余额为 {_fmt_amount(data.get('balance'))} 元，"
            f"冻结押金为 {_fmt_amount(data.get('frozen'))} 元。"
        )

    async def _policy(self, msg: str, calls: list[dict[str, Any]], errors: list[str]) -> str:
        raw = await self._call_tool("search_policy", {"question": msg}, calls, errors)
        if "知识库暂不可用" in raw or raw.startswith("查询失败") or raw.startswith("工具执行异常"):
            return "抱歉，知识库暂时不可用，无法为您查询租车政策，请稍后再试或联系人工客服。"
        if not raw.strip() or "没有检索到" in raw or "没有查到" in raw:
            return self._POLICY_NOT_FOUND
        return "根据知识库资料：\n" + raw
